package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Настоящие кадры дороги домой с Pine Tree. Память снята 27 декабря в запуске 0.15.25, он прошёл дорогу целиком. Кадры
// из других запусков, 0.15.22 и 0.15.24: другие серверы, день и вечер. Место макрос должен узнать верно или промолчать.
func TestHomeReal(t *testing.T) {
	oldRoads(t)
	const id = "1798315281435"
	e := remembering(t, id)
	cfg := e.Config()
	r, err := e.store.route(id)
	if err != nil {
		t.Fatal(err)
	}
	tr := e.recall(id)
	if tr == nil || len(tr.marks) == 0 {
		t.Fatal("память не прочиталась")
	}
	marks := tr.marks
	for i := range marks { // для поиска с нуля отпечаток должен узнаться хоть раз
		marks[i].good = max(1, marks[i].good)
	}
	road := newTrailRoad(r, cfg.Speed, e.readWalls(r))
	found := 0
	for _, c := range []struct {
		run, shot int
		ms        float64 // где персонаж на самом деле
	}{
		{22, 48, 2079}, {22, 50, 4343}, {22, 51, 5246}, {22, 52, 7526}, {22, 54, 9955}, {22, 55, 11095}, // день
		{22, 56, 14300}, {22, 57, 15450}, {22, 58, 16500}, {22, 59, 17700}, {22, 60, 18550}, // тут макрос думал, что он на 95 студов раньше
		{22, 87, 1259}, {22, 88, 2531}, {22, 91, 7240}, {22, 93, 9827}, // вечер
		{24, 46, 6962}, {24, 48, 9203}, {24, 49, 10516}, {24, 50, 11756}, {24, 52, 14650}, // синий коридор: пол одного цвета
	} {
		p := loadPlate(t, fmt.Sprintf("../home/%d-%d", c.run, c.shot))
		q, ok := e.locate(p, roadTurn(r), []memo{{r: r, marks: marks}})
		if !ok {
			continue
		}
		found++
		_, want, _ := road.where(c.ms)
		if far := q.on.far(want); far > 20 {
			t.Errorf("0.15.%d, кадр %d: узнал место на %.0f мс (похоже на %.2f), это мимо на %.0f студов", c.run, c.shot, q.m.ms, q.like, far)
		}
	}
	t.Logf("узнал %d из 20", found)
	if found < 11 {
		t.Errorf("узнал только %d из 20", found)
	}
}

// remembering — макрос с настоящими дорогами и памятью о них.
func remembering(t *testing.T, ids ...string) *Engine {
	t.Helper()
	dir := t.TempDir()
	for _, id := range ids {
		road := "testdata/roads/" + id + ".json"
		if _, err := os.Stat(road); err != nil {
			road = "testdata/home/" + id + ".json"
		}
		for from, to := range map[string]string{road: "маршруты", "testdata/home/" + id + ".bin": "память"} {
			b, err := os.ReadFile(from)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(dir, to), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, to, filepath.Base(from)), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	e := newEngine(newSim(), Store{dir})
	cfg := e.Config()
	cfg.Speed = 29
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return e
}

// Настоящие кадры у ульев 1, 4 и 6. Ульи похожи, и место по дороге от чужого улья макрос узнавал уверенно, но мимо на
// 100–180 студов. Узнавать его можно только по дороге своего, а если её память ещё пуста, то промолчать.
func TestTwinHives(t *testing.T) {
	oldRoads(t)
	roads := map[int]string{1: "1798312471430", 4: "1798312830510"}
	for _, c := range []struct {
		name string
		hive int
		at   spotXY // где персонаж на карте
	}{
		{"улей4-а", 4, spotXY{-88, -19}}, {"улей4-б", 4, spotXY{-88, 0}}, {"улей4-в", 4, spotXY{-36, 0}},
		{"улей1-а", 1, spotXY{-160, 0}}, {"улей1-б", 1, spotXY{-193, 0}}, {"улей1-в", 1, spotXY{-160, 0}},
		{"улей6-а", 6, spotXY{-16, -15}}, {"улей6-б", 6, spotXY{-16, 0}},
	} {
		p := loadPlate(t, "../home/"+c.name)
		for _, known := range []bool{true, false} { // помнит ли дорогу от своего улья
			var ids []string
			for hive, id := range roads {
				if known || hive != c.hive {
					ids = append(ids, id)
				}
			}
			e := remembering(t, ids...)
			cfg := e.Config()
			cfg.Hive = c.hive
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			q, ok := e.locate(p, 0, e.memos(false))
			at, _ := e.whereOnMap(q, ok)
			switch {
			case ok && at.far(c.at) > 8:
				t.Errorf("%s, свою дорогу помнит %v: узнал %s, мимо на %.0f студов", c.name, known, q, at.far(c.at))
			case !ok && known && (c.name == "улей4-в" || c.name == "улей1-в"):
				t.Errorf("%s: не узнал своей дороги, похоже на %.2f", c.name, q.like)
			}
		}
	}
}

// Настоящий кадр с дороги домой с Pumpkin: почти половину земли закрыл луч прожектора. Целиком она уже не узнаётся, но по
// другой половине видно, что персонаж там, где и думал. А на чужом месте так не выходит.
func TestBeamReal(t *testing.T) {
	beam := loadPlate(t, "../home/pumpkin-луч")
	for name, d := range map[string]spotXY{"pumpkin-16434": {0, 1.7}, "pumpkin-16635": {0, -4}} {
		m := loadPlate(t, "../home/"+name)
		if f := m.seek(beam, d, markReach); f.ok() {
			t.Errorf("%s: луч уже не мешает, похоже на %.2f", name, f.like)
		}
		if !m.halved(beam, d) {
			t.Errorf("%s: половина земли видна, а место не узнал", name)
		}
	}
	for _, name := range []string{"22-48", "22-55", "22-57", "24-49", "24-52", "улей4-а", "улей1-б", "улей6-б"} {
		if loadPlate(t, "../home/"+name).halved(beam, spotXY{}) {
			t.Errorf("%s: чужое место принял за своё", name)
		}
	}
}

// Настоящие кадры на Sunflower из двух запусков 27 декабря, 0.15.25. Цветы стоят на поле через каждые 4 студа, а их цвета на
// каждом сервере свои, поэтому с памятью с другого сервера поле сходится одинаково в семи местах. Макрос выбирал из них любое,
// прошёл из-за этого лишние 7 студов и упёрся в забор. Верить можно только ближайшему, а узнавать по нему место с нуля нельзя.
func TestFlowersReal(t *testing.T) {
	for _, c := range [][2]string{{"25-57", "26-32"}, {"25-57", "26-33"}, {"25-58", "26-34"}} {
		f := loadPlate(t, "../home/"+c[0]).seek(loadPlate(t, "../home/"+c[1]), spotXY{}, markReach)
		if f.at.far(spotXY{}) > 3 || f.place() {
			t.Errorf("%v: сдвиг %.1f %.1f, место с нуля %v, похоже на %.2f", c, f.at.x, f.at.y, f.place(), f.like)
		}
	}
}
