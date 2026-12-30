//go:build kit

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	bss "flozmacro/world"
)

// С любого места Pine Tree в его угол: и с дальнего края, и когда счёт шагов врёт, и когда по пути стоит игрок.
func TestFieldCorner(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	data, err := os.ReadFile("testdata/roads/1798315281435.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []spotXY{{85, -500}, {90, -570}, {108, -575}, {66, -573}, {127, -530}, {160, -560}, {165, -490}, {120, -590}} {
		for _, wrong := range []spotXY{{}, {18, -10}, {-20, 12}, {40, 40}} {
			for _, man := range []bool{false, true} {
				if man && wrong.x > 30 && from.x > 100 && from.x < 125 {
					continue // и счёт врёт на полполя, и игрок ровно там, где по счёту стенка: тут не угадать
				}
				t.Run(fmt.Sprint(from, wrong, man), func(t *testing.T) {
					t.Parallel()
					s := newSim()
					s.from = s.now
					dir := t.TempDir()
					st := Store{dir}
					if err := os.MkdirAll(filepath.Join(dir, "маршруты"), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, "маршруты", "1798315281435.json"), data, 0o644); err != nil {
						t.Fatal(err)
					}
					m := settle(t, s, w, 1)
					m.put(bss.Vec{R: from.x, A: from.y, H: 64})
					if man {
						block := rock{from.x + 4, from.y - 2, from.x + 8, from.y + 2, false}
						was := m.b.At
						spy := s.spy
						s.spy = func() {
							spy()
							if b := m.b; block.has(b.At.R, b.At.A) {
								switch {
								case !block.has(b.At.R, was.A):
									b.At.A = was.A
								case !block.has(was.R, b.At.A):
									b.At.R = was.R
								default:
									b.At = was
								}
								m.show()
							}
							was = m.b.At
						}
					}
					e := newEngine(s, st)
					e.pace()
					back, err := e.store.route("1798315281435")
					if err != nil {
						t.Fatal(err)
					}
					e.here.stand(from.add(wrong), s.now)
					_, err = e.backTo(&Route{Name: "Pine Tree", Events: nil}, stWall)
					at := m.at()
					if err != nil || math.Hypot(at.R-173.6, at.A+609.1) > 2 {
						t.Errorf("пришёл в %.1f %.1f, %v, пробовал %v, %v %s", at.R, at.A, err, e.tried, back.Name, e.State().Log)
					}
				})
			}
		}
	}
}

// Дорога записана от одной стенки: откуда бы он ни кончил фармить, к стенке выходит в одном и том же месте.
func TestLevel(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	data, err := os.ReadFile("testdata/roads/1798315281435.json")
	if err != nil {
		t.Fatal(err)
	}
	var r Route
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	both := slices.Clone(r.Part)
	one := []Event{{200, KeyS, true}, {1400, KeyS, false}}
	for _, from := range []spotXY{{100, -530}, {120, -545}, {150, -540}, {165, -525}} {
		for _, part := range [][]Event{one, both} {
			t.Run(fmt.Sprint(from, len(part)), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.from = s.now
				st := Store{t.TempDir()}
				r := r
				r.Part, r.PartMs, r.PartWalls = part, part[len(part)-1].Ms+500, nil
				if err := os.MkdirAll(filepath.Join(st.dir, "маршруты"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := save(filepath.Join(st.dir, "маршруты", "1798315281435.json"), &r); err != nil {
					t.Fatal(err)
				}
				m := settle(t, s, w, 1)
				m.put(bss.Vec{R: from.x, A: from.y, H: 64})
				e := newEngine(s, st)
				e.pace()
				back, err := e.store.route("1798315281435")
				if err != nil {
					t.Fatal(err)
				}
				if err := e.turn(back.Turn); err != nil {
					t.Fatal(err)
				}
				e.here.put(from, e.yaw, s.now)
				e.here.ok = true
				g, _ := e.fieldSpot("Pine Tree")
				if err := e.level(back); err != nil {
					t.Fatal(err)
				}
				at, _, _, _ := e.here.now()
				real := spotXY{m.at().R, m.at().A}
				d := rotated(spotXY{0, -1}, e.yaw) // к стенке
				along := func(p spotXY) float64 { return p.x*d.y - p.y*d.x }
				switch want := along(g.land); {
				case len(part) > 2 && real.far(from) > .5:
					t.Errorf("записан угол, подравниваться незачем, а ушёл с %v на %v", from, real)
				case len(part) == 2 && math.Abs(along(real)-want) > 3.5:
					t.Errorf("вышел на %v, вдоль стенки %.1f вместо %.1f", real, along(real), want)
				case at.far(real) > 2.5:
					t.Errorf("стоит в %v, а думает, что в %v", real, at)
				}
			})
		}
	}
}
