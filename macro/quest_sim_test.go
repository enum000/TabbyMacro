//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
)

// questSim — игра с журналом, квестодателями, мобами и кормлением.
type questSim struct {
	*farmSim
	log    bool // журнал открыт
	roll   int
	givers map[string]bss.Vec
	taken  map[string]*simQuest
	queue  map[string][]simQuest
	page   *image.RGBA
	talk   int // сколько ещё щёлкать в разговоре
	then   func()
	mobs   map[string]time.Time // когда появится на поле
	fight  time.Time
	was    time.Time
	ask    bool // спрашивает, сколько скормить
	typed  string
	diary  []string
}

type simQuest struct {
	title string
	tasks []simTask
}
type simTask struct {
	text  string
	field string // где копится, * — на любом поле
	mob   string
	need  float64
	have  float64
}

func (q *simQuest) done() bool {
	for _, t := range q.tasks {
		if t.have < t.need {
			return false
		}
	}
	return true
}

func (f *questSim) giver() string {
	for id, p := range f.givers {
		if f.m.b.At.Flat(p) < 12 && math.Abs(f.m.b.At.H-p.H) < 8 && !f.m.b.Air {
			return id
		}
	}
	return ""
}

func (f *questSim) icon(x float64) image.Point { return image.Pt(f.px(x), f.px(125)) }

// live: время идёт, пыльца копится, мобы гибнут.
func (f *questSim) live() {
	d := f.now.Sub(f.was).Seconds()
	f.was = f.now
	name := f.field()
	if name == "" || !f.dead.IsZero() {
		f.fight = time.Time{}
		return
	}
	for _, q := range f.taken {
		for i := range q.tasks {
			if t := &q.tasks[i]; (t.field == name || t.field == "*") && t.have < t.need {
				t.have, f.page = min(t.need, t.have+d), nil
			}
		}
	}
	if at, ok := f.mobs[name]; ok && f.now.After(at) {
		if f.fight.IsZero() {
			f.fight = f.now
		} else if f.now.Sub(f.fight) > 6*time.Second {
			f.fight, f.mobs[name] = time.Time{}, f.now.Add(20*time.Minute)
			f.diary = append(f.diary, "убил на "+name)
			for _, q := range f.taken {
				for i := range q.tasks {
					if t := &q.tasks[i]; t.mob == name && t.have < t.need {
						t.have, f.page = t.have+1, nil
					}
				}
			}
		}
	}
}

func (f *questSim) sheet() *image.RGBA {
	if f.page == nil {
		list := []drawnQuest{{"Bee Bear: Beesmas Feast", true, []drawnTask{{"Collect 10 Gingerbread Bears. 1/10", .1}}}}
		for _, id := range []string{"black", "bucko", "polar", "riley"} {
			if q := f.taken[id]; q != nil {
				d := drawnQuest{title: q.title}
				for _, t := range q.tasks {
					end := fmt.Sprintf(" %.0f/%.0f", t.have, t.need)
					if t.have >= t.need {
						end = " Complete!"
					}
					d.tasks = append(d.tasks, drawnTask{t.text + end, t.have / t.need})
				}
				list = append(list, d)
			}
		}
		list = append(list, drawnQuest{"Bee Bear: Snow Machine", true, []drawnTask{{"Collect 10 Snowflakes. 1/10", .1}, {"Collect 10 Honey Suckles. 1/10", .1}, {"Collect 10 Gingerbread Bears. 1/10", .1}, {"Collect 10 Snowflakes. 1/10", .1}, {"Collect 10 Snowflakes. 1/10", .1}, {"Collect 10 Snowflakes. 1/10", .1}, {"Collect 10 Snowflakes. 1/10", .1}}})
		f.page = drawLog(list, f.k)
	}
	return f.page
}

func (f *questSim) Wheel(n int) {
	if f.log && f.mouse.In(image.Rect(0, f.px(150), f.px(306), 720)) {
		defer f.lock()()
		f.roll = max(0, min(f.sheet().Rect.Dy()-(720-f.px(150)), f.roll-n*f.px(60)))
		return
	}
	f.farmSim.Wheel(n)
}

func (f *questSim) feedAt() image.Point { return image.Pt(691-f.px(150), 331) }

func (f *questSim) Send(k Key, d bool) {
	f.mu.Lock()
	near := func(p image.Point) bool { return f.mouse.Sub(p).In(image.Rect(-25, -25, 25, 25)) }
	if k == MouseL && d {
		switch {
		case near(f.icon(85)):
			f.log, f.open = !f.log, false
		case near(f.icon(30)), near(f.icon(250)):
			f.log = false
		case f.talk > 0 && f.mouse.X > 400 && f.mouse.X < 880 && f.mouse.Y > 480:
			if f.talk--; f.talk == 0 && f.then != nil {
				f.then()
			}
		case f.ask && near(f.feedAt()):
			f.ask = false
			n := 0.
			fmt.Sscan(f.typed, &n)
			f.diary = append(f.diary, "скормил "+f.typed)
			for _, q := range f.taken {
				for i := range q.tasks {
					if t := &q.tasks[i]; t.field == "" && t.mob == "" {
						t.have, f.page = min(t.need, t.have+n), nil
					}
				}
			}
		}
	}
	if k == MouseL && !d && f.drag == "Blueberry" && f.mouse.In(image.Rect(540, 200, 740, 400)) {
		f.ask, f.typed = true, ""
	}
	if d && f.ask && len(k) == 1 && k[0] >= '0' && k[0] <= '9' {
		f.typed += string(k)
	}
	if id := f.giver(); k == KeyE && d && id != "" && f.talk == 0 {
		q := f.taken[id]
		f.talk, f.then = 5, nil
		switch {
		case q != nil && q.done():
			f.then = func() { f.diary = append(f.diary, "сдал "+q.title); delete(f.taken, id); f.page = nil }
		case q == nil && len(f.queue[id]) > 0:
			f.then = func() {
				n := f.queue[id][0]
				f.queue[id], f.page = f.queue[id][1:], nil
				f.taken[id] = &n
				f.diary = append(f.diary, "взял "+n.title)
			}
		}
	}
	f.mu.Unlock()
	f.farmSim.Send(k, d)
}

func (f *questSim) Capture(r image.Rectangle) (*image.RGBA, error) {
	f.mu.Lock()
	f.live()
	id := f.giver()
	f.mu.Unlock()
	img, err := f.farmSim.Capture(r)
	if err != nil {
		return nil, err
	}
	defer f.lock()()
	fill := func(b image.Rectangle, c color.RGBA) {
		draw.Draw(img, b.Intersect(r), image.NewUniform(c), image.Point{}, draw.Src)
	}
	if id != "" && f.talk == 0 { // подсказка у квестодателя
		fill(image.Rect(461, 78, 820, 150), color.RGBA{60, 120, 230, 255})
		for x := 461; x < 820; x += 34 {
			fill(image.Rect(x, 111, x+9, 126), color.RGBA{255, 255, 255, 255})
		}
	}
	if !f.log {
		c := f.icon(85)
		fill(image.Rect(c.X-f.px(22), c.Y-f.px(22), c.X+f.px(22), c.Y+f.px(22)), color.RGBA{190, 215, 215, 255})
	} else {
		panel := image.Rect(0, f.px(150), f.px(306), 720)
		draw.Draw(img, panel.Intersect(r), f.sheet(), panel.Intersect(r).Min.Sub(panel.Min).Add(image.Pt(0, f.roll)), draw.Src)
	}
	if f.talk > 0 {
		fill(image.Rect(400, 500, 880, 512), color.RGBA{34, 87, 168, 255})
		fill(image.Rect(400, 512, 880, 640), color.RGBA{50, 131, 255, 255})
	}
	if !f.fight.IsZero() {
		fill(image.Rect(700, 300, 740, 306), color.RGBA{0x1f, 0xe7, 0x44, 255})
	}
	if f.ask {
		p := f.feedAt()
		fill(image.Rect(p.X-f.px(70), p.Y-f.px(18), p.X+f.px(70), p.Y+f.px(18)), color.RGBA{60, 170, 70, 255})
		stamp(img, f.pics["feed"], float64(p.X)-30*f.k, float64(p.Y)-10*f.k, f.k, color.RGBA{247, 255, 249, 255})
	}
	return img, nil
}

// Целые круги с квестами: прочитал журнал, взял квест, пошёл на его поле, побил мобов, покормил, сдал, взял следующий.
func TestQuestCircles(t *testing.T) {
	w := bssWorld(t)
	const hive = 5
	gather := func(field, text string) simTask { return simTask{text: text, field: field, need: 200} }
	for name, c := range map[string]struct {
		id    string
		queue []simQuest
		want  []string
		mobs  bool
	}{
		"поле": {"riley", []simQuest{{"Riley Bee: Medley", []simTask{gather("Bamboo", "Collect 9,000 Pollen from the Bamboo Field."), gather("*", "Collect 5,000 Red Pollen.")}},
			{"Riley Bee: Petals", []simTask{gather("Sunflower", "Collect 9,000 Pollen from the Sunflower Field.")}}},
			[]string{"взял Riley Bee: Medley", "сдал Riley Bee: Medley", "взял Riley Bee: Petals"}, true},
		"моб": {"polar", []simQuest{{"Polar Bear: Mantis Meatballs", []simTask{gather("Pine Tree", "Collect 9,000 Pollen from the Pine Tree Forest."), {text: "Defeat 1 Mantis.", mob: "Pine Tree", need: 1}}}, {"Polar Bear: Prickly Pears", []simTask{gather("Cactus", "Collect 9,000 Pollen from the Cactus Field.")}}},
			[]string{"взял Polar Bear: Mantis Meatballs", "убил на Pine Tree", "сдал Polar Bear: Mantis Meatballs", "взял Polar Bear: Prickly Pears"}, true},
		"кормление": {"bucko", []simQuest{{"Bucko Bee: Picnic", []simTask{gather("Blue Flower", "Collect 9,000 Pollen from the Blue Flower Field."), {text: "Feed 25 Blueberries to your bees.", need: 25}}}, {"Bucko Bee: Bamboo", []simTask{gather("Bamboo", "Collect 9,000 Pollen from the Bamboo Field.")}}},
			[]string{"взял Bucko Bee: Picnic", "скормил 25", "сдал Bucko Bee: Picnic", "взял Bucko Bee: Bamboo"}, true},
		"новых нет": {"riley", nil, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// где на модели кончается дорога, там квестодатель и стоит
			probe, pm := newFarm(t, w, hive, 1.25)
			pe := farmEngine(t, probe, hive, func(*Config) {})
			pe.pace()
			if err := pe.natroRun("paths/gtq-"+c.id+".ahk", pe.natroVars(pe.Config())); err != nil {
				t.Fatal(err)
			}
			farm, m := newFarm(t, w, hive, 1.25)
			f := &questSim{farmSim: farm, givers: map[string]bss.Vec{c.id: pm.at()}, taken: map[string]*simQuest{}, queue: map[string][]simQuest{c.id: c.queue}, mobs: map[string]time.Time{"Pine Tree": {}}, was: farm.now}
			f.bag = append(f.bag, "Blueberry")
			f.sellSec = 5
			f.within = func() bool { return f.field() != "" }
			e := newEngine(f, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Clover", 2
			cfg.Quests.On, cfg.Quests.Givers, cfg.Quests.Min = true, []string{c.id}, 2
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			circles := 5
			if c.queue == nil {
				circles = 3
			}
			_ = m
			at := time.Now()
			st := run(t, f.sim, e, func(x State) bool { return x.Cycles >= circles })
			v := e.QuestView()
			f.mu.Lock()
			defer f.mu.Unlock()
			t.Logf("%s: кругов %d, ресетов %d, %.0f мин игры за %.0f с, %v\n%s", name, st.Cycles, f.resets, f.now.Sub(f.from).Minutes(), time.Since(at).Seconds(), st.Error, strings.Join(f.diary, "\n"))
			left := f.diary
			for _, w := range c.want {
				i := 0
				for ; i < len(left) && left[i] != w; i++ {
				}
				if i == len(left) {
					t.Errorf("нет: %s", w)
					break
				}
				left = left[i+1:]
			}
			if len(c.want) > 1 && strings.HasPrefix(c.want[1], "сдал") && v.Count == 0 {
				t.Error("сданных не посчитал")
			} else {
				t.Logf("%+v", v)
			}
			if st.Cycles < circles {
				t.Error("кругов мало")
			}
			if t.Failed() || os.Getenv("TELL") != "" {
				b, _ := os.ReadFile(filepath.Join(e.store.dir, "журнал.txt"))
				t.Log(string(b))
			}
		})
	}
}
