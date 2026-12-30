// corners ищет на карте углы полей: откуда бы персонаж ни начал, пара клавиш приводит его в одно место.
package main

import (
	"fmt"
	"math"
	"os"
	"sort"

	bss "flozmacro/world"
)

type run struct {
	keys string
	ms   int
}

func main() {
	w, err := bss.Load(os.Args[1])
	if err != nil {
		panic(err)
	}
	dir := map[byte][2]float64{'w': {0, 1}, 's': {0, -1}, 'd': {1, 0}, 'a': {-1, 0}}
	go1 := func(b *bss.Body, keys string, ms int, v float64) {
		dr, da := 0.0, 0.0
		for i := range keys {
			dr, da = dr+dir[keys[i]][0], da+dir[keys[i]][1]
		}
		n := math.Hypot(dr, da)
		for t := 0; t < ms; t += 5 {
			b.Walk(dr/n*v*.005, da/n*v*.005, .005)
		}
	}
	for _, p := range w.Places {
		if p.Kind != "field" || len(os.Args) > 2 && os.Args[2] != p.Name {
			continue
		}
		type res struct {
			s             string
			spread, share float64
			at            bss.Vec
		}
		var out []res
		for _, q := range []string{"wd", "wa", "sd", "sa", "dw", "ds", "aw", "as"} {
			var ends []bss.Vec
			for i := 1; i < 6; i++ {
				for j := 1; j < 6; j++ {
					b := &bss.Body{W: w, Do: bss.Human}
					b.Put(p.Box[0]+(p.Box[2]-p.Box[0])*float64(i)/6, p.Box[1]+(p.Box[3]-p.Box[1])*float64(j)/6, p.At.H+2)
					if len(os.Args) > 3 {
						fmt.Println(b.At)
					}
					go1(b, q[:1], 4500, 29)
					go1(b, q[1:], 4500, 29)
					go1(b, q, 2500, 29)
					ends = append(ends, b.At)
					if len(os.Args) > 3 && os.Args[3] == q {
						name := ""
						if b.Hit != nil {
							name = b.Hit.Name
						}
						fmt.Printf("%d %d: %.0f %.0f %.0f %s\n", i, j, b.At.R, b.At.A, b.At.H, name)
					}
				}
			}
			best, n := bss.Vec{}, 0
			for _, c := range ends {
				k := 0
				for _, e := range ends {
					if c.Flat(e) < 3 {
						k++
					}
				}
				if k > n {
					best, n = c, k
				}
			}
			out = append(out, res{q, 0, float64(n) / float64(len(ends)), best})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].share > out[j].share })
		fmt.Printf("%-13s поле %.0f..%.0f, %.0f..%.0f высота %.0f\n", p.Name, p.Box[0], p.Box[2], p.Box[1], p.Box[3], p.At.H)
		for _, r := range out[:5] {
			fmt.Printf("   %s %3.0f%% в %.0f %.0f %.0f\n", r.s, r.share*100, r.at.R, r.at.A, r.at.H)
		}
	}
}
