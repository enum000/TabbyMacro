package main

import "testing"

// Фургон у Sunflower стоит у самой дороги домой с Pine Tree. Упёршись в него, нельзя решить, что это нужная стенка: до угла
// у пушки тогда не хватит шагов. А от стенки Red HQ, в которую человек упирался нарочно, хватит.
func TestBeyondVan(t *testing.T) {
	oldRoads(t)
	_, _, e := pineOn(t, bssWorld(t), 3)
	flower, err := e.store.route("1798259295442")
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.store.route("1798315281435")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		r     *Route
		where float64 // место дороги, у которого он стоит
		off   spotXY  // на сколько соврал счёт шагов
		leg   int
		since float64
		want  bool
	}{
		{"фургон", r, 29300, spotXY{}, 12, 29000, true},
		{"фургон, а счёт шагов соврал", r, 29300, spotXY{5, 6}, 12, 29000, true},
		{"стенка Red HQ", r, 18965, spotXY{}, 4, 18130, false},
		{"стенка Red HQ, а счёт шагов соврал", r, 18965, spotXY{-6, -10}, 4, 18130, false},
		{"стенка Red HQ сбоку", r, 18965, spotXY{4, -2}, 6, 20060, false},
		{"угол у пушки", r, 34273, spotXY{20, 8}, 16, 34000, false},
		{"забор у Blue Flower", flower, 1052, spotXY{}, 2, 1200, false},
	} {
		m := e.mapRoad(c.r, nil)
		if m == nil {
			t.Fatal("дороги нет на карте")
		}
		e.walked = e.tracker(c.r, 0, nil)
		e.walked.r = c.r
		if e.beyond(c.r, c.leg, c.since) {
			t.Errorf("%s: места ещё не знает, а решил", c.name)
		}
		at, _ := m.place(c.where)
		e.walked.feet = []footing{{at: m.pts[0].spotXY.add(rotated(at.add(c.off).sub(m.at[0]), -m.turn)), ms: c.since}}
		if got := e.beyond(c.r, c.leg, c.since); got != c.want {
			t.Errorf("%s: обходить %v, а должно быть %v", c.name, got, c.want)
		}
	}
}
