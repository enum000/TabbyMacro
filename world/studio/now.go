package main

import (
	"math"
	"regexp"

	"flozmacro/world"
)

// Now — чем нынешняя игра отличается от файла. Каждая строчка снята с кадров игры, а не придумана.
type Now struct {
	Gone  []*regexp.Regexp // деталей больше нет
	Paint []repaint
	New   []world.Part
}

type repaint struct {
	name *regexp.Regexp
	at   world.Vec
	near float64
	col  [3]byte
}

var today = &Now{
	Gone: []*regexp.Regexp{
		regexp.MustCompile(`^Map/Ground/Campsite/RV(/|$)`), // фургон у Sunflower
		regexp.MustCompile(`^NPCs/Sun Bear 5(/|$)`),
	},
	Paint: []repaint{
		{regexp.MustCompile(`^Map/Ground/Wedge$`), world.Vec{R: 138, A: -354, H: 40}, 6, [3]byte{58, 98, 235}},        // коридор Pine Tree — Rose
		{regexp.MustCompile(`^Map/Ground/(Wedge|Part)$`), world.Vec{R: 39, A: -350, H: 34}, 20, [3]byte{58, 98, 235}}, // подъём у Strawberry
		{regexp.MustCompile(`^Map/Ground/Wedge$`), world.Vec{R: -18, A: -298, H: 23}, 6, [3]byte{58, 98, 235}},
	},
	New: []world.Part{{
		Name: "праздничный ящик", Shape: "block", At: world.Vec{R: 37.06, A: -93.43, H: 6}, Size: [3]float64{11, 11, 12},
		Axes: [3]world.Vec{{R: .94777, A: .31896}, {R: -.31896, A: .94777}, {H: 1}}, From: "снимок игры", Look: "Plastic #e8a0a0",
	}},
}

func (n *Now) gone(name string) bool {
	for _, x := range n.Gone {
		if x.MatchString(name) {
			return true
		}
	}
	return false
}

func (n *Now) paint(name string, k *Item, t turn) (c [3]byte, ok bool) {
	for _, x := range n.Paint {
		if x.name.MatchString(name) {
			f, _ := k.Has["CFrame"].(Frame)
			if d := t.of(studio(f.At)).Add(x.at.Times(-1)); math.Hypot(d.R, math.Hypot(d.A, d.H)) < x.near {
				return x.col, true
			}
		}
	}
	return
}

// apply правит карту для столкновений.
func (n *Now) apply(w *world.World) error {
	var keep []world.Part
	for _, p := range w.Parts {
		if !n.gone(p.Name) {
			keep = append(keep, p)
		}
	}
	w.Parts = append(keep, n.New...)
	if len(n.New) > 0 {
		if _, ok := w.Place("field", "Stump"); !ok {
			w.Places = append(w.Places, world.Place{Name: "Stump", Kind: "field", Box: [4]float64{-680, -585, -570, -472}, At: world.Vec{R: -625, A: -529, H: 95}, From: world.Exact})
		}
		// Жёлтая пушка у Stump: куда прилетает, видно по записанной дороге домой, высота полёта догадка.
		seat := world.Vec{R: -462, A: -373, H: 113}
		w.Others = []world.Cannon{{At: world.Vec{R: -467.7, A: -378.4, H: 105.3}, Reach: 15, Seat: &seat, Speed: world.Vec{R: 198.947, A: 156.316, H: 126.916},
			Wait: .031, Glide: 72.4, Turn: 9.34, Sink: 4.69, Coast: 5.33, Fall: 7.33, From: "место из файла, полёт подобран по записанной дороге"}}
	}
	return w.Build()
}

func (p *pic) box(x world.Part) {
	at := func(a, b, c float64) world.Vec {
		return x.At.Add(x.Axes[0].Times(a * x.Size[0] / 2)).Add(x.Axes[1].Times(b * x.Size[1] / 2)).Add(x.Axes[2].Times(c * x.Size[2] / 2))
	}
	var col [3]byte
	if m := regexp.MustCompile(`#(..)(..)(..)`).FindStringSubmatch(x.Look); m != nil {
		for i := range col {
			col[i] = hex(m[i+1])
		}
	}
	p.many++
	for i := range 3 {
		for _, s := range [2]float64{-1, 1} {
			q := func(u, v float64) world.Vec {
				var c [3]float64
				c[i], c[(i+1)%3], c[(i+2)%3] = s, u, v
				return at(c[0], c[1], c[2])
			}
			p.face(col, true, q(-1, -1), q(1, -1), q(1, 1), q(-1, 1))
		}
	}
}

func hex(s string) (b byte) {
	for _, c := range []byte(s) {
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		default:
			c = c | 32 - 'a' + 10
		}
		b = b<<4 | c
	}
	return
}
