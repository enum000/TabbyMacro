package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

// Окошко «Что видит макрос»: маленький экран игры с рамками и список того, что макрос на нём узнаёт.
// Смотрит оно теми же детекторами, что и сам макрос, но отдельно от него, поэтому работает и когда макрос стоит.

// sight — одно место на экране, за которым следит макрос.
type sight struct {
	id, name string
	at       image.Rectangle // рамка в окне игры
	ok       bool            // нашёл
	need     bool            // макрос ищет это прямо сейчас
	text     string
	pic      *image.RGBA
}

type eyesView struct {
	size image.Point
	shot *image.RGBA
	list []sight
	note string // почему смотреть не на что

	tokens []token
}

type eyes struct {
	g     Game
	store Store
	bag   bagEye
	album album
	honey []bool    // число Honey в прошлый раз
	grew  time.Time // когда оно менялось

	tokens func() ([]token, bool) // что нашёл сбор токенов, nil — их не собирают. Второй ответ: смотрит ли он сейчас
	recent func() *image.RGBA     // только что сделанный снимок всего окна, если есть
	ranks  []int                  // место каждого вида токенов в списке человека
}

// want отмечает, что макрос сейчас ищет; возвращённая функция снимает отметку.
func (e *Engine) want(id string) func() {
	old := ""
	e.set(func(s *State) { old, s.Want = s.Want, id })
	return func() { e.set(func(s *State) { s.Want = old }) }
}

func hintBox(size image.Point) image.Rectangle {
	return image.Rect(size.X/2-225, 78, size.X/2+225, 150).Intersect(image.Rectangle{Max: size})
}

func viewBox(size image.Point) image.Rectangle {
	return image.Rect(size.X*22/100, size.Y*13/100, size.X*92/100, size.Y*86/100)
}

// look снимает игру один раз и показывает снимок всем детекторам. w — ширина маленького экрана, thumb — размер кусочков.
func (y *eyes) look(st State, hive int, w int, thumb image.Point) (v eyesView, err error) {
	size, ok := y.g.Window()
	if !ok || size.X < 400 || size.Y < 300 {
		return v, errors.New("игра не открыта")
	}
	var img *image.RGBA
	if y.recent != nil {
		img = y.recent()
	}
	if img == nil || img.Rect.Size() != size {
		var err error
		if img, err = y.g.Capture(image.Rectangle{Max: size}); err != nil {
			return v, err
		}
	}
	part := func(r image.Rectangle) *image.RGBA { return img.SubImage(r).(*image.RGBA) }
	v.size = size
	v.shot = shrink(img, img.Bounds(), image.Pt(w, w*size.Y/size.X))

	add := func(s sight) {
		s.need = !s.ok && st.Want == s.id
		if s.need && s.id != "corner" { // у угла важнее процент
			s.text = "Ищу"
		}
		r := s.at.Intersect(img.Bounds())
		if r.Empty() {
			return
		}
		k := min(float64(thumb.X)/float64(r.Dx()), float64(thumb.Y)/float64(r.Dy()))
		s.pic = shrink(img, r, image.Pt(max(1, int(float64(r.Dx())*k)), max(1, int(float64(r.Dy())*k))))
		v.list = append(v.list, s)
	}

	strip := bagStrip(size)
	bag := sight{id: "bag", name: "Рюкзак", at: usualBag.Add(strip.Min), text: "Не вижу"}
	if b, ok := y.bag.see(part(strip), size); ok {
		bag.at, bag.ok, bag.text = b.rect, true, fmt.Sprintf("Полон на %.0f%%", b.fill*100)
	}
	add(bag)

	honey := sight{id: "honey", name: "Мёд", at: honeyBox(bag.at), text: "Не вижу"}
	if ink, n := honeyInk(img, honey.at); n >= 40 {
		now := y.g.Now()
		if y.honey != nil && differ(ink, y.honey) > 4 {
			y.grew = now
		}
		y.honey = ink
		if honey.ok, honey.text = true, "Стоит на месте"; now.Sub(y.grew) < 2*time.Second {
			honey.text = "Растёт"
		}
		if st.Honey > 0 {
			honey.text += ", жду пчёл"
		}
	}
	add(honey)

	hint := sight{id: "hint", name: "Подсказка с E", at: hintBox(size), text: "Сейчас нет"}
	switch hintKind(part(hintArea(size))) {
	case canSell:
		hint.ok, hint.text = true, "Вижу"
	case isSelling:
		hint.ok, hint.text = true, "Пчёлы сдают"
	}
	add(hint)

	balloon := sight{id: "balloon", name: "Шар", text: "Не вижу", at: image.Rect(size.X/2-110, size.Y*56/100-15, size.X/2+110, size.Y*56/100+15)}
	if n, at, ok := balloonSee(part(balloonBox(size)), size); ok {
		balloon.at, balloon.ok, balloon.text = at.Inset(-4), true, big(n)
	}
	add(balloon)

	speed := sight{id: "speed", name: "Movespeed", at: image.Rect(0, menuTop, rowEnd, menuTop+rowH), text: "Меню закрыто"}
	if size.X >= menuW && size.Y >= 400 {
		menu := part(menuArea(size))
		switch n, top := readSpeed(menu); {
		case top >= 0:
			speed.at, speed.ok, speed.text = image.Rect(0, top, rowEnd, top+rowH), n > 0, "Не прочитал"
			if n > 0 {
				speed.text = strings.TrimSuffix(fmt.Sprintf("%.1f", n), ".0")
			}
		case len(statRows(menu)) > 2:
			speed.text = "Строки не видно"
		}
	}
	add(speed)

	haste := sight{id: "haste", name: "Haste", at: image.Rect(0, iconTop, 6*iconSize, iconTop+iconSize), text: "Сейчас нет"}
	switch n, at := findHaste(part(hasteArea(size))); {
	case n > 0:
		haste.at, haste.ok, haste.text = at, true, fmt.Sprintf("x%d", n)
	case n < 0:
		haste.at, haste.ok, haste.text = at, true, "Вижу, число не прочитал"
	}
	add(haste)

	if y.tokens != nil {
		list, ok := y.tokens()
		if ok {
			v.tokens = list
		}
		s := tokenSight(size, v.tokens, y.ranks)
		if !ok {
			s.text = "Ищу только на поле"
		}
		add(s)

		post := sight{id: "post", name: "Спринклер", at: image.Rect(size.X/2-40, size.Y/2-40, size.X/2+40, size.Y/2+40), text: "Ищу только на поле"}
		if ok {
			post.text = "Не вижу"
			l := lens{size, camPitch}
			for _, p := range sprinklers(img, l) {
				x, y := l.screen(p.x, p.y, postHigh)
				post.at, post.ok, post.text = image.Rect(int(x)-50, int(y)-35, int(x)+50, int(y)+65), true, fmt.Sprintf("Вижу, до него %.0f студов", math.Hypot(p.x, p.y))
				break
			}
		}
		add(post)
	}

	ground := sight{id: "ground", name: "Земля под ногами", at: image.Rect(size.X/2-size.Y/5, size.Y*45/100, size.X/2+size.Y/5, size.Y*75/100), text: "Смотрю по дороге"}
	if st.ground != "" {
		ground.ok, ground.text = strings.HasPrefix(st.ground, "Узнаю"), st.ground
	}
	add(ground)

	corner := sight{id: "corner", name: "Угол у пушки", at: viewBox(size), text: "Ещё не записан"}
	if r, err := y.store.road(hive); err == nil {
		if old := y.album.get(filepath.Join(y.store.dir, cornerShot(r.Name))); old != nil {
			if share := old.like(viewOf(img)); share >= 0 {
				corner.ok, corner.text = share >= viewSame, fmt.Sprintf("Похож на %.0f%%", share*100)
			}
		}
	}
	add(corner)
	return v, nil
}

// shrink уменьшает кусок снимка, усредняя точки, чтобы мелкий текст не рассыпался.
func shrink(img *image.RGBA, r image.Rectangle, to image.Point) *image.RGBA {
	out := image.NewRGBA(image.Rectangle{Max: to})
	// какие столбцы снимка складываются в каждую точку
	var cols []int
	ends := make([]int, to.X)
	for x := range to.X {
		x0, x1 := r.Min.X+x*r.Dx()/to.X, r.Min.X+(x+1)*r.Dx()/to.X
		for j := x0; j < max(x1, x0+1); j += 1 + (x1-x0)/4 {
			cols = append(cols, (j-img.Rect.Min.X)*4)
		}
		ends[x] = len(cols)
	}
	sum := make([][3]uint32, to.X)
	for y := range to.Y {
		y0, y1 := r.Min.Y+y*r.Dy()/to.Y, r.Min.Y+(y+1)*r.Dy()/to.Y
		clear(sum)
		rows := uint32(0)
		for i := y0; i < max(y1, y0+1); i += 1 + (y1-y0)/4 {
			line := img.Pix[(i-img.Rect.Min.Y)*img.Stride:]
			from := 0
			for x, end := range ends {
				q := &sum[x]
				for _, j := range cols[from:end] {
					p := line[j : j+3 : j+3]
					q[0], q[1], q[2] = q[0]+uint32(p[0]), q[1]+uint32(p[1]), q[2]+uint32(p[2])
				}
				from = end
			}
			rows++
		}
		from := 0
		for x, end := range ends {
			n, d := rows*uint32(end-from), out.Pix[y*out.Stride+x*4:][:4]
			d[0], d[1], d[2], d[3] = uint8(sum[x][0]/n), uint8(sum[x][1]/n), uint8(sum[x][2]/n), 255
			from = end
		}
	}
	return out
}

// --- рисование ---

const (
	eyesPad  = 12.0
	eyesW    = 290.0
	eyesHead = 34.0
	eyesRow  = 38.0
	thumbW   = 112.0
	thumbH   = 30.0
)

var (
	foundColor = toneColor[yourTurn]
	needColor  = toneColor[waiting]
	idleColor  = color.RGBA{120, 126, 142, 255}
)

func (s sight) color() color.RGBA {
	switch {
	case s.ok:
		return foundColor
	case s.need:
		return needColor
	}
	return idleColor
}

// eyesSize — размер окошка без тени.
func eyesSize(v eyesView) (w, h float64) {
	if v.shot == nil {
		return eyesW, eyesHead + 34
	}
	screen := (eyesW - 2*eyesPad) * float64(v.size.Y) / float64(v.size.X)
	return eyesW, eyesHead + screen + 8 + eyesRow*float64(len(v.list)) + eyesPad - 4
}

func eyesClose() box { return box{eyesW - 32, 4, 26, 26} }

// frame — рамка толщиной t внутри b.
func (c canvas) frame(b box, t float64, col color.RGBA) {
	px := func(v float64) int { return int(v*c.scale + .5) }
	x0, y0, x1, y1, d := px(b.x), px(b.y), px(b.x+b.w), px(b.y+b.h), max(1, px(t))
	for _, r := range []image.Rectangle{image.Rect(x0, y0, x1, y0+d), image.Rect(x0, y1-d, x1, y1), image.Rect(x0, y0, x0+d, y1), image.Rect(x1-d, y0, x1, y1)} {
		draw.Draw(c.img, r, image.NewUniform(col), image.Point{}, draw.Src)
	}
}

func (c canvas) picture(src *image.RGBA, b box) {
	r := image.Rect(int(b.x*c.scale), int(b.y*c.scale), int((b.x+b.w)*c.scale), int((b.y+b.h)*c.scale))
	if r.Size() == src.Rect.Size() {
		draw.Draw(c.img, r, src, src.Rect.Min, draw.Src)
		return
	}
	draw.ApproxBiLinear.Scale(c.img, r, src, src.Bounds(), draw.Src, nil)
}

func (p *painter) paintEyes(v eyesView, hover bool) *image.RGBA {
	k := p.scale
	w, h := eyesSize(v)
	c := canvas{image.NewRGBA(image.Rect(0, 0, int((w+2*shadow)*k+1), int((h+2*shadow)*k+1))), k, 1}
	for i := 0; i < 6; i++ {
		g := shadow - 2 - float64(i)*2
		c.round(box{shadow - g, shadow - g + 3, w + 2*g, h + 2*g - 3}, 16+g, color.RGBA{0, 0, 0, 16})
	}
	c.round(box{shadow - 1.5, shadow - 1.5, w + 3, h + 3}, 17.5, color.RGBA{255, 255, 255, 34})
	c.round(box{shadow, shadow, w, h}, 16, body)
	c.text(p.label, tr("Что видит макрос"), shadow+eyesPad, shadow+22, ink)
	x := eyesClose()
	x.x, x.y = x.x+shadow, x.y+shadow
	col := dim
	if hover {
		c.round(x, 13, button)
		col = ink
	}
	mx, my := x.x+x.w/2, x.y+x.h/2
	c.line(mx-4.5, my-4.5, mx+4.5, my+4.5, 1.7, col)
	c.line(mx-4.5, my+4.5, mx+4.5, my-4.5, 1.7, col)

	left, top := shadow+eyesPad, shadow+eyesHead
	if v.shot == nil {
		c.text(p.sub, tr(upper(v.note)), left, top+14, dim)
		return c.img
	}
	screen := box{left, top, w - 2*eyesPad, (w - 2*eyesPad) * float64(v.size.Y) / float64(v.size.X)}
	c.picture(v.shot, screen)
	s := screen.w / float64(v.size.X)
	for _, q := range v.list {
		if q.id == "corner" && !q.ok && !q.need { // большая рамка на весь экран только мешает
			continue
		}
		t := 1.5
		if q.ok || q.need {
			t = 2
		}
		c.frame(box{left + float64(q.at.Min.X)*s - 1, top + float64(q.at.Min.Y)*s - 1, float64(q.at.Dx())*s + 2, float64(q.at.Dy())*s + 2}, t, q.color())
	}
	for _, t := range v.tokens {
		c.frame(box{left + float64(t.at.Min.X)*s, top + float64(t.at.Min.Y)*s, float64(t.at.Dx()) * s, float64(t.at.Dy()) * s}, 1.5, foundColor)
	}
	y := screen.y + screen.h + 8
	for _, q := range v.list {
		slot := box{left, y + 3, thumbW, thumbH}
		c.round(slot, 4, color.RGBA{36, 38, 47, 255})
		b := q.pic.Bounds()
		z := min(slot.w/float64(b.Dx()), slot.h/float64(b.Dy()))
		pw, ph := float64(b.Dx())*z, float64(b.Dy())*z
		in := box{slot.x + (slot.w-pw)/2, slot.y + (slot.h-ph)/2, pw, ph}
		c.picture(q.pic, in)
		c.frame(in, 1.5, q.color())
		tx := left + thumbW + 10
		c.text(p.sub, tr(q.name), tx, y+15, ink)
		c.round(box{tx, y + 23, 8, 8}, 4, q.color())
		c.text(p.sub, tr(q.text), tx+13, y+31.5, dim)
		y += eyesRow
	}
	return c.img
}

// dodge сдвигает окно, если оно закрыло место, куда макрос нажимает: ближе всего и не выходя за край.
func dodge(r, in image.Rectangle, keep []image.Point) image.Rectangle {
	const gap = 24
	clear := func(r image.Rectangle) bool {
		for _, p := range keep {
			if p.In(r.Inset(-gap)) {
				return false
			}
		}
		return true
	}
	if clear(r) {
		return r
	}
	best, far := r, 1<<30
	for _, p := range keep {
		for _, x := range []int{r.Min.X, p.X + gap + 1, p.X - gap - r.Dx() - 1} {
			for _, q := range append(keep, image.Pt(0, -1<<20)) {
				for _, y := range []int{r.Min.Y, q.Y + gap + 1, q.Y - gap - r.Dy() - 1} {
					to := image.Rect(x, y, x+r.Dx(), y+r.Dy())
					if d := abs(x-r.Min.X) + abs(y-r.Min.Y); d < far && to.In(in) && clear(to) {
						best, far = to, d
					}
				}
			}
		}
	}
	return best
}

// clickSpots — куда макрос нажимает сам: середина, шестерёнка и меню под ней.
func clickSpots(size image.Point) []image.Point {
	m := menuArea(size)
	return []image.Point{size.Div(2), gearAt, image.Pt(m.Dx()/2, (m.Min.Y+m.Max.Y)/2)}
}
