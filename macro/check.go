package main

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Самопроверка: макрос смотрит, туда ли он пришёл, и поправляется сам.

var (
	errOff    = errors.New("пришёл не в тот угол у пушки. Проверь первый этап и, если надо, перепиши его")
	errCannon = errors.New("не нашёл пушку: рядом нет её подсказки. Перепиши второй этап")
	errAgain  = fmt.Errorf("всё ещё в углу: %w", errCannon) // дорогу к пушке можно просто начать заново
)

// Вид сравнивается кусочками: пчёлы, эффекты и чужие улья меняют часть экрана, а остальное на том же месте не меняется.
const (
	viewCell = 16
	viewW    = 9
	viewH    = 6
	viewSame = .35 // на снимках из игры в том же углу совпадает от 50% кусочков, в другом месте не больше 20%
	viewNone = .2  // а это точно не тот угол или камера смотрит в другую сторону
	viewOld  = 2   // если столько кругов подряд угол не тот, дело, наверное, в самом снимке
)

type view [viewH * viewCell][viewW * viewCell]float64

// viewOf уменьшает середину экрана, без полосок и меню по краям.
func viewOf(img *image.RGBA) *view {
	b, v := img.Bounds(), new(view)
	x0, x1 := b.Min.X+b.Dx()*22/100, b.Min.X+b.Dx()*92/100
	y0, y1 := b.Min.Y+b.Dy()*13/100, b.Min.Y+b.Dy()*86/100
	for i := range v {
		top, end := y0+(y1-y0)*i/len(v), y0+(y1-y0)*(i+1)/len(v)
		for j := range v[i] {
			left, right := x0+(x1-x0)*j/len(v[i]), x0+(x1-x0)*(j+1)/len(v[i])
			sum, n := 0, 0
			for y := top; y < end; y += 2 {
				for x := left; x < right; x += 2 {
					c := at(img, x, y)
					sum += c.r + c.g + c.b
					n += 3
				}
			}
			v[i][j] = float64(sum) / float64(max(n, 1))
		}
	}
	return v
}

func (v *view) cell(x, y int) (mean, dev float64) {
	const n = viewCell * viewCell
	for i := y; i < y+viewCell; i++ {
		for j := x; j < x+viewCell; j++ {
			mean += v[i][j] / n
			dev += v[i][j] * v[i][j] / n
		}
	}
	return mean, math.Sqrt(max(0, dev-mean*mean))
}

// like — какая доля кусочков a нашлась на том же месте в b. Слева от пушки стоят чужие ульи,
// на каждом сервере другие, поэтому смотрим туда, где пушка и стена.
func (a *view) like(b *view) float64 {
	if share := a.likeFrom(b, viewW/2*viewCell); share >= 0 {
		return share
	}
	return a.likeFrom(b, 0)
}

func (a *view) likeFrom(b *view, left int) float64 {
	const reach = 8 // камера бывает наклонена чуть иначе, и весь вид съезжает
	same, all := 0, 0
	for y := 0; y < len(a); y += viewCell {
		for x := left; x < len(a[0]); x += viewCell {
			ma, da := a.cell(x, y)
			if da < 5 { // гладкое место ни о чём не говорит
				continue
			}
			all++
			best := 0.0
			for yy := max(0, y-reach); yy <= min(len(a)-viewCell, y+reach); yy++ {
				for xx := max(0, x-reach); xx <= min(len(a[0])-viewCell, x+reach); xx++ {
					mb, db := b.cell(xx, yy)
					if db < 3 {
						continue
					}
					sum := 0.0
					for i := range viewCell {
						for j := range viewCell {
							sum += (a[y+i][x+j] - ma) * (b[yy+i][xx+j] - mb)
						}
					}
					best = max(best, sum/viewCell/viewCell/da/db)
				}
			}
			if best > .8 {
				same++
			}
		}
	}
	if all < 8 {
		return -1 // слишком пустой вид
	}
	return float64(same) / float64(all)
}

type savedView struct {
	at time.Time
	v  *view
}

// album помнит виды со снимков, чтобы не читать их с диска каждый раз.
type album map[string]savedView

func (a album) get(path string) *view {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	if old, ok := a[path]; ok && old.at.Equal(st.ModTime()) {
		return old.v
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil
	}
	v := viewOf(toRGBA(img))
	a[path] = savedView{st.ModTime(), v}
	return v
}

func cornerShot(road string) string { return "конец записи " + fileName(road) + ".png" }

// ownCorner: пушка доставила на поле, значит, угол был тот. Если снимка угла нет, например дорога чужая, берёт свой.
func (e *Engine) ownCorner(cfg Config) {
	img := e.newCorner
	if e.newCorner = nil; img == nil {
		return
	}
	road, err := e.store.road(cfg.Hive)
	if err != nil {
		return
	}
	name := cornerShot(road.Name)
	_, err = os.Stat(filepath.Join(e.store.dir, name))
	if err == nil && !e.sure && !cfg.UseTool {
		return // поле он не узнал и пыльцу не проверял, менять снимок рано
	} else if err == nil { // снимок устарел: угол много раз казался не тем, а пушка всё равно доставила на поле
		err = os.Rename(filepath.Join(e.store.dir, name), filepath.Join(e.store.dir, "прежний угол у пушки.png"))
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil {
		e.shot(name, img)
		e.note("Запомнил, как выглядит угол у пушки")
	}
}

// looksLike сравнивает экран со снимком, который сохранился при записи. ok=false, если сравнить не с чем.
func (e *Engine) looksLike(name string) (share float64, ok bool) {
	old := e.views.get(filepath.Join(e.store.dir, name))
	if old == nil {
		return 0, false
	}
	size, seen := e.g.Window()
	if !seen {
		return 0, false
	}
	img, err := e.g.Capture(image.Rectangle{Max: size})
	if err != nil {
		return 0, false
	}
	share = old.like(viewOf(img))
	return share, share >= 0
}

func toRGBA(img image.Image) *image.RGBA {
	if q, ok := img.(*image.RGBA); ok {
		return q
	}
	b := img.Bounds()
	out := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out
}

// inCorner проверяет по виду, что персонаж в углу у пушки, и если нет, дожимает ещё раз.
// Вид может измениться и сам: ночь, другой сервер. Поэтому непохожий вид считается ошибкой,
// только если раньше он совпадал, и не два раза подряд.
func (e *Engine) inCorner(road *Route, keys []Key) error {
	name := cornerShot(road.Name)
	e.likeness = 0
	e.moment("угол у пушки")
	defer e.want("corner")()
	for try := 0; ; try++ {
		share, ok := e.looksLike(name)
		if !ok { // снимка угла нет, остаётся земля
			if e.strayed() {
				return errOff
			}
			if size, seen := e.g.Window(); seen && e.State().At == stOut {
				e.newCorner, _ = e.g.Capture(image.Rectangle{Max: size})
			}
			return nil
		}
		e.note(fmt.Sprintf("Угол у пушки похож на записанный на %.0f%%", share*100))
		e.likeness = share
		if e.strayed() {
			e.keep("угол не тот.png")
			e.here.lost()
			return errOff
		}
		if share >= viewSame {
			e.cornerSeen, e.doubt, e.offs = true, false, 0
			e.proven()
			return nil
		}
		if try == 1 && e.State().At == stCannon { // шёл домой: мог проскочить за столб чужого улья
			e.note("Угол всё ещё не похож, отхожу от ульев и иду вдоль них до стенки")
			if err := e.alongHives(50); err != nil {
				return err
			}
			continue
		}
		if try > 0 {
			break
		}
		e.say("Угол не похож, поправляю камеру и дожимаю ещё раз")
		if err := e.camera(); err != nil {
			return err
		}
		if err := e.squeeze(keys, 1500*time.Millisecond); err != nil {
			return err
		}
	}
	e.keep("угол не похож.png")
	e.spill("угол у пушки не похож")
	e.here.lost() // по счёту шагов он в углу, а по виду нет: значит, где он, неизвестно
	if e.likeness < viewNone {
		if e.State().At != stOut || e.offs < viewOld {
			return errOff // отсюда идти дальше нельзя, до пушки он всё равно не дойдёт
		}
		// если пушка сейчас доставит на поле, значит, угол был тот, и снимок надо сделать заново
		if size, seen := e.g.Window(); seen {
			e.newCorner, _ = e.g.Capture(image.Rectangle{Max: size})
		}
		return nil
	}
	if e.cornerSeen && !e.doubt {
		e.doubt = true
		return errOff
	}
	e.doubt = false
	return nil
}

// hinted ждёт синюю подсказку «E» вверху экрана.
func (e *Engine) hinted(d time.Duration) (bool, error) {
	defer e.want("hint")()
	for end := e.g.Now().Add(d); ; {
		if e.home() {
			return true, nil
		}
		if !e.g.Now().Before(end) {
			return false, nil
		}
		if err := e.sleep(50 * time.Millisecond); err != nil {
			return false, err
		}
	}
}

// cannonAt — на какой мс записи человек нажал E у пушки, 0 — пушки на этой дороге нет.
func cannonAt(r *Route) float64 {
	if r.Name == "" || r.Hive > 0 || r.Back || r.Cannon < 0 {
		return 0
	}
	for _, ev := range r.Events {
		if ev.Key == KeyE && ev.Down {
			return float64(ev.Ms)
		}
	}
	return 0
}

// findCannon: перед E должна быть видна подсказка пушки. Если персонаж проскочил или не дошёл,
// он сам шагает назад, вперёд и в стороны, пока её не увидит.
func (e *Engine) findCannon(r *Route, before []Event) error {
	if ok, err := e.hinted(600 * time.Millisecond); ok || err != nil {
		e.cannonSeen = e.cannonSeen || ok
		return err
	}
	ahead, side := KeyW, KeyD // куда персонаж шёл последним и куда до этого сворачивал
	for _, ev := range before {
		if !isWalk(ev.Key) || !ev.Down {
			continue
		}
		if ev.Key != ahead && ev.Key != against[ahead] {
			side = ahead
		}
		ahead = ev.Key
	}
	if e.groundCorner() > 0 { // подвис и не запрыгнул на выступ
		e.note("До пушки не дошёл: всё ещё стою в углу")
		return errAgain
	}
	e.say("Пушки не видно, ищу её рядом")
	ax, ay := way([]Key{ahead})
	sx, sy := way([]Key{side})
	at := spotXY{} // где он относительно начала поиска
	for _, round := range []struct {
		jump bool // пушка стоит на возвышении, туда иногда надо запрыгнуть
		far  float64
	}{{false, 4}, {false, 8}, {true, 4}, {false, 12}} {
		for _, to := range []spotXY{{-1, 0}, {1, 0}, {0, 1}, {0, -1}, {-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			if round.jump {
				if err := e.tap(KeySpace); err != nil {
					return err
				}
			}
			went, err := e.goBy(spotXY{ax, ay}.times(to.x * round.far).add(spotXY{sx, sy}.times(to.y * round.far)).sub(at))
			if err != nil {
				return err
			}
			at = at.add(went)
			if ok, err := e.hinted(250 * time.Millisecond); err != nil {
				return err
			} else if ok {
				e.cannonSeen = true
				e.say("Нашёл пушку")
				return nil
			}
		}
	}
	e.keep("пушки не видно.png")
	if e.cannonSeen || r.Cannon > 0 {
		return errCannon
	}
	e.note("Подсказку пушки ни разу не видел, жму E как в записи")
	return nil
}

const blindStep = 5.0 // студов: больше этого без взгляда не идти

// stepTo проходит несколько студов и останавливается раньше, если появилась подсказка.
func (e *Engine) stepTo(k Key, studs float64) (ok bool, went float64, err error) {
	speed, look := e.pace(), 0.0 // look — сколько секунд уходит на взгляд: на слабом компьютере за это время уйдёшь далеко
	if err := e.press(k, true); err != nil {
		return false, 0, err
	}
	last := e.g.Now()
	walked := func() {
		now := e.g.Now()
		went += now.Sub(last).Seconds() * speed
		last = now
	}
	for went < studs {
		from := e.g.Now()
		if e.home() {
			break
		}
		if e.pace(); e.g.Now().Sub(from).Seconds() > look {
			look = e.g.Now().Sub(from).Seconds()
		}
		walked()
		speed = e.speed
		left := max(0, (studs-went)/speed)
		if err := e.sleep(time.Duration(min(.05, left) * float64(time.Second))); err != nil {
			return false, went, err
		}
		if walked(); left-.05 < 1.3*look { // ещё раз посмотреть на ходу уже не успеть
			rest := studs - went
			if rest > blindStep { // но столько вслепую не пройти: подсказка видна всего на несколько студов. Встать и посмотреть
				rest = blindStep
			}
			if err := e.sleep(time.Duration(max(0, rest/speed) * float64(time.Second))); err != nil {
				return false, went, err
			}
			if walked(); went >= studs-.5 {
				break
			}
			e.press(k, false)
			if walked(); e.home() {
				break
			}
			if err := e.press(k, true); err != nil {
				return false, went, err
			}
			last = e.g.Now()
		}
	}
	e.press(k, false)
	walked()
	dx, dy := way([]Key{k})
	e.went = e.went.add(rotated(spotXY{dx, dy}.times(went), e.yaw))
	ok, err = e.hinted(250 * time.Millisecond)
	return ok, went, err
}

// stillHere: подсказка пушки не пропала, значит персонаж не взлетел.
func (e *Engine) stillHere() (bool, error) {
	for range 14 {
		if !e.home() {
			return false, nil
		}
		if err := e.sleep(50 * time.Millisecond); err != nil {
			return false, err
		}
	}
	return true, nil
}
