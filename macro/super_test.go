//go:build kit

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
)

// superWorld собирает игру со всем, что макрос умеет: улей, поля, плантеры, раздатчики и медведи.
func superWorld(t *testing.T, seed int, calm float64) (*Engine, *questSim, string) {
	if os.Getenv("BSS_WORLD") == "" {
		t.Skip("нужна карта, см. world/README.md")
	}
	w, hive := bssWorld(t), seed%6+1
	givers, quests := map[string]bss.Vec{}, map[string][]simQuest{}
	for _, g := range questGivers {
		probe, pm := newFarm(t, w, hive, 1.25)
		pe := farmEngine(t, probe, hive, func(*Config) {})
		pe.pace()
		if err := pe.natroRun("paths/gtq-"+g.id+".ahk", pe.natroVars(pe.Config())); err != nil {
			t.Logf("%s: %v", g.id, err)
			continue
		}
		givers[g.id] = pm.at()
		quests[g.id] = []simQuest{{g.title + ": Medley", []simTask{{text: "Collect 5,000 Red Pollen.", field: "*", need: 200}}}}
	}
	farm, m := newFarm(t, w, hive, 1.25)
	f := &questSim{farmSim: farm, givers: givers, taken: map[string]*simQuest{}, queue: quests, mobs: map[string]time.Time{"Pine Tree": {}}, was: farm.now}
	f.bag = append(f.bag, "Blueberry")
	f.sellSec, f.wild = 6, true
	f.within = func() bool { return f.field() != "" }
	storm := newStorm(t, m, uint64(seed), calm)
	y := putToys(f.sim, m)
	y.rest, f.toys = map[string]time.Time{}, y
	dir := t.TempDir()
	e := newEngine(f, Store{dir})
	storm.e = e
	e.finder, e.finderNow, e.finderTook, e.finderRest = storm.find, true, 60*time.Millisecond, 40*time.Millisecond
	cfg := e.Config()
	cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Pine Tree", 8
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return e, f, dir
}

// superPlay ждёт конца проверки или пока until не ответит «да», потом останавливает.
func superPlay(t *testing.T, e *Engine, f *questSim, most time.Duration, until func(*Super) bool) *Super {
	from := f.Now()
	for e.State().Mode == "run" && f.Now().Sub(from) < most {
		time.Sleep(5 * time.Millisecond)
		if x := e.State().Super; until != nil && x != nil && until(x) {
			break
		}
		f.mu.Lock()
		if p := f.m.path; len(p) > 3000 {
			f.m.path = append(p[:0], p[2000:]...)
		}
		f.mu.Unlock()
	}
	e.Stop()
	e.Wait()
	return e.State().Super
}

func superPrint(t *testing.T, x *Super) {
	t.Logf("%s: проход %d, %d мин", x.End, x.Round, x.Sec/60)
	for _, r := range x.Rows {
		t.Logf("%-5s %-28s %d/%d/%d %s", r.state(), r.Name, r.OK, r.Bad, r.Later, r.Note)
	}
}

// Весь супер-чек. SUPERSEED — какой случай, OUT — куда положить журнал.
func TestSuper(t *testing.T) {
	seed, _ := strconv.Atoi(os.Getenv("SUPERSEED"))
	calm, err := strconv.ParseFloat(os.Getenv("LONGCALM"), 64)
	if err != nil {
		calm = 1
	}
	e, f, dir := superWorld(t, seed, calm)
	was := e.Config()
	if err := e.SuperCheck(SuperSet{Spend: os.Getenv("SPEND") != ""}); err != nil {
		t.Fatal(err)
	}
	x := superPlay(t, e, f, 6*time.Hour, nil)
	if out := os.Getenv("OUT"); out != "" {
		os.MkdirAll(out, 0o755)
		log, _ := os.ReadFile(filepath.Join(dir, "журнал.txt"))
		os.WriteFile(filepath.Join(out, fmt.Sprintf("супер %d.txt", seed)), log, 0o644)
		b, _ := os.ReadFile(e.store.superPath())
		os.WriteFile(filepath.Join(out, "отчёт.json"), b, 0o644)
	}
	superPrint(t, x)
	if st := e.State(); st.Error != "" || x.End != "Проверка закончена" {
		t.Errorf("не дошёл до конца: %q, %q", x.End, st.Error)
	}
	if !reflect.DeepEqual(was, e.Config()) {
		t.Error("проверка поменяла настройки")
	}
	for _, r := range x.Rows {
		if r.state() == "" {
			t.Errorf("%s: очередь так и не дошла", r.Name)
		}
		if r.Bad > 0 && r.Note == "" {
			t.Errorf("%s: нет причины", r.Name)
		}
	}
	for _, id := range []string{"reset", "bag", "speed", "sell", "tokens", "smart", "patterns", "log", "plant", "reap", "field Pine Tree"} {
		if i := slices.IndexFunc(x.Rows, func(r SuperRow) bool { return r.ID == id }); x.Rows[i].OK == 0 {
			t.Errorf("%s: %s", x.Rows[i].Name, x.Rows[i].Note)
		}
	}
	defer f.lock()()
	if len(f.plants) > 0 || x.Pot != nil {
		t.Errorf("плантер остался на поле: %v, %v", f.plants, x.Pot)
	}
}

// Плантер стоит около минуты, забран недозрелым, и всё это недолго.
func TestSuperPlanter(t *testing.T) {
	e, f, _ := superWorld(t, 2, 1000)
	from := f.Now()
	if err := e.SuperCheck(SuperSet{Groups: []string{"planters"}}); err != nil {
		t.Fatal(err)
	}
	x := superPlay(t, e, f, time.Hour, nil)
	superPrint(t, x)
	if took := f.Now().Sub(from); took > 8*time.Minute {
		t.Errorf("плантер проверял %v", took)
	}
	for _, r := range x.Rows {
		if r.ID != "nectar" && r.state() != "ok" {
			t.Errorf("%s: %s", r.Name, r.Note)
		}
	}
	for _, s := range e.planters().Slots {
		if !s.free() {
			t.Errorf("место осталось занятым: %v", s)
		}
	}
	if !strings.Contains(strings.Join(f.farmSim.log, "\n"), "собрал") {
		t.Errorf("в игре плантер не собран: %q", f.farmSim.log)
	}
}

// Остановка посреди дела не теряет отчёт, а сломанное показано сломанным.
func TestSuperStop(t *testing.T) {
	e, f, _ := superWorld(t, 1, 1000)
	f.within = func() bool { return f.field() != "" && f.field() != "Dandelion" } // на Dandelion пыльца не идёт
	if err := e.SuperCheck(SuperSet{Groups: []string{"fields"}, Min: -1}); err != nil {
		t.Fatal(err)
	}
	x := superPlay(t, e, f, 5*time.Hour, func(x *Super) bool {
		i := slices.IndexFunc(x.Rows, func(r SuperRow) bool { return r.ID == "field Dandelion" })
		return x.Rows[i].state() != ""
	})
	superPrint(t, x)
	disk := e.store.super()
	if disk == nil || disk.End != "Остановлена раньше" || len(disk.Rows) != len(fieldNames) {
		t.Fatalf("на диске не то: %+v", disk)
	}
	for _, r := range disk.Rows {
		if r.Name != "Dandelion" {
			continue
		}
		if r.state() != "bad" || !r.Shot {
			t.Errorf("Dandelion: %+v", r)
		}
		if _, err := os.Stat(e.store.superShot(r.ID)); err != nil {
			t.Error(err)
		}
	}
	if e.State().Mode != "idle" || e.proofs != nil || e.examFor != 0 {
		t.Error("после остановки осталось лишнее")
	}
}

// «Допроверить остальное» берёт готовое из прошлого отчёта и ходит только туда, где ещё не вышло.
func TestSuperRest(t *testing.T) {
	e, f, _ := superWorld(t, 1, 1000)
	old := Super{Rows: superRows(SuperSet{Groups: []string{"fields"}}, e.Config())}
	for i := range old.Rows {
		if r := &old.Rows[i]; r.Name != "Sunflower" {
			r.OK, r.Note = 1, "раньше"
		} else {
			r.Bad = 1
		}
	}
	if err := save(e.store.superPath(), old); err != nil {
		t.Fatal(err)
	}
	if err := e.SuperCheck(SuperSet{Groups: []string{"fields"}, Rest: true}); err != nil {
		t.Fatal(err)
	}
	x := superPlay(t, e, f, time.Hour, nil)
	superPrint(t, x)
	if x.Sec > 15*60 {
		t.Error("проверял всё заново")
	}
	for _, r := range x.Rows {
		if r.state() != "ok" || (r.Note == "раньше") != (r.Name != "Sunflower") {
			t.Errorf("%+v", r)
		}
	}
}

// Поворот камеры съедал паузу между нажатием и отпусканием пробела, и персонаж не прыгал.
func TestJumpHeld(t *testing.T) {
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	n := &natroWalk{e: e, at: s.Now()}
	if err := n.tap(KeyRight, 2); err != nil {
		t.Fatal(err)
	}
	if err := n.key(KeySpace, true); err != nil {
		t.Fatal(err)
	}
	from := s.Now()
	if err := n.wait(100); err != nil {
		t.Fatal(err)
	}
	if err := n.key(KeySpace, false); err != nil {
		t.Fatal(err)
	}
	if held := s.Now().Sub(from); held < natroTap {
		t.Errorf("пробел держал всего %v", held)
	}
}
