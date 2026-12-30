//go:build kit

package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"testing"
)

func load(t testing.TB, name string) *image.RGBA {
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(src.Bounds())
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min, draw.Src)
	return out
}

func crop(img *image.RGBA, r image.Rectangle) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

// Настоящие кадры игры: полный рюкзак, 674 из 1126 и ещё один.
func TestBagOnRealFrames(t *testing.T) {
	for name, want := range map[string]float64{"full.png": 1, "part.png": 674.470 / 1126.558, "hive.png": 0, "hive2.png": 0, "beside.png": 0, "field.png": 11567785.0 / 134230078} {
		img := load(t, name)
		var eye bagEye
		bar, ok := eye.see(crop(img, bagStrip(img.Bounds().Size())), img.Bounds().Size())
		if !ok {
			t.Errorf("%s: полоска не найдена", name)
			continue
		}
		t.Logf("%s: %.3f, ждали %.3f, %v", name, bar.fill, want, bar.rect)
		if math.Abs(bar.fill-want) > 0.02 {
			t.Errorf("%s: %.3f вместо %.3f", name, bar.fill, want)
		}
	}
}

func TestNoBagWhenHidden(t *testing.T) {
	for _, name := range []string{"none1.png", "none2.png", "none3.png"} {
		img := load(t, name)
		var eye bagEye
		if bar, ok := eye.see(crop(img, bagStrip(img.Bounds().Size())), img.Bounds().Size()); ok {
			t.Errorf("%s: нашёл полоску там, где её нет: %+v", name, bar)
		}
	}
}

// Снимки с компьютера: дома, дома под углом, рядом с ульем и на поле.
func TestHint(t *testing.T) {
	for name, want := range map[string]bool{"hive.png": true, "hive2.png": true, "hive3.png": true, "cannon.png": true, "beside.png": false, "field.png": false} {
		img := load(t, name)
		if got := hasHint(crop(img, hintArea(img.Bounds().Size()))); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Цифры на двух снимках разные, а сами с собой совпадают.
func TestDigits(t *testing.T) {
	r := image.Rect(1034, 31, 1310, 67)
	a, b := digits(load(t, "hive.png"), r), digits(load(t, "field.png"), r)
	if differ(a, a) != 0 || differ(a, b) < 100 {
		t.Fatal(differ(a, b))
	}
}

// Широкая цветная полоса между белым ниже рюкзака раньше принималась за полный рюкзак.
func TestDecoy(t *testing.T) {
	size := image.Pt(1920, 1351)
	fake := func(img *image.RGBA) {
		draw.Draw(img, image.Rect(60, 90, 640, 140), image.White, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(80, 95, 600, 135), image.NewUniform(color.RGBA{40, 110, 230, 255}), image.Point{}, draw.Src)
	}
	strip := func(name string) *image.RGBA {
		return crop(load(t, name), bagStrip(size).Intersect(image.Rect(0, 0, 1920, 226)))
	}
	for _, name := range []string{"hive2.png", "beside.png", "field.png"} {
		img := strip(name)
		fake(img)
		if len(findBags(img)) < 2 {
			t.Fatal("обманка не похожа на полоску")
		}
		var eye bagEye
		if v, ok := eye.see(img, size); !ok || !v.read || v.fill > .1 {
			t.Errorf("%s: %+v %v", name, v, ok)
		}
		// цифры закрыты: место остаётся прежним
		draw.Draw(img, eye.rect, image.NewUniform(color.RGBA{110, 110, 110, 255}), image.Point{}, draw.Src)
		if v, ok := eye.see(img, size); v.read || ok && v.fill > .1 {
			t.Errorf("%s, цифры закрыты: %+v", name, v)
		}
	}
	// цифр нет с самого начала: подсказка ниже полоски рюкзаком не считается
	img := image.NewRGBA(image.Rect(0, 0, 980, 160))
	fake(img)
	var eye bagEye
	if v, ok := eye.see(img, size); ok {
		t.Errorf("принял подсказку за рюкзак: %+v", v)
	}
}

// То же место в координатах окна, как снимает сама программа, и с яркой рамкой вместо белой плашки.
func TestUsualPlace(t *testing.T) {
	size := image.Pt(1920, 1351)
	for name, want := range map[string]int64{"hive2.png": 0, "hive3.png": 0, "field.png": 11567785} {
		img := load(t, name).SubImage(bagStrip(size)).(*image.RGBA)
		var eye bagEye
		if v, ok := eye.see(img, size); !ok || !v.read || v.have != want || v.rect.Min.X < 1000 {
			t.Errorf("%s: %+v %v", name, v, ok)
		}
	}
}
