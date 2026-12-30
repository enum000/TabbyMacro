//go:build kit

package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

// islandCases — остров во всех видах.
func islandCases() []islandView {
	my := myData{roads: map[int]Route{2: {}}, routes: []Route{{Name: "Pine Tree"}, {Name: "Bamboo"}}, hive: 2, inCircle: 1, field: "Pine Tree", backs: map[string]bool{"Pine Tree": true}, eyes: true}
	run := State{Mode: "run", Phase: "macro", Field: "Pine Tree", RunSec: 6180, PerHour: 214.6e9, FieldSec: 633, FieldMax: 1200, LeaveIn: 192, LeaveWhy: "balloon", Bag: .68,
		Next: []string{"сдать мёд и шар", "Wealth Clock", "поле Pine Tree"}}
	with := func(s State, f func(*State)) State { f(&s); return s }
	none := my
	none.hive, none.inCircle, none.field = 0, 0, ""
	return []islandView{
		describe(State{Mode: "idle"}, my, true, ""),
		describe(State{Mode: "idle"}, my, true, "more"),
		describe(State{Mode: "idle"}, my, false, ""),
		describe(State{Mode: "idle"}, none, true, ""),
		describe(run, my, true, ""),
		describe(run, my, true, "more"),
		describe(with(run, func(s *State) { s.Phase, s.Paused = "pause", true }), my, true, ""),
		describe(with(run, func(s *State) {
			s.LeaveIn, s.LeaveWhy, s.Bag, s.Next = 170, "bag", .81, []string{"сдать мёд", "посмотреть журнал квестов"}
		}), my, true, ""),
		describe(with(run, func(s *State) {
			s.FieldMax, s.Selling, s.Bag, s.Next = 0, true, .43, []string{"сдать шар", "Wealth Clock"}
		}), my, true, ""),
		describe(with(run, func(s *State) {
			s.FieldMax, s.Selling, s.Full, s.Honey, s.Balloon, s.BalloonEta, s.Next = 0, true, true, 7, 11.9e9, 130, []string{"собрать плантер на Mountain Top", "поле Pine Tree"}
		}), my, true, ""),
		describe(with(run, func(s *State) {
			s.FieldMax, s.At, s.Act, s.Next = 0, stField, stageAct(stField, false), []string{"фарм 20 мин"}
		}), my, true, ""),
		describe(with(run, func(s *State) {
			s.FieldMax, s.Field, s.Task, s.Act, s.Next = 0, "Rose", "Собираю плантер на Rose", "Ищу его на поле", []string{"Wealth Clock", "поле Pine Tree"}
		}), my, true, ""),
		describe(with(run, func(s *State) {
			s.FieldMax, s.At, s.Hitch, s.Next = 0, stWall, "Обхожу препятствие", []string{"сдать мёд", "поле Rose"}
		}), my, true, ""),
		describe(with(run, func(s *State) { s.FieldMax, s.Homing, s.Next = 0, true, []string{"сдать мёд", "поле Rose"} }), my, true, ""),
		describe(State{Mode: "record", Phase: "you", Step: stField, Field: "Rose", RecSec: 5}, my, true, ""),
		describe(State{Mode: "record", Phase: "you", Step: stWall, Field: "Mountain Top", RecSec: 65, Walls: 2}, my, true, ""),
		describe(State{Mode: "record", Phase: "you", Step: stWall, Field: "Mountain Top", RecSec: 65, Walls: 2, OneWall: true}, my, true, ""),
		describe(State{Mode: "record", Phase: "wait"}, my, true, ""),
		describe(State{Mode: "idle", Last: "recorded", LastName: "Rose", LastBack: true, Whole: true}, my, true, ""),
		describe(State{Mode: "idle", Error: "пыльца на поле «Pine Tree» не прибавляется. Проверь путь кнопкой «Проверить»"}, my, true, ""),
		describe(State{Mode: "idle"}, my, true, "field"),
		describe(State{Mode: "idle"}, my, true, "stages:Pine Tree"),
	}
}

// Подписи не вылезают за кнопки, а кнопки за остров и друг на друга. OUT=файл с картинкой.
func TestIsland(t *testing.T) {
	english.Store(os.Getenv("ENGLISH") != "")
	defer english.Store(false)
	const w, h = 900, 2500
	sheet := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(sheet, sheet.Rect, image.NewUniform(color.RGBA{58, 120, 62, 255}), image.Point{}, draw.Src)
	p, y := newPainter(1), 0
	for n, v := range islandCases() {
		pl := p.layout(v)
		for i, a := range pl.hits {
			if a.x < 0 || a.y < 0 || a.x+a.w > pl.w || a.y+a.h > pl.h || a.x < pl.text.x+pl.text.w && a.y < pl.row {
				t.Errorf("%d: кнопка %q не на месте: %+v, остров %.0fx%.0f", n, a.id, a.box, pl.w, pl.h)
			}
			if a.label != "" && p.width(p.label, a.label)+8 > a.w {
				t.Errorf("%d: подпись %q шире кнопки", n, a.label)
			}
			for _, b := range pl.hits[:i] {
				if a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h {
					t.Errorf("%d: кнопки %q и %q друг на друге", n, a.id, b.id)
				}
			}
		}
		if pl.w > 640 {
			t.Errorf("%d: остров слишком широкий, %.0f", n, pl.w)
		}
		pic := p.paint(v, pl, pl.w, pl.h, 0, 1, "", "")
		draw.Draw(sheet, pic.Rect.Add(image.Pt(0, y)), pic, image.Point{}, draw.Over)
		y += pic.Rect.Dy() - 12
	}
	if out := os.Getenv("OUT"); out != "" {
		f, _ := os.Create(out)
		png.Encode(f, sheet)
		f.Close()
	}
}

// Улей выбран, но дорог от него нет: островок не должен снова спрашивать номер.
func TestIslandNoRoads(t *testing.T) {
	for hive, want := range map[int]string{0: "Какой у тебя улей?", 2: "Нет дорог от улья 2"} {
		if v := describe(State{Mode: "idle"}, myData{hive: hive, field: "Rose"}, true, ""); v.title != want {
			t.Errorf("улей %d: %q, нужно %q", hive, v.title, want)
		}
	}
}

// «Потом», «Да» и «Понятно» закрывают любой итог, и остров снова готов к работе.
func TestDismiss(t *testing.T) {
	my := myData{routes: []Route{{Name: "Pine Tree"}}, roads: map[int]Route{3: {}}, hive: 3, inCircle: 1, field: "Pine Tree"}
	for _, last := range []string{"recorded", "tried", "stopped", "snapped"} {
		for at := 0; at <= stHome; at++ {
			for _, back := range []bool{false, true} {
				for hive := 0; hive <= 3; hive += 3 {
					e := newEngine(newSim(), Store{t.TempDir()})
					e.set(func(s *State) {
						s.Last, s.LastAt, s.LastBack, s.LastHive, s.LastName = last, at, back, hive, "Pine Tree"
					})
					if v := describe(e.State(), my, true, ""); v.key == "idle" && (last != "stopped" || at > 0) {
						t.Errorf("%s %d: итог не показан", last, at)
					}
					e.Dismiss()
					if v := describe(e.State(), my, true, ""); v.key != "idle" {
						t.Errorf("%s, этап %d, домой %v, улей %d: остался %q", last, at, back, hive, v.title)
					}
				}
			}
		}
	}
}
