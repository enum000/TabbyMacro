package world

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
)

// Простые ходы, которые человек может записать: направление до упора, второе до упора, потом макрос дожимает оба.
func TestCornerKeys(t *testing.T) {
	if os.Getenv("FD") == "" {
		t.Skip("нет поля")
	}
	w, err := Load(os.Getenv("BSS_WORLD"))
	if err != nil {
		t.Fatal(err)
	}
	dirs := []string{"w", "s", "a", "d", "wa", "wd", "sa", "sd"}
	for _, fd := range strings.Split(os.Getenv("FD"), ",") {
		f, _ := w.Place("field", fd)
		type res struct {
			s     string
			share float64
			v     Vec
		}
		var out []res
		for _, k1 := range dirs {
			for _, k2 := range dirs {
				if k1 == k2 {
					continue
				}
				got := map[Vec]int{}
				n := 0
				ah, si := "", ""
				for _, k := range k1 + k2 {
					if k == 'w' || k == 's' {
						ah = string(k)
					} else {
						si = string(k)
					}
				}
				if ah == "" || si == "" {
					continue
				}
				hr, ha := min(35, (f.Box[2]-f.Box[0])/2-4), min(35, (f.Box[3]-f.Box[1])/2-4)
				for i := -2; i <= 2; i++ {
					for j := -2; j <= 2; j++ {
						for _, v := range []float64{29, 36, 46} {
							bd := NewBody(w, f.At.R+hr*float64(i)/2, f.At.A+ha*float64(j)/2, f.At.H+1)
							run := func(ks string, ms int) {
								var e []Event
								for _, k := range ks {
									e = append(e, Event{Ms: 0, Key: string(k), Down: true})
								}
								for _, k := range ks {
									e = append(e, Event{Ms: ms, Key: string(k)})
								}
								bd.Run(e, ms+50, Steady(v), nil)
							}
							T := int(4500 * 29 / v)
							run(k1, T)
							run(k2, T)
							run(ah+si, 2500)
							n++
							got[Vec{math.Round(bd.At.R/4) * 4, math.Round(bd.At.A/4) * 4, math.Round(bd.At.H/6) * 6}]++
						}
					}
				}
				// самое частое место вместе с соседними клетками
				best := res{}
				for v := range got {
					c := 0
					for u, m := range got {
						if u.Flat(v) <= 5 && math.Abs(u.H-v.H) <= 6 {
							c += m
						}
					}
					if s := float64(c) / float64(n); s > best.share {
						best = res{k1 + " " + k2, s, v}
					}
				}
				out = append(out, best)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].share > out[j].share })
		s := fd + fmt.Sprintf(" %.0f:", f.At)
		for _, r := range out[:min(9, len(out))] {
			s += fmt.Sprintf("\n   %-6s %3.0f%% (%.0f,%.0f,%.0f)", r.s, r.share*100, r.v.R, r.v.A, r.v.H)
		}
		t.Log(s)
	}
}
