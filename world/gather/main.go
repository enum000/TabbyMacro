// gather ищет короткий ход клавишами, который собирает персонажа в одно место, откуда бы на поле он ни начал.
// gather карта поле полуширина ходов
package main

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"sync"

	bss "flozmacro/world"
)

type state struct {
	keys   []string
	bodies []bss.Body
	spread float64
	ms     int
}

func main() {
	w, err := bss.Load(os.Args[1])
	if err != nil {
		panic(err)
	}
	p, _ := w.Place("field", os.Args[2])
	half, depth := 30.0, 3
	fmt.Sscan(os.Args[3], &half)
	fmt.Sscan(os.Args[4], &depth)
	cr, ca := (p.Box[0]+p.Box[2])/2, (p.Box[1]+p.Box[3])/2
	hr, ha := min(half, (p.Box[2]-p.Box[0])/2-3), min(half, (p.Box[3]-p.Box[1])/2-3)
	first := state{spread: 1e9}
	for i := -2; i <= 2; i++ {
		for j := -2; j <= 2; j++ {
			b := bss.Body{W: w, Do: bss.Human}
			b.Put(cr+hr*float64(i)/2, ca+ha*float64(j)/2, p.At.H+2)
			first.bodies = append(first.bodies, b)
		}
	}
	dir := map[string][2]float64{"w": {0, 1}, "s": {0, -1}, "d": {1, 0}, "a": {-1, 0}, "wd": {1, 1}, "wa": {-1, 1}, "sd": {1, -1}, "sa": {-1, -1}}
	beam := []state{first}
	for range depth {
		var next []state
		var mu sync.Mutex
		var wg sync.WaitGroup
		gate := make(chan bool, 2)
		for _, s := range beam {
			for k, v := range dir {
				if n := len(s.keys); n > 0 && strings.TrimRight(s.keys[n-1], "0123456789") == k {
					continue
				}
				wg.Add(1)
				gate <- true
				go func() {
					defer func() { <-gate; wg.Done() }()
					bodies := make([]bss.Body, len(s.bodies))
					copy(bodies, s.bodies)
					n := math.Hypot(v[0], v[1])
					was := 0
					for _, ms := range []int{700, 1500, 2500, 3500, 5000} {
						for i := range bodies {
							for t := was; t < ms; t += 10 {
								bodies[i].Walk(v[0]/n*.29, v[1]/n*.29, .01)
							}
						}
						was = ms
						// разброс: среднее расстояние до медианы, упавшие ниже поля не годятся
						var rs, as []float64
						low := false
						for i := range bodies {
							rs, as = append(rs, bodies[i].At.R), append(as, bodies[i].At.A)
							low = low || bodies[i].At.H < p.At.H-12
						}
						if low && len(os.Args) < 6 {
							break
						}
						sort.Float64s(rs)
						sort.Float64s(as)
						mr, ma := rs[len(rs)/2], as[len(as)/2]
						sum := 0.0
						for i := range bodies {
							sum += min(40, math.Hypot(bodies[i].At.R-mr, bodies[i].At.A-ma))
						}
						c := make([]bss.Body, len(bodies))
						copy(c, bodies)
						mu.Lock()
						next = append(next, state{append(append([]string{}, s.keys...), fmt.Sprint(k, ms)), c, sum / float64(len(bodies)), s.ms + ms})
						mu.Unlock()
					}
				}()
			}
		}
		wg.Wait()
		sort.Slice(next, func(i, j int) bool {
			return next[i].spread*300+float64(next[i].ms)*.1 < next[j].spread*300+float64(next[j].ms)*.1
		})
		beam = next[:min(len(next), 60)]
		for _, s := range beam[:min(3, len(beam))] {
			b := s.bodies[len(s.bodies)/2].At
			fmt.Printf("%-32s разброс %.1f, %.1f с, в %.0f %.0f %.0f\n", strings.Join(s.keys, " "), s.spread, float64(s.ms)/1000, b.R, b.A, b.H)
		}
	}
}
