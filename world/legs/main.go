// legs ищет на карте углы полей: откуда бы персонаж ни начал, пара клавиш приводит его в одно место.
package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	bss "flozmacro/world"
)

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
	// corners карта поле "a700 s4500 d4500 sd2500" [полуширина по R и A от середины]
	p, _ := w.Place("field", os.Args[2])
	half := 1e9
	if len(os.Args) > 4 {
		fmt.Sscan(os.Args[4], &half)
	}
	cr, ca := (p.Box[0]+p.Box[2])/2, (p.Box[1]+p.Box[3])/2
	hr, ha := min(half, (p.Box[2]-p.Box[0])/2-3), min(half, (p.Box[3]-p.Box[1])/2-3)
	ends := map[string]int{}
	for i := -4; i <= 4; i++ {
		for j := -4; j <= 4; j++ {
			b := &bss.Body{W: w, Do: bss.Human}
			b.Put(cr+hr*float64(i)/4, ca+ha*float64(j)/4, p.At.H+2)
			for _, m := range strings.Fields(os.Args[3]) {
				k := strings.TrimRight(m, "0123456789")
				ms, _ := strconv.Atoi(m[len(k):])
				go1(b, k, ms, 29)
			}
			ends[fmt.Sprintf("%4.0f %4.0f %3.0f", 4*math.Round(b.At.R/4), 4*math.Round(b.At.A/4), b.At.H)]++
		}
	}
	for e, n := range ends {
		fmt.Printf("%3d%% %s\n", n*100/81, e)
	}
}
