//go:build kit

package main

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// lawn — цветы на поле: пройденные пустеют, потом отрастают, у спринклера быстрее.
type lawn struct {
	m    *meadow
	grow float64
	been map[[2]int]float64
	sum  float64
	dist float64 // среднее расстояние до спринклера
	n    int
}

func (f *lawn) step() {
	now := f.m.at.Seconds()
	x, z := f.m.x-f.m.fx, f.m.z-f.m.fz
	f.dist, f.n = f.dist+math.Hypot(x, z), f.n+1
	for a := -2; a <= 2; a++ {
		for b := -2; b <= 2; b++ {
			c := [2]int{int(math.Round(x/4)) + a, int(math.Round(z/4)) + b}
			u, v := float64(c[0])*4, float64(c[1])*4
			if math.Hypot(u-x, v-z) > 5 {
				continue
			}
			was, ok := f.been[c]
			if !ok {
				was = -100
			}
			grow := f.grow
			if math.Hypot(u, v) > 28 {
				grow *= 3
			}
			f.sum += 1 - math.Exp((was-now)/grow)
			f.been[c] = now
		}
	}
}

func smartRun(t *testing.T, seed int64, pattern string, every time.Duration, grow float64, tokens bool) (got, born, top int, pollen, dist, far float64) {
	m := newMeadow(seed)
	m.every, m.took, m.rest = every, 30*time.Millisecond, 40*time.Millisecond
	f := &lawn{m: m, grow: grow, been: map[[2]int]float64{}}
	e := newEngine(m, Store{t.TempDir()})
	m.eng = e
	m.hide = nil
	e.finder, e.finderNow, e.stop = m.find, true, make(chan struct{})
	e.finderTook, e.finderRest = m.took, m.rest
	e.speed = 28
	c := e.Config()
	c.Size, c.UseTool, c.Pattern, c.Tokens = 3, false, pattern, tokens
	end := m.Now().Add(2 * time.Minute)
	if err := e.gather(c, "Clover", func() (bool, error) { f.step(); return m.Now().After(end), nil }); err != nil {
		t.Fatal(err)
	}
	got, born = m.total()
	return got, born, m.got[0] + m.got[1] + m.got[2], f.sum, f.dist / float64(f.n), m.far
}

// На пустом поле умный рисунок собирает больше пыльцы, чем змейка, а с токенами их не меньше.
func TestSmartPollen(t *testing.T) {
	t.Parallel()
	var snake, smart float64
	for i, grow := range []float64{6, 15, 40} {
		_, _, _, a, _, _ := smartRun(t, int64(i), "snake", time.Hour, grow, true)
		_, _, _, b, near, far := smartRun(t, int64(i), "smart", time.Hour, grow, true)
		snake, smart = snake+a, smart+b
		if near > 18 || far > wiseRound(3)+3 {
			t.Errorf("ушёл от спринклера: в среднем %.1f, дальше всего %.1f", near, far)
		}
	}
	t.Logf("змейка %.0f, умный %.0f", snake, smart)
	if smart < 1.15*snake {
		t.Errorf("пыльцы мало: змейка %.0f, умный %.0f", snake, smart)
	}
}

func TestSmartTokens(t *testing.T) {
	t.Parallel()
	got, born, top, _, _, _ := smartRun(t, 2, "smart", 900*time.Millisecond, 15, true)
	was, _, tops, _, _, _ := smartRun(t, 2, "snake", 900*time.Millisecond, 15, true)
	t.Logf("умный %d из %d, важных %d; змейка %d, важных %d", got, born, top, was, tops)
	if got < born*9/10 || got < was*95/100 {
		t.Errorf("собрал %d из %d, змейка %d", got, born, was)
	}
}

// Маленькое поле, спринклер у края: за край не ходит, с токенами и без.
func TestSmartBorders(t *testing.T) {
	for _, tokens := range []bool{true, false} {
		t.Run(fmt.Sprint("токены ", tokens), func(t *testing.T) {
			t.Parallel()
			m := newMeadow(5)
			e := newEngine(m, Store{t.TempDir()})
			m.eng = e
			area, _ := theMap().field("Stump")
			mid := area.mid()
			out, all := 0, 0
			m.spy = func() {
				all++
				p := spotXY{m.x - m.fx, m.z - m.fz}
				if !area.has(spotXY{mid.x + p.x, mid.y + p.y}) {
					out++
				}
			}
			m.farmOn(t, e, "Stump", 2*time.Minute, func(c *Config) { c.Tokens, c.Pattern, c.Size = tokens, "smart", 5 })
			got, born := m.total()
			t.Logf("за краем %d из %d, собрал %d из %d, дальше всего %.0f", out, all, got, born, m.far)
			if out > all/500 {
				t.Errorf("за краем %d из %d", out, all)
			}
			if m.far < 12 {
				t.Errorf("почти не ходил: %.1f", m.far)
			}
		})
	}
}

// Умный рисунок не ставит спринклер в самый угол, если человек сам не выбрал место.
func TestSmartPlace(t *testing.T) {
	c := defaults()
	was := c.natroSet("Rose").dist
	c.Pattern = "smart"
	if d := c.natroSet("Rose").dist; was <= wiseDist || d != wiseDist {
		t.Errorf("было %d, у умного %d", was, d)
	}
	c.PerField = map[string]FieldSet{"Rose": {Dist: 9}}
	if d := c.natroSet("Rose").dist; d != 9 {
		t.Errorf("выбор человека не слушается: %d", d)
	}
}
