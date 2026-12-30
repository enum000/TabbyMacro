//go:build kit

package main

import (
	"image"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Число на шаре читается на настоящих снимках, а там, где шара нет, ничего не мерещится.
func TestReadBalloon(t *testing.T) {
	files, _ := os.ReadDir("testdata/balloon")
	for _, f := range files {
		name := strings.TrimSuffix(f.Name(), ".png")
		if name == "red" || name == "red-reset" || name == "blue" {
			continue
		}
		img := load(t, "balloon/"+f.Name())
		n, box, ok := readBalloon(img, image.Pt(960-576, 756-540))
		if want, _, _ := strings.Cut(name, "-"); want == "none" {
			if ok {
				t.Errorf("%s: померещилось %d в %v", name, n, box)
			}
		} else if !ok || strconv.FormatInt(n, 10) != want {
			t.Errorf("%s: прочитано %d %v", name, n, ok)
		}
	}
}

func TestHintKind(t *testing.T) {
	size := image.Pt(1920, 1351)
	if got := hintKind(load(t, "field.png").SubImage(hintArea(size)).(*image.RGBA)); got != noHint {
		t.Error("на поле померещилась надпись", got)
	}
	for name, want := range map[string]hiveHint{"balloon/red.png": isSelling, "balloon/red-reset.png": isSelling, "balloon/blue.png": canSell, "cannon.png": canSell} {
		if got := hintKind(load(t, name).SubImage(hintArea(size)).(*image.RGBA)); got != want {
			t.Errorf("%s: %d, а нужно %d", name, got, want)
		}
	}
	// Это уже вырезанное место подсказки: синяя пчела вплотную к камере на Pumpkin и синие шары на Pine Tree.
	for _, name := range []string{"none-bee.png", "none-balloons.png"} {
		if got := hintKind(load(t, name)); got != noHint {
			t.Errorf("%s: померещилась надпись %d", name, got)
		}
	}
}

func BenchmarkReadBalloon(b *testing.B) {
	img := load(b, "balloon/14814745157.png")
	for b.Loop() {
		readBalloon(img, image.Pt(384, 216))
	}
}
