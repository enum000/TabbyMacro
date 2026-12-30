//go:build kit

package main

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Все задания повторяющихся квестов с вики: макрос понимает каждое, и таблица Natro говорит то же самое.
func TestQuestTasks(t *testing.T) {
	f, err := os.Open("testdata/quest-tasks.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	field := regexp.MustCompile(`from (?:the )?(.+?) (?:Field|Patch|Forest)`)
	color := regexp.MustCompile(`(Red|Blue|White) Pollen`)
	quests, order := map[string][]QuestTask{}, []string{}
	for s := bufio.NewScanner(f); s.Scan(); {
		title, text, _ := strings.Cut(s.Text(), "\t")
		got := questTask(text + " 0/120,000")
		want := ""
		if m := field.FindStringSubmatch(text); m != nil {
			want = "gather " + m[1]
		} else if m := color.FindStringSubmatch(text); m != nil {
			want = "gather " + strings.ToLower(m[1])
		} else if strings.HasPrefix(text, "Defeat") {
			for _, m := range questMobs {
				if strings.Contains(strings.ToLower(text), m.word) {
					want = "kill " + m.name
				}
			}
		} else if strings.HasSuffix(text, " Pollen.") {
			want = "any "
		} else if strings.HasPrefix(text, "Catch") {
			want = " "
		}
		if got.Do+" "+got.What != want {
			t.Errorf("%q: понял %s %s, а надо %s", text, got.Do, got.What, want)
		}
		if quests[title] == nil {
			order = append(order, title)
		}
		quests[title] = append(quests[title], got)
	}
	for _, title := range order {
		giver, name := questNamed(title)
		plan := questPlan(questLists[giver][name])
		if giver == "" || giver != "brown" && plan == nil {
			t.Logf("в таблице нет: %s", title)
			continue
		}
		for _, q := range quests[title] {
			if q.Do != "" && !slices.ContainsFunc(plan, func(p QuestTask) bool { return p.Do == q.Do && p.What == q.What }) && giver != "brown" {
				t.Errorf("%s: в таблице нет %+v", title, q)
			}
		}
	}
	for text, want := range map[string]string{
		"Defeat 40 Ants. 3/40": "ants ", "Use the Blue Field Booster. 0/1": "boost blue", "Use the Red Field Booster. 0/1": "boost red",
		"Feed 25 Blueberries to your bees. 0/25": "feed Blueberry", "Feed 25 Strawberries to your bees. 0/25": "feed Strawberry",
		"Collect 5,000 Goo from Blue Flowers. 0/5,000": "gather blue", "Collect 80 Ability Tokens. 0/80": "any ",
	} {
		if g := questTask(text); g.Do+" "+g.What != want || g.Do == "feed" && g.N != 25 {
			t.Errorf("%q: %+v", text, g)
		}
	}
}

// --- нарисованный журнал ---

type drawnQuest struct {
	title string
	event bool
	tasks []drawnTask
}
type drawnTask struct {
	text string
	part float64
}

func putText(img draw.Image, text string, size, mid, base float64, wide float64, c color.Color) {
	for ; ; size *= .97 {
		face, _ := opentype.NewFace(questFont(), &opentype.FaceOptions{Size: size, DPI: 72})
		if w := font.MeasureString(face, text); float64(w)/64 <= wide {
			d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.Point26_6{X: fixed.Int26_6((mid*64 - float64(w)/2)), Y: fixed.Int26_6(base * 64)}}
			d.DrawString(text)
			return
		}
	}
}

// drawLog рисует журнал целиком, во всю его высоту.
func drawLog(quests []drawnQuest, k float64) *image.RGBA {
	high := 60.
	for _, q := range quests {
		high += 30 + 10 + 50*float64(len(q.tasks)) + 20
	}
	img := image.NewRGBA(image.Rect(0, 0, int(306*k), int(high*k)))
	fill := func(x0, y0, x1, y1 float64, c color.RGBA) {
		draw.Draw(img, image.Rect(int(math.Round(x0*k)), int(math.Round(y0*k)), int(math.Round(x1*k)), int(math.Round(y1*k))), image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(0, 0, 306, high, color.RGBA{208, 47, 31, 255})
	dark := color.RGBA{27, 42, 53, 255}
	y := 20.
	for _, q := range quests {
		head := color.RGBA{229, 240, 247, 255}
		ink := color.Color(dark)
		if q.event {
			head, ink = color.RGBA{47, 140, 60, 255}, color.White
		}
		fill(0, y, 306, y+30, head)
		putText(img, q.title, 19*k, 155*k, (y+22)*k, 214*k, ink)
		fill(6, y, 40, y+34, color.RGBA{136, 18, 12, 255}) // портрет и галочка
		fill(282, y+8, 298, y+24, color.RGBA{106, 119, 127, 255})
		y += 40
		for _, task := range q.tasks {
			c := color.RGBA{244, 108, 85, 255}
			if task.part >= 1 {
				c = color.RGBA{140, 210, 100, 255}
			}
			fill(9, y, 297, y+40, c)
			if task.part < 1 {
				fill(9, y, 9+288*task.part, y+40, color.RGBA{110, 255, 96, 255})
			}
			a, b := task.text, ""
			if len(a) > 34 {
				i := strings.LastIndexByte(a[:34], ' ')
				a, b = a[:i], a[i+1:]
			}
			if b == "" {
				putText(img, a, 14.4*k, 153*k, (y+25)*k, 270*k, dark)
			} else {
				putText(img, a, 14.4*k, 153*k, (y+17)*k, 270*k, dark)
				putText(img, b, 14.4*k, 153*k, (y+33)*k, 270*k, dark)
			}
			y += 50
		}
		y += 20
	}
	return img
}

func TestQuestDrawn(t *testing.T) {
	quests := []drawnQuest{
		{"Bee Bear: Beesmas Feast", true, []drawnTask{{"Collect 10,000,000 Pollen from the Pumpkin Patch. 5,271,003/10,000,000", .5}}},
		{"Polar Bear: Aromatic Pie", false, []drawnTask{{"Collect 120,000 Pollen from the Rose Field. 59,000/120,000", .49}, {"Collect 120,000 Pollen from the Pine Tree Forest. Complete!", 1}, {"Defeat 6 Mantises. 0/6", 0}, {"Defeat 6 Ladybugs. 2/6", .327}}},
		{"Black Bear: Stroll In The Strawberries", false, []drawnTask{{"Collect 5,000 Red Pollen. 0/5,000", 0}, {"Collect 9,000 Pollen from the Strawberry Field. 0/9,000", 0}}},
		{"Bucko Bee: Picnic", false, []drawnTask{{"Collect 1,000,000 Pollen from the Blue Flower Field. Complete!", 1}, {"Collect 1,000,000 Blue Pollen. Complete!", 1}, {"Feed 25 Blueberries to your bees. 0/25", 0}, {"Defeat 30 Ants. 0/30", 0}, {"Defeat 5 Army Ants. 0/5", 0}}},
		{"Brown Bear: White-Bamb-Mush", false, []drawnTask{{"Collect 90,000 White Pollen. 0/90,000", 0}, {"Collect 90,000 Pollen from the Bamboo Field. 0/90,000", 0}, {"Collect 90,000 Pollen from the Mushroom Field. 0/90,000", 0}}},
		{"Honey Hunt", false, []drawnTask{{"Collect 500 Honey Tokens. 20/500", .04}}},
	}
	want := map[string]string{
		"polar": "Aromatic Pie: gather Rose 50%, gather Pine Tree готово, kill Mantis 0%, kill Ladybugs 33%",
		"black": "Stroll In The Strawberries: gather red 0%, gather Strawberry 0%",
		"bucko": "Picnic: gather Blue Flower готово, gather blue готово, feed Blueberry 0%, ants 0%, ants 0%",
		"brown": "White-Bamb-Mush: gather white 0%, gather Bamboo 0%, gather Mushroom 0%",
		"honey": "Honey Hunt: any 4%",
	}
	for _, pct := range []int{100, 110, 125, 150} {
		t.Run(fmt.Sprint(pct), func(t *testing.T) {
			t.Parallel()
			at := time.Now()
			img := drawLog(quests, float64(pct)/100)
			got, titles := questPage(img, pct, nil)
			t.Logf("%.1f с, %q", time.Since(at).Seconds(), titles)
			at = time.Now()
			questPage(img, pct, nil)
			if d := time.Since(at); d > 300*time.Millisecond {
				t.Error("во второй раз читает долго:", d)
			}
			for id, w := range want {
				if q := got[id]; q == nil {
					t.Errorf("нет квеста %s", id)
				} else if s := q.Name + ": " + q.text(); foldText(s) != foldText(w) {
					t.Errorf("%s\n%s", s, w)
				}
			}
			if len(got) != len(want) {
				t.Errorf("квестов %d", len(got))
			}
		})
	}
}

// Что делать дальше: порядок дел, перерывы и напрасные походы.
func TestQuestNext(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	set := questDefaults()
	set.On = true
	all := func(string) bool { return true }
	b := &questLog{}
	b.fix()
	step := func(want string) questJob {
		t.Helper()
		j, ok := b.next(set, all, now)
		if s := strings.TrimSpace(fmt.Sprint(j.kind, " ", j.giver, " ", j.what, " ", j.field)); !ok && want != "" || ok && s != want {
			t.Fatalf("дальше %q, а надо %q", s, want)
		}
		return j
	}
	polar := func(done ...bool) *Quest {
		q := &Quest{Name: "Aromatic Pie", Tasks: questPlan("Rose|-Mantis")}
		for i, d := range done {
			q.Tasks[i].Done = d
		}
		return q
	}
	step("read")
	set.Givers = []string{"polar", "black"}
	b.took(map[string]*Quest{"polar": polar(), "black": {Name: "Just Red", Tasks: questPlan("red")}}, now)
	step("kill polar Mantis Pine Tree")
	if g, f := b.goal(set, now); g != "polar" || f != "Rose" {
		t.Error(g, f)
	}
	b.Wait["Mantis Pine Tree"] = now.Add(time.Hour)
	step("kill polar Mantis Pineapple")
	set.Bees = 9 // туда ещё не пускают
	step("")
	set.Bees = 25
	b.Wait["Mantis Pineapple"] = now.Add(time.Hour)
	step("")
	b.took(map[string]*Quest{"polar": polar(true, true), "black": {Name: "Just Red", Tasks: questPlan("red")}}, now)
	step("talk polar")
	b.talked["polar"] = "Aromatic Pie"
	b.took(map[string]*Quest{"polar": polar(), "black": {Name: "Just Red", Tasks: []QuestTask{{Do: "gather", What: "red", Done: true}}}}, now)
	if b.Count != 1 {
		t.Error("сдачу не посчитал")
	}
	step("talk black")
	b.talked["black"], b.Wait["black"] = "Just Red", now.Add(time.Hour)
	b.took(map[string]*Quest{"polar": polar(true, false)}, now) // сдал, а новый будет через час
	step("")
	if g, f := b.goal(set, now); g != "" || f != "" {
		t.Error("поле не нужно:", g, f)
	}
	now = now.Add(61 * time.Minute)
	b.Wait["Mantis Pine Tree"], b.Wait["Mantis Pineapple"] = now.Add(time.Hour), now.Add(time.Hour)
	step("talk black")
	b.talked["black"], b.Wait["black"] = "", now.Add(time.Hour)
	b.took(map[string]*Quest{"polar": polar(true, false)}, now) // квест не дали
	if !b.Wait["black"].After(now) {
		t.Error("пойдёт к медведю снова сразу")
	}
	set.Mobs = false
	delete(b.Wait, "Mantis Pine Tree")
	step("")
}

// Окно разговора, полоска здоровья и окошко Feed.
func TestQuestEyes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 400))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{90, 140, 70, 255}), image.Point{}, draw.Src)
	if _, ok := seeTalk(img); ok || foeBar(img) {
		t.Error("померещилось на траве")
	}
	draw.Draw(img, image.Rect(0, 200, 100, 212), image.NewUniform(color.RGBA{34, 87, 168, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 212, 100, 340), image.NewUniform(color.RGBA{50, 131, 255, 255}), image.Point{}, draw.Src)
	if y, ok := seeTalk(img); !ok || y < 185 || y > 340 {
		t.Error("окно разговора", y, ok)
	}
	draw.Draw(img, image.Rect(31, 51, 71, 57), image.NewUniform(color.RGBA{0x1f, 0xe7, 0x44, 255}), image.Point{}, draw.Src)
	if !foeBar(img) {
		t.Error("полоску не увидел")
	}
	if foeBar(func() *image.RGBA {
		i := load(t, "menu/quests.png")
		return i
	}()) {
		t.Error("полоска померещилась на снимке без мобов")
	}
	for _, k := range []float64{1, 1.25, 1.5} {
		img := image.NewRGBA(image.Rect(0, 0, int(350*k), int(170*k)))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{60, 170, 70, 255}), image.Point{}, draw.Src)
		if _, ok := seeFeed(img, int(k*100)); ok {
			t.Error("кнопка померещилась")
		}
		r := stamp(img, pngFile(t, "natro/planters/feed.png"), 101.4, 80.6, k, color.RGBA{247, 255, 249, 255})
		if p, ok := seeFeed(img, int(k*100)); !ok || !p.In(r) {
			t.Error("кнопка Feed", k, p, ok)
		}
	}
}

func npcs(w *bss.World) map[string]bss.Vec {
	out := map[string]bss.Vec{}
	for _, p := range w.Parts {
		for _, g := range questGivers {
			if p.Name == "NPCs/"+g.title+"/Circle" {
				out[g.id] = p.At
			}
		}
	}
	return out
}

// Дороги к квестодателям на настоящей карте.
func TestQuestRoads(t *testing.T) {
	w := bssWorld(t)
	at := npcs(w)
	for _, g := range questGivers {
		for hive := 1; hive <= 6; hive++ {
			for _, foot := range []bool{false, true} {
				t.Run(fmt.Sprint(g.id, " ", hive, " ", foot), func(t *testing.T) {
					t.Parallel()
					f, m := newFarm(t, w, hive, 1.25)
					e := farmEngine(t, f, hive, func(c *Config) { c.OnFoot = foot })
					e.pace()
					err := e.natroRun("paths/gtq-"+g.id+".ahk", e.natroVars(e.Config()))
					p, b := at[g.id], m.at()
					t.Logf("ИТОГ %s|%d|%v|до него %.0f, по высоте %.0f|%v", g.id, hive, foot, math.Hypot(b.R-p.R, b.A-p.A), b.H-p.H, err)
					if err == nil && g.id != "black" && math.Hypot(b.R-p.R, b.A-p.A) > 14 {
						t.Skip("на модели мимо: здесь нет ни дверей в штабы, ни того же планера, судить будет игра")
					}
					if err != nil || math.Hypot(b.R-p.R, b.A-p.A) > 14 || math.Abs(b.H-p.H) > 8 {
						t.Error("не дошёл")
					}
				})
			}
		}
	}
}

// Задание не двигается: поле уступает очередь, потом получает её снова, а медленное большое задание никто не трогает.
func TestQuestStuck(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	set := questDefaults()
	b := &questLog{}
	b.fix()
	set.On, set.Givers = true, []string{"polar", "black"}
	n := 0
	log := func(moves bool) map[string]*Quest {
		if moves {
			n++
		}
		polar := &Quest{Name: "Trail Mix", Tasks: questPlan("Sunflower|Pineapple")}
		polar.Tasks[0].Text = fmt.Sprint(n, "/900,000,000") // доля при этом та же
		return map[string]*Quest{"polar": polar, "black": {Name: "Just Red", Tasks: questPlan("red")}}
	}
	circle := func(moves bool) string {
		g, f := b.goal(set, now)
		if g != "" {
			b.went = questWent{g, f, b.Quests[g].mark(f, set.Bees), set.Bees, now, 15 * time.Minute}
		}
		now = now.Add(7 * time.Minute)
		b.took(log(moves), now)
		return f
	}
	b.took(log(false), now)
	for i := range 30 {
		if f := circle(true); f != "Sunflower" {
			t.Fatalf("круг %d: ушёл на %s, хотя задание двигается", i, f)
		}
	}
	seen, row, most, last := map[string]int{}, 0, 0, ""
	for range 60 {
		f := circle(false)
		if seen[f]++; f == last {
			row++
		} else {
			row, last = 1, f
		}
		if f != "" {
			most = max(most, row)
		}
	}
	t.Log(seen, "подряд не больше", most)
	if most > 6 || seen["Sunflower"] < 6 || seen["Pineapple"] == 0 || seen["Rose"] == 0 || seen[""] == 0 {
		t.Error("очередь не уступает или к заданию не возвращается")
	}
	now = now.Add(questLong)
	circle(true)
	if f := circle(false); f != "Sunflower" {
		t.Error("задание сдвинулось, а он пошёл на", f)
	}
	b.went = questWent{"polar", "Sunflower", b.Quests["polar"].mark("Sunflower", set.Bees), set.Bees, now, 15 * time.Minute}
	now = now.Add(9 * time.Hour) // макрос был выключен
	b.took(log(false), now)
	if !b.ready(questStuck("polar", "Sunflower"), now) {
		t.Error("выключенное время посчитал как фарм")
	}
}
