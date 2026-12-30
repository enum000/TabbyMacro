//go:build kit

package main

import (
	"math"
	"testing"
	"time"
)

// Персонаж погиб посреди поворота и появился у улья с кривой камерой. По земле макрос ставит её ровно, а ровную не трогает.
func TestSquare(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for hive := 1; hive <= 6; hive++ {
		s := newSim()
		s.wild, s.from = true, s.now
		settle(t, s, w, hive)
		e := newEngine(s, Store{t.TempDir()})
		if err := e.reset(e.Config()); err != nil {
			t.Fatal(err)
		}
		if e.pad == nil {
			t.Fatalf("улей %d: земля после ресета не запомнилась", hive)
		}
		straight := s.yaw
		for n := range 8 {
			s.yaw, e.yaw = straight+float64(n)*math.Pi/4, 0
			if _, _, err := e.square(); err != nil {
				t.Fatal(err)
			}
			if off := math.Remainder(s.yaw-straight, 2*math.Pi); math.Abs(off) > .01 || e.yaw != 0 {
				t.Errorf("улей %d, камера повёрнута на %d°: осталась на %.0f°, макрос считает %d", hive, n*45, off*180/math.Pi, e.yaw)
			}
		}
	}
}

// Пока впереди было другое окно, персонаж погиб. Макрос замечает это сразу, а не фармит у улья.
func TestDiedAway(t *testing.T) {
	t.Parallel()
	s := newSim()
	s.sellSec = 20
	e := newEngine(s, Store{t.TempDir()})
	if err := e.reset(e.Config()); err != nil {
		t.Fatal(err)
	}
	s.x, s.z = 60, 90
	cfg := e.cfg
	cfg.Sprinkler, cfg.Tokens, cfg.BagFull, cfg.Balloon = 0, false, 100, "never"
	e.cfg = cfg
	start, left := s.now, false
	s.spy = func() {
		if !left && s.now.Sub(start) > 20*time.Second {
			left = true
			away(s, 6*time.Second)
			s.dead = s.now.Add(3 * time.Second)
		}
	}
	if err := e.farm(cfg, "Rose"); err != errKnocked {
		t.Errorf("вместо гибели: %v", err)
	}
	if on := s.now.Sub(start); on > 28*time.Second {
		t.Errorf("заметил только через %v", on)
	}
}

// После гибели персонаж успел отбежать от улья, а сколько, макрос знает только примерно. Дойти он должен по земле.
func TestBackToPad(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for hive := 1; hive <= 6; hive++ {
		for i, off := range []spotXY{{0, -12}, {-9, -9}, {11, 0}, {-12, 4}, {19, -6}, {-19, 2}} {
			if hive == 6 && off.x > 15 { // там уже стена
				continue
			}
			s := newSim()
			s.wild, s.from = true, s.now
			m := settle(t, s, w, hive)
			e := newEngine(s, Store{t.TempDir()})
			if err := e.reset(e.Config()); err != nil {
				t.Fatal(err)
			}
			at := m.hive
			at.R += off.x
			at.A += off.y
			m.put(at)
			if e.hint() != noHint {
				continue
			}
			start, n := s.now, s.resets
			e.missedDeath()
			s.yaw += float64(i) * math.Pi / 4 // и камеру с тех пор успел повернуть
			here, _, err := e.risen()
			if took := s.now.Sub(start); err != nil || !here || s.resets > n || took > 6*time.Second {
				t.Errorf("улей %d, отбежал на %v: %v, %v, за %v", hive, off, here, err, took)
			}
		}
	}
}

// Настоящие снимки у ульев, день и вечер, камера везде стоит ровно. Ни на одном макрос не должен решить, что она повёрнута.
// А если снимок повернуть, макрос или видит, на сколько, или ничего не трогает: пол в плитку сбоку почти такой же.
func TestSquareReal(t *testing.T) {
	t.Parallel()
	names := []string{"улей-день", "улей-шар", "улей-вечер", "улей-сдача", "улей-другой", "улей-близко", "../home/улей1-а", "../home/улей1-б",
		"../home/улей1-в", "../home/улей4-а", "../home/улей4-б", "../home/улей4-в", "../home/улей6-а", "../home/улей6-б"}
	saw, all := 0, 0
	for _, a := range names {
		pad := loadPlate(t, a)
		for _, b := range names {
			p := loadPlate(t, b)
			if _, turn, was := onPad(pad, p); turn != 0 {
				t.Errorf("%s и %s: камера ровная, а макрос видит поворот на %d°, прямо похоже на %.0f%%", a, b, turn*45, was*100)
			}
			for n := 1; n < 8 && pad.seek(p, spotXY{}, padReach).like > .8; n++ {
				_, turn, _ := onPad(pad, p.spun(n))
				if all++; turn == n {
					saw++
				} else if turn != 0 {
					t.Errorf("%s и %s: камера повёрнута на %d°, а макрос видит %d°", a, b, n*45, turn*45)
				}
			}
		}
	}
	t.Logf("поворот виден в %d случаях из %d", saw, all)
	if saw < all*3/4 {
		t.Error("поворот почти не виден")
	}
}
