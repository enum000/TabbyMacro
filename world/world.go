// Package world — модель карты Bee Swarm для проверок макроса: детали с точными размерами, стенки, склоны, обрывы,
// и персонаж, который ходит, прыгает и падает по ним. В саму программу пакет не входит: его берут только тесты.
//
// Координаты те же, что в map-studs.json, в студах: R вправо (клавиша D), A вперёд (клавиша W, к ульям), H вверх от земли
// у ульев. Камера стоит как сразу после ресета.
package world

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
)

type Vec struct{ R, A, H float64 }

func (v Vec) Add(w Vec) Vec       { return Vec{v.R + w.R, v.A + w.A, v.H + w.H} }
func (v Vec) Times(k float64) Vec { return Vec{v.R * k, v.A * k, v.H * k} }
func (v Vec) Dot(w Vec) float64   { return v.R*w.R + v.A*w.A + v.H*w.H }
func (v Vec) Flat(w Vec) float64  { return math.Hypot(v.R-w.R, v.A-w.A) }
func (v Vec) MarshalJSON() ([]byte, error) {
	return json.Marshal([3]float64{round(v.R), round(v.A), round(v.H)})
}
func (v *Vec) UnmarshalJSON(b []byte) error {
	var a [3]float64
	err := json.Unmarshal(b, &a)
	*v = Vec{a[0], a[1], a[2]}
	return err
}

func round(x float64) float64 { return math.Round(x*1000) / 1000 }

// Откуда известна деталь.
const (
	Exact    = "файл"     // из файла Roblox Studio
	Measured = "измерено" // по снимкам игры и записанным дорогам
	Mapped   = "карта"    // место с карты вики, высота на глаз
	Guess    = "догадка"
)

// Part — деталь карты. Shape: block, wedge, corner, cylinder, ball, как в Roblox, или hull — выпуклый кусок сложной
// детали, ограниченный плоскостями Planes. Axes — куда на карте смотрят её собственные оси X, Y и Z.
type Part struct {
	Name  string     `json:"name,omitempty"`
	Shape string     `json:"shape"`
	At    Vec        `json:"at"`
	Size  [3]float64 `json:"size"`
	Axes  [3]Vec     `json:"axes"`
	Ghost bool       `json:"ghost,omitempty"` // сквозь неё ходят
	Rough bool       `json:"rough,omitempty"` // настоящая форма сложнее, это коробка вокруг неё
	// Для hull: внутри точки p, для которых x*n0 + y*n1 + z*n2 <= n3, от середины детали по её осям.
	Planes [][4]float64 `json:"planes,omitempty"`
	From   string       `json:"from"`
	Err    float64      `json:"err,omitempty"` // на сколько студов может быть ошибка
	Why    string       `json:"why,omitempty"`
	Look   string       `json:"look,omitempty"` // материал, цвет, есть ли картинка; невидимая — пусто

	planes []plane
	lo, hi Vec
}

type plane struct {
	n Vec
	d float64
}

// Place — место, которое нужно проверкам: улей, поле, пушка.
type Place struct {
	Name string     `json:"name"`
	Kind string     `json:"kind"`
	Box  [4]float64 `json:"box,omitempty"` // r0, a0, r1, a1
	At   Vec        `json:"at"`
	From string     `json:"from"`
}

// Cannon — полёт из красной пушки. Подобран по записанным дорогам, внутри игры он может считаться иначе.
type Cannon struct {
	At    Vec     `json:"at"`
	Reach float64 `json:"reach"`
	Seat  *Vec    `json:"seat,omitempty"` // откуда вылетает; нет — оттуда же, где стоит At
	Speed Vec     `json:"speed"`          // скорость сразу после выстрела
	Wait  float64 `json:"wait"`           // секунд от E до выстрела
	Glide float64 `json:"glide"`          // скорость на планере
	Turn  float64 `json:"turn"`           // как быстро планер слушается, 1/с
	Sink  float64 `json:"sink"`           // как быстро планер опускается
	Coast float64 `json:"coast"`          // как быстро планер без клавиш приходит к своей скорости, 1/с. Летит туда же, куда летел
	Fall  float64 `json:"fall"`           // как быстро падающий после планера слушается клавиш
	From  string  `json:"from"`
}

type World struct {
	Note  string   `json:"note"`
	Floor *float64 `json:"floor,omitempty"` // земля под всем; нет — под картой пустота
	Parts []Part   `json:"parts"`
	// Known — прямоугольники r0, a0, r1, a1, где модель полная. Пусто — везде. Новые пути прокладываются только там.
	Known  [][4]float64 `json:"known,omitempty"`
	Places []Place      `json:"places"`
	Cannon Cannon       `json:"cannon"`
	Others []Cannon     `json:"others,omitempty"` // остальные пушки игры

	cells map[[2]int32][]int32
}

const cell = 8.0

func Read(r io.Reader) (*World, error) {
	w := new(World)
	if err := json.NewDecoder(r).Decode(w); err != nil {
		return nil, err
	}
	return w, w.Build()
}

func Load(path string) (*World, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Read(f)
}

// Build готовит детали к вопросам «что здесь». Нужен после любой правки Parts.
func (w *World) Build() error {
	w.cells = map[[2]int32][]int32{}
	for i := range w.Parts {
		p := &w.Parts[i]
		if err := p.build(); err != nil {
			return fmt.Errorf("деталь %d %q: %w", i, p.Name, err)
		}
		if p.Ghost {
			continue
		}
		if (p.hi.R-p.lo.R)*(p.hi.A-p.lo.A) > 1e8 {
			return fmt.Errorf("деталь %d %q слишком большая", i, p.Name)
		}
		for r := key(p.lo.R); r <= key(p.hi.R); r++ {
			for a := key(p.lo.A); a <= key(p.hi.A); a++ {
				w.cells[[2]int32{r, a}] = append(w.cells[[2]int32{r, a}], int32(i))
			}
		}
	}
	return nil
}

func key(x float64) int32 { return int32(math.Floor(x / cell)) }

var xAxis, yAxis, zAxis = [3]float64{1, 0, 0}, [3]float64{0, 1, 0}, [3]float64{0, 0, 1}

func (p *Part) build() error {
	h := [3]float64{p.Size[0] / 2, p.Size[1] / 2, p.Size[2] / 2}
	for i := range h {
		if !(h[i] >= 0) || math.IsInf(h[i], 0) {
			return fmt.Errorf("размер %v", p.Size)
		}
		h[i] = max(h[i], .01)
	}
	p.planes = nil // не [:0]: у копии карты был бы тот же массив, и сдвиг копии сдвинул бы и саму карту
	add := func(n [3]float64, d float64) {
		l := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
		v := p.Axes[0].Times(n[0] / l).Add(p.Axes[1].Times(n[1] / l)).Add(p.Axes[2].Times(n[2] / l))
		p.planes = append(p.planes, plane{v, d/l + v.Dot(p.At)})
	}
	neg := func(n [3]float64) [3]float64 { return [3]float64{-n[0], -n[1], -n[2]} }
	switch p.Shape {
	case "", "block":
		p.Shape = "block"
		for i, n := range [3][3]float64{xAxis, yAxis, zAxis} {
			add(n, h[i])
			add(neg(n), h[i])
		}
	case "wedge": // высокая сторона сзади, +Z, склон поднимается от -Z
		add(xAxis, h[0])
		add(neg(xAxis), h[0])
		add(neg(yAxis), h[1])
		add(zAxis, h[2])
		add([3]float64{0, h[2], -h[1]}, 0)
	case "corner": // вершина справа спереди: +X, -Z
		add(neg(yAxis), h[1])
		add(xAxis, h[0])
		add(neg(zAxis), h[2])
		add([3]float64{-h[1], h[0], 0}, 0)
		add([3]float64{0, h[2], h[1]}, 0)
	case "cylinder": // лежит вдоль X
		add(xAxis, h[0])
		add(neg(xAxis), h[0])
		r := min(h[1], h[2])
		h[1], h[2] = r, r
		for i := range 24 {
			s, c := math.Sincos(float64(i) * math.Pi / 12)
			add([3]float64{0, c, s}, r)
		}
	case "ball":
		r := min(h[0], h[1], h[2])
		h = [3]float64{r, r, r}
	case "hull":
		if len(p.Planes) < 4 {
			return fmt.Errorf("у куска %d граней", len(p.Planes))
		}
		for _, q := range p.Planes {
			add([3]float64{q[0], q[1], q[2]}, q[3])
		}
	default:
		return fmt.Errorf("форма %q", p.Shape)
	}
	var e Vec
	if p.Shape == "ball" {
		e = Vec{h[0], h[0], h[0]}
	} else {
		for i, a := range p.Axes {
			e = e.Add(Vec{math.Abs(a.R), math.Abs(a.A), math.Abs(a.H)}.Times(h[i]))
		}
	}
	p.lo, p.hi = p.At.Add(e.Times(-1)), p.At.Add(e)
	return nil
}

// Span — от какой до какой высоты деталь занимает место над точкой карты.
func (p *Part) Span(r, a float64) (lo, hi float64, ok bool) {
	if r < p.lo.R || r > p.hi.R || a < p.lo.A || a > p.hi.A {
		return
	}
	if p.Shape == "ball" {
		k := (p.hi.R-p.lo.R)*(p.hi.R-p.lo.R)/4 - (r-p.At.R)*(r-p.At.R) - (a-p.At.A)*(a-p.At.A)
		if k <= 0 {
			return
		}
		return p.At.H - math.Sqrt(k), p.At.H + math.Sqrt(k), true
	}
	lo, hi = p.lo.H, p.hi.H
	for _, q := range p.planes {
		left := q.d - q.n.R*r - q.n.A*a
		switch {
		case q.n.H > 1e-9:
			hi = min(hi, left/q.n.H)
		case q.n.H < -1e-9:
			lo = max(lo, left/q.n.H)
		case left < 0:
			return 0, 0, false
		}
	}
	return lo, hi, hi > lo
}

// Spans — всё, что есть над точкой карты, снизу вверх.
func (w *World) Spans(r, a float64) (out [][2]float64, parts []*Part) {
	type one struct {
		s [2]float64
		p *Part
	}
	var list []one
	for _, i := range w.cells[[2]int32{key(r), key(a)}] {
		if lo, hi, ok := w.Parts[i].Span(r, a); ok {
			list = append(list, one{[2]float64{lo, hi}, &w.Parts[i]})
		}
	}
	slices.SortFunc(list, func(x, y one) int { return cmp.Compare(x.s[1], y.s[1]) })
	for _, o := range list {
		out, parts = append(out, o.s), append(parts, o.p)
	}
	return
}

// Ground — на чём стоит персонаж, если его ноги не выше from.
func (w *World) Ground(r, a, from float64) (h float64, p *Part) {
	h = math.Inf(-1)
	if w.Floor != nil && *w.Floor <= from {
		h = *w.Floor
	}
	for _, i := range w.cells[[2]int32{key(r), key(a)}] {
		if _, hi, ok := w.Parts[i].Span(r, a); ok && hi <= from && hi > h {
			h, p = hi, &w.Parts[i]
		}
	}
	return
}

// Sure: здесь на модель можно положиться.
func (w *World) Sure(r, a float64) bool {
	return len(w.Known) == 0 || slices.ContainsFunc(w.Known, func(k [4]float64) bool { return r >= k[0] && a >= k[1] && r <= k[2] && a <= k[3] })
}

func (w *World) Place(kind, name string) (Place, bool) {
	for _, p := range w.Places {
		if p.Kind == kind && p.Name == name {
			return p, true
		}
	}
	return Place{}, false
}
