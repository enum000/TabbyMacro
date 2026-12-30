//go:build kit

package main

import (
	"fmt"
	"strings"
	"testing"

	bss "flozmacro/world"
)

// С любого места Pine Tree персонаж приходит в угол, откуда начинается дорога домой. У заднего края поля стоит белая
// стенка: кто шёл вдоль края, останавливался в ней и принимал её за угол.
func TestWorldEdge(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	var back *Route
	for _, r := range realRoads(t) {
		if r.Name == "Pine Tree" && r.Back && r.Hive == 0 {
			back = r
		}
	}
	corner := bss.Vec{R: 174, A: -609, H: 64}
	for _, from := range []bss.Vec{{R: 75, A: -515}, {R: 75, A: -600}, {R: 95, A: -600}, {R: 115, A: -600}, {R: 135, A: -555}, {R: 172, A: -515}, {R: 172, A: -600}} {
		t.Run(fmt.Sprintf("%.0f %.0f", from.R, from.A), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.wild = true
			s.from = s.now
			m := settle(t, s, w, 1)
			e := newEngine(s, Store{t.TempDir()})
			e.pace()
			for range 3 { // сначала дорогу домой надо запомнить
				m.put(corner)
				if err := e.play(back); err != nil {
					t.Fatal(err)
				}
				e.memorize(e.passed[len(e.passed)-1])
			}
			from.H = corner.H
			m.put(from)
			if err := e.play(partRoute(back)); err != nil {
				t.Fatal(err)
			}
			if err := e.squeeze(sides(back.Part, 0), fieldPress); err != nil {
				t.Fatal(err)
			}
			short := m.at().Flat(corner) > 5
			if err := e.edge(back); err != nil {
				t.Fatal(err)
			}
			if at := m.at(); at.Flat(corner) > 5 {
				t.Errorf("пришёл в %.1f", at)
			}
			if again := strings.Contains(e.State().Text, "не тот угол"); again != short {
				t.Errorf("не в углу: %v, пошёл заново: %v", short, again)
			}
		})
	}
}

// Настоящий угол Pine Tree, 27 декабря: камера в нём смотрит в листву и в ствол, а поверх летят вспышки и пчёлы. Отпечатки
// начала дороги там сходятся как попало, и в 0.15.26 макрос почти каждый круг уходил из верного угла.
func TestEdgeLeaves(t *testing.T) {
	oldRoads(t)
	e := remembering(t, "1798409923345")
	back, err := e.store.route("1798409923345")
	if err != nil {
		t.Fatal(err)
	}
	marks := e.edgeMarks(back)
	for i := range 12 {
		if len(marks) > 0 && elsewhere(marks, loadPlate(t, fmt.Sprintf("../home/край-%d", i+1))) {
			t.Errorf("кадр %d: ушёл бы из верного угла", i+1)
		}
	}
}

// На Sunflower в углу видно землю, и там проверка работает: чужое место макрос отличает.
func TestEdgeGround(t *testing.T) {
	oldRoads(t)
	e := remembering(t, "1798403613699")
	back, err := e.store.route("1798403613699")
	if err != nil {
		t.Fatal(err)
	}
	old := e.recall(back.ID)
	for i := range old.marks {
		old.marks[i].good = 2
	}
	marks := e.edgeMarks(back)
	if len(marks) == 0 {
		t.Fatal("нечем проверить угол")
	}
	road := newTrailRoad(back, e.Config().Speed, nil)
	for _, m := range old.marks {
		_, _, far := road.where(m.ms)
		if off := elsewhere(marks, m.p); far < 3 && off || far > 60 && !off {
			t.Errorf("%.0f студов от угла: не тот угол %v", far, off)
		}
	}
}
