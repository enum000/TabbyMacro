//go:build kit

package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"golang.org/x/image/draw"
)

var bagRect = image.Rect(34, 11, 310, 47) // полоска на вырезках из testdata/bag

// learn собирает образцы с подписанных снимков, кроме одного.
func learn(t testing.TB, files []string, skip string) []sample {
	type sum struct {
		g glyph
		n float64
	}
	m := map[byte]*sum{}
	for _, f := range files {
		if f == skip || strings.Contains(f, "small") {
			continue
		}
		want := strings.ReplaceAll(strings.Split(strings.TrimSuffix(filepath.Base(f), ".png"), "-")[0], "_", "/")
		var big []glyph
		for _, g := range glyphs(load(t, "bag/"+filepath.Base(f)), bagRect, 165) {
			if g.box.Dy() >= 12 && len(big) < len(want) {
				big = append(big, g)
			}
		}
		if len(big) != len(want) {
			t.Fatalf("%s: знаков %d, а нужно %d", f, len(big), len(want))
		}
		for i, g := range big {
			s := m[want[i]]
			if s == nil {
				s = &sum{}
				m[want[i]] = s
			}
			s.n++
			s.g.wide += g.wide
			for k, v := range g.grid {
				s.g.grid[k] += v
			}
		}
	}
	var out []sample
	for c, s := range m {
		b := make([]byte, len(s.g.grid))
		for k, v := range s.g.grid {
			b[k] = 'a' + byte(v/s.n*25+.5)
		}
		out = append(out, sample{c, s.g.wide / s.n, string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].char < out[j].char })
	return out
}

func bagFiles(t testing.TB) []string {
	f, _ := filepath.Glob("testdata/bag/*.png")
	if len(f) < 8 {
		t.Fatal("нет снимков")
	}
	return f
}

func scaled(img *image.RGBA, r image.Rectangle, k float64) (*image.RGBA, image.Rectangle) {
	s := func(v int) int { return int(float64(v)*k + .5) }
	out := image.NewRGBA(image.Rect(0, 0, s(img.Bounds().Dx()), s(img.Bounds().Dy())))
	draw.CatmullRom.Scale(out, out.Bounds(), img, img.Bounds(), draw.Src, nil)
	return out, image.Rect(s(r.Min.X), s(r.Min.Y), s(r.Max.X), s(r.Max.Y))
}

// Каждый снимок читается по образцам с остальных снимков, в разных размерах окна.
func TestReadNumber(t *testing.T) {
	files := bagFiles(t)
	if out := os.Getenv("SAMPLES"); out != "" {
		var b strings.Builder
		b.WriteString("//go:build kit\n\npackage main\n\n// Образцы знаков, собраны со снимков игры: SAMPLES=samples.go go test -tags kit -run TestReadNumber\nvar samples = []sample{\n")
		for _, s := range learn(t, files, "") {
			fmt.Fprintf(&b, "\t{%q, %.3f, %q},\n", s.char, s.wide, s.grid)
		}
		b.WriteString("}\n")
		os.WriteFile(out, []byte(b.String()), 0o644)
	}
	for _, f := range files {
		name := filepath.Base(f)
		img := load(t, "bag/"+name)
		var a, b int64
		fmt.Sscanf(name, "%d_%d", &a, &b)
		for _, k := range []float64{1, 1.5, .8, .66} {
			im, r := scaled(img, bagRect, k)
			x, y, ok := readNumber(im, r, samples)
			if !ok && k < 1 {
				t.Logf("%s x%.2f: не прочитал", name, k)
				continue
			}
			if x != a || y != b || !ok {
				t.Errorf("%s x%.2f: %d/%d %v", name, k, x, y, ok)
			}
		}
		if x, y, ok := readNumber(img, bagRect, learn(t, files, f)); ok && (x != a || y != b) {
			t.Errorf("%s по чужим образцам: %d/%d", name, x, y)
		} else if !ok {
			t.Logf("%s по чужим образцам не читается", name)
		}
	}
}
