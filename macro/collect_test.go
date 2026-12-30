//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Как эти места называются в файле карты.
var collectToys = map[string]string{
	"stockings": "Stockings", "wreath": "Honey Wreath", "feast": "Beesmas Feast", "gingerbread": "Gingerbread House", "snowmachine": "Snow Machine",
	"candles": "Honeyday Candles", "samovar": "Samovar", "lidart": "Onett's Lid Art", "gummybeacon": "Gummy Beacon", "wintermm": "Winter Memory Match",
	"clock": "Wealth Clock", "honeydis": "Honey Dispenser", "treatdis": "Treat Dispenser", "blueberrydis": "Blueberry Dispenser", "strawberrydis": "Strawberry Dispenser",
	"coconutdis": "Coconut Dispenser", "royaljellydis": "Free Royal Jelly Dispenser", "antpass": "Free Ant Pass Dispenser", "robopass": "Free Robo Pass Dispenser",
	"honeystorm": "Honeystorm", "normalmm": "Memory Match", "megamm": "Mega Memory Match", "extrememm": "Extreme Memory Match",
	"blue": "Blue Field Booster", "red": "Red Field Booster", "mountain": "Field Booster",
}

// toys показывает подсказку, когда персонаж стоит на круге какой-нибудь машины, и помнит, у какой нажали E.
type toys struct {
	near string
	free bool // готова к работе
	used []string
	rest map[string]time.Time // если не nil, машина после E отдыхает своё время и снова готова
}

func putToys(s *sim, m *onMap) *toys {
	y := &toys{}
	type spot struct {
		name string
		at   bss.Vec
		r    float64
	}
	var list []spot
	for _, p := range m.w.Parts {
		name, ok := strings.CutPrefix(p.Name, "Toys/")
		if name, ok2 := strings.CutSuffix(name, "/Platform"); ok && ok2 && !strings.Contains(name, "Cannon") && !strings.Contains(name, "Leader") && !strings.Contains(name, "Gate") && !strings.HasPrefix(name, "Honey Bee") {
			list = append(list, spot{name, p.At, p.Size[1] / 2})
		}
	}
	was, spy := false, s.spy
	s.spy = func() {
		if spy != nil {
			spy()
		}
		y.near = ""
		best := 0.0
		for _, p := range list {
			if d := m.b.At.Flat(p.at); d < p.r && math.Abs(m.b.At.H-p.at.H) < 7 && (y.near == "" || d < best) {
				y.near, best = p.name, d
			}
		}
		down := s.down[KeyE]
		free := y.near != "" && !slices.Contains(y.used, y.near)
		if y.rest != nil {
			free = y.near != "" && !s.now.Before(y.rest[y.near])
		}
		if y.near != "" && down && !was {
			if y.used = append(y.used, y.near); y.rest != nil && free {
				for id, name := range collectToys {
					if k, _ := collectKindOf(id); name == y.near {
						y.rest[name] = s.now.Add(k.Every)
					}
				}
			}
			free = false
		}
		was = down
		if y.free, s.pot = free, (time.Time{}); free {
			s.pot = s.now.Add(20 * time.Millisecond)
		}
	}
	return y
}

func collector(t *testing.T, w *bss.World, hive int, foot bool, set func(*Config)) (*sim, *onMap, *Engine, *toys) {
	s := newSim()
	s.from = s.now
	m := settle(t, s, w, hive)
	y := putToys(s, m)
	e := newEngine(s, Store{t.TempDir()})
	cfg := e.Config()
	cfg.Hive, cfg.OnFoot, cfg.Collect.On = hive, foot, true
	if set != nil {
		set(&cfg)
	}
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	e.pace()
	return s, m, e, y
}

// collectSure — дороги, которые на модели карты приходят от любого улья: g — с пушки, f — пешком. Остальные модель не
// проходит: в ней нет лестниц и планер летит грубее, чем в игре. Под модель дороги авторов не правим, поэтому про них тест
// только рассказывает.
var collectSure = map[string]string{
	"stockings": "g", "wreath": "gf", "gingerbread": "gf", "lidart": "g", "honeydis": "gf", "treatdis": "f", "blueberrydis": "f",
	"antpass": "gf", "robopass": "g", "honeystorm": "g", "normalmm": "f", "megamm": "gf", "red": "f",
}

// Каждая дорога сбора на настоящей карте, от каждого улья: приводит ли она на круг своей машины.
func TestCollectRoads(t *testing.T) {
	if os.Getenv("BSS_WORLD") == "" {
		t.Skip("нужна карта, см. world/README.md")
	}
	w := bssWorld(t)
	for _, k := range collectKinds {
		for hive := 1; hive <= 6; hive++ {
			for _, foot := range []bool{false, true} {
				if foot && k.Gun || k.ID == glueID { // дорога к клею кончается у двери, см. TestGummyLair
					continue
				}
				t.Run(fmt.Sprint(k.ID, " ", hive, " ", foot), func(t *testing.T) {
					t.Parallel()
					s, m, e, y := collector(t, w, hive, foot, nil)
					err := e.natroRun(k.road(), e.natroVars(e.Config()))
					e.sleep(300 * time.Millisecond)
					s.mu.Lock()
					near := y.near
					s.mu.Unlock()
					at := m.at()
					var want bss.Vec
					for _, p := range w.Parts {
						if p.Name == "Toys/"+collectToys[k.ID]+"/Platform" {
							want = p.At
						}
					}
					t.Logf("ПРИШЁЛ %s %.0f %.0f %.0f", k.ID, at.R-want.R, at.A-want.A, at.H-want.H)
					how := "сразу"
					if near == "" && err == nil && !k.dear {
						h, _ := e.collectSearch()
						s.mu.Lock()
						near, how = y.near, fmt.Sprint("искал ", h != noHint)
						at = bss.Vec{R: m.b.At.R, A: m.b.At.A, H: m.b.At.H}
						s.mu.Unlock()
					}
					t.Logf("ИТОГ %s|%d|%v|%s|%s|мимо %.0f %.0f %.0f|%.0f с|%v", k.ID, hive, foot, near, how, at.R-want.R, at.A-want.A, at.H-want.H, s.now.Sub(s.from).Seconds(), err)
					if near != collectToys[k.ID] {
						if strings.Contains(collectSure[k.ID], map[bool]string{false: "g", true: "f"}[foot]) {
							t.Errorf("не дошёл")
						} else {
							t.Log("на модели не дошёл, в игре не проверено")
						}
					}
					if os.Getenv("TELL") != "" {
						m.tell(t)
					}
				})
			}
		}
	}
}

// Сроки: взял, рано, не дошёл, бустеры по очереди.
func TestCollectTimes(t *testing.T) {
	s := newSim()
	dir := t.TempDir()
	e := newEngine(s, Store{dir})
	cfg := e.Config()
	if _, ok := e.collectDue(cfg, s.Now()); ok || cfg.Collect.On {
		t.Fatal("сбор должен быть выключен, пока его не включили")
	}
	cfg.Collect.On = true
	first, ok := e.collectDue(cfg, s.Now())
	if !ok || first.ID != "stockings" {
		t.Fatal(first.ID, ok)
	}
	e.collectDone(first, collectGot)
	if k, _ := e.collectDue(cfg, s.Now()); k.ID != "feast" { // венок ждёт полного рюкзака
		t.Fatal(k.ID)
	}
	next := func() time.Duration { return e.State().Collect[first.ID].Next.Sub(s.Now()) }
	if next() != time.Hour+collectSpare {
		t.Error(next())
	}
	for i, want := range []time.Duration{0, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 4 * time.Hour} {
		if e.collectDone(first, collectMiss); next() != want {
			t.Error(i, next(), want)
		}
	}
	for i, want := range []time.Duration{15 * time.Minute, 30 * time.Minute, 45 * time.Minute, time.Hour, time.Hour} {
		if e.collectDone(first, collectEarly); next() != want {
			t.Error(i, next(), want)
		}
	}
	if got := newEngine(s, Store{dir}).State().Collect; !got[first.ID].Next.Equal(e.State().Collect[first.ID].Next) {
		t.Error("после перезапуска время забыто")
	}
	e.CollectAll()
	if next() > 0 {
		t.Error("«Проверить всё сейчас» не сработало")
	}

	for id := range cfg.Collect.Items {
		cfg.Collect.Items[id] = collectGroup(id) == "boost"
	}
	var order []string
	for range 12 {
		if k, ok := e.collectDue(cfg, s.Now()); ok {
			order = append(order, fmt.Sprint(k.ID, " ", s.Now().Sub(s.from).Minutes()))
			e.collectDone(k, collectGot)
		}
		s.now = s.now.Add(5 * time.Minute)
	}
	if len(order) != 4 || !strings.HasPrefix(order[0], "blue") || !strings.HasPrefix(order[1], "red") || !strings.HasPrefix(order[2], "mountain") {
		t.Error(order)
	}
}

func collectGroup(id string) string { k, _ := collectKindOf(id); return k.Group }

func TestBoostRoute(t *testing.T) {
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	cfg := e.Config()
	cfg.Collect.On, cfg.Field = true, "Pine Tree"
	at := func(boost, field string) string {
		cfg.Collect.Boost = boost
		e.boost = boostOn{field, s.Now().Add(boostGap)}
		if r := e.boostRoute(cfg); r != nil {
			return r.Name
		}
		return ""
	}
	if at("mine", "Pine Tree") != "Pine Tree" || at("mine", "Bamboo") != "" || at("any", "Bamboo") != "Bamboo" || at("stay", "Pine Tree") != "" {
		t.Error("поле после бустера выбрано не так")
	}
	at("any", "Bamboo")
	s.now = s.now.Add(14 * time.Minute)
	if e.boostRoute(cfg) != nil {
		t.Error("усиление почти кончилось")
	}
}

// Целый круг на карте: сбор между сдачей и полем, потом обычный фарм. Каждая машина нажата один раз.
func TestCollectCircle(t *testing.T) {
	if os.Getenv("BSS_WORLD") == "" {
		t.Skip("нужна карта, см. world/README.md")
	}
	w := bssWorld(t)
	want := []string{"stockings", "wreath", "gingerbread", "honeydis", "antpass", "honeystorm"}
	s, m, e, y := collector(t, w, 5, false, func(c *Config) {
		for id := range c.Collect.Items {
			c.Collect.Items[id] = false
		}
		for _, id := range want {
			c.Collect.Items[id] = true
		}
		c.Field, c.MaxMin, c.Learn = "Pine Tree", 2, "off"
	})
	s.sellSec = 5
	p, _ := w.Place("field", "Pine Tree")
	s.within = func() bool {
		return m.b.At.R > p.Box[0]-6 && m.b.At.R < p.Box[2]+6 && m.b.At.A > p.Box[1]-6 && m.b.At.A < p.Box[3]+6 && math.Abs(m.b.At.H-p.At.H) < 12
	}
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
	t.Logf("%v, ресетов %d, ошибка %q\n%v", y.used, s.resets, st.Error, strings.Join(st.Log, "\n"))
	for _, id := range want {
		n := 0
		for _, u := range y.used {
			n += btoi(u == collectToys[id])
		}
		if n != 1 || st.Collect[id].Got != 1 {
			t.Errorf("%s: нажал %d раз, записано %d", id, n, st.Collect[id].Got)
		}
	}
	if st.Cycles < 2 || st.Error != "" {
		t.Error("после сбора не фармит")
	}
}

// dropSim помнит, что вытащили из инвентаря на середину окна.
type dropSim struct {
	*farmSim
	dropped []string
}

func (d *dropSim) Send(k Key, down bool) {
	if k == MouseL && !down && d.drag != "" && d.mouse.In(image.Rect(540, 260, 740, 460)) {
		d.dropped = append(d.dropped, d.drag)
	}
	d.farmSim.Send(k, down)
}

// Клей: gumdrop вытаскивается из инвентаря, инвентарь закрывается, а без gumdrops макрос просто уходит.
func TestGummyLair(t *testing.T) {
	w := bssWorld(t)
	for _, k := range []float64{1.25, 1} {
		for _, has := range []bool{true, false} {
			f, _ := newFarm(t, w, 6, k)
			d := &dropSim{farmSim: f}
			if !has {
				f.bag = slices.DeleteFunc(f.bag, func(id string) bool { return id == "Gumdrops" })
			}
			e := newEngine(d, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Hive, cfg.Learn = 6, "off"
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			ok, err := e.gummyLair(e.Config())
			if err != nil || ok != has || f.open || has != (len(d.dropped) == 1 && d.dropped[0] == "Gumdrops") {
				t.Errorf("%.2f, есть %v: вошёл %v, вытащил %v, инвентарь открыт %v, %v", k, has, ok, d.dropped, f.open, err)
			}
		}
	}
}

// Настоящий снимок из игры: Gumdrops третьей строкой. Список стоит, даже когда мир под ним и за ним движется.
func TestRealGumdrops(t *testing.T) {
	img := pngAt(t, "testdata/inventory-gumdrops.png")
	p := inkOf(img, img.Rect, true)
	small := p.less(wordLess)
	at, _, like, ok := seePlanter(p, small, "Gumdrops", nameSizes(125))
	if !ok || !image.Pt(260, 610-187).In(at.Inset(-4)) {
		t.Errorf("Gumdrops: %v, %.2f, %v", at, like, ok)
	}
	for _, id := range []string{"Blueberry", "Strawberry", "PaperPlanter", "TicketPlanter"} {
		if at, _, like, ok := seePlanter(p, small, id, nameSizes(125)); ok {
			t.Errorf("%s здесь нет, а нашёл: %v, %.2f", id, at, like)
		}
	}

	world := image.NewRGBA(img.Rect)
	draw.Draw(world, world.Rect, img, image.Point{}, draw.Src)
	draw.Draw(world, image.Rect(0, 1030, 382, 1164), image.NewUniform(color.RGBA{0, 255, 130, 255}), image.Point{}, draw.Src)
	if !sameBag(img, world) {
		t.Error("список стоит, а кажется, что едет: под ним двигался мир")
	}
	for _, dy := range []int{3, 20, 56, 113, 150} {
		moved := image.NewRGBA(img.Rect)
		draw.Draw(moved, moved.Rect, img, image.Point{}, draw.Src)
		draw.Draw(moved, image.Rect(0, 175, 382, 1028-dy), img, image.Pt(0, 175+dy), draw.Src)
		if sameBag(img, moved) {
			t.Errorf("список сдвинулся на %d, а кажется, что стоит", dy)
		}
	}
}

// Остановка в полёте не промах: в следующий раз макрос снова летит. А когда дорога и правда подвела, идёт пешком.
func TestCollectStopped(t *testing.T) {
	w := bssWorld(t)
	k, _ := collectKindOf("clock")
	s, _, e, _ := collector(t, w, 6, false, nil)
	e.stop = make(chan struct{})
	halt, spy, done := s.now.Add(6*time.Second), s.spy, false
	s.spy = func() {
		spy()
		if !done && s.now.After(halt) {
			done = true
			close(e.stop)
		}
	}
	if _, err := e.collectTrip(e.Config(), k); err == nil || errandFault(err) {
		t.Fatal("макрос не остановился в дороге:", err)
	}
	if m := e.State().Collect[k.ID]; m.Misses != 0 {
		t.Errorf("остановка посчитана промахом: %+v", m)
	}
	if e.collectFell(k, errLost); e.State().Collect[k.ID].Misses != 1 {
		t.Error("настоящий промах не посчитан")
	}
}
