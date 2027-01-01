package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"regexp"
	"testing"
	"time"
)

// TestMissedHive: макрос не нашёл свой улей. В записи о сбое видно, сколько подсказок он встретил и какая вокруг земля.
func TestMissedHive(t *testing.T) {
	s := newSim()
	s.from, s.sellSec = s.now, 5
	settle(t, s, bssWorld(t), 3)
	e := newEngine(s, Store{t.TempDir()})
	var got []Trouble
	e.oops = func(x Trouble) {
		if x.Code == "nohive" {
			got = append(got, x)
		}
	}
	cfg := e.Config()
	cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 3, "Pine Tree", 1
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	s.haste = func(time.Duration) int { return 0 }
	spy := s.spy
	s.spy = func() { // пока макрос на поле, улей пропал
		spy()
		s.homeless = s.homeless || s.onField > 20*time.Second
	}
	st := run(t, s, e, func(State) bool { return len(got) > 0 })
	want := regexp.MustCompile(`^Скорость .*, Haste \d+; надписей \d+, чужих \d+, пропало \d+, обменов \d+, строго (true|false), земля; в конце \d+ и \d+$`)
	if len(got) == 0 || !want.MatchString(got[0].Text) || len([]rune(got[0].Text)) > 200 {
		t.Fatalf("запись о сбое: %+v, %v", got, st.Log)
	}
	t.Log(got[0].Text)
}

// TestTerrain: цвет земли берётся с четырёх сторон от персонажа, без снимка его просто нет.
func TestTerrain(t *testing.T) {
	e := newEngine(newSim(), Store{t.TempDir()})
	if got := e.terrain(); got != "земля" {
		t.Fatal(got)
	}
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	draw.Draw(img, img.Rect, image.NewUniform(color.Gray{0}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, 300, 360), image.NewUniform(color.Gray{255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	e.box.shots = []boxShot{{jpg: buf.Bytes()}}
	if got := e.terrain(); got != "земля ffffff 000000 000000 000000" {
		t.Fatal(got)
	}
}
