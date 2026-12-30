//go:build kit

package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	xdraw "golang.org/x/image/draw"
)

func pngAt(t *testing.T, path string) *image.RGBA {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
	draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	return out
}

// Доски на снимках с вики: сколько карточек, какой масштаб и какие пары одинаковые.
func TestMatchBoard(t *testing.T) {
	for _, c := range []struct {
		file      string
		mid       image.Point
		cols, pct int
		pairs     [][2]int
	}{
		{"scr45.png", image.Pt(326, 208), 5, 80, [][2]int{{0, 5}, {1, 11}, {2, 19}, {3, 14}, {6, 7}, {8, 15}, {9, 13}, {10, 18}, {4, 17}}},
		{"scr44.png", image.Pt(211, 150), 4, 57, [][2]int{{0, 8}, {1, 14}, {2, 5}, {3, 11}, {4, 10}, {7, 12}, {9, 13}}},
	} {
		img := pngAt(t, "testdata/match/"+c.file)
		b, ok := findBoard(img, c.mid)
		if !ok || b.cols != c.cols || abs(b.pct*80/100-c.pct) > 2 {
			t.Errorf("%s: %+v %v", c.file, b, ok)
			continue
		}
		twin := map[int]int{}
		for _, p := range c.pairs {
			twin[p[0]], twin[p[1]] = p[1], p[0]
		}
		same, other := 0.0, 255.0
		for i := range b.tiles() {
			for j := range i {
				_, a := twin[i]
				_, c := twin[j]
				if d := b.card(img, i).far(b.card(img, j)); a && c && twin[i] == j {
					same = max(same, d)
				} else if a && c {
					other = min(other, d)
				}
			}
		}
		t.Logf("%s: масштаб %d%%, одинаковые до %.1f, разные от %.1f", c.file, b.pct, same, other)
		if same >= matchSame || other <= matchSame {
			t.Errorf("%s: пары путаются", c.file)
		}
	}
	files, _ := filepath.Glob("testdata/*.png")
	for _, f := range files {
		img := pngAt(t, f)
		if b, ok := findBoard(img, img.Rect.Max.Div(2)); ok {
			t.Errorf("%s: доска там, где её нет: %+v", f, b)
		}
	}
}

// matchSim рисует доску поверх игры и отвечает на нажатия.
type matchSim struct {
	*sim
	b      matchBoard
	face   []int
	art    []*image.RGBA
	up     map[int]time.Time // когда карточка повернётся
	down   map[int]time.Time // когда ляжет обратно
	won    map[int]bool
	turn   []int
	left   int
	ends   time.Time
	closed bool
}

func newMatchSim(seed uint64, cols, pct, chances int, art []*image.RGBA) *matchSim {
	m := &matchSim{sim: newSim(), b: matchBoard{image.Pt(640, 360), pct, cols}, art: art, up: map[int]time.Time{}, down: map[int]time.Time{}, won: map[int]bool{}, left: chances}
	for i := range m.b.tiles() / 2 {
		m.face = append(m.face, i%len(art), i%len(art))
	}
	rand.New(rand.NewPCG(seed, 1)).Shuffle(len(m.face), func(i, j int) { m.face[i], m.face[j] = m.face[j], m.face[i] })
	return m
}

func (m *matchSim) shows(i int, now time.Time) bool {
	if m.won[i] || !m.ends.IsZero() && now.After(m.ends.Add(-3*time.Second)) {
		return true
	}
	up, ok := m.up[i]
	return ok && now.After(up)
}

func (m *matchSim) Send(k Key, d bool) {
	m.sim.Send(k, d)
	if k != MouseL || !d || m.left == 0 {
		return
	}
	now := m.Now()
	for i := range m.b.tiles() {
		if c := m.b.tile(i); m.mouse.In(image.Rectangle{c, c}.Inset(-32*m.b.pct/100)) && !m.won[i] && len(m.turn) < 2 && (len(m.turn) == 0 || m.turn[0] != i) {
			if at, ok := m.down[i]; ok && now.Before(at) {
				return
			}
			m.up[i] = now.Add(300 * time.Millisecond)
			delete(m.down, i)
			if m.turn = append(m.turn, i); len(m.turn) == 2 {
				a, b := m.turn[0], m.turn[1]
				if m.turn = nil; m.face[a] == m.face[b] {
					m.won[a], m.won[b] = true, true
				} else {
					m.down[a], m.down[b] = now.Add(1200*time.Millisecond), now.Add(1200*time.Millisecond)
				}
				if m.left--; m.left == 0 {
					m.ends = now.Add(5 * time.Second)
				}
			}
			return
		}
	}
}

func (m *matchSim) Capture(r image.Rectangle) (*image.RGBA, error) {
	img, err := m.sim.Capture(r)
	now := m.Now()
	if err != nil || r != matchArea(image.Pt(1280, 720)) || m.closed || !m.ends.IsZero() && now.After(m.ends) {
		return img, err
	}
	fill := func(c image.Point, half int, ink color.RGBA) {
		draw.Draw(img, image.Rectangle{c, c}.Inset(-half*m.b.pct/100), image.NewUniform(ink), image.Point{}, draw.Src)
	}
	draw.Draw(img, image.Rectangle{m.b.mid, m.b.mid}.Inset(-m.b.cols*42*m.b.pct/100), image.NewUniform(color.RGBA{235, 200, 76, 255}), image.Point{}, draw.Src)
	for i := range m.b.tiles() {
		if at, ok := m.down[i]; ok && now.After(at) {
			delete(m.up, i)
			delete(m.down, i)
		}
		c := m.b.tile(i)
		fill(c, 32, color.RGBA{177, 128, 62, 255})
		fill(c, 22, color.RGBA{159, 115, 56, 255})
		if m.shows(i, now) {
			a := m.art[m.face[i]]
			xdraw.ApproxBiLinear.Scale(img, image.Rectangle{c, c}.Inset(-20*m.b.pct/100), a, a.Rect, draw.Over, nil)
		}
	}
	return img, nil
}

// Игра целиком: макрос запоминает карточки и находит столько пар, сколько можно при такой памяти.
func TestMatchPlay(t *testing.T) {
	var art []*image.RGBA
	for _, n := range []string{"ticket", "treat", "blueberry", "strawberry-item", "coconut-item", "royal-jelly", "gingerbread", "gift", "ant-pass", "robo-pass"} {
		art = append(art, pngAt(t, "web/img/"+n+".png"))
	}
	for seed := range uint64(6) {
		cols, pct, chances := 4+int(seed%2), []int{125, 100, 80}[seed%3], []int{6, 10, 40}[seed%3]
		if pct*cols > 500 { // не помещается в окно симуляции
			pct = 100
		}
		m := newMatchSim(seed, cols, pct, chances, art)
		e := newEngine(m, Store{t.TempDir()})
		ok, err := e.playMatch()
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		t.Logf("%d карточек, попыток %d: пар %d, осталось %d", m.b.tiles(), chances, len(m.won)/2, m.left)
		if chances >= 40 && len(m.won) < m.b.tiles()-6 || chances == 10 && len(m.won) == 0 || m.left > 0 && chances < 14 {
			t.Errorf("сыграл плохо: %v", e.State().Log)
		}
	}
	m := newMatchSim(1, 4, 100, 6, art)
	m.closed = true
	if ok, err := newEngine(m, Store{t.TempDir()}).playMatch(); ok || err != nil {
		t.Error("доски нет, а он играет", ok, err)
	}
}

// Значок усиленного поля узнаётся на любом месте ряда и не путается с другими значками.
func TestBoostIcon(t *testing.T) {
	sheet := pngAt(t, "pictures/boosts.png")
	for i, name := range boostIcons {
		img := image.NewRGBA(hasteArea(image.Pt(1280, 720)))
		draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{70, 140, 60, 255}), image.Point{}, draw.Src)
		drawHaste(img, 3)
		x := img.Rect.Min.X + 190
		tile := image.Rect(x, iconTop, x+iconSize, iconTop+iconSize)
		draw.Draw(img, tile, image.NewUniform(color.RGBA{205, 186, 82, 255}), image.Point{}, draw.Src)
		draw.Draw(img, tile, sheet, image.Pt(i*iconSize, 0), draw.Over)
		want := ""
		for id, fields := range boostFields {
			for _, f := range fields {
				if f == name {
					want = id
				}
			}
		}
		for id, fields := range boostFields {
			got := readBoost(img, fields)
			if id == want && got != name || id != want && got != "" {
				t.Errorf("%s, бустер %s: увидел %q", name, id, got)
			}
		}
		draw.Draw(img, tile, image.NewUniform(color.RGBA{190, 200, 206, 255}), image.Point{}, draw.Src) // от ветров
		draw.Draw(img, tile, sheet, image.Pt(i*iconSize, 0), draw.Over)
		if got := readBoost(img, boostFields[want]); got != "" {
			t.Errorf("%s: ветер принял за бустер", name)
		}
	}
}

// Кнопка Keep: белое слово на красном, при увеличенном масштабе и обычном.
func TestKeepWord(t *testing.T) {
	word := pngAt(t, "natro/pictures/keep.png")
	for _, pct := range []int{100, 125} {
		img := image.NewRGBA(image.Rect(0, 0, 640, 500))
		draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{230, 200, 90, 255}), image.Point{}, draw.Src)
		if _, ok := findKeep(img, pct); ok {
			t.Error("Keep там, где его нет")
		}
		draw.Draw(img, image.Rect(100, 300, 300, 360), image.NewUniform(color.RGBA{200, 40, 30, 255}), image.Point{}, draw.Src)
		if _, ok := findKeep(img, pct); ok {
			t.Error("пустую красную кнопку принял за Keep")
		}
		xdraw.ApproxBiLinear.Scale(img, image.Rect(150, 312, 150+keepWide*pct/100, 312+keepHigh*pct/100), word, word.Rect, draw.Over, nil)
		if p, ok := findKeep(img, pct); !ok || abs(p.X-150-keepWide*pct/200) > 4 || abs(p.Y-312-keepHigh*pct/200) > 4 {
			t.Error(pct, p, ok)
		}
	}
}
