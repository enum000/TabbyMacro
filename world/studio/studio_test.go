package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"flozmacro/world"
)

// dump печатает детали так же, как это делает чужая независимая программа (tools/oracle): с ней и сравниваем.
func dump(root *Item) (out []string) {
	th := func(v float64) int { return int(math.Copysign(math.Floor(math.Abs(float64(float32(v)*1000))+.5), v)) }
	var down func(i *Item)
	down = func(i *Item) {
		f, ok1 := i.Has["CFrame"].(Frame)
		s, ok2 := i.Has["Size"].([3]float64)
		if ok1 && ok2 {
			var n []string
			for _, v := range append(append(f.At[:], f.Rot[:]...), s[:]...) {
				n = append(n, fmt.Sprint(th(v)))
			}
			shape, touch := -1, -1
			if v, ok := i.Has["Shape"].(int); ok {
				shape = v
			}
			if v, ok := i.Has["CanCollide"].(bool); ok {
				if touch = 0; v {
					touch = 1
				}
			}
			line := fmt.Sprintf("%s\t%s\t[%s]\t%d\t%d\t", i.Class, strings.NewReplacer("\n", " ", "\t", " ").Replace(i.Name()), strings.Join(n, ", "), shape, touch)
			list, err := i.Physics()
			switch {
			case err != nil:
				line += "-"
			case len(list) == 0:
				line += "BLOCK"
			}
			for _, m := range list {
				lo, hi := [3]float64{1e9, 1e9, 1e9}, [3]float64{-1e9, -1e9, -1e9}
				for _, q := range m.pts {
					for k := range q {
						lo[k], hi[k] = min(lo[k], q[k]), max(hi[k], q[k])
					}
				}
				v := 0.0
				for _, f := range m.faces {
					v += dot(m.pts[f[0]], cross(m.pts[f[1]], m.pts[f[2]]))
				}
				line += fmt.Sprintf("[%d %d [%d, %d, %d, %d, %d, %d] %.3f]", len(m.pts), len(m.faces), th(lo[0]), th(lo[1]), th(lo[2]), th(hi[0]), th(hi[1]), th(hi[2]), math.Abs(v)/6)
			}
			out = append(out, line)
		}
		for _, k := range i.Kids {
			down(k)
		}
	}
	down(root)
	return
}

// RBX_DUMP=файл печатает детали любого файла в RBX_OUT.
func TestDump(t *testing.T) {
	p := os.Getenv("RBX_DUMP")
	if p == "" {
		t.Skip()
	}
	r, err := open(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("RBX_OUT"), []byte(strings.Join(dump(r), "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func scene(t testing.TB, name string) *Item {
	r, err := open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Обе записи одной карты читаются одинаково и так же, как их прочитала чужая программа.
func TestFormats(t *testing.T) {
	want, err := os.ReadFile("testdata/pine.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pine.rbxl", "pine.rbxlx"} {
		if got := strings.Join(dump(scene(t, name)), "\n") + "\n"; got != string(want) {
			t.Errorf("%s прочитан иначе", name)
		}
	}
}

func prepare(t testing.TB) ([]world.Part, []field, *world.World, []*world.Road) {
	fs, err := fields("map-studs.json")
	if err != nil {
		t.Fatal(err)
	}
	base, err := world.Load("../data/pine.json")
	if err != nil {
		t.Fatal(err)
	}
	roads, err := world.Roads("../../macro/testdata/roads")
	if err != nil || len(roads) == 0 {
		t.Fatal("нет дорог", err)
	}
	return gather(scene(t, "pine.rbxl"), nil, false).Parts, fs, base, roads
}

// Как бы ни лежала карта в файле, она встаёт на место, и записанные дороги по ней проходят.
func TestPlacing(t *testing.T) {
	t.Parallel()
	parts, fs, base, roads := prepare(t)
	for n := range 8 {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			placing(t, n, parts, fs, base, roads)
		})
	}
}

func placing(t *testing.T, n int, parts []world.Part, fs []field, base *world.World, roads []*world.Road) {
	rnd := rand.New(rand.NewPCG(1, uint64(n)))
	away := turn{n % 4, world.Vec{R: rnd.Float64()*2000 - 1000, A: rnd.Float64()*2000 - 1000, H: rnd.Float64()*200 - 100}}
	var moved []world.Part
	for _, p := range parts {
		p = away.part(p)
		if strings.Contains(p.Name, "FlowerZones/") {
			p.At = p.At.Add(world.Vec{R: rnd.Float64()*6 - 3, A: rnd.Float64()*6 - 3}) // наша картинка неточна
			if n >= 4 {
				p.Name = "Part" // названий может не быть
			}
		}
		moved = append(moved, p)
	}
	at, found, err := place(moved, fs)
	if err != nil {
		t.Fatal(err)
	}
	w, err := settle(moved, at, found, base, fs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nudge(w, roads); err != nil {
		t.Fatal(err)
	}
	_, list := cost(w, roads)
	bad := 0
	for _, o := range list {
		if far := slices.Contains([]string{"Mountain Top", "Blue Flower", "Spider", "Pumpkin"}, o.Road.Name); !o.OK() && !far { // эти места в модели ещё не построены
			bad++
			t.Log(o)
		}
	}
	if len(found) < 12 || bad > 0 || len(list) < 20 {
		t.Errorf("поворот %d: полей %d, дорог %d, мимо %d", n%4, len(found), len(list), bad)
	}
}

// Испорченный файл даёт ошибку, а не падение.
func TestBroken(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewPCG(3, 4))
	for _, name := range []string{"pine.rbxl", "pine.rbxlx"} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		read := readBinary
		if strings.HasSuffix(name, "x") {
			read = readXML
		}
		for range 120 {
			c := slices.Clone(b)
			for range 1 + rnd.IntN(4) {
				c[rnd.IntN(len(c))] = byte(rnd.Uint32())
			}
			if rnd.IntN(3) == 0 {
				c = c[:rnd.IntN(len(c))]
			}
			if r, err := read(c); err == nil {
				gather(r, nil, true)
			}
		}
	}
	whole := gather(scene(t, "pine.rbxl"), nil, true)
	var forms []string
	var down func(i *Item)
	down = func(i *Item) {
		if s, _ := i.Has["Shared"].(string); len(s) > 20 {
			forms = append(forms, s)
		}
		for _, k := range i.Kids {
			down(k)
		}
	}
	down(scene(t, "pine.rbxl"))
	if len(whole.Parts) == 0 || len(forms) < 20 {
		t.Fatal("в образце нет сложных форм")
	}
	for range 4000 { // распакованную запись формы портим отдельно: снаружи её прикрывает сжатие
		s := forms[rnd.IntN(len(forms))]
		if s[6] != 8 {
			continue
		}
		b, err := unzstd([]byte(s[12:]), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		for range 1 + rnd.IntN(3) {
			b[rnd.IntN(len(b))] = byte(rnd.Uint32())
		}
		list, err := hulls8(&tape{b: b})
		for _, m := range list {
			if err == nil {
				m.solid()
			}
		}
	}
}
