package main

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/klauspost/compress/zstd"
)

// Чтение .rbxl и .rbxm. Файл — только данные: из него берутся места, размеры и формы деталей, скрипты пропускаются
// и никогда не выполняются.

// Item — один объект из файла: класс и те свойства, которые нужны карте.
type Item struct {
	Class  string
	Parent *Item
	Kids   []*Item
	Has    map[string]any // string, bool, int, float64, [3]float64, Frame
}

// Frame — место и поворот: три строки матрицы, как в Roblox (R00 R01 R02 / R10 ...).
type Frame struct {
	At  [3]float64
	Rot [9]float64
}

func (i *Item) Name() string { s, _ := i.Has["Name"].(string); return s }

// Physics читает запись столкновений сложной детали. Она лежит в одном из двух мест, в другом бывает пусто или заглушка.
// Пустой список без ошибки значит «простая коробка».
func (i *Item) Physics() (out []mesh, err error) {
	err = errHull
	for _, k := range []string{"Shared", "Physics"} {
		s, _ := i.Has[k].(string)
		if s == "" {
			continue
		}
		list, e := hulls(s)
		if e == nil && len(list) > 0 {
			return list, nil
		}
		if e == nil || err == errHull {
			err = e
		}
	}
	return nil, err
}

// wanted — свойства, которые читаем. Остальные, в том числе код скриптов, пропускаем.
var wanted = map[string]string{
	"Name": "Name", "CFrame": "CFrame", "size": "Size", "Size": "Size", "CanCollide": "CanCollide", "shape": "Shape", "Shape": "Shape",
	"Transparency": "Transparency", "PhysicsData": "Physics", "PhysicalConfigData": "Shared", "InitialSize": "InitialSize",
	"CollisionFidelity": "Fidelity", "MeshId": "MeshId", "MeshID": "MeshId",
	"Material": "Material", "Color3uint8": "Color",
	"MeshType": "MeshType", "Scale": "Scale", "Offset": "Offset",
}

var magic = []byte("<roblox!\x89\xff\r\n\x1a\n")

const tooLong = 1 << 30

var errShort = errors.New("файл обрывается раньше времени")

// tape читает числа подряд. Ошибку запоминает и дальше отдаёт нули.
type tape struct {
	b   []byte
	err error
}

func (t *tape) take(n int) []byte {
	if t.err == nil && (n < 0 || n > len(t.b)) {
		t.err = errShort
	}
	if t.err != nil {
		return nil
	}
	b := t.b[:n]
	t.b = t.b[n:]
	return b
}

func (t *tape) u8() byte {
	if b := t.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (t *tape) u32() uint32 {
	if b := t.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (t *tape) f32() float64 { return float64(math.Float32frombits(t.u32())) }

func (t *tape) str() []byte { return t.take(int(t.u32())) }

// mixed: n чисел по 4 байта, сначала все старшие байты, потом следующие и так далее.
func (t *tape) mixed(n int) []uint32 {
	if n > len(t.b)/4 {
		t.err = first(t.err, errShort)
		return make([]uint32, 0)
	}
	b, out := t.take(4*n), make([]uint32, n)
	if b == nil {
		return out[:0]
	}
	for i := range out {
		out[i] = uint32(b[i])<<24 | uint32(b[n+i])<<16 | uint32(b[2*n+i])<<8 | uint32(b[3*n+i])
	}
	return out
}

func first(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func (t *tape) ints(n int) []int32 {
	u := t.mixed(n)
	out := make([]int32, len(u))
	for i, x := range u {
		out[i] = int32(x>>1) ^ -int32(x&1)
	}
	return out
}

func (t *tape) refs(n int) []int32 {
	out := t.ints(n)
	for i := 1; i < len(out); i++ {
		out[i] += out[i-1]
	}
	return out
}

func (t *tape) floats(n int) []float64 {
	u := t.mixed(n)
	out := make([]float64, len(u))
	for i, x := range u {
		out[i] = float64(math.Float32frombits(x>>1 | x<<31))
	}
	return out
}

func (t *tape) vecs(n int) [][3]float64 {
	x, y, z := t.floats(n), t.floats(n), t.floats(n)
	if t.err != nil {
		return nil
	}
	out := make([][3]float64, n)
	for i := range out {
		out[i] = [3]float64{x[i], y[i], z[i]}
	}
	return out
}

var six = [6][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}, {-1, 0, 0}, {0, -1, 0}, {0, 0, -1}}

func (t *tape) frames(n int) []Frame {
	out := make([]Frame, 0, min(n, len(t.b)))
	for range n {
		var f Frame
		switch id := int(t.u8()); {
		case id == 0:
			for k := range f.Rot {
				f.Rot[k] = t.f32()
			}
		case id <= 36:
			x, y := six[(id-1)/6], six[(id-1)%6]
			z := cross(x, y)
			f.Rot = [9]float64{x[0], y[0], z[0], x[1], y[1], z[1], x[2], y[2], z[2]}
		default:
			t.err = first(t.err, fmt.Errorf("поворот %d", id))
		}
		if t.err != nil {
			return nil
		}
		out = append(out, f)
	}
	for i, v := range t.vecs(n) {
		out[i].At = v
	}
	if t.err != nil {
		return nil
	}
	return out
}

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// lz4 распаковывает один блок LZ4.
func lz4(in []byte, size int) ([]byte, error) {
	out := make([]byte, 0, min(size, 255*len(in)+16))
	bad := errors.New("сжатый кусок повреждён")
	for i := 0; i < len(in); {
		token := in[i]
		i++
		long := func(n int) (int, bool) {
			if n < 15 {
				return n, true
			}
			for i < len(in) {
				c := in[i]
				i++
				if n += int(c); c != 255 {
					return n, true
				}
			}
			return 0, false
		}
		n, ok := long(int(token >> 4))
		if !ok || n > len(in)-i || len(out)+n > size {
			return nil, bad
		}
		out = append(out, in[i:i+n]...)
		if i += n; i == len(in) {
			break
		}
		if len(in)-i < 2 {
			return nil, bad
		}
		back := int(in[i]) | int(in[i+1])<<8
		i += 2
		if n, ok = long(int(token & 15)); !ok || back == 0 || back > len(out) || len(out)+n+4 > size {
			return nil, bad
		}
		for n += 4; n > 0; n-- {
			out = append(out, out[len(out)-back])
		}
	}
	if len(out) != size {
		return nil, bad
	}
	return out, nil
}

func unzstd(in []byte, limit int) ([]byte, error) {
	d, err := zstd.NewReader(bytes.NewReader(in), zstd.WithDecoderMaxMemory(tooLong), zstd.WithDecoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	out, err := io.ReadAll(io.LimitReader(d, int64(limit)+1))
	if err == nil && len(out) > limit {
		err = errors.New("распакованный кусок длиннее обещанного")
	}
	return out, err
}

func readBinary(b []byte) (*Item, error) {
	t := &tape{b: b}
	if !bytes.Equal(t.take(len(magic)), magic) {
		return nil, errors.New("это не файл Roblox")
	}
	t.take(2 + 4 + 4 + 8)
	f := &binaryFile{kinds: map[uint32]kind{}, items: map[int32]*Item{}, root: &Item{Class: "DataModel", Has: map[string]any{}}}
	for {
		name := string(t.take(4))
		packed, size := int(t.u32()), int(t.u32())
		t.take(4)
		if t.err != nil {
			return nil, t.err
		}
		if size > tooLong {
			return nil, fmt.Errorf("кусок %q слишком большой: %d", name, size)
		}
		body := t.take(cmp.Or(packed, size))
		if t.err != nil {
			return nil, t.err
		}
		var err error
		if packed != 0 {
			if bytes.HasPrefix(body, []byte{0x28, 0xb5, 0x2f, 0xfd}) {
				body, err = unzstd(body, size)
			} else {
				body, err = lz4(body, size)
			}
			if err != nil {
				return nil, fmt.Errorf("кусок %q: %w", name, err)
			}
		}
		if name == "END\x00" {
			break
		}
		if err := f.chunk(name, &tape{b: body}); err != nil {
			return nil, fmt.Errorf("кусок %q: %w", name, err)
		}
	}
	return f.root, f.hang()
}

type kind struct {
	name string
	ids  []int32
}

type binaryFile struct {
	kinds       map[uint32]kind
	items       map[int32]*Item
	kids, above []int32
	shared      [][]byte
	root        *Item
}

func (f *binaryFile) chunk(name string, t *tape) error {
	switch name {
	case "INST":
		id, class := t.u32(), string(t.str())
		t.u8()
		k := kind{class, t.refs(int(t.u32()))}
		if t.err != nil {
			return t.err
		}
		f.kinds[id] = k
		for _, r := range k.ids {
			f.items[r] = &Item{Class: class, Has: map[string]any{}}
		}
	case "SSTR":
		t.u32()
		for n := t.u32(); n > 0 && t.err == nil; n-- {
			t.take(16)
			f.shared = append(f.shared, t.str())
		}
	case "PROP":
		k, ok := f.kinds[t.u32()]
		prop := wanted[string(t.str())]
		if ok && prop != "" {
			f.prop(k, prop, t)
		}
	case "PRNT":
		t.u8()
		n := int(t.u32())
		f.kids, f.above = append(f.kids, t.refs(n)...), append(f.above, t.refs(n)...)
	}
	return t.err
}

func (f *binaryFile) prop(k kind, prop string, t *tape) {
	n := len(k.ids)
	set := func(i int, v any) {
		if t.err == nil {
			f.items[k.ids[i]].Has[prop] = v
		}
	}
	switch kind := t.u8(); kind {
	case 0x01:
		for i := range n {
			set(i, string(t.str()))
		}
	case 0x02:
		for i := range n {
			set(i, t.u8() != 0)
		}
	case 0x04:
		for i, v := range t.floats(n) {
			set(i, v)
		}
	case 0x0e:
		for i, v := range t.vecs(n) {
			set(i, v)
		}
	case 0x10:
		for i, v := range t.frames(n) {
			set(i, v)
		}
	case 0x12:
		for i, v := range t.mixed(n) {
			set(i, int(v))
		}
	case 0x1a:
		if b := t.take(3 * n); b != nil {
			for i := range n {
				set(i, [3]byte{b[i], b[n+i], b[2*n+i]})
			}
		}
	case 0x1c:
		for i, v := range t.mixed(n) {
			if int64(v) < int64(len(f.shared)) {
				set(i, string(f.shared[v]))
			}
		}
	}
}

// hang собирает дерево.
func (f *binaryFile) hang() error {
	if len(f.kids) != len(f.above) {
		return errShort
	}
	for i, id := range f.kids {
		kid, up := f.items[id], f.items[f.above[i]]
		if up == nil {
			up = f.root
		}
		if kid == nil || kid.Parent != nil {
			return errors.New("дерево объектов повреждено")
		}
		kid.Parent = up
		up.Kids = append(up.Kids, kid)
	}
	return nil
}
