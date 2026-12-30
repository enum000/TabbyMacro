//go:build kit

package main

import (
	"encoding/json"
	"image"
	"image/draw"
	_ "image/jpeg"
	"math"
	"math/rand"
	"os"
	"sync"
	"testing"
	"time"
)

func frameOf(t testing.TB, name string) *image.RGBA {
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Rect, src, src.Bounds().Min, draw.Src)
	return img
}

// Снимки с настоящего фарма: день, ночь, закат, и два, где спринклера не видно, зато полно голубых пузырей.
func TestSprinklerReal(t *testing.T) {
	var want map[string][][2]float64
	b, err := os.ReadFile("testdata/sprinkler/места.json")
	if err == nil {
		err = json.Unmarshal(b, &want)
	}
	if err != nil {
		t.Fatal(err)
	}
	for name, list := range want {
		img := frameOf(t, "testdata/sprinkler/"+name)
		got := sprinklers(img, lens{img.Rect.Size(), camPitch})
		if len(got) != len(list) {
			t.Errorf("%s: нашёл %v, а должно быть %v", name, got, list)
			continue
		}
		for _, w := range list {
			ok := false
			for _, g := range got {
				ok = ok || math.Hypot(g.x-w[0], g.y-w[1]) < 1
			}
			if !ok {
				t.Errorf("%s: нашёл %v, а должно быть %v", name, got, list)
			}
		}
	}
}

// Запись того же фарма: что макрос видел и где себя считал. Спринклер стоит на месте, а по счёту он «уезжает», это и есть
// ошибка. На поле 18:02 она под конец была около (26, -5), в 18:10 около (-15, 45): персонаж ушёл под ёлки в углу.
func TestSprinklerRecord(t *testing.T) {
	var runs []struct {
		End  [2]float64
		Look []struct {
			T, X, Y float64
			See     [][2]float64
		}
	}
	b, err := os.ReadFile("testdata/sprinkler/запись.json")
	if err == nil {
		err = json.Unmarshal(b, &runs)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range runs {
		h := &gatherer{e: &Engine{}}
		var drift spotXY
		t0 := time.Date(2026, 12, 27, 18, 0, 0, 0, time.UTC)
		for _, l := range r.Look {
			g := glance{at: t0.Add(time.Duration(l.T * float64(time.Second))), x: l.X - drift.x, y: l.Y - drift.y, eye: lens{image.Pt(1920, 1351), camPitch}, sought: true}
			for _, s := range l.See {
				g.posts = append(g.posts, spotXY{s[0], s[1]})
			}
			h.x, h.y = g.x, g.y
			h.moor(&g)
			drift = spotXY{l.X - h.x, l.Y - h.y}
		}
		t.Logf("%s, снос %.0f", h.posts.report(), drift)
		if math.Hypot(drift.x-r.End[0], drift.y-r.End[1]) > 5 {
			t.Errorf("снос %.0f, а был %v", drift, r.End)
		}
	}
}

// slide — поле, где счёт сбивается: настоящая скорость не та, что в меню, и раз в полминуты персонажа толкают.
type slide struct {
	*meadow
	luck       *rand.Rand
	run, till  time.Duration
	push, move time.Duration
	still      []spotXY // спринклеры, первый свой
	sum        float64
	n          int
}

func (w *slide) Sleep(d time.Duration) {
	w.meadow.Sleep(d)
	defer w.lock()()
	w.run += d
	if w.run > w.till {
		w.till = w.run + time.Duration(500+w.luck.Intn(2500))*time.Millisecond
		if w.skew = 1; w.luck.Intn(3) > 0 {
			w.skew += (w.luck.Float64()*2 - 1) * .3
		}
	}
	if w.run > w.push {
		if w.push > 0 {
			a := w.luck.Float64() * 2 * math.Pi
			w.x, w.z = w.x+10*math.Cos(a), w.z+10*math.Sin(a)
		}
		w.push += 30 * time.Second
	}
	if w.move > 0 && w.run > w.move { // чужой спринклер переставили
		w.move = 0
		w.still[1] = spotXY{w.fx + 9, w.fz + 6}
	}
}

// see — спринклеры, как их видно на настоящих снимках: в четырёх случаях из десяти, и изредка вместо них пузырь.
func (w *slide) see(_ *image.RGBA, l lens) (out []spotXY) {
	defer w.lock()()
	for _, p := range w.still {
		r, a := spinBy(p.x-w.x, p.y-w.z, -w.yaw)
		x, y := l.screen(r, a, postHigh)
		if w.luck.Float64() < .4 && math.Hypot(r, a) < postFar && image.Pt(int(x), int(y)).In(image.Rectangle{Max: l.size}) && !covered(l.size, x, y) {
			out = append(out, spotXY{r + w.luck.NormFloat64()*.4, a + w.luck.NormFloat64()*.4})
		}
	}
	if w.luck.Float64() < .02 {
		out = append(out, spotXY{w.luck.Float64()*40 - 20, w.luck.Float64()*40 - 20})
	}
	return
}

func TestSprinklerDrift(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{"smart", "snake"} {
		end, mean, got := map[bool]float64{}, map[bool]float64{}, map[bool]int{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				seed, posted := int64(i/2), i%2 == 0
				w := &slide{meadow: newMeadow(seed), luck: rand.New(rand.NewSource(seed + 100)), move: 130 * time.Second}
				w.still = []spotXY{{w.fx - 1, w.fz - 1}, {w.fx - 1, w.fz + 3}, {w.fx - 1, w.fz - 23}}
				e := newEngine(w, Store{t.TempDir()})
				w.eng = e
				e.finder, e.finderNow, e.stop, e.speed = w.find, true, make(chan struct{}), 28
				e.finderTook, e.finderRest = w.took, w.rest
				if posted {
					e.posts = w.see
				}
				c := e.Config()
				c.Size, c.UseTool, c.Pattern, c.TokenCam = 2, false, pattern, false
				off := func() float64 {
					e.trail.mu.Lock()
					defer e.trail.mu.Unlock()
					if len(e.trail.steps) == 0 {
						return 0
					}
					s := e.trail.steps[len(e.trail.steps)-1]
					return math.Hypot(w.x-w.fx-s.x, w.z-w.fz-s.y)
				}
				till, last := w.Now().Add(350*time.Second), 0.0
				if err := e.gather(c, "Clover", func() (bool, error) {
					last = off()
					w.sum, w.n = w.sum+last, w.n+1
					return w.Now().After(till), nil
				}); err != nil {
					t.Error(err)
				}
				mu.Lock()
				defer mu.Unlock()
				a, _ := w.total()
				got[posted] += a
				end[posted] = max(end[posted], last)
				mean[posted] += w.sum / float64(w.n) / 4
			}()
		}
		wg.Wait()
		t.Logf("%s: снос в среднем %.1f, без спринклера %.1f; в конце до %.0f и %.0f; токенов %d и %d", pattern, mean[true], mean[false], end[true], end[false], got[true], got[false])
		if mean[true] > 5 || end[true] > 12 || got[true] < got[false] {
			t.Error("спринклер не помогает держать место")
		}
	}
}

func BenchmarkSprinkler(b *testing.B) {
	src := frameOf(b, "testdata/sprinkler/день.jpg")
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1351))
	for y := range 1351 {
		for x := range 1920 {
			img.SetRGBA(x, y, src.RGBAAt(x*1535/1920, y*1080/1351))
		}
	}
	for b.Loop() {
		sprinklers(img, lens{img.Rect.Size(), camPitch})
	}
}

// Место потеряно далеко: спринклер надо узнать заново, а одиночному пузырю и новому чужому спринклеру не поверить.
func TestSprinklerLost(t *testing.T) {
	for name, c := range map[string]struct {
		froze, due, found bool
		to                spotXY
	}{
		"унесло":                           {false, true, true, spotXY{19, -21}},
		"компьютер замер":                  {true, true, true, spotXY{29, -41}},
		"свой за краем экрана":             {false, false, false, spotXY{19, -21}},
		"замер, а свой за краем":           {true, false, false, spotXY{19, -21}},
		"так далеко счёт сбиться не успел": {false, true, false, spotXY{40, -41}},
	} {
		var p posts
		at := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
		for range 20 {
			at = at.Add(300 * time.Millisecond)
			p.fix([]spotXY{{-1, 0}}, at, c.due)
		}
		if c.froze {
			p.froze(at, time.Second, 60)
			if !p.wait(at) {
				t.Errorf("%s: должен остановиться и осмотреться", name)
			}
		}
		if off, ok := p.fix([]spotXY{{20, 38}}, at.Add(100*time.Millisecond), c.due); ok {
			t.Errorf("%s: поверил одному снимку: %v", name, off)
		}
		from, found := at, false
		for at.Sub(from) < 8*time.Second && !found {
			at = at.Add(300 * time.Millisecond)
			var off spotXY
			if off, found = p.fix([]spotXY{c.to}, at, c.due); found && math.Hypot(off.x-c.to.x-1, off.y-c.to.y) > 1 {
				t.Errorf("%s: поправка %v", name, off)
			}
		}
		if found != c.found || p.wait(at) {
			t.Errorf("%s: узнал %v", name, found)
		}
		if c.froze && found && at.Sub(from) > postWait {
			t.Errorf("%s: узнал только через %v", name, at.Sub(from))
		}
	}
}

// Фарм кончился, а персонаж за краем поля: сначала вернуться, и карта должна знать, где он.
func TestLeaveInside(t *testing.T) {
	for _, c := range []struct{ x, y float64 }{{0, 70}, {-50, -45}, {10, 25}} {
		w := newMeadow(1)
		e := newEngine(w, Store{t.TempDir()})
		w.eng = e
		e.finder, e.finderNow, e.stop, e.speed = w.find, true, make(chan struct{}), 28
		e.here.land(&pasture{})
		h := &gatherer{e: e, x: c.x, y: c.y, left: 14, top: 14, last: w.Now(), back: make(chan glance, 1)}
		x, z, t0 := w.x, w.z, w.Now()
		if err := h.leave(nil); err != nil {
			t.Fatal(err)
		}
		if math.Hypot(c.x+w.x-x, c.y+w.z-z) > 4 || h.x != 0 || h.y != 0 {
			t.Errorf("%v: прошёл %.0f %.0f, по счёту стоит в %.0f %.0f", c, w.x-x, w.z-z, h.x, h.y)
		}
		if at, _, _, ok := e.here.now(); !ok || math.Hypot(at.x-h.x, at.y-h.y) > 1 {
			t.Errorf("%v: на карте %v", c, at)
		}
		if d := w.Now().Sub(t0); d > 5*time.Second {
			t.Errorf("%v: %v", c, d)
		}
	}
}

// Перед самым концом фарма макрос проверял, не у улья ли он. Это время персонаж никуда не шёл.
func TestLeaveRested(t *testing.T) {
	w := newMeadow(1)
	e := newEngine(w, Store{t.TempDir()})
	w.eng = e
	e.finder, e.finderNow, e.stop, e.speed = w.find, true, make(chan struct{}), 28
	c := e.Config()
	c.Size, c.UseTool, c.TokenCam = 2, false, false
	from, x, z := w.Now(), w.x, w.z
	if err := e.gather(c, "Clover", func() (bool, error) {
		if w.Now().Sub(from) < 5*time.Second {
			return false, nil
		}
		return true, e.stand("", "", func() error { w.Sleep(4 * time.Second); return nil })
	}); err != nil {
		t.Fatal(err)
	}
	at, _, _, ok := e.here.now()
	if at = e.here.field.offMap(at); !ok || math.Hypot(at.x-(w.x-x), at.y-(w.z-z)) > 3 {
		t.Errorf("на карте %v, а стоит %.0f %.0f", at, w.x-x, w.z-z)
	}
}
