package world

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
)

// Модель сама неточна: у каждой детали есть Err. Двигаем детали случайно в этих пределах и смотрим, сколько карт
// путь всё равно проходит. Так видно, на что в игре можно надеяться.
func TestShaken(t *testing.T) {
	t.Parallel()
	w := theWorld(t)
	corner, _ := w.Place("corner", Corner)
	pine, _ := w.Place("field", "Pine Tree")
	var own Road
	b, err := os.ReadFile("data/way-pine.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &own); err != nil {
		t.Fatal(err)
	}
	list := []*Road{&own}
	for _, r := range roads(t) {
		if r.Name == "Pine Tree" && r.Back && len(list) < 2 {
			list = append(list, r)
		}
	}
	good, all, maps, bad := 0, 0, 0, 0
	for n := range 90 {
		rnd := rand.New(rand.NewPCG(uint64(n), 5))
		x := &World{Floor: w.Floor, Parts: slices.Clone(w.Parts)}
		for j := range x.Parts {
			p := &x.Parts[j]
			if p.Name == "ульи" || p.Name == "столб за углом" || p.Name == "пандус к пушке" { // угол у пушки проверен дорогами точно
				continue
			}
			d := func() float64 { return (rnd.Float64()*2 - 1) * p.Err }
			p.At = p.At.Add(Vec{d(), d(), d() / 2})
		}
		if err := x.Build(); err != nil {
			t.Fatal(err)
		}
		var g [2]int
		for i, r := range list {
			s := NewBody(x, pine.At.R, pine.At.A, pine.At.H+4)
			s.Run(r.Part, r.PartMs+500, Steady(29), nil)
			g[i], _ = Luck(x, s.At, .5, r.Events, r.Ms, 29, corner.At, 4, .02, 20, 20)
		}
		if g[1] < 18 { // по такой карте не прошёл бы и человек, а в игре он прошёл: значит, она неверная
			continue
		}
		maps, all, good = maps+1, all+20, good+g[0]
		if g[0] < 18 {
			bad++
		}
	}
	t.Logf("карт, где проходит записанный путь: %d из 90; свой на них: %d из %d, плохих карт %d", maps, good, all, bad)
	if maps < 20 || good < all*9/10 {
		t.Error("путь держится только на точности модели")
	}
}
