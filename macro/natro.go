package main

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Движение как в Natro Macro (github.com/NatroTeam/NatroMacro, GPL-3.0). Пути и рисунки ходьбы лежат в папке natro
// такими, какими их сделали авторы. В natro/spare запасные дороги домой с нашими правками, они нужны, только если обычная не вышла. Круг тоже их: ресет, угол у пушки, пушка, поле, дорога домой в стенки, поиск улья.
// Скорость, сдачу мёда и токены ведёт сам макрос.

//go:embed natro
var natroFiles embed.FS

// natroOnly: ходит только по дорогам Natro, записи дорог в этой сборке нет.
var natroOnly = true

const natroTile = 4.0 // Natro считает шаги в клетках, одна клетка это 4 студа

// natroField — как Natro ходит по этому полю, пока человек не выбрал своё.
type natroField struct {
	id      string
	pattern string
	size    int // 1..5: XS, S, M, L, XL
	reps    int
	turn    int    // на сколько повернуть рисунок, по 45 градусов вправо
	loc     string // где ставить спринклер: "вверх", "вниз", "влево", "вправо" через пробел, пусто — посередине
	dist    int    // как далеко от середины, 1..10
	flip    bool   // рисунок в другую сторону, влево вместо вправо
	long    float64
	wide    float64 // полуразмеры поля в миллисекундах ходьбы со скоростью 18
}

var natroFields = map[string]natroField{
	"Sunflower":    {"sunflower", "cornerxsnake", 3, 4, 0, "вверх влево", 8, true, 1250, 2000},
	"Dandelion":    {"dandelion", "cornerxsnake", 3, 6, 0, "вверх влево", 10, true, 2500, 1000},
	"Mushroom":     {"mushroom", "cornerxsnake", 3, 2, 0, "вверх влево", 8, true, 1250, 1750},
	"Blue Flower":  {"blueflower", "cornerxsnake", 3, 7, 2, "", 1, false, 2750, 750},
	"Clover":       {"clover", "stationary", 2, 1, 0, "", 1, false, 2000, 1500},
	"Spider":       {"spider", "cornerxsnake", 3, 1, 0, "вверх влево", 6, true, 2000, 2000},
	"Strawberry":   {"strawberry", "cornerxsnake", 3, 1, 2, "вверх вправо", 6, true, 1500, 2000},
	"Bamboo":       {"bamboo", "cornerxsnake", 3, 3, -2, "вверх влево", 4, true, 3000, 1250},
	"Pineapple":    {"pineapple", "cornerxsnake", 3, 1, 0, "вверх влево", 8, true, 1750, 3000},
	"Stump":        {"stump", "stationary", 2, 1, 0, "", 1, false, 1500, 1500},
	"Cactus":       {"cactus", "stationary", 2, 1, 0, "", 1, false, 1500, 2500},
	"Pumpkin":      {"pumpkin", "cornerxsnake", 3, 5, 2, "вправо", 8, true, 1500, 2500},
	"Pine Tree":    {"pinetree", "cornerxsnake", 3, 3, -2, "вверх влево", 7, false, 2500, 1750},
	"Rose":         {"rose", "cornerxsnake", 3, 1, -4, "вниз вправо", 10, true, 2500, 1500},
	"Mountain Top": {"mountaintop", "cornerxsnake", 3, 3, -4, "вниз влево", 5, false, 2250, 1500},
	"Coconut":      {"coconut", "cornerxsnake", 3, 3, 2, "вправо", 6, true, 1500, 2250},
	"Pepper":       {"pepper", "cornerxsnake", 3, 5, 0, "вверх вправо", 7, false, 1500, 2250},
}

var natroSizes = [...]float64{1, .25, .5, 1, 1.5, 2}

// --- файлы ---

var natroCache sync.Map // имя файла → *ahkScript

// natroScript берёт скрипт из папки «natro» рядом с настройками, а если там такого нет, то вложенный в программу.
func natroScript(dir, name string) (*ahkScript, error) {
	if dir != "" {
		if b, err := os.ReadFile(filepath.Join(dir, "natro", filepath.FromSlash(name))); err == nil {
			return ahkParse(name, string(b))
		}
	}
	if s, ok := natroCache.Load(name); ok {
		return s.(*ahkScript), nil
	}
	b, err := natroFiles.ReadFile("natro/" + name)
	if err != nil {
		return nil, fmt.Errorf("в Natro нет такого файла: %s", name)
	}
	s, err := ahkParse(name, string(b))
	if err != nil {
		return nil, err
	}
	natroCache.Store(name, s)
	return s, nil
}

func natroHas(name string) bool {
	f, err := natroFiles.Open("natro/" + name)
	if err == nil {
		f.Close()
	}
	return err == nil
}

// --- рисунки ---

// natroPen записывает рисунок: какие клавиши зажаты и сколько пройдено.
type natroPen struct {
	held []Key
	legs []leg
}

func (p *natroPen) key(k Key, down bool) error {
	p.held = slices.DeleteFunc(slices.Clone(p.held), func(h Key) bool { return h == k })
	if down && isWalk(k) {
		p.held = append(p.held, k)
	}
	return nil
}

func (p *natroPen) tap(Key, int) error { return nil }

func (p *natroPen) walk(tiles float64) error {
	if tiles > 0 {
		p.legs = append(p.legs, leg{p.held, tiles * natroTile})
	}
	return nil
}

func (p *natroPen) wait(ms float64) error {
	if ms > 0 {
		p.legs = append(p.legs, leg{p.held, ms / 1000 * baseSpeed})
	}
	return nil
}
func (p *natroPen) soon(ms float64, _ Key) error { return p.wait(ms) }
func (p *natroPen) call(string) (bool, error)    { return false, nil }

const baseSpeed = 28

// natroLegs — рисунок Natro, готовый для ходьбы: уже повёрнутый и отражённый.
func natroLegs(id string, size float64, reps, turn int, flip, corner bool) []leg {
	b, ok := natroPatterns()[id]
	if !ok {
		return nil
	}
	s, err := natroScript("", "patterns/"+b)
	if err != nil {
		return nil
	}
	vars := map[string]ahkVal{"size": size, "reps": float64(reps), "facingcorner": 0.0}
	if corner {
		vars["facingcorner"] = 1.0
	}
	if flip {
		vars["tclrkey"], vars["afclrkey"] = "d", "a"
	}
	pen := new(natroPen)
	if s.run(pen, vars) != nil {
		return nil
	}
	for i := range pen.legs {
		pen.legs[i].keys = turnKeys(pen.legs[i].keys, turn)
	}
	return pen.legs
}

var rose8 = [8][]Key{{KeyW}, {KeyW, KeyD}, {KeyD}, {KeyS, KeyD}, {KeyS}, {KeyS, KeyA}, {KeyA}, {KeyW, KeyA}}

// turnKeys: те же клавиши, как будто камера повёрнута на n раз по 45 градусов вправо.
func turnKeys(keys []Key, n int) []Key {
	dx, dy := way(keys)
	if dx == 0 && dy == 0 {
		return nil
	}
	i := int(math.Round(math.Atan2(dx, dy) / (math.Pi / 4)))
	return rose8[((i+n)%8+8)%8]
}

// natroPatterns — рисунки по имени: файл каждого.
var natroPatterns = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	files, _ := fs.Glob(natroFiles, "natro/patterns/*.ahk")
	for _, f := range files {
		name := filepath.Base(f)
		out[strings.ToLower(strings.TrimSuffix(name, ".ahk"))] = name
	}
	return out
})

func natroPatternName(id string) string {
	return strings.TrimSuffix(natroPatterns()[id], ".ahk")
}

// --- ходьба ---

// natroWalk ведёт персонажа по скрипту. at — когда должно было кончиться прошлое действие: паузы считаются от него,
// поэтому потраченное на само нажатие не сдвигает следующие.
type natroWalk struct {
	e      *Engine
	at     time.Time
	fired  bool         // только что нажал E: пушка должна выстрелить
	flew   bool         // улетел с пушки
	locked bool         // включил shift lock
	trod   *[]natroStep // что прошёл по дороге, если это кому-то нужно
	ink    *inkWalk     // где это на карте: только для картинки
	jumped time.Time    // когда нажал пробел
	saw    int          // сколько подсказок встретил у ульев
	alien  int          // и сколько из них не свои
	gone   int          // подсказка была, но пропала, пока он к ней возвращался
	trades int          // вместо улья предлагали обмен
	calm   bool         // ищет подсказку с остановками
	east   float64      // на сколько студов ушёл вправо, если камера не повёрнута
}

// natroStep — кусок дороги: с какими клавишами, как стояла камера и сколько прошёл.
type natroStep struct {
	keys  []Key
	yaw   int
	studs float64
}

func (e *Engine) natroRun(name string, vars map[string]ahkVal) error {
	s, err := natroScript(e.store.dir, name)
	if err != nil {
		return err
	}
	defer e.box.walks(name, e.g.Now())()
	n := &natroWalk{e: e, at: e.g.Now(), trod: new([]natroStep), ink: e.ink}
	e.trod, e.ink = n.trod, nil
	defer func() {
		e.aloft = false
		e.releaseAll()
		if n.locked { // иначе камера так и останется привязанной к персонажу
			e.g.Send(KeyShift, true)
			e.g.Send(KeyShift, false)
		}
	}()
	e.rested()
	return s.run(n, vars)
}

func (n *natroWalk) walking() bool {
	return slices.ContainsFunc([]Key{KeyW, KeyA, KeyS, KeyD}, func(k Key) bool { return n.e.held[k] })
}

func (n *natroWalk) key(k Key, down bool) error {
	if down && isWalk(k) && !n.walking() || n.at.After(n.e.g.Now()) {
		n.at = n.e.g.Now()
	}
	if k == KeySpace {
		// Повороты камеры съедают паузу, которая стоит за ними, и пробел отпускался в тот же миг. Такого прыжка игра не видит,
		// и персонаж оставался внизу. Лишнее время вернёт следующая пауза.
		if left := natroTap - n.e.g.Now().Sub(n.jumped); !down && left > 0 {
			if err := n.e.sleep(left); err != nil {
				return err
			}
		}
		n.jumped = n.e.g.Now()
	}
	if err := n.e.press(k, down); err != nil {
		return err
	}
	if k == KeyE && !down {
		n.fired, n.flew = true, true
		n.e.vigil.flies(true)
		n.e.aloft = true
	}
	return nil
}

const natroTap = 45 * time.Millisecond

func (n *natroWalk) tap(k Key, times int) (err error) {
	if k == KeyShift && times%2 == 1 {
		n.locked = !n.locked
	}
	if k == KeyLeft || k == KeyRight {
		side := 1
		if (k == KeyLeft) != n.e.flipTurn {
			side = -1
		}
		before := n.e.standing()
		defer func() {
			if err == nil {
				err = n.e.squared(before, side*times)
			}
		}()
	}
	for range times {
		if err := n.e.press(k, true); err != nil {
			return err
		}
		err := n.e.sleep(natroTap)
		n.e.press(k, false)
		if err != nil {
			return err
		}
		if err := n.e.sleep(natroTap); err != nil {
			return err
		}
	}
	if k == KeyE {
		n.fired, n.flew = true, true
		n.e.vigil.flies(true)
		n.e.aloft = true
	}
	return nil
}

func (n *natroWalk) wait(ms float64) error {
	d := time.Duration(ms * float64(time.Millisecond))
	if n.fired && d > 500*time.Millisecond {
		if err := n.launched(); err != nil {
			return err
		}
	}
	n.at = n.at.Add(d)
	if now := n.e.g.Now(); n.at.Before(now) {
		if now.Sub(n.at) > 400*time.Millisecond { // нажатия заняли больше, чем вся пауза: дальше считать отсюда
			n.at = now
		}
		return nil
	}
	return n.e.until(n.at)
}

func (n *natroWalk) soon(ms float64, k Key) error {
	at := n.at.Add(time.Duration(ms * float64(time.Millisecond)))
	if n.fired {
		if err := n.launched(); err != nil {
			return err
		}
		at = later(n.at, time.Duration(ms*float64(time.Millisecond)))
	}
	if first := at.Add(-2 * natroTap); first.After(n.e.g.Now()) {
		if err := n.e.until(first); err != nil {
			return err
		}
	}
	if err := n.tap(k, 2); err != nil {
		return err
	}
	n.at = at
	return nil
}

// launched: пушка сработала, если её подсказка пропала. Иначе E нажимается ещё раз, и время полёта идёт заново.
func (n *natroWalk) launched() error {
	n.fired = false
	e := n.e
	for try := 0; ; try++ {
		if err := e.until(n.at.Add(350 * time.Millisecond)); err != nil {
			return err
		}
		if !e.home() {
			if n.ink != nil && n.ink.next != nil {
				n.inkOn(n.ink.next)
			}
			return nil
		}
		if try == 3 {
			e.mishap("nocannon", false, e.gait())
			return errCannon
		}
		e.note("Пушка не выстрелила, жму E ещё раз")
		if err := e.press(KeyE, true); err != nil {
			return err
		}
		err := e.sleep(100 * time.Millisecond)
		e.press(KeyE, false)
		if err != nil {
			return err
		}
		n.at = e.g.Now()
	}
}

func (n *natroWalk) walk(tiles float64) error {
	_, err := n.walkTill(tiles*natroTile, nil)
	return err
}

// walkTill идёт studs, пока stop не скажет, что хватит.
func (n *natroWalk) walkTill(studs float64, stop func() bool) (bool, error) {
	e, left := n.e, studs
	if n.trod != nil {
		defer func() {
			var keys []Key
			for _, k := range []Key{KeyW, KeyA, KeyS, KeyD} {
				if e.held[k] {
					keys = append(keys, k)
				}
			}
			*n.trod = append(*n.trod, natroStep{keys, e.yaw, studs - max(0, left)})
		}()
	}
	e.aloft = false // по шагам дорога идёт только на земле
	for left > 0 {
		speed := e.pace()
		step := min(time.Duration(left/speed*float64(time.Second))+time.Microsecond, 30*time.Millisecond)
		if err := e.until(n.at.Add(step)); err != nil {
			return false, err
		}
		if err := e.standBy(); err != nil {
			return false, err
		}
		if err := e.away(); err != nil {
			return false, err
		}
		n.at = n.at.Add(e.rested())
		now := e.g.Now()
		gone := now.Sub(n.at).Seconds() * speed
		left -= gone
		n.east += gone * float64(btoi(e.held[KeyD])-btoi(e.held[KeyA]))
		n.inked(gone)
		n.at = now
		e.vigil.peek(e, time.Duration(left/speed*float64(time.Second))) // не погиб ли. Время, пока смотрит, посчитает следующий шаг
		if stop != nil && stop() {
			return true, nil
		}
	}
	return false, nil
}

func (n *natroWalk) call(name string) (bool, error) {
	switch name {
	case "nm_gotoramp":
		return true, n.ramp()
	case "nm_gotocannon":
		return true, n.cannon()
	}
	return false, nil
}

func (n *natroWalk) go1(k Key, studs float64) error {
	if err := n.key(k, true); err != nil {
		return err
	}
	_, err := n.walkTill(studs, nil)
	n.key(k, false)
	return err
}

// ramp — от улья в угол у пушки. Отдельной дороги для каждого улья нет: чем он дальше, тем дольше вправо.
func (n *natroWalk) ramp() error {
	n.e.stage(stOut)
	if road := n.ink; road != nil {
		n.inkOn(inkBetween(theMap().hive(max(1, n.e.Config().Hive)), spotXY{}))
		defer func() { n.ink = road }()
	}
	e := n.e
	for try := 0; ; try++ {
		was := e.swings
		if err := n.toWall(); err != nil {
			return err
		}
		if e.swings == was || e.loaded() || try == 2 {
			// с запасом: если персонаж идёт медленнее, чем кажется, от дальних ульев он не доходил, а в углу всё равно стенка
			if err := n.go1(KeyD, (9.2*natroHive(e.Config().Hive)-4)*natroTile*1.3+2*natroTile); err != nil {
				return err
			}
		}
		if e.swings == was || try == 2 || e.loaded() {
			return nil
		}
		// Вернуть камеру мышью точно получается не у всех, а рюкзак ещё пустой: ресет ставит её надёжнее.
		e.say("Камеру повернули мышкой у самого улья, начинаю от него заново")
		if err := e.reset(e.Config()); err != nil {
			return err
		}
		n.at = e.g.Now()
		e.rested()
	}
}

const (
	wallPeek  = 3.5 // студов ходьбы между снимками земли
	wallPeeks = 4   // столько раз подряд земля уехала, как на открытом месте, хотя впереди должна быть стенка
)

// toWall идёт от улья вперёд, до стенки за ульями: до неё 19 студов. Если персонаж прошёл намного больше и всё ещё не упёрся, значит,
// камера смотрит от улья, чего faceHive по цвету пола не заметил. Тогда макрос поворачивает её кругом и идёт к стенке снова.
func (n *natroWalk) toWall() error {
	was := n.e.swings
	if err := n.go1(KeyW, 5*natroTile); err != nil {
		return err
	}
	if n.e.swings != was && !n.e.loaded() { // ramp начнёт от улья заново
		return nil
	}
	free, err := n.open()
	if err != nil || !free {
		return err
	}
	e := n.e
	if e.faced { // у улья по полу было ясно видно, что камера стоит верно: земля уехала по другой причине, и разворот только помешал бы
		e.note("Стенки за ульем не почувствовал, но камера стоит верно. Иду дальше")
		return nil
	}
	e.keep("пошёл от улья.png")
	e.say("Пошёл не к улью, а от него, поворачиваю камеру кругом")
	if err := e.about(); err != nil {
		return err
	}
	e.pad = nil // этот отпечаток снят с повёрнутой камерой
	n.at = e.g.Now()
	e.rested()
	if err := n.go1(KeyW, 10*natroTile+wallPeek*wallPeeks); err != nil {
		return err
	}
	if free, err = n.open(); err != nil {
		return err
	}
	e.mishap("errand", !free, "Пошёл от улья, повернул камеру кругом. "+e.facing+". "+e.gait())
	return nil
}

// open: персонаж идёт вперёд и ни во что не упирается. Если по земле не понять, отвечает «нет».
func (n *natroWalk) open() (bool, error) {
	e := n.e
	if err := n.key(KeyW, true); err != nil {
		return false, err
	}
	defer n.key(KeyW, false)
	was := e.groundNow(camPitch)
	for range wallPeeks {
		if _, err := n.walkTill(wallPeek, nil); err != nil {
			return false, err
		}
		now := e.groundNow(camPitch)
		if far, sure := shifted(was, now, 0, 1, wallPeek); !sure || far < wallPeek/2 {
			return false, nil
		}
		was = now
	}
	return true, nil
}

// natroHive: у Natro первый улей стоит у пушки, а у нас там шестой.
func natroHive(hive int) float64 { return float64(hives + 1 - hive) }

const natroTries = 10

// natroPrompt — какую подсказку ищет prompt.
type natroPrompt int

const (
	cannonPrompt natroPrompt = iota // первую, кроме обмена. Если она пропала, поиск окончен
	anyPrompt                       // любую у ульев, кроме обмена. Если она пропала, идёт дальше
	ownPrompt                       // только с текстом своего улья
)

// cannon запрыгивает на выступ и идёт вправо, пока не увидит подсказку пушки. Проскочил — шагает обратно.
func (n *natroWalk) cannon() error {
	e := n.e
	defer e.want("hint")()
	e.act("Ищу пушку")
	for try := 0; try < natroTries; try++ {
		if try > 0 {
			e.say("Пушку не нашёл, возвращаюсь к улью и пробую ещё раз")
			e.keep("пушку не нашёл.png")
			if err := e.reset(e.Config()); err != nil {
				return err
			}
			n.at = e.g.Now()
			e.rested()
			if err := n.ramp(); err != nil {
				return err
			}
			e.act("Ищу пушку")
		}
		if err := n.leap(); err != nil {
			return err
		}
		if found, err := n.prompt(KeyD, 10*time.Second, cannonPrompt); err != nil {
			return err
		} else if found {
			if try > 0 {
				e.mishap("nocannon", true, e.gait())
			}
			e.stage(stField)
			n.at = e.g.Now()
			return nil
		}
	}
	e.mishap("nocannon", false, e.gait())
	return errCannon
}

// leap прыгает на выступ. Если прямо в прыжке впереди открыли другое окно, клавиши отпустились, и он прыгает ещё раз.
func (n *natroWalk) leap() error {
	was := n.e.stood
	if err := n.leap1(); err != nil || n.e.stood == was {
		return err
	}
	return n.leap1()
}

func (n *natroWalk) leap1() error {
	e := n.e
	for _, k := range []Key{KeySpace, KeyD} {
		if err := n.key(k, true); err != nil {
			return err
		}
	}
	if err := e.sleep(100 * time.Millisecond); err != nil {
		return err
	}
	e.press(KeySpace, false)
	n.at = e.g.Now()
	if _, err := n.walkTill(2*natroTile, nil); err != nil {
		return err
	}
	if err := n.key(KeyW, true); err != nil {
		return err
	}
	_, err := n.walkTill(1.5*natroTile, nil)
	n.key(KeyW, false)
	return err
}

// prompt идёт в сторону k, пока не появится синяя подсказка. Если она мелькнула и пропала, возвращается по шагу: мог проскочить.
func (n *natroWalk) prompt(k Key, most time.Duration, kind natroPrompt) (bool, error) {
	e := n.e
	since := 0. // сколько прошёл без остановки
	for left := most.Seconds() * baseSpeed; left > 0; {
		if !e.held[k] {
			if err := n.key(k, true); err != nil {
				return false, err
			}
		}
		saw, err := n.walkTill(e.pace()*.05, e.home)
		if err != nil {
			return false, err
		}
		left -= e.pace() * .05
		if since += e.pace() * .05; !saw && n.calm && since >= calmStep { // на бегу подсказка может не успеть показаться
			n.key(k, false)
			if saw, err = e.hinted(calmWait); err != nil {
				return false, err
			}
			n.at, since = e.g.Now(), 0
		}
		if !saw {
			continue
		}
		since = 0
		n.saw++
		// подсказка обмена с игроком узнаётся по тексту, а пока она выезжает, его не прочесть
		n.key(k, false)
		if err = e.sleep(150 * time.Millisecond); err != nil {
			return false, err
		}
		n.at = e.g.Now()
		if e.trading() {
			n.trades++
			continue
		}
		if kind == ownPrompt {
			ok, err := e.ownSoon(450 * time.Millisecond)
			if err != nil {
				return false, err
			}
			n.at = e.g.Now()
			if !ok { // это чья-то ещё подсказка: пройти её целиком и смотреть дальше
				n.alien++
				if err = n.key(k, true); err != nil {
					return false, err
				}
				if _, err = n.walkTill(5*natroTile, func() bool { return !e.home() }); err != nil {
					return false, err
				}
				left -= 5 * natroTile
				continue
			}
		}
		// Свой текст прочитан, значит, это точно свой улей, и ждать, не мелькнула ли чужая подсказка, незачем.
		if kind == ownPrompt {
			if ok, err := e.steadyHint(ownStill); ok || err != nil {
				return ok, err
			}
		}
		tries, back := natroTries, 0.
		if kind != cannonPrompt {
			tries = 4 // столько хватает, чтобы вернуться, если пробежал свой улей
		}
		for range tries {
			if ok, err := e.stillSoon(); ok || err != nil {
				return ok, err
			}
			n.at = e.g.Now()
			if kind != cannonPrompt && e.trading() {
				break
			}
			if err := n.go1(turnKeys([]Key{k}, 4)[0], 1.5*natroTile); err != nil {
				return false, err
			}
			back += 1.5 * natroTile
		}
		if kind == cannonPrompt {
			return false, nil
		}
		n.gone++
		// Мелькнула и пропала: сосед отошёл от своего улья. Свой улей дальше, и макрос продолжает путь к нему.
		if err := n.key(k, true); err != nil {
			return false, err
		}
		if _, err := n.walkTill(back+natroTile, nil); err != nil {
			return false, err
		}
		left -= natroTile
	}
	n.key(k, false)
	return false, nil
}

func (e *Engine) natroVars(cfg Config) map[string]ahkVal {
	how := "Cannon"
	if cfg.OnFoot {
		how = "Walk"
	}
	bees := 24.0 // с жёлтой пушкой, но с Pine Tree пешком: короткую дорогу через синюю пушку включает человек
	if cfg.BlueGun {
		bees = 50
	}
	return map[string]ahkVal{"movemethod": how, "hiveslot": natroHive(e.Config().Hive), "hivebees": bees}
}

// natroFlies: есть ли до поля и полёт, и дорога пешком.
func natroFlies(field string) bool {
	return !slices.Contains([]string{"Sunflower", "Dandelion", "Mushroom", "Coconut", "Pepper"}, field)
}

func natroRoad(kind, field string) (string, error) {
	f, ok := natroFields[field]
	if !ok {
		return "", errors.New("нет дороги до поля «" + field + "»")
	}
	return "paths/" + kind + "-" + f.id + ".ahk", nil
}

const natroLand = 500 * time.Millisecond

const natroMisses = 3

// natroSwap: пушка на это поле не попадает, пора идти пешком. Пешком выбирает человек, сам макрос — только после трёх промахов подряд.
func (e *Engine) natroSwap(cfg Config, field string) bool {
	return !cfg.OnFoot && e.natroMiss[field] >= natroMisses && natroFlies(field)
}

// natroOut — от улья до места, где ставится спринклер.
func (e *Engine) natroOut(cfg Config, field string) error {
	name, err := natroRoad("gtf", field)
	if err != nil {
		return err
	}
	e.passed = nil
	if e.natroSwap(cfg, field) {
		cfg.OnFoot = true
		e.note("С пушки три раза подряд на поле не попал, иду пешком")
	}
	e.ink = e.natroInked(cfg, field, false)
	if err := e.natroRun(name, e.natroVars(cfg)); err != nil {
		return err
	}
	if err := e.sleep(natroLand); err != nil { // с некоторых пушек персонаж ещё падает
		return err
	}
	e.fieldYaw = e.yaw
	e.stage(0)
	e.act("Встаю на место")
	e.keep("прибыл на " + fileName(field) + ".png")
	return nil
}

// natroSet — как Natro ходит по этому полю, с правками человека.
func (c Config) natroSet(field string) natroField {
	f, s := natroFields[field], c.PerField[field]
	if s.Reps > 0 {
		f.reps = s.Reps
	}
	if s.Loc != "" {
		f.loc, f.dist = strings.TrimSpace(strings.ReplaceAll(s.Loc, "середина", "")), max(1, f.dist)
	}
	if s.Dist > 0 {
		f.dist = s.Dist
	} else if c.smart(field) {
		f.dist = min(f.dist, wiseDist)
	}
	if s.Flip != 0 {
		f.flip = s.Flip > 0
	}
	return f
}

// far — сколько студов от середины поля до спринклера вдоль стороны, по которой от середины до края идти ms.
func (f natroField) far(ms float64) float64 { return ms * 18 / 1000 * float64(f.dist) / 10 }

// stand — где спринклер от середины поля: x вправо, y вперёд, если смотреть камерой.
func (f natroField) stand() (p spotXY) {
	for _, s := range strings.Fields(f.loc) {
		switch s {
		case "вверх":
			p.y = f.far(f.long)
		case "вниз":
			p.y = -f.far(f.long)
		case "влево":
			p.x = -f.far(f.wide)
		case "вправо":
			p.x = f.far(f.wide)
		}
	}
	return p
}

// natroPlace: сначала к месту спринклера, потом спринклеры, как это делает Natro.
func (e *Engine) natroPlace(cfg Config, field string) error {
	f := cfg.natroSet(field)
	defer e.releaseAll()
	if cfg.Sprinkler == 0 {
		e.act("Встаю на место")
	} else {
		e.act("Ставлю спринклер")
	}
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	fb, lr := KeyW, KeyA
	for _, s := range strings.Fields(f.loc) {
		var err error
		switch s {
		case "вверх":
			fb, err = KeyS, n.go1(KeyW, f.far(f.long))
		case "вниз":
			err = n.go1(KeyS, f.far(f.long))
		case "влево":
			lr, err = KeyD, n.go1(KeyA, f.far(f.wide))
		case "вправо":
			err = n.go1(KeyD, f.far(f.wide))
		}
		if err != nil {
			return err
		}
	}
	if cfg.Sprinkler == 0 {
		return nil
	}
	back := []Key{fb, lr, turnKeys([]Key{fb}, 4)[0]}
	for i := 0; i < cfg.SprCount; i++ {
		if i > 0 {
			n.at = e.g.Now()
			if err := n.go1(back[i-1], 18); err != nil {
				return err
			}
			if err := e.tap(KeySpace); err != nil { // без прыжка новый спринклер заменит прошлый
				return err
			}
		}
		if err := e.tap(slotKey(cfg.Sprinkler)); err != nil {
			return err
		}
		if err := e.sleep(time.Duration(btoi(i > 0)) * 900 * time.Millisecond); err != nil {
			return err
		}
	}
	for i := cfg.SprCount - 1; i > 0; i-- { // вернуться к первому
		n.at = e.g.Now()
		if err := n.go1(turnKeys([]Key{back[i-1]}, 4)[0], 18); err != nil {
			return err
		}
	}
	return nil
}

// natroSpot возвращает к месту, где начал фармить: x вправо и y вперёд от него он сейчас. deep — сначала вперёд или назад.
func (e *Engine) natroSpot(x, y float64, deep bool) error {
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	type side struct {
		plus, minus Key
		far         float64
	}
	sides := []side{{KeyA, KeyD, x}, {KeyS, KeyW, y}}
	if deep {
		sides[0], sides[1] = sides[1], sides[0]
	}
	for _, s := range sides {
		k := s.plus
		if s.far < 0 {
			k = s.minus
		}
		if far := min(math.Abs(s.far), 80); far > 1 {
			if err := n.go1(k, far); err != nil {
				return err
			}
		}
	}
	return nil
}

// natroHome — с любого места поля к своему улью. Дорога сама выравнивается о стенки, а у ульев макрос идёт влево,
// пока не увидит подсказку. here — нашёл, selling — улей уже делает мёд.
func (e *Engine) natroHome(cfg Config, field string) (here, selling bool, err error) {
	name, err := natroRoad("wf", field)
	if err != nil {
		return false, false, err
	}
	bad := e.natroBad[field]
	if bad >= 4 && bad%6 > 1 && !e.loaded() { // дорога домой раз за разом не выходит: ресет быстрее, если терять нечего. Изредка пробует её снова
		e.natroBad[field]++
		return false, false, nil
	}
	e.stage(stWall)
	if err := e.turn(around8(e.fieldYaw - e.yaw)); err != nil {
		return false, false, err
	}
	vars := e.natroVars(cfg)
	vars["hiveslot"] = 0.0 // для третьего улья Natro кончает дорогу прямо у него, а промахнуться там легко: пусть идёт до пушки, как для всех
	spare := false         // прошлый раз по дороге авторов не дошёл: у некоторых полей есть запасная
	if bad%2 == 1 && !cfg.BlueGun {
		if other := "spare/" + filepath.Base(name); natroHas(other) {
			name, spare = other, true
		}
	}
	e.ink = e.natroInked(cfg, field, true)
	if err := e.natroRun(name, vars); err != nil {
		return false, false, err
	}
	if err := e.turn(around8(-e.yaw)); err != nil {
		return false, false, err
	}
	e.yaw = 0
	e.stage(stHome)
	if ok, err := e.hinted(300 * time.Millisecond); err != nil {
		return false, false, err
	} else if !ok && bad%2 == 1 && !spare { // после неудачи пробует то с этим концом, то как у авторов
		if err := e.natroAgain(); err != nil {
			return false, false, err
		}
	}
	if here, err = e.natroFind(); err != nil {
		return false, false, err
	}
	if !here {
		if e.natroBad == nil {
			e.natroBad = map[string]int{}
		}
		e.natroBad[field]++
		e.failed()
		e.keep("не дошёл до улья.png")
		e.spill("не дошёл до улья")
		return false, false, nil
	}
	if bad > 0 {
		e.natroBad[field] = bad % 2
	}
	if v, ok := e.look(); ok && v >= .01 && e.hint() == canSell {
		e.hintFull = true
	}
	return true, e.hint() == isSelling, nil
}

// natroAgain — конец любой дороги домой ещё раз и с запасом: в сторону от того, во что упёрся, вперёд до ульев и вправо до пушки. Помогает там, где по
// пути стоит то, чего у авторов не было, и персонаж не дошёл до ульев.
func (e *Engine) natroAgain() error {
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	return n.steps(natroStride{KeyA, 14}, natroStride{KeyW, 28}, natroStride{KeyS, 1.5}, natroStride{KeyD, 60}, natroStride{KeyS, 2.7})
}

type natroStride struct {
	k     Key
	tiles float64
}

func (n *natroWalk) steps(list ...natroStride) error {
	for _, s := range list {
		if err := n.go1(s.k, s.tiles*natroTile); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) natroFind() (found bool, err error) {
	defer e.want("hint")()
	defer e.box.walks("ищу улей", e.g.Now())()
	defer e.releaseAll()
	if _, err := e.dismiss(); err != nil {
		return false, err
	}
	// С полным рюкзаком подсказку сначала читает: похожие бывают у медведей и плантеров. Если надпись у улья вдруг незнакомая,
	// последний проход верит любой, а после сдачи макрос её запомнит.
	loaded, kind := e.loaded(), anyPrompt
	if e.proofs != nil { // супер-чек ходит почти пустым, а проверить надо ту же дорогу, что и с полным рюкзаком
		loaded = true
	}
	if loaded && e.signed {
		kind = ownPrompt
	}
	if ok, err := e.hinted(300 * time.Millisecond); err != nil {
		return false, err
	} else if ok {
		if kind == ownPrompt {
			if ok, err = e.ownSoon(450 * time.Millisecond); err != nil {
				return false, err
			}
		}
		if ok {
			still := e.stillHere
			if kind == ownPrompt {
				still = func() (bool, error) { return e.steadyHint(ownStill) }
			}
			if ok, err := still(); ok || err != nil {
				return ok, err
			}
		}
	}
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	n.inkOn(inkBetween(theMap().hive(hives), theMap().hive(max(1, e.Config().Hive))))
	if loaded && e.overran { // уже пробегал мимо: сразу идёт по середине площадок и с остановками, как второй поиск
		n.calm = true
		if err := n.steps(natroStride{KeyW, 8}, natroStride{KeyS, midPad}); err != nil {
			return false, err
		}
	}
	if ok, err := n.prompt(KeyA, 9*time.Second, kind); ok || err != nil || !loaded {
		return ok, err
	}
	// Мимо: столкнули, задержался лаг или кто-то стоял на дороге. Ресет опустошит рюкзак, поэтому сначала проходит вдоль ульев
	// обратно, а если и так нет, то выравнивается в углу у пушки, как авторы дорог, и идёт ещё раз.
	first := fmt.Sprintf("надписей %d, чужих %d, пропало %d, обменов %d, строго %v, %s", n.saw, n.alien, n.gone, n.trades, kind == ownPrompt, e.terrain())
	e.say("Свой улей не нашёл, а рюкзак не пустой. Прохожу вдоль ульев ещё раз")
	defer e.hitch("Улей не нашёл, ищу ещё раз")()
	defer func() {
		if err == nil {
			e.mishap("nohive", found, fmt.Sprintf("%s; %s; в конце %d и %d", e.gait(), first, n.saw, n.alien))
		}
	}()
	// Стенка за ульями почти ровная, и отсчёт от неё ставит его на середину площадок. Ищет с остановками: с Haste и при
	// лагах на бегу подсказка не успевает показаться, а то и вся площадка остаётся позади между двумя снимками. Слева от ульев стенки
	// может и не быть, поэтому там вперёд идёт немного.
	n.calm, e.overran = true, true
	e.store.ranPast()
	if err := n.steps(natroStride{KeyD, 11}, natroStride{KeyW, 8}, natroStride{KeyS, midPad}); err != nil {
		return false, err
	}
	if ok, err := n.prompt(KeyD, 8*time.Second, kind); ok || err != nil {
		return ok, err
	}
	// Дорога могла оборваться и далеко от ульев, а они всегда впереди: теперь вперёд идёт с запасом, пока не упрётся. Упереться он может
	// и в забор или скалу на полпути, поэтому отступает на пару шагов, сдвигается вправо и снова идёт вперёд, пока не найдёт проход. Дальше пушки
	// вправо не пускает стенка, а оттуда до последнего улья всё идёт влево.
	list := []natroStride{{KeyA, 14}, {KeyW, 45}}
	for range 8 {
		list = append(list, natroStride{KeyS, 3}, natroStride{KeyD, 4}, natroStride{KeyW, 12})
	}
	if err := n.steps(append(list, natroStride{KeyS, midPad})...); err != nil {
		return false, err
	}
	if ok, err := n.prompt(KeyA, 9*time.Second, anyPrompt); ok || err != nil {
		return ok, err
	}
	return n.prompt(KeyD, 9*time.Second, anyPrompt) // при сильном лаге подсказка могла и не показаться: обратно тем же рядом
}

// Кто пробегает мимо своего улья, у того это повторяется почти каждый круг. Поэтому макрос помнит об этом и после перезапуска: первый
// поиск потерять жалко, второй идёт почти минуту, и человек останавливал макрос посреди него, с полным рюкзаком.
const ranPastLong = 3 * 24 * time.Hour

func (s Store) ranPastPath() string { return filepath.Join(s.dir, "мимо улья.json") }
func (s Store) ranPast()            { os.WriteFile(s.ranPastPath(), []byte("true"), 0o644) }
func (s Store) ranPastLately() bool {
	f, err := os.Stat(s.ranPastPath())
	return err == nil && time.Since(f.ModTime()) < ranPastLong
}

const (
	midPad   = 5.4 // клеток от стенки за ульями до середины площадок. Между ульями стенка дальше на две клетки, и это посередине
	calmStep = 5.  // студов между остановками: площадка шире
	calmWait = 250 * time.Millisecond
)

// ownSoon: за это время на подсказке прочиталось, что улей свой. Пока она выезжает, текст не разобрать.
func (e *Engine) ownSoon(d time.Duration) (bool, error) {
	for end := e.g.Now().Add(d); ; {
		if e.hiveHint() != noHint {
			return true, nil
		}
		if e.g.Now().After(end) {
			return false, nil
		}
		if err := e.sleep(60 * time.Millisecond); err != nil {
			return false, err
		}
	}
}

// loaded: в рюкзаке есть что терять.
func (e *Engine) loaded() bool {
	_, ok := e.look()
	return ok && e.blind.IsZero() && e.have > 0 && e.have*20 >= e.fits
}

// natroView — что показать в меню: как Natro ходит по каждому полю, список рисунков и авторы.
func natroView(c Config) map[string]any {
	type field struct {
		ID      string `json:"id"`
		Pattern string `json:"pattern"`
		Size    int    `json:"size"`
		Reps    int    `json:"reps"`
		Loc     string `json:"loc"`
		Dist    int    `json:"dist"`
		Flip    bool   `json:"flip"`
		Flies   bool   `json:"flies"`
	}
	fields := map[string]field{}
	for name, f := range natroFields {
		if c.smart(name) {
			f.dist = min(f.dist, wiseDist)
		}
		fields[name] = field{strings.ToLower(f.pattern), natroPatternName(f.pattern), f.size, f.reps, f.loc, f.dist, f.flip, natroFlies(name)}
	}
	list := [][2]string{}
	for id := range natroPatterns() {
		list = append(list, [2]string{id, natroPatternName(id)})
	}
	slices.SortFunc(list, func(a, b [2]string) int { return strings.Compare(strings.ToLower(a[1]), strings.ToLower(b[1])) })
	return map[string]any{"fields": fields, "patterns": list, "locs": natroLocs[1:], "shapes": patternShapes()}
}
