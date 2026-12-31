package main

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// poles рисует отвесные рёбра вокруг персонажа, как углы ульев и стен.
func poles(img *image.RGBA, l lens) {
	for i, p := range [][2]float64{{-30, 20}, {-18, 28}, {16, 25}, {33, 12}, {-24, -4}, {22, 2}} {
		x1, y1 := l.screen(p[0], p[1], 0)
		x2, y2 := l.screen(p[0], p[1], 14)
		x3, _ := l.screen(p[0]+5, p[1], 0)
		c := color.RGBA{uint8(200 + i*8), uint8(150 + i*10), 90, 255}
		for y := int(math.Max(0, y2)); float64(y) < y1; y++ {
			t := (float64(y) - y1) / (y2 - y1)
			for x := x1 + (x2-x1)*t; x < x3+(x2-x1)*t; x++ {
				if (image.Point{int(x), y}).In(img.Rect) {
					img.SetRGBA(int(x), y, c)
				}
			}
		}
	}
}

func TestPlumb(t *testing.T) {
	for _, size := range []image.Point{{1280, 720}, {1920, 1080}, {1920, 1351}, {1366, 705}, {2560, 1377}} {
		for _, want := range []float64{23, 47, 56.3, 65.7, 72} {
			img := image.NewRGBA(image.Rectangle{Max: size})
			poles(img, lens{size, want})
			if p, ok := plumb(img); !ok || math.Abs(p-want) > .7 {
				t.Errorf("%v: наклон %.1f, а увидел %.1f, уверен: %v", size, want, p, ok)
			}
		}
	}
	if p, ok := plumb(image.NewRGBA(image.Rect(0, 0, 1280, 720))); ok {
		t.Errorf("на пустом снимке увидел %.1f", p)
	}
}

// Чувствительность мыши у каждого своя, а наклон после camera() должен быть один и тот же.
func TestCameraLevel(t *testing.T) {
	for _, c := range []struct {
		name  string
		mouse float64
		walls bool
		want  float64
	}{
		{"обычная", 23.7 / 200, true, camPitch},
		{"поменьше", 14.3 / 200, true, camPitch},
		{"большая", .27, true, camPitch},
		{"очень большая", .6, true, camPitch},
		{"рёбер не видно", 14.3 / 200, false, 80 - 14.3},
	} {
		m := newMeadow(1)
		m.mouse, m.walls = c.mouse, c.walls
		e := newEngine(m, Store{t.TempDir()})
		m.eng, e.stop, e.mouse.calm = e, make(chan struct{}), true
		for i := range 3 {
			from := m.Now()
			if err := e.camera(); err != nil {
				t.Fatal(err)
			}
			if math.Abs(m.pitch-c.want) > levelNear {
				t.Errorf("%s, раз %d: камера на %.1f°, а надо %.1f", c.name, i, m.pitch, c.want)
			}
			if m.down[MouseR] {
				t.Errorf("%s: правая кнопка осталась зажатой", c.name)
			}
			t.Log(c.name, i, m.pitch, m.Now().Sub(from))
		}
	}
}
