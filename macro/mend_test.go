package main

import (
	"archive/zip"
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Починка остаётся, только если с ней дорога проходит лучше, а новая запись начинает всё сначала.
func TestMendJudge(t *testing.T) {
	e := newEngine(newSim(), Store{t.TempDir()})
	r := &Route{ID: "5", Back: true, Made: time.Unix(1, 0), Ms: 9000, Events: []Event{{0, KeyW, true}, {3000, KeyW, false}, {3000, KeyD, true}, {6000, KeyD, false}, {6000, KeyS, true}, {9000, KeyS, false}}}
	walls := []Wall{{0, 2500}}
	pass := func(ok bool) (time.Duration, string) {
		e.passed = nil
		e.setOut(r)
		press, _ := e.mended(r, walls, 28)
		way := e.passed[0].mend
		e.learn(ok)
		return press, way
	}
	for range 5 {
		if p, _ := pass(true); p != 0 {
			t.Fatal("чинит хорошую дорогу")
		}
	}
	pass(false)
	if p, _ := pass(true); p != 0 {
		t.Fatal("чинит после одной неудачи")
	}
	pass(false)
	if p, w := pass(false); p != 400*time.Millisecond || w != "дожим" {
		t.Fatal(p, w)
	}
	pass(false) // первый способ не помог, пробует второй
	for range 5 {
		if p, _ := pass(true); p != 900*time.Millisecond {
			t.Fatal(p)
		}
	}
	m := e.mends[r.ID]
	if !m.Kept || !slices.Equal(m.Bad, []string{"дожим"}) {
		t.Fatalf("%+v", m)
	}
	e.mends = nil // переживает перезапуск
	if p, _ := pass(true); p != 900*time.Millisecond {
		t.Fatal("забыл починку", p)
	}
	for range 5 {
		pass(false)
	}
	if p, _ := pass(true); p != 0 || e.mends[r.ID].Kept {
		t.Fatalf("держится за плохую починку: %+v", e.mends[r.ID])
	}
	for range 3 {
		pass(false)
	}
	r.Made = time.Unix(2, 0)
	if pass(true); len(e.mends[r.ID].Plain) != 1 || e.mends[r.ID].Bad != nil {
		t.Fatalf("новая запись чинится по старой памяти: %+v", e.mends[r.ID])
	}
}

// Препятствие, которое раз за разом обходится одинаково, макрос потом обходит, не упираясь.
func TestDodgeEarly(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for name, box := range map[string]rock{"камень": {12, -40, 14, 4, false}, "низкий": {12, -40, 14, 4, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			e, err := recorded(t, s, walk)
			if err != nil {
				t.Fatal(err)
			}
			e.outToo = true
			s.boxes = []rock{box}
			road, _ := e.store.road(1)
			st := run(t, s, e, func(x State) bool { return x.Cycles >= mendRow })
			if st.Error != "" || st.Stuck < mendRow {
				t.Fatal(st.Error, st.Stuck, st.Log)
			}
			if l := e.trouble()[road.ID]; len(l) != 1 || l[0].Row < mendRow {
				t.Fatalf("%+v", l)
			}
			st = run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
			l := e.trouble()[road.ID]
			if st.Error != "" || st.Stuck != 0 || len(l) != 1 || l[0].Early {
				t.Fatalf("%q застрял %d раз %+v %v", st.Error, st.Stuck, l, st.Log)
			}
			if name == "камень" { // каждый десятый раз проверяет, есть ли там ещё что-то
				l[0].Row = mendAgain - 1
				if st = run(t, s, e, func(x State) bool { return x.Cycles >= 1 }); st.Stuck != 1 || e.trouble()[road.ID][0].Row != mendAgain {
					t.Fatal(st.Stuck, e.trouble()[road.ID], st.Log)
				}
			}
			s.boxes = nil // препятствие исчезло: дорога всё равно приводит куда надо
			if st = run(t, s, e, func(x State) bool { return x.Cycles >= 2 }); st.Error != "" {
				t.Fatal(st.Error, st.Log)
			}
		})
	}
}

// Макрос вышел на 8 студов дальше от стенки, чем человек. Как в записи он до неё не дойдёт, с починкой дойдёт.
func TestMendPress(t *testing.T) {
	r := &Route{ID: "5", Back: true, Watched: true, Ms: 6500, Haste: []Pace{{Speed: 28}}, Walls: []Wall{{0, 2300}},
		Events: []Event{{0, KeyW, true}, {2500, KeyW, false}, {2500, KeyD, true}, {4500, KeyD, false}, {4500, KeyS, true}, {6500, KeyS, false}}}
	off := func(way string) float64 {
		s := newSim()
		s.x, s.z = 5000, 5000-2.3*28-8
		s.boxes = []rock{{4900, 5000, 5300, 5004, false}}
		s.from = s.now
		e := newEngine(s, Store{t.TempDir()})
		e.mends = map[string]*Mend{r.ID: {Made: r.Made, Way: way}}
		e.pace()
		if err := e.play(r); err != nil {
			t.Fatal(err)
		}
		return math.Abs(s.z - (5000 - 2*28))
	}
	plain, mended := off(""), off("дожим")
	if t.Log(plain, mended); plain < 2 || mended > 2 {
		t.Fatalf("без починки мимо на %.1f, с ней на %.1f", plain, mended)
	}
}

// Каждое застревание остаётся примером: снимки, что пробовал и помогло ли. Одно и то же место много раз не пишется.
func TestLessons(t *testing.T) {
	oldRoads(t)
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	e.outToo, e.box.on, e.box.dir = true, true, filepath.Join(e.store.dir, "чёрный ящик")
	s.boxes = []rock{{12, -40, 14, 4, false}}
	if st := run(t, s, e, func(x State) bool { return x.Cycles >= 5 }); st.Error != "" {
		t.Fatal(st.Error)
	}
	e.box.busy.Wait()
	files, _ := filepath.Glob(filepath.Join(e.lessonsDir(), "*дошёл Улей 1*.zip"))
	if len(files) != 1 && len(files) != lessonSame {
		t.Fatal(files)
	}
	z, err := zip.OpenReader(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	got := map[string]any{}
	names := ""
	for _, f := range z.File {
		names += f.Name + " "
		if f.Name == "данные.json" {
			r, _ := f.Open()
			json.NewDecoder(r).Decode(&got)
		}
	}
	if !strings.Contains(names, "упор.jpg") || !strings.Contains(names, "после.jpg") || got["end"] != "дошёл" || got["cure"] != "слева" || got["map"] == nil || len(got["keys"].([]any)) == 0 || len(got["tried"].([]any)) == 0 {
		t.Fatal(names, got)
	}
	t.Log(len(files), names, got)
}
