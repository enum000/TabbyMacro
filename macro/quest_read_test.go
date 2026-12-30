//go:build kit

package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Настоящий журнал с крупным интерфейсом: праздничные квесты макрос не ведёт, но текст заданий читает верно.
func TestQuestLogReal(t *testing.T) {
	img := load(t, "menu/quests.png")
	groups := questGroups(img, 125)
	want := [][]struct {
		text, do, what string
		done           bool
	}{
		{{"Grow 50 Bamboo Shoots. 0/50", "", "", false}, {"Collect 10 Blue Extracts from Bamboo Shoots. 0/10", "any", "", false},
			{"Discover the \"Explosively Cool\" Hive Combo. 0/1", "", "", false}, {"Discover the \"Blue Team Go!\" Hive Combo. 0/1", "", "", false}},
		{{"Collect 10,000,000 Pollen from the Pumpkin Patch. 5,271,003/10,000,000", "gather", "Pumpkin", false}, {"Collect 2 Hours of Satisfying Nectar. (0%)", "any", "", false},
			{"Pop 10 Puffshrooms in the Pumpkin Patch. 0/10", "", "", false}, {"Pop 10 Puffshrooms in the Strawberry Field. 0/10", "", "", false},
			{"Pop 1 Rare Puffshroom. Complete!", "", "", true}, {"Collect 500 Sunflower Seeds. Complete!", "any", "", true}, {"Collect 10 Gingerbread Bears. Complete!", "any", "", true}},
		{{"Defeat 5 Spiders. 3/5", "kill", "Spider", false}, {"Defeat 5 Vicious Bees. 1/5", "", "", false}},
	}
	if len(groups) != len(want) {
		t.Fatalf("квестов %d", len(groups))
	}
	for i, g := range groups {
		if len(g) != len(want[i]) {
			t.Fatalf("квест %d: заданий %d", i, len(g))
		}
		for j, p := range g {
			w := want[i][j]
			text, cost := questText(img, p.r.Inset(2), false, questTaskSize*1.25, .16)
			got := questTask(text)
			t.Logf("%.2f %.2f %q", cost, p.part, text)
			if d := nearText(text, w.text); d > .13 || got.Do != w.do || got.What != w.what || (p.kind == boxDone) != w.done {
				t.Errorf("%q: ошибок %.2f, понял %s %s", w.text, d, got.Do, got.What)
			}
		}
	}
	if p := groups[1][0].part; p < .5 || p > .55 {
		t.Errorf("закрашено %.2f, а сделано 0,527", p)
	}
	if got, titles := questPage(img, 125, nil); len(got) != 0 || len(titles) != 0 {
		t.Error(titles)
	}
}

// Обычные квесты на снимке из игры: у названия слева портрет, справа галочка.
func TestQuestLogLight(t *testing.T) {
	all := load(t, "menu/quests-light.png")
	img := all.SubImage(image.Rect(0, 187, 382, 1351)).(*image.RGBA)
	got, titles := questPage(img, 125, nil)
	t.Logf("%q", titles)
	if len(titles) != 2 || nearText(titles[0], "Riley Bee: Rampage") > .1 || nearText(titles[1], "Sticker-Seeker: Rank 1") > .15 {
		t.Error("названия")
	}
	q := got["riley"]
	if len(got) != 1 || q == nil || q.Name != "Rampage" {
		t.Fatalf("%+v", got)
	}
	if s := q.text(); s != "any 0%, kill Ladybugs готово, ants готово" {
		t.Error(s)
	}
}

func TestQuestCrops(t *testing.T) {
	dir := os.Getenv("NATRO")
	if dir == "" {
		t.Skip("нужна папка nm_image_assets")
	}
	read := func(name string) (string, float64) {
		f, err := os.Open(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(name, err)
		}
		defer f.Close()
		src, _ := png.Decode(f)
		b := src.Bounds()
		img := image.NewRGBA(image.Rect(0, 0, b.Dx()+20, b.Dy()+16))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{229, 240, 247, 255}), image.Point{}, draw.Src)
		draw.Draw(img, b.Sub(b.Min).Add(image.Pt(10, 8)), src, b.Min, draw.Src)
		return questText(img, img.Bounds(), false, questTitleSize, .4)
	}
	for file, id := range map[string]string{"polar_bear": "polar", "polar_bear2": "polar", "polar_bear3": "polar", "black_bear": "black", "black_bear2": "black", "black_bear3": "black", "black_bear4": "black", "black_bear5": "black", "black_bear6": "black", "brown_bear1": "brown", "brown_bear2": "brown", "brown_bear3": "brown", "brown_bear4": "brown", "brown_bear5": "brown", "bucko": "bucko", "riley": "riley", "honeyhunt": "honey"} {
		s, c := read(file)
		if g, _ := questNamed(s); g != id {
			t.Errorf("%s: прочёл %q %.2f", file, s, c)
		}
	}
	titles := map[string]string{"polar": "Polar Bear", "black": "Black Bear", "bucko": "Bucko Bee", "riley": "Riley Bee"}
	for id, list := range questLists {
		for name := range list {
			s, c := read(strings.ToLower(strings.TrimSuffix(name, " Bug Bar")))
			// часть картинок обрезана по краям: в прочитанном должно быть то, что от названия осталось
			if _, got := questNamed(titles[id] + ": " + s); got != name && nearText(name, s) > .15 {
				t.Errorf("%s %s: прочёл %q %.2f, узнал %q", id, name, s, c, got)
			}
		}
	}
}
