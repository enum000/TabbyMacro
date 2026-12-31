package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Скорость персонажа из самой игры: шестерёнка слева вверху, ниже список статистики, в нём строка Movespeed.
// В ней учтено всё сразу: Haste, масло, смузи, морф. Меню игры не меняет размер вместе с окном.

const (
	menuTop = 205
	menuW   = 400
	rowH    = 33 // высота строки статистики
	labelW  = 130
	valueX  = 268 // правее этого стоит число
	rowEnd  = 376
)

var gearAt = image.Pt(314, 157)

//go:embed pictures/digits.txt
var digitsTXT string

// digitSamples — цифры статистики после пересчёта с других масштабов, шрифт Inconsolata. В строке: цифра, ширина к высоте, сетка.
var digitSamples = sync.OnceValue(func() (list []sample) {
	for line := range strings.Lines(digitsTXT) {
		f := strings.Fields(line)
		wide, err := strconv.ParseFloat(f[1], 64)
		if err != nil || len(f[0]) != 1 || len(f[2]) != glyphW*glyphH {
			panic("pictures/digits.txt: " + line)
		}
		list = append(list, sample{f[0][0], wide, f[2]})
	}
	return
})

//go:embed pictures/movespeed.png
var movespeedPNG []byte

// moveLabel — надпись «Movespeed:», сколько в каждой точке чернил.
var moveLabel = func() (m labelInk) {
	img, err := png.Decode(bytes.NewReader(movespeedPNG))
	if err != nil {
		panic(err)
	}
	for y := range m {
		for x := range m[y] {
			v, _, _, _ := img.At(x, y).RGBA()
			m[y][x] = 1 - float64(v)/0xffff
		}
	}
	return
}()

func menuArea(size image.Point) image.Rectangle {
	return image.Rect(0, menuTop, menuW, size.Y-120).Intersect(image.Rectangle{Max: size})
}

func isRow(c rgb) bool { return abs(c.r-203) < 14 && abs(c.g-219) < 14 && abs(c.b-242) < 14 }

// rowSlack — на сколько точек строка может быть выше или ниже обычной. При другом масштабе её края после пересчёта мягкие.
func rowSlack() int {
	if resized.Load() {
		return 2
	}
	return 1
}

// statRows — верх каждой строки статистики, которая видна целиком.
func statRows(img *image.RGBA) (rows []int) {
	b := img.Bounds()
	from := b.Min.Y - 1
	for y := b.Min.Y; y <= b.Max.Y; y++ {
		if y < b.Max.Y && isRow(at(img, b.Min.X+rowEnd-6, y)) && isRow(at(img, b.Min.X+3, y)) {
			if from < b.Min.Y {
				from = y
			}
			continue
		}
		if from >= b.Min.Y && abs(y-from-rowH) <= rowSlack() {
			rows = append(rows, from)
		}
		from = b.Min.Y - 1
	}
	return
}

type labelInk [rowH][labelW]float64

// labelSizes — та же надпись чуть крупнее и мельче. Roblox округляет размер букв до целых точек, поэтому при масштабе 100 %
// она после пересчёта на 3–5 % крупнее, чем при 125 %, и к концу слова буквы уезжают на полширины. Первая — без изменений.
var labelSizes = sync.OnceValue(func() (list []labelInk) {
	const left, base = 8, 21 // отсюда буквы растут: начало слова и строка, на которой они стоят
	for _, k := range [][2]float64{{1, 1}, {1.03, 1.05}, {1.045, 1.05}, {1.02, 1.02}, {1.06, 1.07}, {.98, .98}} {
		var m labelInk
		for y := range m {
			for x := range m[y] {
				fx, fy := left+float64(x-left)/k[0], base+float64(y-base)/k[1]
				x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
				dx, dy := fx-float64(x0), fy-float64(y0)
				ink := func(x, y int) float64 { return moveLabel[max(0, min(rowH-1, y))][max(0, min(labelW-1, x))] }
				m[y][x] = (ink(x0, y0)*(1-dx)+ink(x0+1, y0)*dx)*(1-dy) + (ink(x0, y0+1)*(1-dx)+ink(x0+1, y0+1)*dx)*dy
			}
		}
		list = append(list, m)
	}
	return
})

// labelLike — с какого сходства строка считается той самой. После пересчёта «Movespeed:» похожа на 0,77 и больше, а чужие строки
// не больше чем на 0,6.
func labelLike() float64 {
	if resized.Load() {
		return .72
	}
	return .85
}

// likeLabel — насколько надпись в строке похожа на «Movespeed:», от 0 до 1.
func likeLabel(img *image.RGBA, top int) float64 {
	list := labelSizes()
	if !resized.Load() {
		return likeInk(img, top, &list[0])
	}
	best := 0.0
	for i := range list {
		if best = max(best, likeInk(img, top, &list[i])); best > .9 || i == 0 && best < .2 {
			break
		}
	}
	return best
}

func likeInk(img *image.RGBA, top int, m *labelInk) float64 {
	b, best := img.Bounds(), 0.0
	for dy := -rowSlack(); dy <= rowSlack(); dy++ {
		for dx := -1; dx <= 1; dx++ {
			var sa, sb, aa, bb, ab, n float64
			for y := 4; y < rowH-4; y++ {
				for x := 4; x < labelW-4; x++ {
					c := at(img, b.Min.X+x+dx, top+y+dy)
					p, q := 1-float64(c.g)/255, m[y][x]
					sa, sb, aa, bb, ab, n = sa+p, sb+q, aa+p*p, bb+q*q, ab+p*q, n+1
				}
			}
			if d := (aa - sa*sa/n) * (bb - sb*sb/n); d > 0 {
				best = max(best, (ab-sa*sb/n)/math.Sqrt(d))
			}
		}
	}
	return best
}

// readSpeed ищет строку Movespeed и читает число. top — где строка, -1 — её не видно.
func readSpeed(img *image.RGBA) (v float64, top int) {
	own := ownLabel.Load()
	for _, y := range statRows(img) {
		if likeLabel(img, y) > labelLike() || own != nil && likeInk(img, y, own) > .93 {
			return rowNumber(img, y), y
		}
	}
	return 0, -1
}

// ownLabel — как эта строка подписана у человека, если не «Movespeed:»: Roblox умеет переводить игру, а шрифт можно поменять.
var ownLabel atomic.Pointer[labelInk]

const (
	rowStep = 45 // от строки до строки в одном разделе
	partGap = 90 // между разделами стоит заголовок
)

// playerRow ищет ту же строку по устройству списка, не читая слов: в разделе Player ровно четыре строки, в первых двух числа без
// процентов (Movespeed и Jump Power), в двух других проценты (Defense и Loot Luck). Таких разделов больше нет. -1 — не видно.
func playerRow(img *image.RGBA) int {
	rows := statRows(img)
	near := func(a, b, want int) bool { return a >= 0 && b < len(rows) && abs(rows[b]-rows[a]-want) <= 3 }
	for i := range rows {
		if near(i-1, i, partGap) && near(i, i+1, rowStep) && near(i+1, i+2, rowStep) && near(i+2, i+3, rowStep) && near(i+3, i+4, partGap) &&
			rowNumber(img, rows[i]) > 0 && rowNumber(img, rows[i+1]) > 0 && rowPercent(img, rows[i+2]) && rowPercent(img, rows[i+3]) {
			return rows[i]
		}
	}
	return -1
}

// rowPercent: в строке стоят проценты, то есть за понятными цифрами идёт один непонятный знак. Он бывает вырезан двумя кусками.
func rowPercent(img *image.RGBA, top int) bool {
	text := rowText(img, top)
	digits := strings.TrimRight(text, "?")
	return digits != "" && !strings.Contains(digits, "?") && len(text)-len(digits) >= 1 && len(text)-len(digits) <= 4
}

// learnLabel запоминает подпись строки, найденной по устройству списка.
func learnLabel(img *image.RGBA, top int) {
	m := new(labelInk)
	for y := range m {
		for x := range m[y] {
			m[y][x] = 1 - float64(at(img, img.Bounds().Min.X+x, top+y).g)/255
		}
	}
	ownLabel.Store(m)
}

// rowGlyphs вырезает знаки числа. Они чёрные на голубом, поэтому строка сначала выворачивается.
func rowGlyphs(img *image.RGBA, top int) []glyph {
	b := img.Bounds()
	neg := image.NewRGBA(image.Rect(0, 0, rowEnd-valueX, rowH-6))
	for y := range rowH - 6 {
		for x := range rowEnd - valueX {
			c := at(img, b.Min.X+valueX+x, top+3+y)
			q := uint8(max(0, min(255, (219-c.g)*255/205)))
			neg.SetRGBA(x, y, color.RGBA{q, q, q, 255})
		}
	}
	return glyphs(neg, neg.Bounds(), 110)
}

// rowNumber возвращает 0, если хоть один знак непонятен.
func rowNumber(img *image.RGBA, top int) float64 {
	v, err := strconv.ParseFloat(rowText(img, top), 64)
	if err != nil || v < 8 || v > 250 {
		return 0
	}
	return v
}

// rowText — что стоит в строке справа. Непонятный знак — «?».
func rowText(img *image.RGBA, top int) string {
	list, tall := rowGlyphs(img, top), 0
	for _, g := range list {
		tall = max(tall, g.box.Dy())
	}
	if tall < 12 {
		return ""
	}
	samples := rowSamples()
	if resized.Load() {
		samples = slices.Concat(samples, digitSamples())
	}
	var text []byte
	for _, g := range list {
		if g.box.Dy()*3 < tall { // точка стоит у самой строки
			// точка бывает шире, чем выше, и тогда вырезается двумя кусками
			if g.box.Dy() >= 2 && g.box.Min.Y > list[0].box.Min.Y+tall/2 && !bytes.ContainsRune(text, '.') {
				text = append(text, '.')
			}
			continue
		}
		best, next, char := 9.0, 9.0, byte(0)
		for _, s := range samples {
			switch d := g.far(s); {
			case d < best:
				if s.char != char {
					next = best
				}
				best, char = d, s.char
			case s.char != char:
				next = min(next, d)
			}
		}
		if best > .15 || next < best*1.2 {
			char = '?'
		}
		text = append(text, char)
	}
	return string(text)
}

// bareSpeed — Movespeed со снимка всей игры без прибавки от Haste. 0, если меню закрыто или уровень Haste не прочитался.
func bareSpeed(img *image.RGBA, size image.Point) float64 {
	area := menuArea(size)
	if size.X < menuW || size.Y < 400 || area.Empty() {
		return 0
	}
	v, _ := readSpeed(img.SubImage(area).(*image.RGBA))
	n := readHaste(img.SubImage(hasteArea(size)).(*image.RGBA))
	if n < 0 {
		return 0
	}
	return math.Round(v/level(n).speed()*10) / 10
}

// movespeed читает строку Movespeed в открытом меню игры. Обычно она стоит на том же месте,
// поэтому сначала снимается только она, а всё меню просматривается, если её там не оказалось.
func (e *Engine) movespeed() (float64, bool) {
	size, ok := e.g.Window()
	if !ok || size.X < menuW || size.Y < 400 {
		return 0, false
	}
	area := menuArea(size)
	if e.rowAt > 0 {
		one := image.Rect(area.Min.X, e.rowAt-3, area.Max.X, e.rowAt+rowH+3)
		if img, err := e.glimpse(one); err == nil {
			if v, top := readSpeed(img); top >= 0 {
				return v, v > 0
			}
		}
	}
	now := e.g.Now()
	if now.Sub(e.menuAt) < 250*time.Millisecond {
		return 0, false
	}
	e.menuAt, e.rowAt = now, 0
	img, err := e.glimpse(area)
	if err != nil {
		return 0, false
	}
	v, top := readSpeed(img)
	if top < 0 {
		if top = playerRow(img); top < 0 {
			return 0, false
		}
		learnLabel(img, top)
		v = rowNumber(img, top)
	}
	e.rowAt = top
	return v, v > 0
}

// speedo сводит вместе два прибора: число Movespeed и значок Haste. Верим числу: в него входит всё. Но меню игры
// обновляет его на 0,2–0,4 с позже, а значок меняется сразу, поэтому на это время скорость считается по значку.
// Значок полупрозрачный, на светлом фоне он читается то так, то эдак. Если меню его не подтвердило, какое-то время его не слушаем.
type speedo struct {
	menu   float64 // последнее число из меню
	menuAt time.Time
	moved  time.Time // когда число в меню менялось
	base   float64   // оно же без Haste
	ref    level     // какому уровню Haste это число соответствует
	last   level     // уровень на значке в прошлый раз
	same   int       // сколько раз подряд он такой
	since  time.Time // с какого времени скорость считается по значку
	guess  bool
	lies   int // сколько раз подряд значок ошибся
	deaf   time.Time
	lag    time.Duration // на сколько меню отстало в последний раз
}

const (
	menuLag  = 500 * time.Millisecond
	menuGone = time.Second // на столько строку в меню может что-то закрыть
)

// read: v — число из меню или 0, если его не видно; h — уровень на значке; usual — скорость без Haste из настроек.
func (s *speedo) read(now time.Time, v float64, h level, usual float64) float64 {
	if s.same++; h != s.last {
		s.last, s.same = h, 1
	}
	if v == 0 { // меню закрыто или строку что-то закрыло
		s.guess = false
		if s.menu > 0 && now.Sub(s.menuAt) < menuGone {
			return s.menu
		}
		if s.base > 0 {
			usual = s.base
		}
		return usual * h.speed()
	}
	s.menuAt = now
	if math.Abs(v-s.menu) > .04 {
		if s.guess {
			s.lag, s.lies = now.Sub(s.since), 0
		}
		s.ref, s.guess, s.moved = h, false, now
		if s.base > 0 && !s.fits(v, h) {
			for n := level(0); n <= 10; n++ { // меню обогнало значок
				if s.fits(v, n) {
					s.ref = n
				}
			}
		}
		s.menu, s.base = v, v/s.ref.speed()
		return v
	}
	switch {
	case h == s.ref:
		if s.guess { // значок передумал сам
			s.lied(now)
		}
	case s.guess && now.Sub(s.since) > menuLag: // меню не согласилось
		s.ref, s.base = h, v/h.speed()
		s.lied(now)
	case !s.guess && s.same >= 3 && now.After(s.deaf) && now.Sub(s.moved) > menuLag:
		s.guess, s.since = true, now
	}
	if s.guess {
		return s.base * h.speed()
	}
	return v
}

// lied: значок показал не то, и каждый следующий раз ему не верим всё дольше.
func (s *speedo) lied(now time.Time) {
	s.guess, s.lies = false, min(s.lies+1, 5)
	s.deaf = now.Add(5 * time.Second << s.lies)
}

func (s *speedo) fits(v float64, h level) bool { return math.Abs(v/h.speed()-s.base) < s.base*.012 }

type gear int

const (
	gearNone gear = iota // значка не видно
	gearIdle
	gearOpen // раздел с шестерёнкой открыт, она белая и крупнее
)

func gearArea() image.Rectangle {
	return image.Rectangle{Min: gearAt.Sub(image.Pt(42, 42)), Max: gearAt.Add(image.Pt(42, 42))}
}

func seeGear(img *image.RGBA) gear {
	b := img.Bounds()
	c := image.Pt((b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2)
	var ring, hole, around, white, n, nh, na float64
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			p := at(img, x, y)
			v := float64(p.r+p.g+p.b) / 3
			switch d := math.Hypot(float64(x-c.X), float64(y-c.Y)); {
			case d < 9:
				hole, nh = hole+v, nh+1
			case d > 16 && d < 22:
				if ring, n = ring+v, n+1; p.min() >= 250 {
					white++
				}
			case d > 38 && d < 42:
				around, na = around+v, na+1
			}
		}
	}
	ring, hole, around = ring/n, hole/nh, around/na
	switch {
	case ring-hole < 8 || ring-around < 8: // на белом фоне значок не разобрать
		return gearNone
	case white/n > .95:
		return gearOpen
	}
	return gearIdle
}

// menuBlank — сколько щелчков колеса листать, пока строк статистики не видно. Настройки над ними занимают около 980 точек, щелчок
// сдвигает меню примерно на 100.
const menuBlank = 15

// openStats открывает статистику и листает до Movespeed. Если не получилось, скорость считается по значку Haste.
func (e *Engine) openStats() error {
	e.menuAt = time.Time{}
	if _, ok := e.movespeed(); ok || e.noMenu >= 2 {
		return nil
	}
	size, ok := e.g.Window()
	if !ok || size.X < menuW*2 || size.Y < 600 {
		return nil
	}
	look := func() gear {
		img, err := e.g.Capture(gearArea())
		if err != nil {
			return gearNone
		}
		return seeGear(img)
	}
	e.say("Открываю статистику игры, чтобы видеть скорость")
	defer e.want("speed")()
	defer e.g.CenterMouse()
	for try := 0; look() != gearOpen; try++ {
		if try == 2 || look() == gearNone {
			return e.noStats("не получилось открыть шестерёнку")
		}
		if !e.g.Focused() {
			return errFocus
		}
		e.g.Point(gearAt)
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return err
		}
		if err := e.tap(MouseL); err != nil {
			return err
		}
		if _, err := e.till(300*time.Millisecond, 700*time.Millisecond, func() bool { return look() == gearOpen }); err != nil {
			return err
		}
	}
	// Крутить можно только над самим меню, иначе колесо двигает камеру.
	area := menuArea(size)
	e.g.Point(image.Pt(area.Dx()/2, (area.Min.Y+area.Max.Y)/2))
	if err := e.sleep(150 * time.Millisecond); err != nil {
		return err
	}
	shot := func() (*image.RGBA, error) { return e.g.Capture(area) }
	blurred, like, most := false, 0.0, 0
	for _, way := range []int{-1, 1} { // сначала вниз до конца, потом вверх
		var old *image.RGBA
		img, err := shot()
		for same, blank, i := 0, 0, 0; same < 3 && i < 150; i++ {
			if err != nil {
				return e.noStats("не вижу меню")
			}
			v, top := readSpeed(img)
			if top < 0 {
				if top = playerRow(img); top >= 0 {
					learnLabel(img, top)
					v = rowNumber(img, top)
					e.note("Строку скорости узнал по месту в списке, а не по слову Movespeed")
				}
			}
			if v > 0 {
				e.rowAt, e.menuAt, e.noMenu = top, e.g.Now(), 0
				e.note("Movespeed в статистике: " + strconv.FormatFloat(v, 'f', -1, 64))
				return nil
			} else if top >= 0 && !blurred { // строка есть, а число не разобрать: по снимку видно почему
				blurred = true
				e.shot("строка Movespeed.png", img.SubImage(image.Rect(area.Min.X, top-4, area.Max.X, top+rowH+4)))
			} else if !blurred {
				rows := statRows(img)
				most = max(most, len(rows))
				for _, y := range rows {
					like = max(like, likeLabel(img, y))
				}
			}
			if same++; old == nil || !sameMenu(old, img) {
				same = 0
			}
			// Над статистикой стоят промокоды и настройки. В невысоком окне видны только они, строк нет, и кажется, что меню не сдвинулось.
			if len(statRows(img)) == 0 && blank < menuBlank {
				same, blank = 0, blank+1
			}
			old = img
			if !e.g.Focused() {
				return errFocus
			}
			if look() != gearOpen {
				return e.noStats("меню закрылось")
			}
			e.g.Wheel(way)
			if img, err = e.slid(old, shot, sameMenu, 120*time.Millisecond); errors.Is(err, errStop) || errors.Is(err, errMoved) || errors.Is(err, errReborn) {
				return err
			}
		}
	}
	if blurred {
		return e.noStats("строку Movespeed нашёл, но число не прочитал")
	}
	if like > 0 {
		e.note(fmt.Sprintf("Самая похожая на Movespeed строка: %.2f, а надо %.2f", like, labelLike()))
	}
	return e.noStats(fmt.Sprintf("не нашёл строку Movespeed, строк %d, похожа на %.0f%%", most, like*100))
}

func (e *Engine) noStats(why string) error {
	e.noMenu++
	e.keep("меню игры.png")
	e.say("Скорость в игре не вижу: %s. Считаю по значку Haste", why)
	e.mishap("errand", true, "Скорость: "+why)
	return nil
}

// sameMenu: меню не сдвинулось. Оно полупрозрачное, поэтому сравнивается, где стоят строки и что в них написано.
func sameMenu(a, b *image.RGBA) bool {
	ra, rb := statRows(a), statRows(b)
	if len(ra) != len(rb) {
		return false
	}
	diff := 0
	for i, y := range ra {
		if y != rb[i] {
			return false
		}
		for x := 4; x < rowEnd-6; x += 2 {
			for dy := 6; dy < rowH-6; dy += 2 {
				if abs(at(a, a.Bounds().Min.X+x, y+dy).g-at(b, b.Bounds().Min.X+x, y+dy).g) > 90 {
					diff++
				}
			}
		}
	}
	return diff < 40
}
