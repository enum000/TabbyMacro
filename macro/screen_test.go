package main

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zoomed — игра, у которой по ходу дела меняются размер окна и масштаб.
type zoomed struct {
	*sim
	size image.Point
	pct  int
}

func (z *zoomed) Screen() (image.Point, int) { return z.size, z.pct }

// Посреди дороги поменяли масштаб или окно: макрос постоял, забыл прежние места и дошёл туда же.
func TestScreenChanges(t *testing.T) {
	t.Parallel()
	r := &Route{ID: "9", Watched: true, Back: true, Hive: 1, Haste: []Pace{{Speed: 28}}, Ms: 9000, Events: []Event{
		{0, KeyW, true}, {3000, KeyD, true}, {3500, KeyW, false}, {6000, KeyD, false}}}
	at, _ := track(r)
	want := at[len(at)-1]
	for name, c := range map[string]struct {
		size image.Point
		pct  int
		back time.Duration // через сколько вернули как было
		err  error
	}{
		"масштаб": {size: image.Pt(1920, 1369), pct: 100},
		"окно":    {size: image.Pt(2560, 1369), pct: 125},
		"слишком мало, вернули":   {size: image.Pt(900, 700), pct: 125, back: 20 * time.Second},
		"слишком мало, и надолго": {size: image.Pt(900, 700), pct: 125, back: 90 * time.Second, err: errFocus},
	} {
		s := newSim()
		s.x, s.z, s.from = 5000, 5000, s.now
		z := &zoomed{sim: s, size: image.Pt(1920, 1351), pct: 125}
		e := newEngine(z, Store{t.TempDir()})
		if err := e.roomy(); err != nil {
			t.Fatal(err)
		}
		e.rowAt, e.noMenu = 500, 2
		e.pace()
		start := s.now
		s.spy = func() {
			switch d := s.now.Sub(start); {
			case c.back > 0 && d > 2*time.Second+c.back:
				z.size, z.pct = image.Pt(1920, 1351), 125
			case d > 2*time.Second:
				z.size, z.pct = c.size, c.pct
			}
		}
		err := e.play(r)
		if err != c.err {
			t.Errorf("%s: %v, а надо %v", name, err, c.err)
		}
		if off := math.Hypot(s.x-5000-want[0], s.z-5000-want[1]); c.err == nil && off > 3 {
			t.Errorf("%s: мимо на %.1f", name, off)
		}
		if e.screen != (gameScreen{z.size, z.pct}) || len(e.held) > 0 {
			t.Errorf("%s: подстроен под %v, нажато %v", name, e.screen, e.held)
		}
		if c.back == 0 && (e.noMenu != 0 || e.rowAt != 0) {
			t.Errorf("%s: помнит прежний экран", name)
		}
		if c.back > 0 != strings.Contains(strings.Join(e.State().Log, "\n"), "весь экран") {
			t.Errorf("%s: %q", name, e.State().Log)
		}
	}
}

type clocked struct {
	photo
	now time.Time
}

func (c *clocked) Now() time.Time { return c.now }

// Масштаб уже подтверждён, а игра показала другой: сама, без Windows, или вслед за ним.
func TestFitFollows(t *testing.T) {
	was := resized.Load()
	defer resized.Store(was)
	base := pngAt(t, "testdata/hive.png")
	as := func(pct int) *image.RGBA {
		return resize(base, image.Rectangle{Max: base.Rect.Size().Mul(pct).Div(uiBase)}, uiBase*uiBase/pct)
	}
	c := &clocked{photo{img: base, dpi: 125}, time.Unix(1000, 0)}
	g := newFit(c)
	pass := func(d time.Duration) int {
		for range int(d / time.Second) {
			c.now = c.now.Add(time.Second)
			g.Window()
		}
		_, pct := g.Screen()
		return pct
	}
	if pct := pass(30 * time.Second); pct != 125 || !g.Settled() {
		t.Fatal(pct)
	}
	for _, pct := range []int{100, 150, 200, 125} {
		c.img = as(pct) // Windows молчит
		if got := pass(30 * time.Second); got != pct || !g.Settled() {
			t.Errorf("игра стала %d %%, а он думает %d", pct, got)
		}
	}
	c.img, c.dpi = as(100), 100
	if got := pass(5 * time.Second); got != 100 || !g.Settled() {
		t.Error("вслед за Windows:", got)
	}
}

// На настоящих снимках ни один чужой масштаб не похож на правду, даже когда шестерёнку что-то закрывает.
func TestFitNoFalse(t *testing.T) {
	dir := os.Getenv("BSS_REAL")
	if dir == "" {
		t.Skip()
	}
	files, _ := filepath.Glob(dir + "/*.png")
	for _, f := range files {
		img := pngAt(t, f)
		own, worst, which := gearAtScale(img, uiBase), 0.0, 0
		for _, pct := range uiScales {
			if v := gearAtScale(img, pct); pct != uiBase && v > worst {
				worst, which = v, pct
			}
		}
		t.Logf("%.2f, чужой %d %%: %.2f  %s", own, which, worst, filepath.Base(f))
		if worst > .7 {
			t.Error("слишком похоже", f)
		}
	}
}
