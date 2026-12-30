package world

import (
	"slices"
	"testing"
	"time"
)

// Путь с поля Pine Tree к пушке модель находит сама, и он не хуже записанного.
func TestPlan(t *testing.T) {
	t.Parallel()
	w := theWorld(t)
	pine, _ := w.Place("field", "Pine Tree")
	corner, _ := w.Place("corner", Corner)
	for _, r := range roads(t) {
		if r.Name == "Pine Tree" && r.Back {
			b := NewBody(w, pine.At.R, pine.At.A, pine.At.H+1)
			b.Run(r.Part, r.PartMs, r.Speed(), nil)
			for _, off := range []float64{0, .01, .02, .03} {
				good, worst := Luck(w, b.At, 1, r.Events, r.Ms, 29, corner.At, 4, off, 20, 200)
				t.Logf("записанный путь из угла поля, ошибка скорости %.0f%%: %d из 200, худший %.1f", off*100, good, worst)
			}
			break
		}
	}
	start := time.Now()
	_, p, from, good, err := Leave(w, pine, 42, corner.At, 29)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("свой путь: %d нажатий, %d мс, верно %d из 300, искал %v", len(p.Legs), p.Ms, good, time.Since(start))
	if good < 297 {
		t.Error("путь ненадёжный")
	}
	show(t, w, from, p)
	evs, ms := p.Events(100)
	for _, off := range []float64{0, .01, .02, .03, .05} {
		good, worst := Luck(w, from, 1, evs, ms, 29, corner.At, 2.5, off, 20, 500)
		t.Logf("ошибка скорости %.0f%%: %d из 500, худший %.1f", off*100, good, worst)
	}
}

func show(t *testing.T, w *World, from Vec, p *Plan) {
	evs, ms := p.Events(100)
	b, next := NewBody(w, from.R, from.A, from.H+1), 0
	b.Run(evs, ms, Steady(29), func(at int, b *Body) {
		for next < len(evs) && evs[next].Ms <= at {
			t.Logf("%6d %-5s %-5v %.1f", evs[next].Ms, evs[next].Key, evs[next].Down, b.At)
			next++
		}
	})
}

// На дороге появилось что-то новое: модель строит путь в обход.
func TestDetour(t *testing.T) {
	t.Parallel()
	w := theWorld(t)
	corner, _ := w.Place("corner", Corner)
	from := Vec{173.5, -609, 64} // угол поля Pine Tree
	task := Task{From: from, Wide: 1, To: corner.At, Eps: 1.5, Speed: 29}
	for name, p := range map[string]Part{
		"камень посреди коридора":        block(130, 146, -380, -372, 0, 80),
		"коридор перегорожен наполовину": block(134, 154, -350, -346, 0, 80),
		"низкий забор поперёк":           block(121, 154, -360, -359, 0, 46),
		"камень у выхода с поля":         block(140, 160, -478, -470, 60, 80),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := &World{Floor: w.Floor, Parts: append(slices.Clone(w.Parts), p), Places: w.Places, Known: w.Known}
			if err := x.Build(); err != nil {
				t.Fatal(err)
			}
			p, good, err := Best(x, task)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d нажатий, %d мс, верно %d из 300", len(p.Legs), p.Ms, good)
			if good < 285 {
				t.Error("путь ненадёжный")
			}
			show(t, x, from, p)
		})
	}
	x := &World{Floor: w.Floor, Parts: append(slices.Clone(w.Parts), block(60, 180, -440, -436, 0, 200)), Places: w.Places, Known: w.Known}
	if err := x.Build(); err != nil {
		t.Fatal(err)
	}
	if p, _, err := Best(x, task); err == nil {
		t.Errorf("прошёл сквозь стену: %v", p.Legs)
	}
}
