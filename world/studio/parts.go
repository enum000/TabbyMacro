package main

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"flozmacro/world"
)

// solids — классы, у которых есть тело.
var solids = map[string]string{
	"Part": "", "SpawnLocation": "", "Seat": "", "VehicleSeat": "", "SkateboardPlatform": "", "FlagStand": "", "Platform": "",
	"WedgePart": "wedge", "CornerWedgePart": "corner", "TrussPart": "block",
	"MeshPart": "hull", "UnionOperation": "hull", "IntersectOperation": "hull", "PartOperation": "hull",
}

var tokens = []string{"ball", "block", "cylinder", "wedge", "corner"}

// Haul — что вышло из файла.
type Haul struct {
	Parts   []world.Part
	Classes map[string]int
	Rough   map[string]int // сложные детали без записанной формы, вместо них коробки
	Broken  int            // детали без размера или места
	Terrain bool           // есть земля Terrain, её форму не читаем
}

// studio кладёт координаты Roblox в те же поля, что у карты: R = X, A = -Z, H = Y (камера смотрит в -Z).
func studio(v [3]float64) world.Vec { return world.Vec{R: v[0], A: -v[2], H: v[1]} }

// gather берёт все детали из Workspace, а если это сохранённая модель или нужно everywhere, то все, что есть в файле.
func gather(root *Item, open *regexp.Regexp, everywhere bool) *Haul {
	h := &Haul{Classes: map[string]int{}, Rough: map[string]int{}}
	top := root
	for _, k := range root.Kids {
		if k.Class == "Workspace" && !everywhere {
			top = k
		}
	}
	var down func(i *Item, path []string)
	down = func(i *Item, path []string) {
		for _, k := range i.Kids {
			h.Classes[k.Class]++
			h.Terrain = h.Terrain || k.Class == "Terrain"
			p := append(slices.Clip(path), k.Name())
			if shape, ok := solids[k.Class]; ok {
				h.add(k, shape, strings.Join(p, "/"), open != nil && open.MatchString(strings.Join(p, "/")))
			}
			down(k, p)
		}
	}
	down(top, nil)
	return h
}

func (h *Haul) add(k *Item, shape, name string, open bool) {
	size, ok1 := k.Has["Size"].([3]float64)
	at, ok2 := k.Has["CFrame"].(Frame)
	if !ok1 || !ok2 || !sound(size[:]) || !sound(at.At[:]) || !sound(at.Rot[:]) || min(size[0], size[1], size[2]) < 0 {
		h.Broken++
		return
	}
	if shape == "" {
		shape = "block"
		if n, ok := k.Has["Shape"].(int); ok && n >= 0 && n < len(tokens) {
			shape = tokens[n]
		}
	}
	touch, ok := k.Has["CanCollide"].(bool)
	r := at.Rot
	p := world.Part{Name: name, Look: look(k), Shape: shape, At: studio(at.At), Size: size, Ghost: ok && !touch || open, From: world.Exact,
		Axes: [3]world.Vec{studio([3]float64{r[0], r[3], r[6]}), studio([3]float64{r[1], r[4], r[7]}), studio([3]float64{r[2], r[5], r[8]})}}
	if shape != "hull" {
		h.Parts = append(h.Parts, p)
		return
	}
	p.Shape = "block"
	if n, _ := k.Has["Fidelity"].(int); n == 2 || p.Ghost { // 2 — коробка
		p.Rough = p.Ghost
		h.Parts = append(h.Parts, p)
		return
	}
	list, err := k.Physics()
	if err != nil {
		p.Rough = true
		h.Rough[k.Class]++
	}
	if len(list) == 0 {
		h.Parts = append(h.Parts, p)
		return
	}
	scale := [3]float64{1, 1, 1}
	if from, ok := k.Has["InitialSize"].([3]float64); ok && min(from[0], from[1], from[2]) > 1e-6 && min(size[0], size[1], size[2]) > 1e-6 {
		scale = [3]float64{size[0] / from[0], size[1] / from[1], size[2] / from[2]}
	}
	for _, m := range list {
		c, ok := m.solid()
		if !ok {
			continue
		}
		c = c.stretch(scale)
		q := p
		q.Shape, q.Size, q.Planes = "hull", c.size, c.planes
		q.At = p.At.Add(p.Axes[0].Times(c.at[0])).Add(p.Axes[1].Times(c.at[1])).Add(p.Axes[2].Times(c.at[2]))
		h.Parts = append(h.Parts, q)
	}
}

func sound(v []float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.Abs(x) > 1e6 {
			return false
		}
	}
	return true
}

func (h *Haul) String() string {
	var b strings.Builder
	firm := 0
	for _, p := range h.Parts {
		if !p.Ghost {
			firm++
		}
	}
	fmt.Fprintf(&b, "Деталей: %d, твёрдых: %d. Без места или размера: %d.\n", len(h.Parts), firm, h.Broken)
	type row struct {
		name string
		n    int
	}
	var rows []row
	for k, n := range h.Classes {
		if _, ok := solids[k]; ok {
			rows = append(rows, row{k, n})
		}
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Or(b.n-a.n, strings.Compare(a.name, b.name)) })
	for _, r := range rows {
		fmt.Fprintf(&b, "  %s: %d\n", r.name, r.n)
	}
	for k, n := range h.Rough {
		fmt.Fprintf(&b, "Внимание: у %d деталей %s нет понятной формы столкновений, вместо них коробки.\n", n, k)
	}
	if h.Terrain {
		b.WriteString("В файле есть объект Terrain. Если земля в нём нарисована, её здесь нет: смотри, где персонаж проваливается.\n")
	}
	return b.String()
}

// turn поворачивает карту на четверть оборота k раз и сдвигает.
type turn struct {
	k    int
	move world.Vec
}

func (t turn) dir(v world.Vec) world.Vec {
	for range t.k {
		v.R, v.A = -v.A, v.R
	}
	return v
}

func (t turn) of(v world.Vec) world.Vec { return t.dir(v).Add(t.move) }

func (t turn) part(p world.Part) world.Part {
	p.At = t.of(p.At)
	for i := range p.Axes {
		p.Axes[i] = t.dir(p.Axes[i])
	}
	return p
}

var stuffs = map[int]string{256: "Plastic", 272: "SmoothPlastic", 288: "Neon", 512: "Wood", 528: "WoodPlanks", 784: "Marble", 788: "Basalt",
	800: "Slate", 816: "Concrete", 832: "Granite", 848: "Brick", 864: "Pebble", 880: "Cobblestone", 1040: "CorrodedMetal", 1056: "DiamondPlate",
	1072: "Foil", 1088: "Metal", 1280: "Grass", 1296: "Sand", 1312: "Fabric", 1536: "Ice", 1552: "Glacier", 1568: "Glass", 1584: "ForceField"}

// look — как деталь выглядит: материал, цвет и есть ли на ней картинка. Невидимая — пусто.
func look(k *Item) string {
	if t, _ := k.Has["Transparency"].(float64); t > .9 {
		return ""
	}
	n, _ := k.Has["Material"].(int)
	c, _ := k.Has["Color"].([3]byte)
	s := stuffs[n]
	if s == "" {
		s = fmt.Sprint("материал ", n)
	}
	s += fmt.Sprintf(" #%02x%02x%02x", c[0], c[1], c[2])
	for _, x := range k.Kids {
		if x.Class == "Texture" || x.Class == "Decal" {
			return s + " картинка"
		}
	}
	return s
}
