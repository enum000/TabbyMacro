//go:build kit

package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// fences — маленькие препятствия поперёк дороги. Дорога идёт вперёд через начало координат; y — вперёд, x — вправо.
var fences = map[string][]rock{
	"низкий забор":          {{-30, 0, 30, 1, true}},
	"низкий длинный забор":  {{-300, 0, 300, 1, true}},
	"короткий забор":        {{-5, 0, 5, 1, false}},
	"забор вправо":          {{-3, 0, 12, 1, false}},
	"забор на 18 вправо":    {{-60, 0, 18, 1, false}},
	"забор на 28 влево":     {{-28, 0, 80, 1, false}},
	"камень":                {{-4, 0, 4, 8, false}},
	"большой камень":        {{-9, 0, 9, 18, false}},
	"низкий камень":         {{-4, 0, 4, 8, true}},
	"низкий широкий камень": {{-8, 0, 8, 22, true}},
	"столбик":               {{-.6, 0, .6, 1.2, false}},
	"столбик сбоку":         {{-2, 0, .2, 2, false}},
	"проход справа":         {{-60, 0, 5, 1, false}, {8, 0, 60, 1, false}},
	"узкий проход слева":    {{-60, 0, -11, 1, false}, {-8.6, 0, 60, 1, false}},
	"угол":                  {{-20, 0, 6, 1, false}, {5, -14, 6, 1, false}},
	"угол слева":            {{-6, 0, 20, 1, false}, {-6, -14, -5, 1, false}},
	"карман":                {{-7, 0, 7, 1, false}, {6, -8, 7, 1, false}, {-7, -8, -6, 1, false}},
	"два забора":            {{-10, 0, 6, 1, false}, {-6, 9, 12, 10, false}},
	"забор и камень за ним": {{-20, 0, 20, 1, true}, {-3, 14, 3, 18, false}},
	"два низких забора":     {{-40, 0, 40, 1, true}, {-40, 12, 40, 13, true}},
	"забор вдоль":           {{-1, 0, 0.5, 40, false}},
	"лесенка":               {{-3, 0, 3, 3, false}, {3, 4, 9, 7, false}},
}

func fenceRoad(keys ...Key) *Route {
	r := &Route{ID: "9", Watched: true, Back: true, Hive: 1, Haste: []Pace{{Speed: 28}}, Ms: 6000}
	for _, k := range keys {
		r.Events = append(r.Events, Event{0, k, true})
	}
	for _, k := range keys {
		r.Events = append(r.Events, Event{4500, k, false})
	}
	k := KeyD
	if keys[0] != KeyW && keys[0] != KeyS {
		k = KeyW
	}
	r.Events = append(r.Events, Event{4500, k, true}, Event{6000, k, false})
	return r
}

func TestFences(t *testing.T) { fenced(t, 0) }

// То же с большим Haste: персонаж бежит почти вдвое быстрее, и мерить путь по земле труднее.
func TestFencesFast(t *testing.T) {
	t.Run("5", func(t *testing.T) { fenced(t, 5) })
	t.Run("9", func(t *testing.T) { fenced(t, 9) })
}

func fenced(t *testing.T, haste int) {
	t.Parallel()
	for name, list := range fences {
		for way1, keys := range map[string][]Key{"прямо": {KeyW}, "вправо": {KeyD}, "назад": {KeyS}, "наискосок": {KeyW, KeyD}} {
			t.Run(strings.TrimSuffix(fmt.Sprint(name, " ", way1, " ", haste), " 0"), func(t *testing.T) {
				t.Parallel()
				r := fenceRoad(keys...)
				dx, dy := way(keys)
				s := newSim()
				if haste > 0 {
					s.haste = func(time.Duration) int { return haste }
				}
				s.x, s.z = 5000, 5000
				mx, mz := 5000+dx*45, 5000+dy*45
				for _, b := range list { // поворот вместе с дорогой; наискосок сам забор стоит ровно, а дорога подходит к нему под углом
					a, c := [2]float64{b.x0, b.z0}, [2]float64{b.x1, b.z1}
					fx, fy := dx, dy
					if len(keys) > 1 {
						fx, fy = 0, 1
					}
					turn := func(p [2]float64) (float64, float64) { return mx + p[0]*fy + p[1]*fx, mz - p[0]*fx + p[1]*fy }
					x0, z0 := turn(a)
					x1, z1 := turn(c)
					s.boxes = append(s.boxes, rock{min(x0, x1), min(z0, z1), max(x0, x1), max(z0, z1), b.low})
				}
				s.from = s.now
				e := newEngine(s, Store{t.TempDir()})
				e.pace()
				e.allSlides()[r.ID] = []Wall{} // дорога уже изучена, скользить на ней не надо
				err := e.play(r)
				at, _ := track(r)
				end := at[len(at)-1]
				off := math.Hypot(s.x-5000-end[0], s.z-5000-end[1])
				took := s.now.Sub(s.from).Seconds() - 6/level(haste).speed()
				if name == "забор на 28 влево" && len(keys) > 1 { // пока ехал вправо, проход слева стал дальше, чем макрос ищет
					if err != errStuck {
						t.Error(err)
					}
					return
				}
				most := 5.5 // столько прощает следующий упор или угол
				switch {
				case haste > 5 && len(keys) > 1: // пока заметит, что скользит вдоль забора, успевает проехать весь забор
					most = 21
				case haste > 0:
					most = 7.5
				}
				if name == "угол" && haste > 0 && len(keys) > 1 { // скользил ещё до упора: 8 студов ошибки набежали раньше, чем начал обходить
					most = 8.5
				}
				if err != nil || off > most {
					t.Errorf("мимо на %.1f %.1f, дольше на %.1f с, пробовал %v, %v", s.x-5000-end[0], s.z-5000-end[1], took, e.tried, err)
				} else {
					t.Logf("OK %.1f, дольше на %.1f с, пробовал %v", off, took, e.tried)
				}
			})
		}
	}
}

// Записанная дорога с Pine Tree к пушке, а поперёк неё в разных местах стоят заборы, камни и углы.
func TestPineFences(t *testing.T) {
	t.Parallel()
	for _, r := range realRoads(t) {
		if r.Name != "Pine Tree" || !r.Back {
			continue
		}
		r := *r
		r.Watched = true
		at, _ := track(&r)
		end := at[len(at)-1]
		var spots []int // мс, где по прямой хватает места до поворота в обе стороны; у самой пушки упор считается нужным углом
		for ms := 1500; ms < len(at)-wallLast-1500; ms += 700 {
			a, b, c := at[ms-900], at[ms], at[ms+1100]
			ux, uz, vx, vz := b[0]-a[0], b[1]-a[1], c[0]-b[0], c[1]-b[1]
			if n, m := math.Hypot(ux, uz), math.Hypot(vx, vz); n > 24 && m > 30 && (ux*vx+uz*vz)/n/m > .999 {
				spots = append(spots, ms)
			}
		}
		if len(spots) < 5 {
			t.Fatal("прямых мест мало:", spots)
		}
		for name, list := range fences {
			if name == "забор на 28 влево" {
				continue
			}
			for n, ms := range spots {
				if (n+len(name))%4 != 0 { // каждому препятствию свои места, всё вместе это вся дорога
					continue
				}
				t.Run(fmt.Sprint(r.ID, " ", name, " ", ms), func(t *testing.T) {
					t.Parallel()
					a, b := at[ms-100], at[ms]
					l := math.Hypot(b[0]-a[0], b[1]-a[1])
					dx, dy := (b[0]-a[0])/l, (b[1]-a[1])/l
					s := newSim()
					s.x, s.z = 5000, 5000
					for _, q := range list {
						turn := func(x, y float64) (float64, float64) { return 5000 + b[0] + x*dy + y*dx, 5000 + b[1] - x*dx + y*dy }
						x0, z0 := turn(q.x0, q.z0)
						x1, z1 := turn(q.x1, q.z1)
						s.boxes = append(s.boxes, rock{min(x0, x1), min(z0, z1), max(x0, x1), max(z0, z1), q.low})
					}
					jumpy(200*time.Millisecond)(s, rand.New(rand.NewPCG(uint64(ms), 7)))
					s.from = s.now
					e := newEngine(s, Store{t.TempDir()})
					e.pace()
					e.allSlides()[r.ID] = []Wall{}
					err := e.play(&r)
					if x, z := s.x-5000-end[0], s.z-5000-end[1]; err != nil || math.Hypot(x, z) > 12 { // столько прощает угол у пушки, даже если Haste скачет без конца
						t.Errorf("%s %d: мимо на %.1f %.1f, застрял %d, пробовал %v, %v", name, ms, x, z, e.State().Stuck, e.tried, err)
					}
				})
			}
		}
	}
}
