package world

import (
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
)

// Shot — полёт из пушки на поле: когда раскрыть планер, куда лететь и когда его сложить. Время в мс после выстрела.
type Shot struct {
	Open  int
	Legs  []Leg // подряд, сразу после раскрытия
	Close int   // 0 — не складывать, долететь до земли
	Off   float64
}

// Events — нажатия после выстрела в момент from.
func (s Shot) Events(from int) (out []Event, ms int) {
	tap := func(at int) {
		out = append(out, Event{at, "space", true}, Event{at + 90, "space", false})
	}
	tap(from + s.Open)
	tap(from + s.Open + 200) // первое нажатие в полёте может пропасть
	t := from + s.Open + 330
	for _, l := range s.Legs {
		for _, k := range dirs[l.Dir].keys {
			out = append(out, Event{t, k, true}, Event{t + l.Ms, k, false})
		}
		t += l.Ms
	}
	if s.Close > 0 {
		tap(from + s.Close)
		t = max(t, from+s.Close)
	}
	slices.SortStableFunc(out, func(a, b Event) int { return a.Ms - b.Ms })
	return out, t
}

// Launch ищет полёт, который сажает персонажа ближе всего к середине поля. start — нажатия от угла до выстрела,
// fire — когда нажата E. miss — самый большой промах из проверенных, когда нажатия запаздывают вразнобой.
func Launch(w *World, field, corner Place, start []Event, fire int, tries int) (best Shot, miss float64) {
	land := func(s Shot, late [4]int) float64 {
		evs, ms := s.Events(fire)
		all := append(slices.Clone(start), evs...)
		for i := range all {
			if all[i].Ms > fire {
				all[i].Ms += late[i%4]
			}
		}
		slices.SortStableFunc(all, func(a, b Event) int { return a.Ms - b.Ms })
		b := NewBody(w, corner.At.R, corner.At.A, corner.At.H+1)
		var at *Vec
		flew := false
		b.Run(all, max(ms, fire)+9000, Steady(29), func(_ int, b *Body) {
			if flew = flew || b.Flying(); flew && at == nil && !b.Flying() && !b.Air {
				v := b.At
				at = &v
			}
		})
		if at == nil {
			return 999
		}
		off := max(at.Flat(field.At), b.At.Flat(field.At)) // нажатия не должны увести его уже по земле
		if math.Abs(at.H-field.At.H) > 3 || math.Abs(b.At.H-field.At.H) > 3 {
			off += 200
		}
		return off
	}
	worst := func(s Shot, limit float64) (m float64) {
		for _, l := range [][4]int{{}, {40, 0, 60, 20}, {0, 50, 10, 70}, {-30, 20, -30, 40}, {30, -40, 50, -20}} {
			if m = max(m, land(s, l)); m > limit {
				return m
			}
		}
		return m
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	best.Off = math.Inf(1)
	for seed := range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			rnd := rand.New(rand.NewPCG(uint64(seed), 7))
			my := Shot{Off: math.Inf(1)}
			for n := range tries {
				s := Shot{}
				if n%4 == 0 && n < tries/2 || math.IsInf(my.Off, 1) { // наугад
					s.Open = 100 + rnd.IntN(2600)
					for range 1 + rnd.IntN(3) {
						s.Legs = append(s.Legs, Leg{Dir: rnd.IntN(8), Ms: 200 + rnd.IntN(6000)})
					}
					if rnd.IntN(3) > 0 {
						s.Close = s.Open + 700 + rnd.IntN(9000)
					}
				} else { // рядом с лучшим
					k := 1500 * math.Pow(.02, float64(n)/float64(tries))
					d := func() int { return int(rnd.NormFloat64() * k) }
					s = Shot{Open: max(100, my.Open+d()), Legs: slices.Clone(my.Legs), Close: my.Close}
					for i := range s.Legs {
						s.Legs[i].Ms = max(80, s.Legs[i].Ms+d())
					}
					if s.Close > 0 {
						s.Close = max(s.Open+600, s.Close+d())
					}
				}
				if s.Off = land(s, [4]int{}); s.Off < min(my.Off, 200) || math.IsInf(my.Off, 1) || my.Off >= 200 && s.Off < my.Off {
					if s.Off < 200 {
						s.Off = worst(s, my.Off)
					}
					if s.Off < my.Off {
						my = s
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if my.Off < best.Off {
				best = my
			}
		})
	}
	wg.Wait()
	return best, best.Off
}
