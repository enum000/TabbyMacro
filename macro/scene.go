package main

import (
	"fmt"
	"image"
	"time"
)

var dialogGray = hexRGB(0x393b3d) // так Roblox рисует свои окна, например о потере связи

// scene — что на экране, когда ресет не сработал. Игра могла потерять связь, могла пересадить на другой сервер, где улей ещё не
// занят, а записи о сбоях раньше этого не различали.
func (e *Engine) scene() string {
	size, ok := e.g.Window()
	if !ok {
		return "После ресета: окна игры нет"
	}
	c := size.Div(2)
	area := image.Rect(c.X-size.X/5, c.Y-size.Y/5, c.X+size.X/5, c.Y+size.Y/5)
	a, errA := e.g.Capture(area)
	if e.sleep(700*time.Millisecond) != nil {
		return ""
	}
	b, errB := e.g.Capture(area)
	if errA != nil || errB != nil {
		return "После ресета: экран не снимается"
	}
	n, moved, gray := 0, 0, 0
	for y := area.Min.Y; y < area.Max.Y; y += 6 {
		for x := area.Min.X; x < area.Max.X; x += 6 {
			p, q := at(a, x, y), at(b, x, y)
			n++
			if !sameColor(p, q, 6) {
				moved++
			}
			if sameColor(q, dialogGray, 8) {
				gray++
			}
		}
	}
	bag := "нет"
	if _, ok := e.look(); ok {
		bag = "есть"
	}
	return fmt.Sprintf("После ресета: движется %d%%, серого окна %d%%, рюкзак %s", moved*100/max(1, n), gray*100/max(1, n), bag)
}
