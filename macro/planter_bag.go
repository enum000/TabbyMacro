package main

import (
	"fmt"
	"image"
	"time"
)

// Инвентарь игры: открыть, выключить сетку, найти плантер, вытащить его на поле.
// Размеры ниже — для интерфейса Natro, под это окно они умножаются на масштаб.

const (
	bagTop  = 150 // выше ряд значков
	bagWide = 306
	bagRow  = 80
)

func (e *Engine) scaled(v int) int { return v * e.uiScale() / 100 }

func (e *Engine) bagArea() (image.Rectangle, bool) {
	size, ok := e.g.Window()
	if !ok {
		return image.Rectangle{}, false
	}
	r := image.Rect(0, e.scaled(bagTop), e.scaled(bagWide), size.Y).Intersect(image.Rectangle{Max: size})
	return r, r.Dy() > 200
}

func (e *Engine) bagShot() (*image.RGBA, error) {
	r, ok := e.bagArea()
	if !ok {
		return nil, fmt.Errorf("%w: окно игры слишком маленькое", errPlanter)
	}
	return e.g.Capture(r)
}

// aside убирает мышь туда, где она ничего не закрывает.
func (e *Engine) aside() { e.g.Point(image.Pt(e.scaled(350), e.scaled(100))) }

// eggOpen: значок яйца белый и крупный, пока инвентарь открыт.
func (e *Engine) eggOpen() bool {
	c, r := image.Pt(e.scaled(30), e.scaled(125)), e.scaled(9)
	img, err := e.g.Capture(image.Rectangle{Min: c.Sub(image.Pt(r, r)), Max: c.Add(image.Pt(r, r))})
	if err != nil {
		return false
	}
	white, n := 0, 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y += 2 {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x += 2 {
			n++
			white += btoi(at(img, x, y).min() >= 250)
		}
	}
	return white*10 >= n*7
}

func (e *Engine) openBag() error {
	for try := 0; !e.eggOpen(); try++ {
		if try == 5 {
			e.keep("инвентарь не открылся.png")
			return fmt.Errorf("%w: инвентарь не открылся", errPlanter)
		}
		if err := e.click(image.Pt(e.scaled(30), e.scaled(125))); err != nil {
			return err
		}
		e.aside()
		if _, err := e.till(150*time.Millisecond, 600*time.Millisecond, e.eggOpen); err != nil {
			return err
		}
	}
	if e.planter.flat {
		return nil
	}
	return e.gridOff()
}

// gridOff выключает «Grid View»: с сеткой в инвентаре только картинки, без названий. Галочка стоит в самом верху списка.
func (e *Engine) gridOff() error {
	if _, err := e.scrollEnd(1); err != nil {
		return err
	}
	for try := 0; try < 3; try++ {
		img, err := e.bagShot()
		if err != nil {
			return err
		}
		top := img.Bounds()
		top.Max.Y = min(top.Max.Y, top.Min.Y+e.scaled(200))
		like, r, pct := inkOf(img, top, true).find("grid", gridSizes(e.uiScale()))
		if like < wordLike {
			e.note(fmt.Sprintf("Галочки Grid View не вижу (%.2f), значит, инвентарь уже списком", like))
			break
		}
		box := image.Pt(top.Min.X+r.Min.X-25*pct/100, top.Min.Y+(r.Min.Y+r.Max.Y)/2)
		if !ticked(img, box, max(5, 12*pct/100)) {
			break
		}
		e.say("Выключаю в инвентаре Grid View, иначе не видно названий")
		e.keep("инвентарь сеткой.png")
		if err := e.click(box); err != nil {
			return err
		}
		e.aside()
		if err := e.sleep(700 * time.Millisecond); err != nil {
			return err
		}
	}
	e.planter.flat = true
	e.keep("инвентарь списком.png")
	return nil
}

// gridSizes: у «Grid View» буквы мельче, чем у названий.
func gridSizes(pct int) []int {
	return []int{pct * 64 / 100, pct * 61 / 100, pct * 67 / 100, pct * 71 / 100, pct * 80 / 100, pct}
}

// ticked: в тёмном квадратике белая галочка.
func ticked(img *image.RGBA, c image.Point, r int) bool {
	white, dark := 0, 0
	for y := c.Y - r; y <= c.Y+r; y++ {
		for x := c.X - r; x <= c.X+r; x++ {
			if !image.Pt(x, y).In(img.Bounds()) {
				continue
			}
			switch v := at(img, x, y); {
			case v.min() >= 200:
				white++
			case v.max() <= 130:
				dark++
			}
		}
	}
	n := (2*r + 1) * (2*r + 1)
	return dark*100 >= n*30 && white*100 >= n*4
}

func (e *Engine) wheelBag(way int) error {
	if !e.g.Focused() {
		return errFocus
	}
	r, ok := e.bagArea()
	if !ok {
		return errPlanter
	}
	e.g.Point(image.Pt(e.scaled(30), r.Min.Y+e.scaled(50))) // над самим списком, иначе колесо двигает камеру
	e.g.Wheel(way)
	return nil
}

// bagStep — на сколько щелчков листать за раз. Щелчок сдвигает список примерно на 150 точек, а каждая строка должна
// хоть раз попасть на снимок целиком.
func (e *Engine) bagStep() int {
	r, _ := e.bagArea()
	return clamp((r.Dy()-2*e.scaled(bagRow))/300, 1, 3)
}

// sameBag: список не сдвинулся. Инвентарь полупрозрачный и кончается раньше окна, а мир за ним движется, поэтому
// сравниваются только сами строки: у них светлая непрозрачная подложка с тёмными буквами.
func sameBag(a, b *image.RGBA) bool {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return false
	}
	r, diff, n := a.Bounds(), 0, 0
	r.Max.Y -= r.Dx() * 110 / bagWide // ниже списка виден мир
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		lightA, lightB, other, all := 0, 0, 0, 0
		for x := r.Min.X + r.Dx()*32/100; x < r.Max.X*98/100; x += 2 {
			p, q := at(a, x, y).min() >= 205, at(b, x, y).min() >= 205
			lightA += btoi(p)
			lightB += btoi(q)
			other += btoi(p != q)
			all++
		}
		if max(lightA, lightB)*10 >= all*4 {
			n += all
			diff += other
		}
	}
	return diff*25 <= n
}

// listed: на снимке есть строки инвентаря, хотя бы две. Подложка у них светлая и непрозрачная, как в sameBag.
func (e *Engine) listed(img *image.RGBA) bool {
	r, run, rows := img.Bounds(), 0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		light, all := 0, 0
		for x := r.Min.X + r.Dx()*32/100; x < r.Max.X*98/100; x += 2 {
			light += btoi(at(img, x, y).min() >= 205)
			all++
		}
		if run++; light*10 < all*4 {
			run = 0
		}
		if run == e.scaled(bagRow)/2 {
			rows++
		}
	}
	return rows >= 2
}

// scrollEnd листает до самого верха (1) или низа (-1).
func (e *Engine) scrollEnd(way int) (*image.RGBA, error) {
	var old *image.RGBA
	img, err := e.bagShot()
	if err != nil {
		return nil, err
	}
	for same, i := 0, 0; i < 40; i++ {
		if same++; !sameBag(old, img) {
			same = 0
		}
		if old = img; same >= 2 {
			break
		}
		for range 5 {
			if err := e.wheelBag(way); err != nil {
				return nil, err
			}
			if err := e.sleep(30 * time.Millisecond); err != nil {
				return nil, err
			}
		}
		if img, err = e.slid(old, e.bagShot, sameBag, 250*time.Millisecond); err != nil {
			return nil, err
		}
	}
	return old, nil
}

// seeInBag ищет плантер в той части списка, которая сейчас видна, и возвращает середину его картинки.
func (e *Engine) seeInBag(id string) (image.Point, bool) {
	img, err := e.bagShot()
	if err != nil {
		return image.Point{}, false
	}
	p := inkOf(img, img.Bounds(), true)
	return e.spotInBag(p, p.less(wordLess), img.Bounds().Min, id)
}

func (e *Engine) spotInBag(p, small *inkMap, from image.Point, id string) (image.Point, bool) {
	at, pct, like, ok := seePlanter(p, small, id, e.words())
	if !ok {
		return image.Point{}, false
	}
	if e.planter.text == 0 {
		e.planter.text = pct
		e.note(fmt.Sprintf("Название %s узнал: похоже на %.2f, размер %d%%", planterName(id), like, pct))
	}
	// название стоит вверху строки, картинка слева и ниже
	y := from.Y + at.Min.Y + e.scaled(bagRow/2)
	r, _ := e.bagArea()
	return image.Pt(e.scaled(30), min(y, r.Max.Y-4)), true
}

// namesIn — какие из названий есть на снимке. Ищет сразу несколько: названий полтора десятка, а искать надо на каждой странице.
func (e *Engine) namesIn(p, small *inkMap, names []string) (out []string) {
	found, sizes := make([]bool, len(names)), e.words()
	together(len(names), func(i int) { _, _, _, found[i] = seePlanter(p, small, names[i], sizes) })
	for i, name := range names {
		if found[i] {
			out = append(out, name)
		}
	}
	return out
}

// findPlanter листает инвентарь, пока не найдёт плантер. Плантеры лежат ближе к концу, поэтому ищет снизу вверх.
// Если его нет нигде, запоминает это, а заодно и всех остальных, кого не увидел.
func (e *Engine) findPlanter(id string) (image.Point, bool, error) {
	if at, ok := e.seeInBag(id); ok {
		return at, true, nil
	}
	last, err := e.scrollEnd(-1)
	if err != nil {
		return image.Point{}, false, err
	}
	seen, img, list := map[string]bool{}, last, false
	for same, i := 0, 0; same < 3 && i < 160; i++ {
		if same++; i == 0 || !sameBag(last, img) {
			same = 0
			list = list || e.listed(img)
			p := inkOf(img, img.Bounds(), true)
			small := p.less(wordLess)
			if at, ok := e.spotInBag(p, small, img.Bounds().Min, id); ok {
				// список мог ещё ехать: название должно два раза подряд найтись на одном месте
				if _, err := e.till(100*time.Millisecond, 300*time.Millisecond, func() bool {
					was := at
					at, ok = e.seeInBag(id)
					d := at.Sub(was)
					return ok && abs(d.X)+abs(d.Y) <= 2
				}); err != nil {
					return at, false, err
				}
				if ok {
					return at, true, nil
				}
			}
			book, rest := e.planters(), []string{}
			for _, k := range planterKinds {
				if k.id != id && !seen[k.id] && !book.out(k.id) {
					rest = append(rest, k.id)
				}
			}
			for _, name := range e.namesIn(p, small, rest) {
				_, seen[name] = e.spotInBag(p, small, img.Bounds().Min, name)
			}
		}
		last = img
		for range e.bagStep() {
			if err := e.wheelBag(1); err != nil {
				return image.Point{}, false, err
			}
		}
		if img, err = e.slid(last, e.bagShot, sameBag, 260*time.Millisecond); err != nil {
			return image.Point{}, false, err
		}
	}
	e.keep("плантера нет в инвентаре.png")
	if len(seen) == 0 {
		if !list {
			return image.Point{}, false, fmt.Errorf("%w: не вижу списка в инвентаре", errPlanter)
		}
		// У новичка плантеров может не быть совсем. Это не поломка, и искать их каждые десять минут незачем.
		e.note("Список в инвентаре вижу, но ни одного плантера в нём нет")
		e.mishap("errand", true, "Плантеры: в инвентаре не увидел ни одного")
	}
	e.writePlanters(func(b *planterBook) {
		until := e.g.Now().Add(planterForget)
		for _, k := range planterKinds {
			if !seen[k.id] && !b.out(k.id) {
				b.Missing[k.id] = until
			}
		}
	})
	return image.Point{}, false, nil
}

// drag вытаскивает предмет из инвентаря на середину окна.
func (e *Engine) drag(from image.Point) error {
	size, ok := e.g.Window()
	if !ok || !e.g.Focused() {
		return errFocus
	}
	to := size.Div(2)
	e.g.Point(from)
	if err := e.sleep(150 * time.Millisecond); err != nil {
		return err
	}
	if err := e.press(MouseL, true); err != nil {
		return err
	}
	defer e.press(MouseL, false)
	const steps = 10
	for i := 1; i <= steps; i++ {
		if err := e.sleep(25 * time.Millisecond); err != nil {
			return err
		}
		e.g.Point(from.Add(to.Sub(from).Mul(i).Div(steps)))
	}
	return e.sleep(150 * time.Millisecond)
}

func (e *Engine) waitButton(name string, d time.Duration) (image.Point, bool, error) {
	for end := e.g.Now().Add(d); ; {
		if at, ok := e.button(name); ok {
			return at, true, nil
		}
		if !e.g.Now().Before(end) {
			return image.Point{}, false, nil
		}
		if err := e.sleep(80 * time.Millisecond); err != nil {
			return image.Point{}, false, err
		}
	}
}
