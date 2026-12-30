//go:build kit

package main

import (
	"archive/tar"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// unpack читает все снимки одного вида: описания по порядку и размеры картинок.
func unpack(t *testing.T, dir, kind string) (about []map[string]any, sizes []image.Point) {
	files, _ := filepath.Glob(filepath.Join(dir, kind, "*.tar"))
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for r := tar.NewReader(f); ; {
			h, err := r.Next()
			if err != nil { // файл ещё открыт программой и конца у него нет
				break
			}
			if filepath.Ext(h.Name) == ".jpg" {
				c, err := jpeg.DecodeConfig(r)
				if err != nil {
					t.Fatal(err)
				}
				sizes = append(sizes, image.Pt(c.Width, c.Height))
				continue
			}
			b, _ := io.ReadAll(r)
			m := map[string]any{}
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			about = append(about, m)
		}
	}
	return
}

func TestSamples(t *testing.T) {
	t.Parallel()
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	e.samples.on, e.samples.dir = true, t.TempDir()
	wait := func(n int, kind string) (about []map[string]any, sizes []image.Point) {
		for range 100 {
			if about, sizes = unpack(t, e.samples.dir, kind); len(sizes) >= n {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: снимков %d, а надо %d", kind, len(sizes), n)
		return
	}
	// человек играет сам
	s.down[KeyW] = true
	e.glean()
	about, sizes := wait(1, keepPlay)
	if about[0]["keys"].([]any)[0] != "w" || about[0]["mode"] != "idle" || sizes[0] != image.Pt(1280, 720) {
		t.Error(about, sizes)
	}
	e.glean() // рано
	s.now = s.now.Add(playEvery)
	e.glean()
	wait(2, keepPlay)
	// идёт по дороге: одно место не больше трёх раз
	e.set(func(st *State) { st.Mode, st.At = "run", 2 })
	e.box.on = true
	e.box.follow(&Route{ID: "7"})
	for i := range 6 {
		s.now = s.now.Add(roadEvery)
		e.box.mark(s.now, 3400, 5, 0, 28)
		e.glean()
		wait(min(i+1, samePlace), keepRoads)
	}
	about, sizes = wait(samePlace, keepRoads)
	if len(sizes) != samePlace || about[0]["road"] != "7" || about[0]["ms"].(float64) != 3400 {
		t.Error(about, sizes)
	}
	// важное место снимается сразу
	s.now = s.now.Add(700 * time.Millisecond)
	e.moment("угол у пушки")
	e.glean()
	if about, _ = wait(samePlace+1, keepRoads); about[samePlace]["place"] != "угол у пушки" {
		t.Error(about)
	}
	// чужое окно поверх игры не снимается, выключенное не снимается
	s.unfocusedTill = s.now.Add(time.Hour)
	s.now = s.now.Add(10 * time.Second)
	e.moment("улей")
	e.glean()
	s.unfocusedTill = time.Time{}
	c := e.Config()
	c.Learn = "off"
	e.SetConfig(c)
	e.glean()
	time.Sleep(50 * time.Millisecond)
	if _, sizes = unpack(t, e.samples.dir, keepRoads); len(sizes) != samePlace+1 {
		t.Error("лишние снимки:", len(sizes))
	}
}

func TestSamplesTokens(t *testing.T) {
	t.Parallel()
	e := newEngine(newSim(), Store{t.TempDir()})
	e.samples.on, e.samples.dir = true, t.TempDir()
	h := &gatherer{e: e, field: "Pine Tree", cfg: e.Config(), got: map[int]int{0: 3}}
	size := image.Pt(1740, 1440)
	g := glance{at: time.Now(), eye: lens{size, camPitch}, img: image.NewRGBA(image.Rectangle{Max: size}), list: []token{{kind: 0, sure: .9, at: image.Rect(400, 800, 440, 840)}}}
	about := h.frame(g)
	e.keepFrame(about, g)
	for range 100 {
		if a, sizes := unpack(t, e.samples.dir, keepTokens); len(sizes) == 1 {
			box := a[0]["found"].([]any)[0].([]any)[1].([]any)
			if sizes[0] != image.Pt(1305, 1080) || box[0].(float64) != 300 || box[1].(float64) != 600 || a[0]["collected"].(float64) != 3 {
				t.Error(a, sizes)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("снимок не записан")
}

// Старые файлы уступают место новым.
func TestSamplesTidy(t *testing.T) {
	t.Parallel()
	s := &sampler{dir: t.TempDir()}
	dir := filepath.Join(s.dir, keepPlay)
	os.MkdirAll(dir, 0o755)
	for _, n := range []string{"2026-01-01 10-00-00", "2026-01-02 10-00-00", "2026-01-03 10-00-00"} {
		f, _ := os.Create(filepath.Join(dir, n+".tar"))
		f.Truncate(90 << 20)
		f.Close()
	}
	if _, err := s.open(keepPlay); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.tar"))
	if len(left) != 2 || filepath.Base(left[0]) != "2026-01-03 10-00-00.tar" {
		t.Error(left)
	}
}
