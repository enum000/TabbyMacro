//go:build kit

package main

import (
	"math"
	"testing"
	"time"
)

// Долгие стояния из записи макрос не повторяет, а в угол всё равно приходит.
func TestNoIdling(t *testing.T) {
	t.Parallel()
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	e.speed = 28
	// упор в угол отмечен: иначе первые 8 с макрос ждёт, не человек ли это на дороге
	ev := []Event{{200, KeyD, true}, {700, KeyD, false}, {12000, KeyD, true}, {13000, KeyD, false}, {20000, KeyW, true}, {30000, KeyW, false}}
	r := &Route{ID: "x", Hive: 1, Ms: 34000, Events: ev, Watched: true, Walls: []Wall{{4, 20300}}}
	t0 := s.Now()
	if err := e.play(r); err != nil {
		t.Fatal(err)
	}
	took := s.Now().Sub(t0)
	if took > 5*time.Second || math.Abs(s.x-40) > 3 || s.z < 7.9 {
		t.Fatalf("шёл %v, стоит в %.1f %.1f", took, s.x, s.z)
	}
}

// Макрос учится: во второй раз на том же месте он сразу делает то, что помогло, а плохой способ не повторяет.
func TestLearns(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	e.outToo = true
	s.boxes = []rock{{12, -40, 14, 4, false}}
	if st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 }); st.Error != "" {
		t.Fatal(st.Error, st.Log)
	}
	road, _ := e.store.road(1)
	fresh := newEngine(s, e.store) // память переживает перезапуск
	got := fresh.trouble()[road.ID]
	if len(got) != 1 || got[0].Cure != byLeft || got[0].Times < 2 {
		t.Fatalf("%+v", got)
	}
	leg, ms := got[0].Leg, float64(got[0].Ms)
	for range 2 {
		fresh.passed = []passed{{id: road.ID}}
		fresh.wide = 4
		fresh.remember(road, leg, ms, byLeft, true)
		fresh.failed()
	}
	if q := fresh.snag(road, leg, ms); q.Cure != "" || len(q.Bad) != 1 || q.Bad[0] != byLeft {
		t.Fatalf("%+v", q)
	}
}

// Прыжок на месте у стенки — это не обход.
func TestHopIsNotPass(t *testing.T) {
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	e.speed = 28
	s.boxes = []rock{{0, 66, 200, 70, false}}
	s.x, s.z = 60, 65.9
	if got, err := e.stride([]Key{KeyW}, 9, true); err != nil || got > .5 {
		t.Fatalf("думает, что прошёл %.1f, %v", got, err)
	}
	s.x, s.z = 60, 65.9 // клавиши ведут наискосок в стенку: персонаж скользит вбок
	if got, _ := e.stride([]Key{KeyW, KeyD}, 9, false); got > 7.5 || math.Abs(e.drift) < 2 {
		t.Fatalf("прошёл %.1f, увело на %.1f", got, e.drift)
	}
}
