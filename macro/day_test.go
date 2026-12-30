//go:build kit

package main

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
)

// TestDay — рабочий день целиком: фарм, плантеры, сбор и квесты вместе, и всё это под «штормом» из TestLong: лаги,
// толчки, люди на дороге, гибели, хозяева у чужих ульев. DAY=сколько часов, DAYSEED=какой случай, DAYOFF=чего не
// включать (planters,collect,quests), LONGCALM и LONGDIES как у TestLong, OUT=куда положить журнал.
func TestDay(t *testing.T) {
	if os.Getenv("BSS_WORLD") == "" {
		t.Skip("нужна карта, см. world/README.md")
	}
	hours, err := strconv.ParseFloat(os.Getenv("DAY"), 64)
	if err != nil {
		hours = 1
	}
	seed, _ := strconv.Atoi(os.Getenv("DAYSEED"))
	calm, err := strconv.ParseFloat(os.Getenv("LONGCALM"), 64)
	if err != nil {
		calm = 1
	}
	off := strings.Split(os.Getenv("DAYOFF"), ",")
	w, hive := bssWorld(t), seed%6+1
	gather := func(field string, need float64) simTask {
		if field == "*" {
			return simTask{text: "Collect 5,000 Red Pollen.", field: field, need: need}
		}
		where := field + " Field"
		if field == "Pineapple" {
			where += " Patch"
		}
		return simTask{text: "Collect 9,000 Pollen from the " + where + ".", field: field, need: need}
	}
	quests := map[string][]simQuest{
		"riley": {{"Riley Bee: Medley", []simTask{gather("Rose", 200), gather("*", 200)}}, {"Riley Bee: Petals", []simTask{gather("Strawberry", 200)}}},
		"bucko": {{"Bucko Bee: Picnic", []simTask{gather("Blue Flower", 200), {text: "Feed 25 Blueberries to your bees.", need: 25}}}, {"Bucko Bee: Bamboo", []simTask{gather("Bamboo", 200)}}},
		"polar": {{"Polar Bear: Prickly Pears", []simTask{gather("Cactus", 200)}}, {"Polar Bear: Mantis Meatballs", []simTask{gather("Pineapple", 100), {text: "Defeat 1 Mantis.", mob: "Pine Tree", need: 1}}}},
	}
	givers := map[string]bss.Vec{}
	for id := range quests {
		probe, pm := newFarm(t, w, hive, 1.25)
		pe := farmEngine(t, probe, hive, func(*Config) {})
		pe.pace()
		if err := pe.natroRun("paths/gtq-"+id+".ahk", pe.natroVars(pe.Config())); err != nil {
			t.Fatal(err)
		}
		givers[id] = pm.at()
		for len(quests[id]) < 60 {
			quests[id] = append(quests[id], quests[id][0], quests[id][1])
		}
	}
	for id, list := range quests { // у каждого квеста свой счёт
		for i := range list {
			list[i].tasks = slices.Clone(list[i].tasks)
		}
		quests[id] = list
	}
	farm, m := newFarm(t, w, hive, 1.25)
	f := &questSim{farmSim: farm, givers: givers, taken: map[string]*simQuest{}, queue: quests, mobs: map[string]time.Time{"Pine Tree": {}}, was: farm.now}
	f.bag = append(f.bag, "Blueberry")
	f.sellSec, f.wild = 6, true
	f.within = func() bool { return f.field() != "" }
	f.rivalPic = load(t, "signs/trade.png")
	f.rival = func() bool { // у чужих ульев стоят хозяева
		for n := 1; n <= 6; n++ {
			if h, _ := w.Place("hive", fmt.Sprint(n)); n != hive && m.b.At.Flat(h.At) < 12 && f.flying.IsZero() {
				return (n+seed)%3 > 0
			}
		}
		return false
	}
	storm := newStorm(t, m, uint64(seed), calm)
	y := putToys(f.sim, m)
	y.rest, f.toys = map[string]time.Time{}, y
	dir := t.TempDir()
	seen := &aheadWatch{Game: f, lines: map[string]bool{}}
	e := newEngine(seen, Store{dir})
	seen.e = e
	storm.e = e
	e.finder, e.finderNow, e.finderTook, e.finderRest = storm.find, true, 60*time.Millisecond, 40*time.Millisecond
	cfg := e.Config()
	cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Pine Tree", 8
	cfg.Planters.On, cfg.Collect.On, cfg.Quests.On = !slices.Contains(off, "planters"), !slices.Contains(off, "collect"), !slices.Contains(off, "quests")
	cfg.Quests.Givers = []string{"polar", "bucko", "riley"}
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	begin, wall := f.Now(), time.Now()
	for e.State().Mode == "run" && f.Now().Sub(begin).Hours() < hours {
		time.Sleep(5 * time.Millisecond)
		f.mu.Lock()
		if len(m.path) > 3000 {
			m.path = append(m.path[:0], m.path[2000:]...)
		}
		f.mu.Unlock()
	}
	e.Stop()
	e.Wait()
	st := e.State()
	defer f.lock()()
	all := f.now.Sub(begin)
	count := map[string]int{}
	for _, l := range slices.Concat(f.farmSim.log, f.diary) {
		word, _, _ := strings.Cut(l, " ")
		count[word]++
	}
	t.Logf("случай %d, улей %d: %.1f ч за %.0f с, кругов %d, ресетов %d, обменов %d, на поле %.0f%%, плантеры и квесты %v, собрал с машин %d, рюкзаков сдал %.1f, потерял %.1f, ошибка %q",
		seed, hive, all.Hours(), time.Since(wall).Seconds(), st.Cycles, f.resets, f.trades, 100*f.onField.Seconds()/all.Seconds(), count, len(y.used), f.sold, f.lost, st.Error)
	t.Logf("«Дальше» сбылось %d раз, не сбылось %d\n%s", seen.good, seen.wrong, strings.Join(seen.misses, "\n"))
	if os.Getenv("TELL") != "" {
		t.Log(strings.Join(slices.Sorted(maps.Keys(seen.lines)), "\n"))
	}
	if seen.wrong*10 > seen.good {
		t.Error("остров обещает не то, что макрос потом делает")
	}
	if out := os.Getenv("OUT"); out != "" {
		log, _ := os.ReadFile(filepath.Join(dir, "журнал.txt"))
		lines := append(strings.Split(strings.TrimSpace(string(log)), "\n"), storm.notes...)
		sortLines(lines)
		os.MkdirAll(out, 0o755)
		os.WriteFile(filepath.Join(out, fmt.Sprintf("%d.txt", seed)), []byte(strings.Join(lines, "\n")), 0o644)
		pics, _ := filepath.Glob(filepath.Join(dir, "*.png"))
		for _, p := range pics {
			b, _ := os.ReadFile(p)
			os.WriteFile(filepath.Join(out, fmt.Sprintf("%d %s", seed, filepath.Base(p))), b, 0o644)
		}
	}
	if st.Error != "" || math.IsNaN(all.Hours()) {
		t.Error(st.Error)
	}
}
