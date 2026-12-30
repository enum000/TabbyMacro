//go:build kit

package main

import (
	"math"
	"testing"
	"time"
)

// Пушка в 12 студах от угла: человек дошёл точно, а макрос бежит быстрее, чем думает, и проскакивает.
func TestFindsCannon(t *testing.T) {
	oldRoads(t)
	for name, c := range map[string]struct {
		slick float64
		mute  bool
	}{"проскочил": {1.6, false}, "не дошёл": {.6, false}, "точно": {1, false}, "без подсказки": {1, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.cz, s.reach, s.mute = -4, 3, c.mute
			e, err := recorded(t, s, func(d time.Duration) map[Key]bool {
				ms := d.Milliseconds()
				return map[Key]bool{KeyS: ms > 1000 && ms < 1429, KeyW: ms > 5000 && ms < 6071, KeyE: ms > 2000 && ms < 2100}
			})
			if err != nil {
				t.Fatal(err)
			}
			s.slick = c.slick
			if err := e.TryStage(stField, "Сосны"); err != nil {
				t.Fatal(err)
			}
			e.Wait()
			d := math.Hypot(s.x-60, s.z-60-30*c.slick)
			if d = min(d, math.Hypot(s.x-60, s.z-90)); d > 3 || e.State().Error != "" {
				t.Errorf("не долетел: %.1f %.1f, %s %v", s.x, s.z, e.State().Error, e.State().Log)
			}
		})
	}
}

// Снимки из игры: тот же угол узнаётся, другой нет.
func TestSameCorner(t *testing.T) {
	v := map[string]*view{}
	for _, n := range []string{"corner-a", "corner-b", "corner-c", "corner-d", "corner-low", "field-corner", "field-corner-b", "hive"} {
		v[n] = viewOf(load(t, "views/"+n+".png"))
	}
	for _, c := range []struct {
		a, b string
		same bool
	}{{"corner-a", "corner-b", true}, {"corner-a", "corner-c", true}, {"field-corner", "field-corner-b", true}, {"corner-d", "corner-low", true}, {"corner-a", "corner-low", true},
		{"corner-a", "field-corner", false}, {"corner-a", "hive", false}, {"field-corner", "corner-c", false}, {"hive", "corner-b", false}, {"corner-low", "field-corner", false}, {"hive", "corner-low", false}} {
		if q := v[c.a].like(v[c.b]); (q >= viewSame) != c.same {
			t.Errorf("%s и %s: %.2f", c.a, c.b, q)
		}
	}
}
