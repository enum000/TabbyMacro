//go:build kit

package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// still — игра, в которой всегда один и тот же кадр.
type still struct {
	Game
	img *image.RGBA
}

func (s still) Window() (image.Point, bool) { return s.img.Bounds().Size(), true }
func (s still) Capture(r image.Rectangle) (*image.RGBA, error) {
	return s.img.SubImage(r).(*image.RGBA), nil
}

func (still) Now() time.Time { return time.Unix(1e9, 0) }

func eyesOn(t testing.TB, img *image.RGBA, dir string, st State) eyesView {
	y := eyes{g: still{img: img}, store: Store{dir: dir}, album: album{}}
	v, err := y.look(st, 2, 266, image.Pt(112, 30))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestEyes(t *testing.T) {
	want := map[string]map[string]string{
		"hive.png":   {"hint": "Вижу", "speed": "Меню закрыто"},
		"cannon.png": {"hint": "Вижу"},
		"field.png":  {"hint": "Сейчас нет", "bag": "Полон на 9%"},
	}
	for name, texts := range want {
		img := load(t, name)
		full := image.NewRGBA(image.Rect(0, 0, 1920, 1351)) // у некоторых кадров сохранён только верх
		copy(full.Pix, img.Pix)
		got := map[string]string{}
		for _, s := range eyesOn(t, full, t.TempDir(), State{}).list {
			got[s.id] = s.text
		}
		for id, text := range texts {
			if got[id] != text {
				t.Errorf("%s: %s «%s», а нужно «%s»", name, id, got[id], text)
			}
		}
	}
	v := eyesOn(t, load(t, "field.png"), t.TempDir(), State{Want: "hint"})
	if s := v.list[2]; s.id != "hint" || !s.need || s.text != "Ищу" {
		t.Error("не видно, что макрос ищет подсказку", s.text)
	}
}

func TestWantIsCleared(t *testing.T) {
	e := newEngine(newSim(), Store{dir: t.TempDir()})
	a := e.want("hint")
	b := e.want("speed")
	if b(); e.State().Want != "hint" {
		t.Error(e.State().Want)
	}
	if a(); e.State().Want != "" {
		t.Error(e.State().Want)
	}
}

func TestDodge(t *testing.T) {
	size := image.Pt(1920, 1351)
	in := image.Rect(0, 172, 1920, 1351)
	keep := clickSpots(size)
	for x := 0; x < 1400; x += 37 {
		for y := 172; y < 1000; y += 41 {
			for _, s := range []image.Point{{560, 90}, {290, 440}, {900, 300}} {
				r := image.Rectangle{Max: s}.Add(image.Pt(x, y))
				if !r.In(in) {
					continue
				}
				got := dodge(r, in, keep)
				if !got.In(in) || got.Size() != s {
					t.Fatal(r, got)
				}
				for _, p := range keep {
					if p.In(got) {
						t.Fatalf("%v стало %v и закрыло %v", r, got, p)
					}
				}
			}
		}
	}
}

// Картинки окошка: EYES=папка со снимками OUT=куда положить.
func TestEyesPicture(t *testing.T) {
	dir, out := os.Getenv("EYES"), os.Getenv("OUT")
	if dir == "" {
		t.Skip()
	}
	files, _ := filepath.Glob(dir + "/*.png")
	p := newPainter(1)
	for i, f := range files {
		h, _ := os.Open(f)
		img, err := png.Decode(h)
		h.Close()
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		v := eyesOn(t, toRGBA(img), dir, State{Want: "corner"})
		took := time.Since(at)
		pic := p.paintEyes(v, i%2 == 0)
		t.Log(filepath.Base(f), took, time.Since(at)-took)
		o, _ := os.Create(filepath.Join(out, itoa(i)+".png"))
		png.Encode(o, pic)
		o.Close()
	}
	h, _ := os.Create(filepath.Join(out, "none.png"))
	png.Encode(h, p.paintEyes(eyesView{note: "игра не открыта"}, false))
	h.Close()
}
