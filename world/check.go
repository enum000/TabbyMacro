package world

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

// Road — дорога, записанная макросом в игре.
type Road struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Hive   int     `json:"hive"`
	Ms     int     `json:"ms"`
	Events []Event `json:"events"`
	Back   bool    `json:"back"`
	Part   []Event `json:"part"`
	Turn   int     `json:"turn,omitempty"` // как камера повёрнута на поле
	PartMs int     `json:"partMs"`
	Haste  []Pace  `json:"haste"`

	PartHaste []Pace  `json:"partHaste,omitempty"`
	Walls     []Touch `json:"walls,omitempty"`
	Watched   bool    `json:"watched,omitempty"`
}

// Touch — нужный упор на дороге: после какого нажатия и на какой миллисекунде. Макрос пишет их так же.
type Touch struct {
	Leg int `json:"leg"`
	Ms  int `json:"ms"`
}

// Touches проходит дорогу и отмечает, где персонаж упёрся и встал.
func (w *World) Touches(from Vec, events []Event, ms int, speed float64) (out []Touch) {
	const span = 300 // мс: столько почти стоит — значит, упор
	b, leg, seen := NewBody(w, from.R, from.A, from.H+1), -1, -1
	var was []Vec
	held := 0
	b.Run(events, ms, Steady(speed), func(t int, b *Body) {
		for i := leg + 1; i < len(events) && events[i].Ms < t; i++ {
			if events[i].Key != "space" {
				leg, was = i, nil
				if held--; events[i].Down {
					held += 2
				}
			}
		}
		if was = append(was, b.At); held == 0 || len(was) <= span/tick || seen == leg {
			return
		}
		if b.At.Flat(was[len(was)-1-span/tick]) < speed*span/1000/4 {
			out, seen = append(out, Touch{leg, t - span}), leg
		}
	})
	return
}

// Pace — с какой скоростью персонаж шёл с этого места записи.
type Pace struct {
	Ms    int     `json:"ms"`
	Haste int     `json:"haste"`
	Speed float64 `json:"speed"`
}

// NewRoad записывает найденный путь так, как его записал бы макрос.
func NewRoad(w *World, id, field string, gather, road *Plan, from Vec, speed float64) *Road {
	r := &Road{ID: id, Name: field, Back: true, Haste: []Pace{{Speed: speed}}, PartHaste: []Pace{{Speed: speed}}}
	r.Events, r.Ms = road.Events(200)
	r.Part, r.PartMs = gather.Events(200)
	r.Ms, r.PartMs = r.Ms+300, r.PartMs+300
	r.Walls, r.Watched = w.Touches(from, r.Events, r.Ms, speed), true
	return r
}

func (r *Road) Speed() func(int) float64 { return speeds(r.Haste) }

func speeds(list []Pace) func(int) float64 {
	return func(ms int) float64 {
		v := 29.0
		for _, h := range list {
			if h.Ms <= ms && h.Speed > 0 {
				v = h.Speed
			}
		}
		return v
	}
}

func Roads(dir string) (out []*Road, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		r := new(Road)
		if err := json.Unmarshal(b, r); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out = append(out, r)
	}
	return
}

const Corner = "угол у пушки"

// Trial — чем кончилась записанная дорога на карте.
type Trial struct {
	Road       *Road
	From, Want Vec
	End        Vec
	Off, Eps   float64
}

func (t Trial) OK() bool { return t.Off <= t.Eps && math.Abs(t.End.H-t.Want.H) <= 3 }

func (t Trial) String() string {
	name := t.Road.Name
	if t.Road.Hive > 0 {
		name = "улей " + strconv.Itoa(t.Road.Hive)
	}
	if t.Road.Back {
		name += " обратно"
	}
	mark := "мимо"
	if t.OK() {
		mark = "верно"
	}
	return fmt.Sprintf("%-5s %-24s пришёл в %.1f, надо в %.1f, разница %.1f", mark, name, t.End, t.Want, t.Off)
}

// Try проигрывает записанную дорогу на карте. false — на карте нет места, откуда или куда она ведёт.
// see, если есть, видит каждый шаг.
func (w *World) Try(r *Road, see func(ms int, b *Body)) (t Trial, ok bool) {
	corner, ok1 := w.Place("corner", Corner)
	other, ok2 := w.Place("hive", strconv.Itoa(r.Hive))
	if r.Hive == 0 {
		other, ok2 = w.Place("field", r.Name)
	}
	if !ok1 || !ok2 {
		return
	}
	t = Trial{Road: r, From: corner.At, Want: other.At}
	if t.Eps = 14; r.Hive > 0 { // на поле дорога приводит не ровно в середину
		t.Eps = 8 // место у улья широкое
	}
	if r.Back == (r.Hive == 0) { // с поля и от улья к углу
		t.From, t.Want = other.At, corner.At
		if t.Eps = 1.5; r.Hive == 0 {
			t.Eps = 4 // за углом есть щель в 3,5 студа, туда заносит и в игре
		}
	}
	b := NewBody(w, t.From.R, t.From.A, t.From.H+1)
	if r.Hive == 0 && r.Back {
		b.Yaw = r.Turn
		b.Run(r.Part, r.PartMs, speeds(r.PartHaste), nil)
		b.Run(squeeze(r.Part), 2500, speeds(r.PartHaste), nil) // макрос сам дожимает в угол поля
	}
	b.Run(r.Events, r.Ms+600, r.Speed(), see)
	t.End, t.Off = b.At, b.At.Flat(t.Want)
	return t, true
}

// squeeze — клавиши, которыми человек упирался в угол: последние долгие вперёд-назад и вбок.
func squeeze(part []Event) (out []Event) {
	from, last := map[string]int{}, [2]string{}
	for _, e := range part {
		i := map[string]int{"w": 1, "s": 1, "a": 2, "d": 2}[e.Key]
		if i == 0 {
			continue
		}
		if e.Down {
			from[e.Key] = e.Ms
		} else if e.Ms-from[e.Key] >= 200 {
			last[i-1] = e.Key
		}
	}
	for _, k := range last {
		if k != "" {
			out = append(out, Event{Key: k, Down: true})
		}
	}
	return
}
