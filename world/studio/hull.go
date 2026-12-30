package main

import (
	"bytes"
	"errors"
	"math"
	"slices"
)

// Столкновения сложных деталей (склеенных и сеток) Roblox хранит как набор выпуклых кусков: записи CSGPHS.

type mesh struct {
	pts   [][3]float64
	faces [][3]uint32
}

type hull struct {
	at     [3]float64
	size   [3]float64
	planes [][4]float64
}

var errHull = errors.New("неизвестная запись формы")

// hulls: ok и пустой список значит «простая коробка».
func hulls(s string) (out []mesh, err error) {
	t := &tape{b: []byte(s)}
	if !bytes.Equal(t.take(6), []byte("CSGPHS")) {
		return nil, errHull
	}
	switch v := t.u32(); v {
	case 0:
		if string(t.b) == "BLOCK" {
			return nil, nil
		}
		return nil, errHull
	case 3, 5:
	case 6:
		t.take(40)
	case 7:
		t.u8()
		t.take(40)
	case 8:
		t.u8()
		t.u8()
		b, err := unzstd(t.b, 1<<28)
		if err != nil {
			return nil, err
		}
		return hulls8(&tape{b: b})
	default:
		return nil, errHull
	}
	for len(t.b) > 0 && t.err == nil {
		t.take(int(t.u32()))
		t.take(int(t.u32()))
		n := int(t.u32()) / 3
		t.u32()
		pts := points(t, n)
		faces := make([][3]uint32, 0)
		for m := t.u32() / 3; m > 0 && t.err == nil; m-- {
			faces = append(faces, [3]uint32{t.u32(), t.u32(), t.u32()})
		}
		if t.err != nil {
			return nil, t.err
		}
		out = append(out, mesh{pts, faces})
	}
	return out, t.err
}

func points(t *tape, n int) (out [][3]float64) {
	for ; n > 0 && t.err == nil; n-- {
		out = append(out, [3]float64{t.f32(), t.f32(), t.f32()})
	}
	return
}

// solid превращает точки и треугольники выпуклого куска в плоскости вокруг его середины.
func (m mesh) solid() (h hull, ok bool) {
	pts, faces := m.pts, m.faces
	lo, hi := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	var mid [3]float64
	for _, p := range pts {
		for k, x := range p {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return h, false
			}
			lo[k], hi[k], mid[k] = min(lo[k], x), max(hi[k], x), mid[k]+x/float64(len(pts))
		}
	}
	if len(pts) < 4 {
		return h, false
	}
	for k := range lo {
		h.at[k], h.size[k] = (lo[k]+hi[k])/2, hi[k]-lo[k]
	}
	for _, f := range faces {
		if int(max(f[0], f[1], f[2])) >= len(pts) {
			return h, false
		}
		a, b, c := pts[f[0]], pts[f[1]], pts[f[2]]
		n := cross(sub(b, a), sub(c, a))
		l := math.Sqrt(dot(n, n))
		if l < 1e-9 {
			continue
		}
		n = [3]float64{n[0] / l, n[1] / l, n[2] / l}
		if dot(n, sub(a, mid)) < 0 {
			n = [3]float64{-n[0], -n[1], -n[2]}
		}
		q := [4]float64{n[0], n[1], n[2], math.Inf(-1)}
		for _, p := range pts { // чуть неровная грань не должна срезать кусок
			q[3] = max(q[3], dot(n, sub(p, h.at)))
		}
		if !slices.ContainsFunc(h.planes, func(o [4]float64) bool {
			return o[0]*q[0]+o[1]*q[1]+o[2]*q[2] > .9999 && math.Abs(o[3]-q[3]) < .01
		}) {
			h.planes = append(h.planes, q)
		}
	}
	return h, len(h.planes) >= 4
}

func sub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func dot(a, b [3]float64) float64    { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// stretch тянет кусок вместе с деталью: Size / InitialSize.
func (h hull) stretch(k [3]float64) hull {
	o := hull{}
	for i := range k {
		o.at[i], o.size[i] = h.at[i]*k[i], h.size[i]*k[i]
	}
	for _, q := range h.planes {
		n := [3]float64{q[0] / k[0], q[1] / k[1], q[2] / k[2]}
		l := math.Sqrt(dot(n, n))
		o.planes = append(o.planes, [4]float64{n[0] / l, n[1] / l, n[2] / l, q[3] / l})
	}
	return o
}

// hulls8 — новая запись: часть кусков лежит как есть, у остальных треугольники сжаты обходом граней (edgebreaker).
func hulls8(t *tape) (out []mesh, err error) {
	count, points8, faces8 := int(t.u32()), int(t.u32()), int(t.u32())
	t.u32()
	t.u32()
	raw, bits, long := t.u32(), t.u32(), int(t.u32())
	t.u32()
	t.take(24)
	if raw != 0 {
		list := func() (x []uint32) {
			for n := t.u32(); n > 0 && t.err == nil; n-- {
				x = append(x, t.u32())
			}
			return
		}
		last := func(x []uint32) int {
			if len(x) == 0 {
				return 0
			}
			return int(x[len(x)-1])
		}
		ends := list()
		var idx []uint32
		for n := last(ends); n > 0 && t.err == nil; n-- {
			idx = append(idx, t.u32())
		}
		tops := list()
		pts := points(t, last(tops)/3)
		for i := 1; i < min(len(ends), len(tops)) && t.err == nil; i++ {
			f0, f1, p0, p1 := int(ends[i-1]), int(ends[i]), int(tops[i-1])/3, int(tops[i])/3
			if f0 > f1 || p0 > p1 || f1 > len(idx) || p1 > len(pts) {
				return nil, errHull
			}
			out = append(out, mesh{pts[p0:p1], triples(idx[f0:f1])})
		}
	}
	code := t.take(long)
	pts := points(t, points8)
	if t.err != nil {
		return nil, t.err
	}
	if faces8 > len(code)*8+count+1 { // на каждую грань уходит хотя бы бит
		return nil, errHull
	}
	d := &breaker{code: bitTape{b: code, left: int(bits)}, twin: make([]int, 3*faces8), idx: make([]uint32, 3*faces8)}
	for range count {
		f0, p0 := d.face, d.seen
		if err := d.hull(); err != nil {
			return nil, err
		}
		if d.seen > len(pts) {
			return nil, errHull
		}
		out = append(out, mesh{pts[p0:d.seen], triples(d.idx[3*f0 : 3*d.face])})
	}
	return out, nil
}

func triples(x []uint32) (out [][3]uint32) {
	for i := 0; i+2 < len(x); i += 3 {
		out = append(out, [3]uint32{x[i], x[i+1], x[i+2]})
	}
	return
}

// bitTape отдаёт биты словами по 32, старшие вперёд; в последнем слове биты прижаты к младшему краю.
type bitTape struct {
	b    []byte
	left int
	word uint32
	n    int
}

func (t *bitTape) bit() (uint32, bool) {
	if t.n == 0 {
		if t.left <= 0 || len(t.b) < 4 {
			return 0, false
		}
		t.word = uint32(t.b[0]) | uint32(t.b[1])<<8 | uint32(t.b[2])<<16 | uint32(t.b[3])<<24
		t.n = min(t.left, 32)
		t.b, t.left = t.b[4:], t.left-t.n
	}
	t.n--
	return t.word >> t.n & 1, true
}

const (
	unset = -3
	busy  = -2
	edge  = -1
)

type breaker struct {
	code       bitTape
	twin       []int // ребро напротив или unset, busy, edge
	idx        []uint32
	face, seen int
	steps      int
}

func next(e int) int { return e/3*3 + (e+1)%3 }
func prev(e int) int { return e/3*3 + (e+2)%3 }

func (d *breaker) hull() error {
	if d.face*3+3 > len(d.twin) {
		return errHull
	}
	e := 3 * d.face
	d.twin[e], d.twin[e+1], d.twin[e+2] = edge, unset, edge
	d.idx[e], d.idx[e+1], d.idx[e+2] = 0, 1, 2
	d.face++
	n := uint32(3)
	if err := d.walk(&n, e+1, 0); err != nil {
		return err
	}
	d.seen += int(n)
	return nil
}

func (d *breaker) walk(n *uint32, at, deep int) error {
	for {
		if d.face*3+3 > len(d.twin) || deep > 1e4 || d.steps > 1e8 {
			return errHull
		}
		e := 3 * d.face
		d.face++
		d.twin[e], d.twin[e+1], d.twin[e+2] = at, unset, unset
		d.twin[at] = e
		d.idx[e+1], d.idx[e+2] = d.idx[prev(at)], d.idx[next(at)]
		at = e + 1
		b, ok := d.code.bit()
		if !ok {
			return errHull
		}
		if b == 0 { // новая вершина
			d.idx[e] = *n
			d.twin[next(at)] = edge
			*n++
			continue
		}
		b1, _ := d.code.bit()
		b2, ok := d.code.bit()
		if !ok {
			return errHull
		}
		switch b1<<1 | b2 {
		case 0: // разветвление
			if err := d.walk(n, at, deep+1); err != nil {
				return err
			}
			at = next(at)
		case 1:
			d.twin[at] = busy
			at = next(at)
		case 2:
			d.twin[next(at)] = busy
			if !d.zip(next(at)) {
				return errHull
			}
		case 3:
			d.twin[at], d.twin[next(at)] = busy, busy
			if !d.zip(next(at)) {
				return errHull
			}
			return nil
		}
	}
}

// zip сшивает края, пока сшиваются. false — запись повреждена и обход зациклился.
func (d *breaker) zip(at int) bool {
	step := func() bool { d.steps++; return d.steps < 1e8 }
	for d.twin[at] == busy {
		c := next(at)
		for d.twin[c] >= 0 {
			if c = next(d.twin[c]); !step() {
				return false
			}
		}
		if d.twin[c] != edge {
			break
		}
		d.twin[at], d.twin[c] = c, at
		at = prev(at)
		keep, last := d.idx[prev(c)], at
		d.idx[prev(at)] = keep
		for o := d.twin[at]; o >= 0 && c != last; {
			last = prev(o)
			d.idx[prev(last)] = keep
			if o = d.twin[last]; !step() {
				return false
			}
		}
		for d.twin[at] >= 0 && at != c {
			if at = prev(d.twin[at]); !step() {
				return false
			}
		}
	}
	return true
}
