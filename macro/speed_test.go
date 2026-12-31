//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func menuShot(t testing.TB, name string) *image.RGBA {
	img := load(t, "menu/"+name)
	return crop(img, menuArea(img.Bounds().Size()))
}

// Что написано в строках на снимках, сверху вниз.
var menuTexts = []string{"31", "0", "0", "10", "32", "123", "121", "235", "29", "77", "55", "", "109", "120", "100", "4", "3", "4"}

func menuLearn(t testing.TB) map[byte][]glyph {
	m := map[byte][]glyph{}
	for _, name := range []string{"stats.png", "sent.png"} {
		img := menuShot(t, name)
		rows := statRows(img)
		if len(rows) < 17 {
			t.Fatal(name, rows)
		}
		texts := menuTexts[len(menuTexts)-len(rows):]
		for i, y := range rows {
			for k, g := range rowGlyphs(img, y) {
				if k < len(texts[i]) {
					m[texts[i][k]] = append(m[texts[i][k]], g)
				}
			}
		}
	}
	return m
}

var plainRow *image.RGBA

// drawn рисует строку Movespeed с любым числом. Шрифт в игре Inconsolata, путь к нему в INCONSOLATA.
func drawn(t testing.TB, face font.Face, text string) *image.RGBA {
	if plainRow == nil {
		img := menuShot(t, "stats.png")
		_, y := readSpeed(img)
		plainRow = crop(img, image.Rect(0, y-2, menuW, y+rowH+2))
	}
	const y = 2
	img := crop(plainRow, plainRow.Bounds())
	draw.Draw(img, image.Rect(valueX, y, rowEnd, y+rowH), image.NewUniform(color.RGBA{203, 219, 242, 255}), image.Point{}, draw.Src)
	d := font.Drawer{Dst: img, Src: image.NewUniform(color.RGBA{10, 10, 14, 255}), Face: face, Dot: fixed.P(281, y+25)}
	d.DrawString(text)
	return img
}

func inconsolata(t testing.TB) font.Face {
	b, err := os.ReadFile(os.Getenv("INCONSOLATA"))
	if err != nil {
		t.Skip("нет шрифта")
	}
	f, err := opentype.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 27, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	return face
}

// Образцы: цифры со снимков, а 6 и 8, которых на снимках нет, из того же шрифта.
func TestMenuSamples(t *testing.T) {
	face := inconsolata(t)
	m := menuLearn(t)
	for c := byte('0'); c <= '9'; c++ {
		img := drawn(t, face, string(c))
		_, y := readSpeed(img)
		g := rowGlyphs(img, y)
		if len(g) != 1 {
			t.Fatalf("%c: %d знаков", c, len(g))
		}
		if m[c] == nil {
			m[c] = g
			t.Logf("%c из шрифта, %v", c, g[0].box)
			continue
		}
		b := make([]byte, len(g[0].grid))
		for i, v := range g[0].grid {
			b[i] = 'a' + byte(v*25+.5)
		}
		t.Logf("%c на снимке %v, в шрифте %v, разница %.3f", c, m[c][0].box, g[0].box, m[c][0].far(sample{c, g[0].wide, string(b)}))
	}
	out := os.Getenv("SAMPLES")
	if out == "" {
		return
	}
	var list []string
	for c, gs := range m {
		var sum glyph
		for _, g := range gs {
			sum.wide += g.wide / float64(len(gs))
			for i, v := range g.grid {
				sum.grid[i] += v / float64(len(gs))
			}
		}
		b := make([]byte, len(sum.grid))
		for i, v := range sum.grid {
			b[i] = 'a' + byte(v*25+.5)
		}
		list = append(list, fmt.Sprintf("\t{%q, %.3f, %q},\n", c, sum.wide, b))
	}
	sort.Strings(list)
	os.WriteFile(out, []byte("//go:build kit\n\npackage main\n\n// Цифры в статистике игры: INCONSOLATA=шрифт SAMPLES=menu_samples.go go test -tags kit -run TestMenuSamples\nvar menuSamples = []sample{\n"+strings.Join(list, "")+"}\n"), 0o644)
}

func TestReadSpeed(t *testing.T) {
	for name, want := range map[string]float64{"stats.png": 29, "stats2.png": 29, "sent.png": 29, "fast1.png": 55.1, "fast2.png": 52.2, "quests.png": 0, "white.png": 0} {
		if v, _ := readSpeed(menuShot(t, name)); v != want {
			t.Errorf("%s: %v", name, v)
		}
	}
	for name, want := range map[string]gear{"stats.png": gearOpen, "stats2.png": gearOpen, "quests.png": gearIdle} {
		if g := seeGear(crop(load(t, "menu/"+name), gearArea())); g != want {
			t.Errorf("шестерёнка на %s: %v", name, g)
		}
	}
	if g := seeGear(crop(load(t, "menu/white.png"), gearArea())); g == gearOpen {
		t.Error("закрытая шестерёнка на белом принята за открытую")
	}
}

func TestReadAnySpeed(t *testing.T) {
	face := inconsolata(t)
	for i := 100; i < 2000; i++ {
		for _, text := range []string{fmt.Sprintf("%.1f", float64(i)/10), fmt.Sprintf("%.2f", float64(i)/10+.05), fmt.Sprint(i / 10)} {
			var want float64
			fmt.Sscan(text, &want)
			if v, _ := readSpeed(drawn(t, face, text)); v != want {
				t.Fatalf("%s прочитал как %v", text, v)
			}
		}
		if i > 400 {
			i += 12
		}
	}
}

// menuSim — игра с меню слева: шестерёнка, список статистики, который листается колесом.
type menuSim struct {
	*sim
	shots  map[string]*image.RGBA
	open   bool
	dead   bool // шестерёнка не нажимается
	mouse  image.Point
	scroll int
	zoom   int // сколько раз колесо попало мимо меню
	rowY   int // где Movespeed в списке
	speed  string
	high   int // высота окна, 0 — как у снимков
	head   int // сколько точек над статистикой занимают промокоды и настройки
}

func newMenuSim(t *testing.T) *menuSim {
	return &menuSim{sim: newSim(), shots: map[string]*image.RGBA{"stats": load(t, "menu/stats.png"), "quests": load(t, "menu/quests.png")}, rowY: 3000, speed: "29"}
}

func (m *menuSim) Window() (image.Point, bool) { return image.Pt(1920, m.tall()), true }

func (m *menuSim) tall() int {
	if m.high > 0 {
		return m.high
	}
	return 1351
}
func (m *menuSim) Point(p image.Point) { m.mouse = p }
func (m *menuSim) CenterMouse()        { m.mouse = image.Pt(960, 675) }
func (m *menuSim) Send(k Key, d bool) {
	if k == MouseL && d && m.mouse.Sub(gearAt).In(image.Rect(-30, -30, 30, 30)) && !m.dead {
		m.open = !m.open
	}
	m.sim.Send(k, d)
}
func (m *menuSim) Wheel(n int) {
	if !m.open || !m.mouse.In(image.Rect(0, 212, 400, m.tall()-136)) {
		m.zoom++
		return
	}
	m.scroll = max(0, min(3400+m.head, m.scroll-n*97))
}

func (m *menuSim) Capture(r image.Rectangle) (*image.RGBA, error) {
	if r.Min.X >= 400 || r.Min.Y == iconTop {
		return m.sim.Capture(r)
	}
	out := image.NewRGBA(r)
	src := m.shots["quests"]
	if m.open {
		src = m.shots["stats"]
	}
	draw.Draw(out, r, src, r.Min, draw.Src)
	if !m.open {
		return out, nil
	}
	panel := image.Rect(0, 212, 383, m.tall()-136)
	draw.Draw(out, panel, image.NewUniform(color.RGBA{110, 110, 130, 255}), image.Point{}, draw.Src)
	labels := []int{255, 300, 345, 480, 525, 705, 750, 885} // чужие строки со снимка
	for i := 0; i < 97; i++ {
		y := i*45 + 10
		from := labels[i%len(labels)]
		if y/45 == m.rowY/45 {
			from = 660
		}
		at := 212 + m.head + y - m.scroll
		to := image.Rect(0, at, 383, at+rowH)
		cut := to.Intersect(panel)
		draw.Draw(out, cut, m.shots["stats"], image.Pt(0, from+cut.Min.Y-to.Min.Y), draw.Src)
	}
	return out, nil
}

func TestOpenStats(t *testing.T) {
	for name, set := range map[string]func(m *menuSim){
		"закрыто":        func(m *menuSim) {},
		"уже открыто":    func(m *menuSim) { m.open = true },
		"пролистано":     func(m *menuSim) { m.open, m.scroll = true, 3400; m.rowY = 1000 },
		"строка в конце": func(m *menuSim) { m.rowY = 4300 },
		// в невысоком окне сверху видны одни настройки, до статистики надо листать (1366x705 и 1440x837 при 100 %)
		"низкое окно":     func(m *menuSim) { m.high, m.head = 881, 980 },
		"окно чуть ниже":  func(m *menuSim) { m.high, m.head = 1046, 980 },
		"низкое, в конце": func(m *menuSim) { m.high, m.head, m.scroll = 881, 980, 4380; m.rowY = 1000 },
	} {
		m := newMenuSim(t)
		set(m)
		e := newEngine(m, Store{dir: t.TempDir()})
		if err := e.openStats(); err != nil {
			t.Fatal(name, err)
		}
		if v, ok := e.movespeed(); v != 29 || !ok || m.zoom > 0 || !m.open || e.pace() != 29 || !e.seen {
			t.Errorf("%s: %v %v, мимо меню %d", name, v, ok, m.zoom)
		}
		if m.mouse != image.Pt(960, 675) && name != "уже видно" {
			t.Errorf("%s: мышь осталась в %v", name, m.mouse)
		}
	}
	m := newMenuSim(t)
	m.dead = true
	e := newEngine(m, Store{dir: t.TempDir()})
	for range 3 {
		if err := e.openStats(); err != nil {
			t.Fatal(err)
		}
	}
	if m.zoom > 0 || e.noMenu != 2 || e.pace() != e.Config().Speed {
		t.Errorf("не открылось: мимо меню %d, попыток %d", m.zoom, e.noMenu)
	}
}

// drawSpeed рисует строку Movespeed с числом из образцов.
func drawSpeed(img *image.RGBA, top int, v float64) {
	rowOnce.Do(func() {
		f, _ := os.Open("testdata/menu/stats.png")
		defer f.Close()
		src, _ := png.Decode(f)
		_, y := readSpeed(toRGBA(src))
		rowPic = crop(toRGBA(src), image.Rect(0, y, rowEnd+4, y+rowH))
		draw.Draw(rowPic, image.Rect(valueX, 0, rowEnd, rowH), image.NewUniform(color.RGBA{203, 219, 242, 255}), image.Point{}, draw.Src)
	})
	draw.Draw(img, image.Rect(0, top, rowEnd+4, top+rowH), rowPic, image.Point{}, draw.Src)
	x := 281
	dark := func(x, y int, v float64) {
		if q := image.Pt(x, top+y); q.In(img.Bounds()) {
			c := uint8(219 - v*205)
			img.SetRGBA(q.X, q.Y, color.RGBA{c, c, c, 255})
		}
	}
	for _, c := range []byte(strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0")) {
		if c == '.' {
			for i := range 12 {
				dark(x+i%4, 22+i/4, 1)
			}
			x += 13
			continue
		}
		for _, g := range menuSamples {
			if g.char != c {
				continue
			}
			w := int(17*g.wide + .5)
			from := image.NewGray(image.Rect(0, 0, glyphW, glyphH))
			for i := range g.grid {
				from.Pix[i] = (g.grid[i] - 'a') * 10
			}
			to := image.NewGray(image.Rect(0, 0, w, 17))
			xdraw.BiLinear.Scale(to, to.Rect, from, from.Rect, draw.Src, nil)
			for i, v := range to.Pix {
				if v > 25 {
					dark(x+i%w, 9+i/w, min(1, float64(v)/200))
				}
			}
		}
		x += 13
	}
}

var (
	rowOnce sync.Once
	rowPic  *image.RGBA
)

func TestDrawnSpeed(t *testing.T) {
	for n := level(0); n <= 10; n++ {
		img := image.NewRGBA(image.Rect(0, menuTop, menuW, 600))
		drawSpeed(img, 400, 28*n.speed())
		if v, _ := readSpeed(img); math.Abs(v-28*n.speed()) > .06 {
			t.Errorf("%d: %v", n, v)
		}
	}
}

func TestSpeedo(t *testing.T) {
	var s speedo
	wrong := 0
	now := time.Unix(1e9, 0)
	step := func(ms int, menu float64, h level, want float64) {
		t.Helper()
		now = now.Add(time.Duration(ms) * time.Millisecond)
		if got := s.read(now, menu, h, 29); math.Abs(got-want) > .11 {
			t.Errorf("меню %v, Haste %d: %.1f вместо %.1f", menu, h, got, want)
		}
	}
	step(0, 29, 0, 29)
	step(1000, 29, 0, 29)
	step(30, 29, 5, 29) // одному кадру со значка не верим
	step(30, 29, 5, 29)
	step(30, 29, 5, 43.5) // значок сменился, меню ещё нет
	step(300, 43.5, 5, 43.5)
	step(30, 46.4, 5, 46.4) // меню обогнало значок
	step(30, 46.4, 6, 46.4)
	step(30, 0, 6, 46.4) // строку на мгновение закрыло
	step(30, 0, 0, 46.4)
	step(1100, 0, 0, 29) // меню закрыто
	step(30, 0, 6, 46.4)
	step(30, 46.4, 6, 46.4)
	for i := range 400 { // значок на белом фоне то виден, то нет, а меню всё это время показывает одно и то же
		now = now.Add(30 * time.Millisecond)
		h := level(6)
		if i/12%2 == 1 {
			h = 0
		}
		if got := s.read(now, 46.4, h, 29); got != 46.4 {
			wrong++
		}
	}
	if wrong > 40 {
		t.Errorf("значок сбил скорость %d раз из 400", wrong)
	}
}

// Скорость для первой настройки читается с одного снимка всей игры, прибавка от Haste из неё вычитается.
func TestBareSpeed(t *testing.T) {
	menu, size := load(t, "menu/stats.png"), image.Pt(1740, 1351)
	img := image.NewRGBA(image.Rectangle{Max: size})
	if v := bareSpeed(img, size); v != 0 {
		t.Errorf("меню закрыто, а скорость %v", v)
	}
	draw.Draw(img, menu.Bounds(), menu, menu.Bounds().Min, draw.Src)
	want, _ := readSpeed(menuShot(t, "stats.png"))
	n := readHaste(img.SubImage(hasteArea(size)).(*image.RGBA))
	if v := bareSpeed(img, size); want == 0 || n != 0 || v != want {
		t.Errorf("скорость %v, Haste %d, а в меню %v", v, n, want)
	}
	icon := load(t, "haste/4.png")
	draw.Draw(img, icon.Bounds().Sub(icon.Bounds().Min).Add(hasteArea(size).Min), icon, icon.Bounds().Min, draw.Src)
	if v := bareSpeed(img, size); math.Abs(v-want/1.4) > .06 {
		t.Errorf("с Haste 4 скорость %v, нужно %.1f", v, want/1.4)
	}
}

// Roblox округляет размер букв, поэтому при других масштабах статистика после пересчёта чуть крупнее, чем при 125 %.
func TestSpeedScales(t *testing.T) {
	resized.Store(true)
	defer resized.Store(false)
	real := loadPNG(t, "testdata/menu/scale100.png") // настоящее меню при 100 %, уже пересчитанное; Movespeed в него не попал
	rows := statRows(real)
	if len(rows) != 7 {
		t.Fatalf("строк %d", len(rows))
	}
	if v := rowNumber(real, rows[2]); v != 100 {
		t.Errorf("Bonus Convert Amount: %v", v)
	}
	for _, y := range rows {
		if v := likeLabel(real, y); v > .65 {
			t.Errorf("чужая строка похожа на Movespeed: %.2f", v)
		}
	}
	// строки, нарисованные шрифтом игры при этих масштабах
	want := []float64{29, 31.9, 34.8, 37.7, 40.6, 43.5, 46.4, 49.3, 52.2, 55.1, 58, 33, 36.3, 41.8, 24, 26.4, 21.6, 18, 16, 35.5, 30.7, 38.5, 44, 47.1, 71.5, 66, 100.1, 111.6, 28.6, 25.3}
	for name, pct := range map[string]int{"rows100-17": 100, "rows100-18": 100, "rows150-27": 150, "rows175-31": 175, "rows200-35": 200} {
		img := loadPNG(t, "testdata/menu/"+name+".png")
		img = resize(img, image.Rectangle{Max: fitSize(img.Rect.Size(), pct)}, pct)
		rows := statRows(img)
		if len(rows) != len(want) {
			t.Fatalf("%s: строк %d", name, len(rows))
		}
		for i, y := range rows {
			if v, top := readSpeed(img.SubImage(image.Rect(0, y-4, 400, y+rowH+4)).(*image.RGBA)); v != want[i] || abs(top-y) > 2 {
				t.Errorf("%s: %v вместо %v, строка %d", name, v, want[i], top)
			}
		}
	}
}

// Две неудачи со статистикой в прошлый запуск не мешают открыть её в этот.
func TestStatsAgain(t *testing.T) {
	m := newMenuSim(t)
	e := newEngine(m, Store{dir: t.TempDir()})
	e.noMenu = 2
	if err := e.begin("check", e.openStats); err != nil {
		t.Fatal(err)
	}
	<-e.done
	if v, ok := e.movespeed(); !ok || v != 29 {
		t.Errorf("скорость %v %v: %q", v, ok, e.State().Log)
	}
}

// Скорость видна и там, где слова в списке другие: Roblox перевёл игру или шрифт поменяли. На обычных снимках строка та же самая.
func TestPlayerRow(t *testing.T) {
	seen := 0
	for _, name := range []string{"stats.png", "stats2.png", "sent.png", "white.png", "fast1.png", "fast2.png", "quests.png", "quests-light.png"} {
		img := menuShot(t, name)
		v, top := readSpeed(img)
		row := playerRow(img)
		if row >= 0 && row != top {
			t.Errorf("%s: по устройству списка строка %d, а по слову %d", name, row, top)
		}
		if row < 0 {
			t.Logf("%s: раздел виден не целиком, по слову %d", name, top)
			continue
		}
		seen++
		other := crop(img, img.Bounds()) // то же меню с другими словами
		for _, y := range statRows(other) {
			for x := 4; x < 262; x++ {
				for dy := range rowH {
					c := color.RGBA{203, 219, 242, 255}
					if dy > 8 && dy < 24 && (x*7+y*3+x*x/9)%11 < 3 && x < 150 {
						c = color.RGBA{10, 10, 14, 255}
					}
					other.SetRGBA(other.Rect.Min.X+x, y+dy, c)
				}
			}
		}
		if _, y := readSpeed(other); y >= 0 {
			t.Fatal(name, "слово не закрасилось")
		}
		y := playerRow(other)
		if y != top || rowNumber(other, y) != v {
			t.Errorf("%s: с другими словами строка %d, а надо %d", name, y, top)
			continue
		}
		learnLabel(other, y)
		one := other.SubImage(image.Rect(other.Rect.Min.X, y-3, other.Rect.Max.X, y+rowH+3)).(*image.RGBA)
		if got, at := readSpeed(one); got != v || at != y {
			t.Errorf("%s: одну строку не узнал: %v %d", name, got, at)
		}
		ownLabel.Store(nil)
	}
	if seen < 3 {
		t.Error("проверено снимков всего", seen)
	}
}
