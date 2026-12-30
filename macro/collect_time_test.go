//go:build kit

package main

import (
	"image"
	"image/draw"
	"path/filepath"
	"testing"
	"time"

	xdraw "golang.org/x/image/draw"
)

// timerShots — настоящие подсказки с экрана игры.
var timerShots = map[string]time.Duration{
	"clock":       41*time.Minute + 9*time.Second,
	"gingerbread": 46*time.Minute + 47*time.Second, // за полупрозрачной плашкой полосатая крыша
	"stockings":   0,                               // синие, времени на них нет
	"booster":     0,
}

func TestReadTimer(t *testing.T) {
	for name, want := range timerShots {
		img := pngAt(t, "testdata/timer/"+name+".png")
		for _, pct := range []int{125, 100, 150} {
			at := img
			if pct != 125 { // тот же снимок в другом размере интерфейса
				at = image.NewRGBA(image.Rect(0, 0, img.Rect.Dx()*pct/125, img.Rect.Dy()*pct/125))
				xdraw.CatmullRom.Scale(at, at.Rect, img, img.Rect, draw.Src, nil)
			}
			got, ok := readTimer(at, pct)
			if ok != (want > 0) || got != want {
				t.Errorf("%s, %d%%: %v %v, а там %v", name, pct, got, ok, want)
			}
		}
	}
}

func TestParseTimer(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"Use the Wealth Clock (41:09)":                  41*time.Minute + 9*time.Second,
		"Use the Wealth Clock (4I.O9)":                  41*time.Minute + 9*time.Second,
		"Use the Glue Dispenser (2 23 l4)":              2*time.Hour + 23*time.Minute + 14*time.Second,
		"Check inside the House (46.47 Playtiine)":      46*time.Minute + 47*time.Second,
		"Use the Free Royal Jelly Dispenser (21:58:05)": 21*time.Hour + 58*time.Minute + 5*time.Second,
		"Use (0:07)":                                        7 * time.Second,
		"Use the Glue Dispenser (2 2 3 14)":                 0, // цифры разъехались
		"Use the Glue Dispenser (2 23 14":                   0, // конец не виден
		"Use the Glue Dispenser (2:73:14)":                  0,
		"Use the Glue Dispenser":                            0,
		"Requires 10 Bee Types (You have 7)":                0,
		"Use the Blueberry Dispenser (10 Blueberries) 2:15": 0,
	} {
		if got, ok := parseTimer(text); got != want || ok != (want > 0) {
			t.Errorf("%q: %v %v, а должно быть %v", text, got, ok, want)
		}
	}
}

// shotSim показывает вместо игры верх настоящего снимка.
type shotSim struct {
	*sim
	pic *image.RGBA
}

func (s *shotSim) Window() (image.Point, bool) { return s.pic.Rect.Max, true }
func (s *shotSim) Capture(r image.Rectangle) (*image.RGBA, error) {
	out := image.NewRGBA(r)
	draw.Draw(out, r, s.pic, r.Min, draw.Src)
	return out, nil
}

// Клей на снимке 0.20.0: оставалось 2:23:14, а макрос собирался вернуться через пять с половиной часов.
func TestCollectLeft(t *testing.T) {
	pic := image.NewRGBA(image.Rect(0, 0, 1920, 1351))
	draw.Draw(pic, pic.Rect, pngAt(t, "testdata/timer/glue.png"), image.Point{}, draw.Src)
	s := &shotSim{newSim(), pic}
	e := newEngine(s, Store{t.TempDir()})
	k, _ := collectKindOf(glueID)
	end, err := e.collectHere(e.Config(), k)
	left := e.State().Collect[glueID].Next.Sub(s.Now()).Round(time.Second)
	if want := 2*time.Hour + 23*time.Minute + 14*time.Second + collectSpare; err != nil || end != collectEarly || left != want {
		t.Errorf("вернётся через %v, а надо через %v (%v, %v)", left, want, end, err)
	}

	// времени не разобрать: остаётся прежний расчёт
	draw.Draw(pic, image.Rect(700, 80, 1220, 114), image.NewUniform(pic.At(745, 100)), image.Point{}, draw.Src)
	draw.Draw(pic, image.Rect(745, 114, 1175, 148), image.NewUniform(pic.At(745, 100)), image.Point{}, draw.Src)
	if _, err := e.collectHere(e.Config(), k); err != nil {
		t.Fatal(err)
	}
	m := e.State().Collect[glueID]
	if left := m.Next.Sub(s.Now()).Round(time.Minute); left != k.Every/4 || m.Early != 1 {
		t.Errorf("без времени на подсказке вернётся через %v, а раньше было через %v", left, k.Every/4)
	}
}

// Закрытые места Beesmas: макрос принимал их за «рано» и ходил туда снова и снова.
func TestShutSign(t *testing.T) {
	files, _ := filepath.Glob("testdata/shut/*.png")
	if len(files) != 7 {
		t.Fatal(files)
	}
	for _, f := range files {
		if shut, _ := shutSign(pngAt(t, f), 125); !shut {
			t.Error(f, "не узнал, что закрыто")
		}
	}
	for _, name := range []string{"ant", "robo"} {
		if shut, enough := shutSign(pngAt(t, "testdata/enough/"+name+".png"), 125); shut || !enough {
			t.Error(name, "не понял, что пропусков уже 10")
		}
	}
	for name := range timerShots {
		if shut, enough := shutSign(pngAt(t, "testdata/timer/"+name+".png"), 125); shut || enough {
			t.Error(name, "принял за закрытое")
		}
	}
}
