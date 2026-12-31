package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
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

// terrain — какого цвета земля слева, справа, позади и впереди от персонажа. По этому видно, где оборвалась дорога домой. Смотрит
// на последний снимок чёрного ящика: нового не делает, чтобы не задерживать ходьбу.
func (e *Engine) terrain() string {
	out := "земля"
	e.box.mu.Lock()
	var shot boxShot
	if n := len(e.box.shots); n > 0 {
		shot = e.box.shots[n-1]
	}
	e.box.mu.Unlock()
	pic, err := jpeg.Decode(bytes.NewReader(shot.jpg))
	if err != nil {
		return out
	}
	size := pic.Bounds().Size()
	r := max(size.Y/40, 1)
	for _, p := range []image.Point{{size.X/2 - size.Y/5, size.Y / 2}, {size.X/2 + size.Y/5, size.Y / 2}, {size.X / 2, size.Y * 7 / 10}, {size.X / 2, size.Y * 3 / 10}} {
		var sum [3]uint32
		n := uint32(0)
		for y := p.Y - r; y < p.Y+r; y++ {
			for x := p.X - r; x < p.X+r; x++ {
				R, G, B, _ := pic.At(x, y).RGBA()
				sum[0], sum[1], sum[2], n = sum[0]+R>>8, sum[1]+G>>8, sum[2]+B>>8, n+1
			}
		}
		out += fmt.Sprintf(" %02x%02x%02x", sum[0]/n, sum[1]/n, sum[2]/n)
	}
	return out
}
