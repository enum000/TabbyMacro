package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"unicode"

	"flozmacro/world"
)

// Поле на нашей карте (map-studs.json).
type field struct {
	Name  string
	R, A  float64 // середина
	Wide  float64 // вправо
	Long  float64 // вперёд
	named string
}

func fields(path string) (out []field, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m struct {
		Fields map[string]struct{ Right, Ahead [2]float64 }
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	for name, f := range m.Fields {
		out = append(out, field{name, (f.Right[0] + f.Right[1]) / 2, (f.Ahead[0] + f.Ahead[1]) / 2,
			f.Right[1] - f.Right[0], f.Ahead[1] - f.Ahead[0], plainName(name)})
	}
	slices.SortFunc(out, func(a, b field) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// spot — плоская деталь, которая может быть полем.
type spot struct {
	at         world.Vec
	wide, long float64
	top        float64
	name       string
}

func spots(parts []world.Part) (out []spot) {
	for _, p := range parts {
		var e world.Vec
		for i, a := range p.Axes {
			e = e.Add(world.Vec{R: math.Abs(a.R), A: math.Abs(a.A), H: math.Abs(a.H)}.Times(p.Size[i]))
		}
		if min(e.R, e.A) > 20 && max(e.R, e.A) < 250 {
			out = append(out, spot{p.At, e.R, e.A, p.At.H + e.H/2, plainName(p.Name)})
		}
	}
	return
}

type match struct {
	field field
	spot  spot
	off   world.Vec // насколько середина детали не там, где поле
	sure  int       // 1 — сошлось название или размер, 2 — и то и другое
}

const apart = 14.0 // дальше этого от середины поля деталь уже не это поле

// alike — насколько деталь похожа на поле при повороте карты на k четвертей.
func alike(k int, f field, s spot) (sure int) {
	if strings.Contains(s.name, f.named) {
		sure++
	}
	w, l := s.wide, s.long
	if k%2 == 1 {
		w, l = l, w
	}
	if math.Abs(w-f.Wide) < 8 && math.Abs(l-f.Long) < 8 {
		sure++
	}
	return
}

// pairs — какие поля нашлись при таком повороте и сдвиге.
func pairs(t turn, fs []field, ss []spot) (out []match, sure int, miss float64) {
	for _, f := range fs {
		m, far := match{}, apart
		for _, s := range ss {
			at := t.of(s.at)
			d := math.Hypot(at.R-f.R, at.A-f.A)
			if d >= apart {
				continue
			}
			if n := alike(t.k, f, s); n > m.sure || n == m.sure && n > 0 && d < far {
				m, far = match{f, s, world.Vec{R: at.R - f.R, A: at.A - f.A}, n}, d
			}
		}
		if m.sure > 0 {
			out, sure, miss = append(out, m), sure+m.sure, miss+far
		}
	}
	return
}

// place ищет поворот и сдвиг, при которых детали файла ложатся на поля нашей карты: по названиям и по размерам.
func place(parts []world.Part, fs []field) (best turn, found []match, err error) {
	ss, sure, miss := spots(parts), 0, 0.0
	for k := range 4 {
		for _, f := range fs {
			for _, s := range ss {
				if alike(k, f, s) == 0 {
					continue
				}
				at := turn{k: k}.of(s.at)
				t := turn{k, world.Vec{R: f.R - at.R, A: f.A - at.A}}
				if m, n, d := pairs(t, fs, ss); n > sure || n == sure && d < miss {
					best, found, sure, miss = t, m, n, d
				}
			}
		}
	}
	if len(found) < 4 {
		return turn{}, nil, errors.New("не нашёл в файле поля нашей карты ни по названиям, ни по размерам")
	}
	for range 5 {
		best.move.R -= middle(found, func(m match) float64 { return m.off.R })
		best.move.A -= middle(found, func(m match) float64 { return m.off.A })
		found, _, _ = pairs(best, fs, ss)
	}
	return best, found, nil
}

func middle[T any](x []T, of func(T) float64) float64 {
	var v []float64
	for _, e := range x {
		if y := of(e); !math.IsNaN(y) && !math.IsInf(y, 0) {
			v = append(v, y)
		}
	}
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
}

const deepest = 300

const tooWide = 9e7 // такие подложки и небо для проверок не нужны

// settle строит карту: детали на своих местах, высота считается от земли у ульев, места взяты из base (карты по записям).
func settle(parts []world.Part, t turn, found []match, base *world.World, fs []field) (*world.World, error) {
	w := &world.World{Cannon: base.Cannon, Note: "Прочитано из файла Roblox Studio. Только для проверок: в программу не класть и никому не передавать, это карта Onett."}
	for _, p := range parts {
		if d := math.Hypot(p.Size[0], math.Hypot(p.Size[1], p.Size[2])); d*d < tooWide {
			w.Parts = append(w.Parts, t.part(p))
		}
	}
	if err := w.Build(); err != nil {
		return nil, err
	}
	var hives []world.Place
	for _, p := range base.Places {
		if p.Kind == "hive" || p.Kind == "corner" {
			hives = append(hives, p)
		}
	}
	// Под картой бывает ещё плита далеко внизу. Земля у ульев не дальше такого от полей по высоте.
	mid := middle(found, func(m match) float64 { return m.spot.top })
	// Земля у ульев: самое низкое место вокруг них, где можно стоять.
	seen := map[int]int{}
	for _, p := range hives {
		for dr := -4.0; dr <= 4; dr += 2 {
			for da := -4.0; da <= 4; da += 2 {
				list, _ := w.Spans(p.At.R+dr, p.At.A+da)
				for i, s := range list { // стоять можно только там, где над головой пусто
					if math.Abs(s[1]-mid) < deepest && (i+1 == len(list) || list[i+1][0]-s[1] > 5) {
						seen[int(math.Round(s[1]*4))]++
					}
				}
			}
		}
	}
	low, n := 0, 0
	for h, c := range seen {
		if c >= 3 && (n == 0 || h < low) { // площадки ульев, пушки и столбы стоят на земле, она ниже их всех
			low, n = h, c
		}
	}
	if n == 0 {
		return nil, errors.New("у угла пушки нет ровной земли: файл не той карты или сдвиг найден неверно")
	}
	for i := range w.Parts {
		w.Parts[i].At.H -= float64(low) / 4
	}
	if err := w.Build(); err != nil {
		return nil, err
	}
	w.Places = hives
	for _, f := range fs {
		p := world.Place{Name: f.Name, Kind: "field", Box: [4]float64{f.R - f.Wide/2, f.A - f.Long/2, f.R + f.Wide/2, f.A + f.Long/2},
			At: world.Vec{R: f.R, A: f.A}, From: world.Mapped}
		from := 1e4
		for _, m := range found {
			if m.field.Name == f.Name {
				from = m.spot.top - float64(low)/4 + 3
				p.From = world.Exact
			}
		}
		if h, _ := w.Ground(f.R, f.A, from); !math.IsInf(h, 0) {
			p.At.H = h
			w.Places = append(w.Places, p)
		}
	}
	return w, nil
}

// cost — насколько записанные дороги не сходятся с картой, и чем они кончились.
func cost(w *world.World, roads []*world.Road) (sum float64, list []world.Trial) {
	for _, r := range roads {
		if o, ok := w.Try(r, nil); ok {
			c := min(o.Off, 30)
			if !o.OK() {
				c += 20
			}
			sum += c
			list = append(list, o)
		}
	}
	return
}

// nudge подгоняет сдвиг по дорогам от ульев к углу: угол у пушки известен точнее, чем края полей на картинке.
func nudge(w *world.World, roads []*world.Road) (moved world.Vec, err error) {
	var near []*world.Road
	for _, r := range roads {
		if r.Hive > 0 {
			near = append(near, r)
		}
	}
	// Пока ищем, двигаем не карту, а места на ней: так её не надо собирать заново.
	places := slices.Clone(w.Places)
	try := func(d world.Vec) float64 {
		for i, p := range places {
			w.Places[i].At = p.At.Add(d.Times(-1))
		}
		c, _ := cost(w, near)
		return c
	}
	best := try(moved)
	for _, step := range []float64{3, 1, .3} {
		for better := true; better; {
			better = false
			for _, d := range []world.Vec{{R: step}, {R: -step}, {A: step}, {A: -step}} {
				if m := moved.Add(d); math.Hypot(m.R, m.A) <= 10 {
					if c := try(m); c < best-.01 {
						best, better, moved = c, true, m
					}
				}
			}
		}
	}
	w.Places = places
	for i := range w.Parts {
		w.Parts[i].At = w.Parts[i].At.Add(moved)
	}
	return moved, w.Build()
}

func report(found []match, all int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Полей совпало: %d из %d.\n", len(found), all)
	slices.SortFunc(found, func(a, b match) int { return cmp.Compare(a.field.Name, b.field.Name) })
	for _, m := range found {
		fmt.Fprintf(&b, "  %-13s разница с нашей картой %.1f вправо, %.1f вперёд\n", m.field.Name, m.off.R, m.off.A)
	}
	return b.String()
}
