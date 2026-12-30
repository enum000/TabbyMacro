package main

import (
	"math"
	"sync"
)

// leg — пройти столько-то студов, держа эти клавиши.
type leg struct {
	keys  []Key
	studs float64
}

type pattern struct {
	name string
	legs func(size int) []leg
}

// Все рисунки замкнуты и лежат вокруг точки, где персонаж начал: это середина поля.
var patterns = map[string]pattern{
	"snake": {"Змейка", func(size int) []leg {
		w, step := 8+6*float64(size), 5.0
		var out []leg
		rows := 2 + size
		side := []Key{KeyD, KeyA}
		run := func(dir Key) {
			for i := 0; i < rows; i++ {
				out = append(out, leg{[]Key{side[len(out)/2%2]}, w}, leg{[]Key{dir}, step})
			}
		}
		run(KeyW)
		run(KeyS)
		// начало в середине поля, поэтому сначала в угол рисунка, а в конце обратно
		deep := step * float64(rows)
		in := []leg{{[]Key{KeyA}, w / 2}, {[]Key{KeyS}, deep / 2}}
		return append(append(in, out...), leg{[]Key{KeyD}, w / 2}, leg{[]Key{KeyW}, deep / 2})
	}},
	"squares": {"Квадраты", func(size int) []leg {
		var out []leg
		for i := 1; i <= size+1; i++ {
			a := 6 * float64(i)
			out = append(out, leg{[]Key{KeyW}, a}, leg{[]Key{KeyD}, a}, leg{[]Key{KeyS}, a}, leg{[]Key{KeyA}, a},
				leg{[]Key{KeyS}, a}, leg{[]Key{KeyA}, a}, leg{[]Key{KeyW}, a}, leg{[]Key{KeyD}, a})
		}
		return out
	}},
	"star": {"Звезда", func(size int) []leg {
		a := 6 + 5*float64(size)
		var out []leg
		for _, d := range [][2][]Key{{{KeyW}, {KeyS}}, {{KeyW, KeyD}, {KeyS, KeyA}}, {{KeyD}, {KeyA}}, {{KeyS, KeyD}, {KeyW, KeyA}}} {
			out = append(out, leg{d[0], a}, leg{d[1], 2 * a}, leg{d[0], a})
		}
		return out
	}},
	"smart": {"Умный", func(size int) []leg { // настоящую дорогу он выбирает на ходу, см. smart.go, а это его границы
		a := wiseRound(size)
		return []leg{{[]Key{KeyW}, a}, {[]Key{KeyD}, a}, {[]Key{KeyS}, 2 * a}, {[]Key{KeyA}, 2 * a}, {[]Key{KeyW}, 2 * a}, {[]Key{KeyD}, a}, {[]Key{KeyS}, a}}
	}},
	"stand": {"Стоять", func(int) []leg { return []leg{{nil, 30}} }},
}

func init() {
	patterns["natro"] = pattern{"Как в Natro", func(int) []leg { return nil }} // какой именно, решает поле, см. Config.pattern
	for id := range natroPatterns() {
		patterns[id] = pattern{natroPatternName(id), func(size int) []leg {
			return natroLegs(id, natroSizes[size], 1, 0, false, false)
		}}
	}
}

// patternShapes — дорога каждого рисунка точками x, y подряд, для картинок в меню. Вверх на картинке — вперёд в игре.
var patternShapes = sync.OnceValue(func() map[string][]float64 {
	out := map[string][]float64{}
	for id := range natroPatterns() {
		out[id] = walkLine(natroLegs(id, natroSizes[3], 2, 0, false, false))
	}
	out["star"] = walkLine(patterns["star"].legs(3))
	return out
})

func walkLine(legs []leg) []float64 {
	x, y := 0.0, 0.0
	out := []float64{0, 0}
	for _, l := range legs {
		dx, dy := way(l.keys)
		if dx == 0 && dy == 0 || l.studs == 0 {
			continue
		}
		x, y = x+dx*l.studs, y-dy*l.studs
		out = append(out, math.Round(x*10)/10, math.Round(y*10)/10)
	}
	return out
}
