package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Где карта рисует персонажа и где он был на самом деле. Посадки измерены на кадрах игры по краям поля, на Pumpkin персонаж
// встал ровно в середину. Места по дороге домой посчитаны на модели настоящей карты, которая сходится с кадрами.
func TestDrawnPlace(t *testing.T) {
	oldRoads(t)
	s := Store{t.TempDir()}
	os.MkdirAll(s.routeDir(), 0o755)
	files, _ := filepath.Glob("testdata/drawn/*.json")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.routeDir(), filepath.Base(f)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := newEngine(nil, s)
	for _, c := range []struct {
		id  string
		ms  float64 // меньше нуля — конец дороги
		at  spotXY
		eps float64
	}{
		{"1798315281433", -1, spotXY{131, -538}, 8},     // Pine Tree
		{"1798403502023", -1, spotXY{20, -187}, 10},     // Sunflower
		{"1798403939281", -1, spotXY{-156, -373}, 8},    // Spider
		{"1798404427147", -1, spotXY{-10, -542}, 8},     // Pumpkin
		{"1798403939281", 4000, spotXY{-151, -348}, 15}, // Spider, ещё летит
		{"1798403613699", 0, spotXY{54, -114}, 8},       // Sunflower, угол поля
		{"1798403613699", 6000, spotXY{16, -119}, 10},
		{"1798404049943", 0, spotXY{-102, -417}, 8}, // Spider, угол поля
		{"1798404049943", 6000, spotXY{-115, -289}, 10},
		{"1798404049943", 12000, spotXY{-89, -160}, 10},
		{"1798404632785", 0, spotXY{-17, -573}, 10}, // Pumpkin, край поля
		{"1798404632785", 6000, spotXY{14, -469}, 15},
		{"1798404632785", 18000, spotXY{15, -125}, 30},   // с уступа прыгает на планере, счёт шагов его не знает
		{"1798407557597", -1, spotXY{-276, -526}, 20},    // Mountain Top: летит без глайдера
		{"1798405726938", -1, spotXY{-638, -535}, 18},    // Stump: после полёта ещё долго идёт вдоль стенок
		{"1798405779539", 26000, spotXY{-468, -379}, 35}, // Stump домой: стоит у жёлтой пушки
	} {
		r, err := s.route(c.id)
		if err != nil {
			t.Fatal(err)
		}
		m := e.mapRoad(r, nil)
		if m == nil {
			t.Fatal(r.Name, "дороги нет на карте")
		}
		if c.ms < 0 {
			c.ms = float64(r.Ms)
		}
		at, _ := m.place(c.ms)
		t.Logf("%s, %.0f мс: на карте %.0f, на деле %.0f", r.Name, c.ms, at, c.at)
		if at.far(c.at) > c.eps {
			t.Errorf("%s, %.0f мс: карта врёт на %.0f студов", r.Name, c.ms, at.far(c.at))
		}
	}
}

// Записано не на то поле: карта должна показать, где персонаж на самом деле, а не прикрывать ошибку.
func TestDrawnAstray(t *testing.T) {
	oldRoads(t)
	s := Store{t.TempDir()}
	b, err := os.ReadFile("testdata/drawn/1798403939281.json")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(s.routeDir(), 0o755)
	os.WriteFile(filepath.Join(s.routeDir(), "1798403939281.json"), b, 0o644)
	r, err := s.route("1798403939281")
	if err != nil {
		t.Fatal(err)
	}
	r.Name = "Coconut"
	m := newEngine(nil, s).mapRoad(r, nil)
	if at := m.end(); at.far(spotXY{-156, -373}) > 12 {
		t.Errorf("полёт на Spider под именем Coconut карта кончает в %.0f", at)
	}
}
