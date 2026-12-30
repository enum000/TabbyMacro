package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"flozmacro/world"
)

// Как карта выглядит, а не обо что стукаешься: сюда попадают и призрачные детали, и накладные формы (SpecialMesh), а сетки
// рисуются по их выпуклым кускам. Пишется сеткой треугольников: pos.bin (9 float32), col.bin (3 цвета), part.bin (uint32: номер
// выпуклого куска, перед которым камера игры останавливается, 0 — она смотрит сквозь).

type pic struct {
	pos  []float32
	col  []byte
	part []uint32
	many uint32 // сколько выпуклых кусков уже было
}

// paints — цвет деталей, у которых в файле только картинка из интернета Roblox, а сама деталь серая. Цвета сняты с кадров игры.
var paints = []struct {
	name *regexp.Regexp
	col  [3]byte
}{
	{regexp.MustCompile(`(?i)rose`), [3]byte{130, 12, 14}},
	{regexp.MustCompile(`(?i)strawberr`), [3]byte{190, 25, 30}},
	{regexp.MustCompile(`(?i)pineapple.*egg`), [3]byte{205, 150, 40}},
	{regexp.MustCompile(`(?i)pumpkin`), [3]byte{205, 105, 25}},
	{regexp.MustCompile(`(?i)coconut`), [3]byte{105, 65, 40}},
}

func (p *pic) tri(a, b, c world.Vec, col [3]byte, solid bool) {
	for _, v := range [3]world.Vec{a, b, c} {
		p.pos = append(p.pos, float32(v.R), float32(v.A), float32(v.H))
	}
	p.col = append(append(append(p.col, col[:]...), col[:]...), col[:]...)
	var n uint32
	if solid {
		n = p.many
	}
	p.part = append(p.part, n)
}

func (p *pic) face(col [3]byte, solid bool, v ...world.Vec) {
	for i := 2; i < len(v); i++ {
		p.tri(v[0], v[i-1], v[i], col, solid)
	}
}

func meshOf(k *Item) *Item {
	for _, x := range k.Kids {
		switch x.Class {
		case "SpecialMesh", "BlockMesh", "CylinderMesh":
			return x
		}
	}
	return nil
}

func (p *pic) add(k *Item, shape, name string, t turn) {
	size, ok1 := k.Has["Size"].([3]float64)
	at, ok2 := k.Has["CFrame"].(Frame)
	clear, _ := k.Has["Transparency"].(float64)
	if !ok1 || !ok2 || clear > .6 || !sound(size[:]) || !sound(at.At[:]) || !sound(at.Rot[:]) {
		return
	}
	col, ok := k.Has["Color"].([3]byte)
	if !ok {
		col = [3]byte{163, 162, 165}
	}
	if max(col[0], col[1], col[2])-min(col[0], col[1], col[2]) < 12 {
		for _, q := range paints {
			if q.name.MatchString(name) && (k.Class == "MeshPart" || meshOf(k) != nil) {
				col = q.col
				break
			}
		}
	}
	touch, has := k.Has["CanCollide"].(bool)
	solid := (touch || !has) && clear < .25 && k.Class != "TrussPart"
	r := at.Rot
	if shape == "" {
		shape = "block"
		if n, ok := k.Has["Shape"].(int); ok && n >= 0 && n < len(tokens) {
			shape = tokens[n]
		}
	}
	var off [3]float64
	if shape == "ball" {
		d := min(size[0], size[1], size[2])
		size = [3]float64{d, d, d}
	}
	if m := meshOf(k); m != nil && shape != "hull" {
		n, _ := m.Has["MeshType"].(int)
		switch {
		case m.Class == "CylinderMesh", m.Class == "SpecialMesh" && n == 0:
			shape = "up"
		case m.Class == "BlockMesh", n == 6, n == 1:
			shape = "block"
		case n == 2:
			shape = "wedge"
		case n == 3, n == 5:
			shape = "ball"
		case n == 4:
			shape = "cylinder"
		}
		if s, ok := m.Has["Scale"].([3]float64); ok && n != 5 {
			for i := range size {
				size[i] *= s[i]
			}
		}
		if o, ok := m.Has["Offset"].([3]float64); ok {
			off = o
		}
	}
	world3 := func(v [3]float64) world.Vec { // точка детали, в студах от её середины
		var w [3]float64
		for i := range 3 {
			w[i] = at.At[i]
			for j := range 3 {
				w[i] += r[i*3+j] * (v[j] + off[j])
			}
		}
		return t.of(studio(w))
	}
	if shape == "hull" {
		list, _ := k.Physics()
		if len(list) > 0 {
			scale := [3]float64{1, 1, 1}
			if from, ok := k.Has["InitialSize"].([3]float64); ok && min(from[0], from[1], from[2]) > 1e-6 {
				scale = [3]float64{size[0] / from[0], size[1] / from[1], size[2] / from[2]}
			}
			for _, m := range list {
				p.many++
				for _, f := range m.faces {
					if int(max(f[0], f[1], f[2])) >= len(m.pts) {
						break
					}
					var v [3]world.Vec
					for i, n := range f {
						q := m.pts[n]
						v[i] = world3([3]float64{q[0] * scale[0], q[1] * scale[1], q[2] * scale[2]})
					}
					p.tri(v[0], v[1], v[2], col, solid)
				}
			}
			return
		}
		shape = "block"
		if k.Class == "MeshPart" {
			shape = "ball"
		}
	}
	p.many++
	w := func(x, y, z float64) world.Vec {
		return world3([3]float64{x * size[0] / 2, y * size[1] / 2, z * size[2] / 2})
	}
	switch shape {
	case "wedge", "corner":
		a, b, c, d, e, f := w(-1, -1, -1), w(1, -1, -1), w(1, -1, 1), w(-1, -1, 1), w(-1, 1, 1), w(1, 1, 1)
		p.face(col, solid, a, b, c, d)
		p.face(col, solid, d, c, f, e)
		p.face(col, solid, a, e, f, b)
		p.face(col, solid, a, d, e)
		p.face(col, solid, b, f, c)
	case "cylinder", "up":
		n := 16
		if max(size[0], size[1], size[2]) > 30 {
			n = 32
		}
		q := func(h float64, i int) world.Vec {
			s, c := math.Sincos(2 * math.Pi * float64(i) / float64(n))
			if shape == "up" {
				return w(c, h, s)
			}
			return w(h, c, s)
		}
		var lo, hi []world.Vec
		for i := range n {
			lo, hi = append(lo, q(-1, i)), append(hi, q(1, i))
			p.face(col, solid, q(-1, i), q(1, i), q(1, i+1), q(-1, i+1))
		}
		p.face(col, solid, lo...)
		p.face(col, solid, hi...)
	case "ball":
		q := func(i, j int) world.Vec {
			s, c := math.Sincos(math.Pi * float64(i) / 8)
			u, v := math.Sincos(2 * math.Pi * float64(j) / 12)
			return w(s*v, c, s*u)
		}
		for i := range 8 {
			for j := range 12 {
				p.face(col, solid, q(i, j), q(i+1, j), q(i+1, j+1), q(i, j+1))
			}
		}
	default:
		for i := range 3 {
			for _, s := range [2]float64{-1, 1} {
				q := func(u, v float64) world.Vec {
					var c [3]float64
					c[i], c[(i+1)%3], c[(i+2)%3] = s, u, v
					return w(c[0], c[1], c[2])
				}
				p.face(col, solid, q(-1, -1), q(1, -1), q(1, 1), q(-1, 1))
			}
		}
	}
}

// draw пишет сетку в папку. now — чем игра отличается от файла.
func draw(root *Item, dir string, t turn, now *Now, w *world.World) error {
	p := &pic{}
	var down func(i *Item, path []string)
	down = func(i *Item, path []string) {
		for _, k := range i.Kids {
			q := append(slices.Clip(path), k.Name())
			name := strings.Join(q, "/")
			if now.gone(name) {
				continue
			}
			if shape, ok := solids[k.Class]; ok {
				if c, ok := now.paint(name, k, t); ok {
					k.Has["Color"] = c
				}
				p.add(k, shape, name, t)
			}
			down(k, q)
		}
	}
	for _, k := range root.Kids {
		if k.Class == "Workspace" {
			down(k, nil)
		}
	}
	for _, x := range now.New {
		p.box(x)
	}
	b := make([]byte, 0, 4*len(p.pos))
	for _, x := range p.pos {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
	}
	var ids []byte
	for _, x := range p.part {
		ids = binary.LittleEndian.AppendUint32(ids, x)
	}
	var fields []world.Place
	for _, q := range w.Places {
		if q.Kind == "field" {
			fields = append(fields, q)
		}
	}
	js, _ := json.Marshal(fields)
	os.MkdirAll(dir, 0o700)
	for n, b := range map[string][]byte{"pos.bin": b, "col.bin": p.col, "part.bin": ids, "places.json": js} {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}
