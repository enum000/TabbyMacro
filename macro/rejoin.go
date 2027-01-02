package main

import (
	"errors"
	"fmt"
	"image"
	"math"
	"time"
)

// Ресет не вернул к улью. Чаще всего это значит, что улья больше нет: игра потеряла связь, и человека пересадило на другой сервер.
// Раньше макрос делал шесть ресетов и вставал до утра. Теперь он заходит в игру снова и занимает свободный улей.

const (
	gameLink   = "roblox://placeId=1537690962" // Bee Swarm Simulator
	joinMost   = 4 * time.Minute               // столько игра загружается на слабом компьютере
	freeTries  = 2                             // столько раз искать свободный улей, прежде чем открыть игру заново
	joinTries  = 3                             // столько раз подряд заходить, если ни одного круга не вышло
	kickedWait = 2 * time.Minute               // игра не предлагает вернуться: вдруг человек сам зашёл с телефона
	shutWait   = 30 * time.Second              // столько ждать, не вернётся ли окно само
	spawnFar   = 59.                           // от места, где появляются без улья, до ряда ульев
	spawnHive  = 4                             // напротив него этот улей
)

var errKicked = errors.New("игра отключила от сервера, и вернуться не получилось. Зайди в Bee Swarm, займи улей и нажми старт")

// dialog — окно Roblox посреди экрана: «Disconnected». Кнопка белая, рядом с ней бывает вторая, тёмная.
type dialog struct {
	box    image.Rectangle
	button image.Rectangle
	alone  bool // кнопка одна: игра предлагает только выйти
}

func dialogArea(size image.Point) image.Rectangle {
	return image.Rect(size.X/2-480, size.Y/2-300, size.X/2+480, size.Y/2+300).Intersect(image.Rectangle{Max: size})
}

// findDialog ищет такое окно: ровный тёмно-серый прямоугольник, а в нижней его части ровная белая кнопка.
func findDialog(img *image.RGBA) (d dialog, ok bool) {
	b := img.Bounds()
	count, base := map[rgb]int{}, rgb{}
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			if c := at(img, x, y); max(c.r, c.g, c.b) <= 80 && max(c.r, c.g, c.b)-c.min() <= 14 && max(c.r, c.g, c.b) >= 16 {
				count[c]++
				if count[c] > count[base] {
					base = c
				}
			}
		}
	}
	if count[base] < 600 {
		return d, false
	}
	// строки, где этот цвет занимает середину экрана
	mid := (b.Min.X + b.Max.X) / 2
	flat := func(x, y int) bool { return sameColor(at(img, x, y), base, 3) }
	left, right := b.Max.X, b.Min.X
	top, bottom, n := -1, -1, 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		run := 0
		for x := mid - 110; x < mid+110; x += 2 {
			run += btoi(flat(x, y))
		}
		if run < 100 {
			continue
		}
		if top < 0 {
			top = y
		}
		bottom, n = y+1, n+1
		l, r := mid-100, mid+100
		for l > b.Min.X && flat(l-1, y) {
			l--
		}
		for r < b.Max.X && flat(r, y) {
			r++
		}
		left, right = min(left, l), max(right, r)
	}
	d.box = image.Rect(left, top, right, bottom)
	if n < 30 || d.box.Dx() < 260 || d.box.Dx() > 860 || d.box.Dy() < 110 || d.box.Dy() > 560 {
		return d, false
	}
	in, all := 0, 0
	for y := d.box.Min.Y; y < d.box.Max.Y; y += 3 {
		for x := d.box.Min.X; x < d.box.Max.X; x += 3 {
			all++
			in += btoi(flat(x, y))
		}
	}
	if in*100 < all*55 {
		return d, false
	}
	// белая кнопка: одинаковые строки белого цвета, слова на ней тёмные и посередине
	for y := d.box.Min.Y + d.box.Dy()/2; y < d.box.Max.Y; y++ {
		from, best := -1, image.Rectangle{}
		for x := d.box.Min.X; x <= d.box.Max.X; x++ {
			if x < d.box.Max.X && at(img, x, y).min() >= 235 {
				if from < 0 {
					from = x
				}
				continue
			}
			if from >= 0 && x-from > best.Dx() {
				best = image.Rect(from, y, x, y+1)
			}
			from = -1
		}
		if best.Dx() >= 90 && best.Dx() > d.button.Dx()-6 {
			if d.button.Empty() {
				d.button = best
			} else {
				d.button = d.button.Union(best)
			}
		}
	}
	if d.button.Dy() < 22 || d.button.Dy() > 90 {
		return d, false
	}
	d.alone = d.button.Dx()*10 > d.box.Dx()*6
	return d, true
}

// cutOff: связь с игрой потеряна. still — на экране вообще ничего не движется, а в живой игре всегда летают пчёлы.
func (e *Engine) cutOff() (d dialog, seen, still bool, err error) {
	size, ok := e.g.Window()
	if !ok {
		return
	}
	area := dialogArea(size)
	first, errA := e.g.Capture(area)
	if errA != nil {
		return
	}
	still = true
	for range 3 {
		if err = e.sleep(500 * time.Millisecond); err != nil {
			return
		}
		next, errB := e.g.Capture(area)
		if errB != nil {
			return d, false, false, nil
		}
		still = still && moving(first, next) < .002
	}
	if d, seen = findDialog(first); seen || !still {
		return d, seen && still, false, nil
	}
	live, err := e.answers()
	return d, false, !live, err
}

// answers: игра слушается клавиш. Поворачивает камеру на шаг и обратно и смотрит, поменялся ли вид: в тихом месте на экране
// может ничего не двигаться и в живой игре.
func (e *Engine) answers() (bool, error) {
	size, ok := e.g.Window()
	if !ok {
		return false, nil
	}
	area := dialogArea(size)
	a, errA := e.g.Capture(area)
	if err := e.spin(1); err != nil {
		return false, err
	}
	if err := e.sleep(300 * time.Millisecond); err != nil {
		return false, err
	}
	b, errB := e.g.Capture(area)
	if err := e.spin(-1); err != nil {
		return false, err
	}
	return errA == nil && errB == nil && moving(a, b) > .1, nil
}

// moving — какая доля точек поменялась.
func moving(a, b *image.RGBA) float64 {
	n, moved := 0, 0
	r := a.Bounds().Intersect(b.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y += 6 {
		for x := r.Min.X; x < r.Max.X; x += 6 {
			n++
			moved += btoi(!sameColor(at(a, x, y), at(b, x, y), 6))
		}
	}
	return float64(moved) / float64(max(1, n))
}

// regain возвращает в игру и к улью, когда ресет не помог. Ошибка — вернуться нельзя. again — не помог уже не первый раз: если
// окна о связи нет, а игра не слушается, закрывать её с первого раза рано, мешать могло открытое меню.
func (e *Engine) regain(cfg Config, again bool) error {
	e.releaseAll()
	d, seen, still, err := e.cutOff()
	if err != nil {
		return err
	}
	if still && !again {
		return nil
	}
	fresh := false
	if seen || still {
		if e.joins++; e.joins > joinTries {
			return errKicked
		}
		if err := e.rejoin(d, seen); err != nil {
			return err
		}
		fresh = true
	}
	return e.claim(cfg, fresh)
}

// cameBack: круг кончился ошибкой, после которой макрос останавливается. Если дело в потерянной связи, он вернётся в игру и
// продолжит, а если нет, остановится с той же ошибкой.
func (e *Engine) cameBack(cfg Config, why error) error {
	if _, open := e.g.Window(); !cfg.Rejoin || !open || !e.g.Focused() || errors.Is(why, errStop) {
		return why
	}
	d, seen, _, err := e.cutOff()
	if err != nil {
		return err
	}
	if !seen {
		return why
	}
	if e.joins++; e.joins > joinTries {
		return errKicked
	}
	if err := e.rejoin(d, true); err != nil {
		return err
	}
	return e.claim(cfg, true)
}

// rejoin заходит в игру снова: кнопкой в самом окне, а если не вышло или её нет, то по ссылке.
func (e *Engine) rejoin(d dialog, seen bool) error {
	e.keep("потеряна связь.png")
	e.stage(0)
	e.say("Игра отключилась от сервера, захожу снова")
	defer e.hitch("Захожу в игру снова")()
	if seen && !d.alone {
		if err := e.poke(d.button.Min.Add(d.button.Size().Div(2))); err != nil {
			return err
		}
		if in, err := e.joined(joinMost / 2); err != nil {
			return err
		} else if in {
			e.mishap("errand", true, "Связь пропала, вернулся в игру кнопкой Reconnect")
			return nil
		}
	} else if seen {
		if err := e.sleep(kickedWait); err != nil {
			return err
		}
	}
	if err := e.relaunch(); err != nil {
		return err
	}
	e.mishap("errand", true, "Связь пропала, открыл игру заново")
	return nil
}

// relaunch закрывает игру, открывает её по ссылке и ждёт, пока она загрузится.
func (e *Engine) relaunch() error {
	g, can := e.g.(interface{ Relaunch(link string) error })
	if !can {
		return errKicked
	}
	e.say("Открываю Bee Swarm заново")
	var failed error
	if err := e.brisk(func() { failed = g.Relaunch(gameLink) }); err != nil {
		return err
	} else if failed != nil {
		return errKicked
	}
	if in, err := e.joined(joinMost); err != nil {
		return err
	} else if !in {
		return errKicked
	}
	return nil
}

// anew: улей так и не нашёлся, хотя игра идёт, и макрос остановился бы до утра. Вместо этого он открывает игру заново: на новом
// сервере улей можно занять с чистого листа. why — с чем остановиться, если и это уже не помогло.
func (e *Engine) anew(cfg Config, why error) error {
	e.keep("улья не видно.png")
	e.stage(0)
	for {
		if e.joins++; !cfg.Rejoin || e.joins > joinTries {
			return why
		}
		if err := e.relaunch(); err == nil {
			break
		} else if !errors.Is(err, errKicked) {
			return err
		}
	}
	e.mishap("errand", true, "Улья не видно, открыл игру заново")
	return e.claim(cfg, true)
}

// comeForward ждёт, пока Roblox выйдет вперёд, а если его окна больше нет, открывает игру заново.
func (e *Engine) comeForward(cfg Config) error {
	err := e.awaitGame()
	if errors.Is(err, errShut) {
		return e.reopen(cfg)
	}
	return err
}

// reopen: окна Roblox больше нет, игра вылетела. Раньше макрос на этом останавливался до утра. Сначала ждёт: окно могло пропасть на миг,
// а человек мог закрыть игру сам и ещё не нажать стоп.
func (e *Engine) reopen(cfg Config) error {
	if _, can := e.g.(interface{ Relaunch(link string) error }); !cfg.Rejoin || !can {
		return errShut
	}
	e.releaseAll()
	e.stage(0)
	e.say("Roblox закрылся. Через %d с открою игру заново. Если закрыл её сам, нажми стоп", int(shutWait.Seconds()))
	defer e.hitch("Roblox закрылся, открываю заново")()
	for end := e.g.Now().Add(shutWait); e.g.Now().Before(end); {
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
		if _, back := e.g.Window(); back {
			return nil
		}
	}
	for {
		if e.joins++; e.joins > joinTries { // не загружается: может, у игры перерыв или пропал интернет
			if err := e.respite(errShut); err != nil {
				return err
			}
			e.joins = 0
			continue
		}
		if err := e.relaunch(); err == nil {
			break
		} else if !errors.Is(err, errKicked) {
			return calmed(err)
		}
	}
	e.mishap("errand", true, "Roblox закрылся, открыл игру заново")
	return calmed(e.claim(cfg, true))
}

// calmed: другое окно или рука человека помешали занять улей. Это не повод остановиться: следующий круг начнёт с ресета.
func calmed(err error) error {
	if errors.Is(err, errFocus) || errors.Is(err, errMoved) {
		return nil
	}
	return err
}

// joined ждёт, пока игра загрузится: видно рюкзак, и камера слушается.
func (e *Engine) joined(most time.Duration) (bool, error) {
	since := time.Time{}
	for from := e.g.Now(); e.g.Now().Sub(from) < most; {
		if err := e.sleep(time.Second); err != nil {
			return false, err
		}
		size, ok := e.g.Window()
		if !ok || size.X < 400 || size.Y < 300 {
			since = time.Time{}
			continue
		}
		if !e.g.Focused() {
			e.g.Focus()
			continue
		}
		e.dismiss()
		img, err := e.g.Capture(dialogArea(size))
		if err != nil {
			continue
		}
		_, bag := e.look()
		_, off := findDialog(img)
		switch {
		case !bag || off:
			since = time.Time{}
		case since.IsZero():
			since = e.g.Now()
		case e.g.Now().Sub(since) >= 4*time.Second:
			if live, err := e.answers(); err != nil {
				return false, err
			} else if !live {
				since = time.Time{}
				continue
			}
			e.screenAt = time.Time{}
			return true, e.ready()
		}
	}
	return false, nil
}

// claim занимает свободный улей. Без улья персонаж появляется напротив четвёртого и смотрит на ряд ульев. fresh — он только что
// появился и ещё никуда не ходил.
func (e *Engine) claim(cfg Config, fresh bool) error {
	e.othersSeen = 0
	for try, turned := range []int{0, 4} {
		if try > 0 || !fresh {
			if err := e.respawn(cfg); err != nil {
				return err
			}
			if e.hiveHint() != noHint { // на этот раз ресет сработал, улей на месте
				return nil
			}
		}
		e.say("Своего улья не вижу, ищу свободный")
		if err := e.camera(); err != nil {
			return err
		}
		if err := e.turn(turned); err != nil { // вдруг игра поставила спиной к ульям
			return err
		}
		n, err := e.freeHive()
		if err != nil {
			return err
		}
		if n > 0 {
			return e.moveIn(n)
		}
	}
	e.keep("не нашёл свободный улей.png")
	e.noFree++
	e.mishap("nohome", false, fmt.Sprintf("Свободный улей не нашёл, незнакомых подсказок %d, %s", e.othersSeen, e.terrain()))
	return nil
}

// freeHive идёт к ряду ульев и вдоль него, пока не увидит подсказку, и нажимает E. Возвращает номер улья, 0 — не вышло.
func (e *Engine) freeHive() (int, error) {
	defer e.want("hint")()
	defer e.releaseAll()
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	secs := func(studs float64) time.Duration { // prompt меряет дорогу временем при обычной скорости
		return time.Duration(studs / baseSpeed * float64(time.Second))
	}
	row := theMap()
	x := row.hive(spawnHive).x
	look := func(k Key, studs float64) (int, error) {
		for trod := 0.; trod < studs; {
			step := min(12, studs-trod)
			ok, err := n.prompt(k, secs(step), anyPrompt)
			if err != nil {
				return 0, err
			}
			trod += step
			if !ok {
				continue
			}
			now := x + n.east
			best := 1
			for i := 2; i <= hives; i++ {
				if math.Abs(row.hive(i).x-now) < math.Abs(row.hive(best).x-now) {
					best = i
				}
			}
			if took, err := e.take(); took || err != nil {
				return best, err
			}
			// Улей занят, а подсказка незнакомая: у соседа закрыт обмен. Проходит её целиком и смотрит дальше: раньше макрос здесь бросал
			// всю сторону и до свободного улья не доходил.
			e.othersSeen++
			n.at = e.g.Now()
			e.rested()
			if err := n.key(k, true); err != nil {
				return 0, err
			}
			was := n.east
			if _, err := n.walkTill(5*natroTile, func() bool { return !e.home() }); err != nil {
				return 0, err
			}
			trod += math.Abs(n.east - was)
		}
		return 0, nil
	}
	if got, err := look(KeyW, spawnFar+16); got > 0 || err != nil {
		return got, err
	}
	n.key(KeyW, false)
	if err := n.go1(KeyS, 4.8*natroTile); err != nil { // от стенки до середины площадок
		return 0, err
	}
	// вправо не дальше шестого: за ним пушка со своей подсказкой
	if got, err := look(KeyD, row.hive(hives).x-x+6); got > 0 || err != nil {
		return got, err
	}
	n.key(KeyD, false)
	return look(KeyA, x+n.east-row.hive(1).x+10)
}

// take нажимает E у свободного улья и смотрит, стал ли он своим.
func (e *Engine) take() (bool, error) {
	if e.trading() {
		return false, nil
	}
	if e.hiveHint() != noHint { // он и так свой
		return true, nil
	}
	was, _ := e.signNow()
	if err := e.tap(KeyE); err != nil {
		return false, err
	}
	for end := e.g.Now().Add(3 * time.Second); e.g.Now().Before(end); {
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return false, err
		}
		if s, h := e.signNow(); h == noHint || s != nil && (was == nil || s.like(was) < signSame) {
			return true, nil // подсказка поменялась или ушла, а точно ли улей теперь свой, покажет ресет
		}
	}
	return false, nil
}

// moveIn запоминает новый улей.
func (e *Engine) moveIn(hive int) error {
	cfg := e.Config()
	was := cfg.Hive
	e.say("Занял улей %d", hive)
	e.mishap("errand", true, fmt.Sprintf("Занял улей %d, был %d", hive, was))
	if was == hive {
		return nil
	}
	cfg.Hive = hive
	return e.SetConfig(cfg)
}
