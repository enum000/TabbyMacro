//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/draw"
)

// screenOf собирает из настоящего снимка (масштаб 125 %) экран другого размера. Мир растягивается по высоте окна, как в Roblox,
// а кнопки и плашки остаются своего размера и держатся за свои края. Потом всё переводится в масштаб pct.
func screenOf(src *image.RGBA, window image.Point, pct int) *image.RGBA {
	from, size := src.Rect.Size(), fitSize(window, pct)
	if size == from && pct == uiBase {
		return src
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	w := from.X * size.Y / from.Y
	world := image.Rect(size.X/2-w/2, 0, size.X/2+w-w/2, size.Y)
	if w < size.X { // по бокам чужого мира не видно
		draw.ApproxBiLinear.Scale(img, img.Rect, src, src.Rect, draw.Src, nil)
	}
	draw.CatmullRom.Scale(img, world, src, src.Rect, draw.Src, nil)
	put := func(r image.Rectangle, d image.Point) { draw.Draw(img, r.Add(d), src, r.Min, draw.Src) }
	mid := image.Pt(size.X/2-from.X/2, 0)
	low := image.Pt(mid.X, size.Y-from.Y)
	put(image.Rect(0, 0, 420, 210), image.Point{})
	d := from.Y - size.Y // меню листается: в низком окне видна та его часть, где Movespeed
	put(image.Rect(0, max(210, 210+d), 420, from.Y-125), image.Pt(0, -d))
	put(image.Rect(420, 73, 1100, 120), image.Point{})
	put(image.Rect(from.X/2-400, 0, from.X/2+400, 158), mid)
	put(image.Rect(from.X/2-345, from.Y-195, from.X/2+500, from.Y), low)
	if pct == uiBase {
		return img
	}
	out := image.NewRGBA(image.Rectangle{Max: window})
	draw.CatmullRom.Scale(out, out.Rect, img, img.Rect, draw.Src, nil)
	return out
}

// photo — игра, которая показывает одну картинку.
type photo struct {
	Game // остальное снимку не нужно
	img  *image.RGBA
	dpi  int
	at   image.Point
}

func (s *photo) Window() (image.Point, bool) { return s.img.Rect.Size(), true }
func (s *photo) Focused() bool               { return true }
func (s *photo) Now() time.Time              { return time.Time{}.Add(time.Hour) }
func (s *photo) Zoom() int                   { return s.dpi }
func (s *photo) Point(p image.Point)         { s.at = p }
func (s *photo) Capture(r image.Rectangle) (*image.RGBA, error) {
	out := image.NewRGBA(r)
	draw.Draw(out, r, s.img, r.Min, draw.Src)
	return out, nil
}

type screenCase struct {
	w, h, pct int
}

// commonScreens — размеры окна игры у большинства людей: развёрнутое окно (экран без заголовка и панели задач) и весь экран.
func commonScreens() (out []screenCase) {
	for _, s := range []image.Point{{1920, 1080}, {1366, 768}, {1600, 900}, {2560, 1440}, {3840, 2160}, {2560, 1080}, {3440, 1440}, {1920, 1200}, {1280, 1024}, {1920, 1440}} {
		for _, pct := range []int{100, 125, 150, 200} {
			out = append(out, screenCase{s.X, s.Y, pct}, screenCase{s.X, s.Y - 71*pct/100, pct})
		}
	}
	return
}

func TestFitReal(t *testing.T) {
	dir := os.Getenv("BSS_REAL")
	if dir == "" {
		t.Skip()
	}
	files, _ := filepath.Glob(dir + "/*.png")
	files = append(files, "testdata/field.png", "testdata/hive.png", "testdata/hive2.png", "testdata/hive3.png")
	type seen struct {
		bag     string
		haste   int
		speed   float64
		hint    hiveHint
		balloon int64
	}
	look := func(g Game) seen {
		e := newEngine(g, Store{t.TempDir()})
		size, _ := g.Window()
		var s seen
		img, _ := g.Capture(bagStrip(size))
		v, _ := e.eye.see(img, size)
		s.bag = fmt.Sprint(v.have, "/", v.room, v.read)
		img, _ = g.Capture(hasteArea(size))
		s.haste = readHaste(img)
		img, _ = g.Capture(menuArea(size))
		if img != nil {
			s.speed, _ = readSpeed(img)
		}
		img, _ = g.Capture(hintArea(size))
		s.hint = hintKind(img)
		img, _ = g.Capture(balloonBox(size))
		s.balloon, _, _ = balloonSee(img, size)
		return s
	}
	type job struct {
		f    string
		src  *image.RGBA
		want seen
	}
	var jobs []job
	for _, f := range files {
		src := loadPNG(t, f)
		jobs = append(jobs, job{filepath.Base(f), src, look(&photo{img: src, dpi: 125})})
	}
	only := os.Getenv("SCREEN")
	for _, c := range commonScreens() {
		if k := fmt.Sprint(c.w, "x", c.h, "@", c.pct); only == "" || slices.Contains(strings.Fields(only), k) {
			t.Run(k, func(t *testing.T) {
				t.Parallel()
				for _, j := range jobs {
					g := newFit(&photo{img: screenOf(j.src, image.Pt(c.w, c.h), c.pct), dpi: c.pct})
					if got := look(g); got != j.want || !g.sure {
						t.Log("BAD", c, j.f, got, "надо", j.want, g.sure)
					}
				}
			})
		}
	}
}

func loadPNG(t testing.TB, name string) *image.RGBA {
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(image.Rectangle{Max: p.Bounds().Size()})
	draw.Draw(out, out.Rect, p, p.Bounds().Min, draw.Src)
	return out
}

// Настоящие картинки с других экранов: их интерфейс мельче, чем при 125 %, и после пересчёта макрос видит то же самое.
func TestFitOthers(t *testing.T) {
	resized.Store(true)
	defer resized.Store(false)
	at125 := func(img *image.RGBA, pct int) *image.RGBA {
		return resize(img, image.Rectangle{Max: fitSize(img.Rect.Size(), pct)}, pct)
	}
	word := pngAt(t, "natro/pictures/keep.png")
	for _, pct := range []int{100, 150, 175, 200} {
		img := image.NewRGBA(image.Rect(0, 0, 800, 600))
		draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{230, 200, 90, 255}), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(100, 300, 400, 420), image.NewUniform(color.RGBA{200, 40, 30, 255}), image.Point{}, draw.Src)
		r := image.Rect(150, 330, 150+keepWide*pct/100, 330+keepHigh*pct/100)
		draw.CatmullRom.Scale(img, r, word, word.Rect, draw.Over, nil)
		p, ok := findKeep(at125(img, pct), uiBase)
		if p = rawPoint(p, pct); !ok || !p.In(r.Inset(4)) {
			t.Errorf("Keep при %d %%: %v %v", pct, p, ok)
		}
	}
	img := pngAt(t, "testdata/match/scr45.png") // доска Memory Match, интерфейс 100 %
	mid := image.Pt(326, 208)
	was, _ := findBoard(img, mid)
	big := at125(img, 100)
	now, ok := findBoard(big, mid.Mul(125).Div(100))
	if !ok || now.cols != was.cols || now.pct != uiBase {
		t.Errorf("доска: было %+v, стало %+v", was, now)
	}
	for i := range now.tiles() {
		for j := range i {
			if a, b := was.card(img, i).far(was.card(img, j)) < matchSame, now.card(big, i).far(now.card(big, j)) < matchSame; a != b {
				t.Errorf("карточки %d и %d: было %v, стало %v", i, j, a, b)
			}
		}
	}
	sheet := pngAt(t, "pictures/boosts.png")
	for i, name := range boostIcons {
		for _, pct := range []int{100, 150, 175, 200} {
			img := image.NewRGBA(image.Rect(0, 0, 700, 200))
			draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{70, 140, 60, 255}), image.Point{}, draw.Src)
			tile := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
			draw.Draw(tile, tile.Rect, image.NewUniform(color.RGBA{205, 186, 82, 255}), image.Point{}, draw.Src)
			draw.Draw(tile, tile.Rect, sheet, image.Pt(i*iconSize, 0), draw.Over)
			k := float64(pct) / uiBase
			r := image.Rect(int(190*k+.5), int(iconTop*k+.5), int((190+iconPitch)*k+.5), int((iconTop+iconPitch)*k+.5))
			draw.CatmullRom.Scale(img, r, tile, tile.Rect, draw.Src, nil)
			for id, fields := range boostFields {
				if got := readBoost(resize(img, hasteArea(image.Pt(400, 720)), pct), fields); (got == name) != slices.Contains(fields, name) || got != "" && got != name {
					t.Errorf("%s при %d %%, бустер %s: увидел %q", name, pct, id, got)
				}
			}
		}
	}
}

// На маленьком экране макрос честно говорит, что делать, а на обычных молчит.
func TestCramped(t *testing.T) {
	for _, c := range []struct {
		w, h, pct int
		word      string
	}{
		{1920, 1351, 125, ""}, {1920, 1009, 100, ""}, {1920, 991, 125, ""}, {1920, 1080, 150, ""}, {1920, 974, 150, ""},
		{1366, 697, 100, ""}, {1366, 768, 100, ""}, {2560, 1369, 100, ""}, {3840, 2018, 200, ""}, {3440, 1369, 100, ""},
		{1366, 768, 125, "масштаб 100"}, {1920, 1080, 175, "масштаб 100"}, {1000, 600, 100, "весь экран"}, {900, 700, 150, "весь экран"},
	} {
		got := cramped(image.Pt(c.w, c.h), c.pct)
		if (got == "") != (c.word == "") || !strings.Contains(got, c.word) {
			t.Errorf("%dx%d при %d %%: %q", c.w, c.h, c.pct, got)
		}
		e := newEngine(newFit(&photo{img: image.NewRGBA(image.Rect(0, 0, c.w, c.h)), dpi: c.pct}), Store{t.TempDir()})
		if err := e.roomy(); (err == nil) != (got == "") {
			t.Error(c, err)
		}
	}
}
