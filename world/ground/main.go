// ground считает вид сверху по карте: цвет и высоту земли в каждой клетке. Нужен только тестам.
//
//	go run ./world/ground -in bss.json -out ground
//
// Рядом с -out появятся три файла: .json (размеры сетки), .rgba (цвет) и .h32 (высоты).
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"strings"

	"flozmacro/world"
)

type grid struct {
	R0, A0, Step float64
	Wide, Long   int
}

func main() {
	in := flag.String("in", "bss.json", "карта, которую сделал world/studio")
	out := flag.String("out", "ground", "куда писать, без расширения")
	step := flag.Float64("step", .5, "клетка, студов")
	box := flag.String("box", "-480,-625,380,60", "R0,A0,R1,A1")
	flag.Parse()
	var r0, a0, r1, a1 float64
	if _, err := fmt.Sscanf(*box, "%g,%g,%g,%g", &r0, &a0, &r1, &a1); err != nil {
		log.Fatal("-box: ", err)
	}
	w, err := world.Load(*in)
	if err != nil {
		log.Fatal(err)
	}
	g := grid{r0, a0, *step, int((r1 - r0) / *step), int((a1 - a0) / *step)}
	floor, top, look := g.draw(w)
	b, _ := json.MarshalIndent(g, "", "  ")
	h := make([]byte, 0, len(floor)*8)
	for i := range floor {
		h = binary.LittleEndian.AppendUint32(h, math.Float32bits(float32(floor[i])))
		h = binary.LittleEndian.AppendUint32(h, math.Float32bits(float32(top[i])))
	}
	for name, data := range map[string][]byte{".json": b, ".rgba": look, ".h32": h} {
		if err := os.WriteFile(*out+name, data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println(g.Wide, "x", g.Long)
}

// draw: floor — верх крупных частей (уже 30 студов не считаются), top — верх всего, что начинается не выше 12 студов
// над полом: стенки, заборы, фургон. Цвет берётся у top; у цветов на полях прозрачность 0, их цвет в игре меняется.
func (g grid) draw(w *world.World) (floor, top []float64, look []byte) {
	n := g.Wide * g.Long
	floor, top, look = make([]float64, n), make([]float64, n), make([]byte, n*4)
	for i := range floor {
		floor[i], top[i] = -99, -99
	}
	for i := range w.Parts {
		p := &w.Parts[i]
		s := p.Size
		if !p.Ghost && p.Look != "" && min(max(s[0], s[1]), max(s[1], s[2]), max(s[0], s[2])) > 30 {
			g.each(p, func(i int, _, hi float64) { floor[i] = max(floor[i], hi) })
		}
	}
	for i := range w.Parts {
		p := &w.Parts[i]
		_, hex, ok := strings.Cut(p.Look, "#")
		var c [3]byte
		if !ok || p.Ghost && p.Rough {
			continue
		}
		if k, _ := fmt.Sscanf(hex, "%02x%02x%02x", &c[0], &c[1], &c[2]); k != 3 {
			continue
		}
		g.each(p, func(i int, lo, hi float64) {
			if lo < floor[i]+12 && hi > top[i] {
				top[i] = hi
				copy(look[i*4:], []byte{c[0], c[1], c[2], 255})
			}
		})
	}
	for _, f := range w.Places {
		if f.Kind != "field" {
			continue
		}
		for y := max(0, int((f.Box[1]-g.A0)/g.Step)); y < min(g.Long, int((f.Box[3]-g.A0)/g.Step)); y++ {
			for x := max(0, int((f.Box[0]-g.R0)/g.Step)); x < min(g.Wide, int((f.Box[2]-g.R0)/g.Step)); x++ {
				if i := y*g.Wide + x; top[i] < f.At.H+1.5 {
					copy(look[i*4:], []byte{0, 0, 0, 0})
				}
			}
		}
	}
	return
}

// each зовёт do для каждой клетки, над серединой которой лежит часть.
func (g grid) each(p *world.Part, do func(i int, lo, hi float64)) {
	var er, ea float64
	for k, a := range p.Axes {
		er += math.Abs(a.R) * p.Size[k] / 2
		ea += math.Abs(a.A) * p.Size[k] / 2
	}
	for y := max(0, int((p.At.A-ea-g.A0)/g.Step)); y < min(g.Long, int((p.At.A+ea-g.A0)/g.Step)+1); y++ {
		for x := max(0, int((p.At.R-er-g.R0)/g.Step)); x < min(g.Wide, int((p.At.R+er-g.R0)/g.Step)+1); x++ {
			if lo, hi, ok := p.Span(g.R0+(float64(x)+.5)*g.Step, g.A0+(float64(y)+.5)*g.Step); ok {
				do(y*g.Wide+x, lo, hi)
			}
		}
	}
}
