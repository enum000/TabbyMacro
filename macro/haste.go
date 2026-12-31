package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/png"
	"math"
	"time"
)

// Haste меняет скорость персонажа посреди дороги, поэтому время шагов считается от неё: каждый уровень даёт +10%.
// Уровень виден в ряду значков слева вверху: бегущий человечек и число, без числа это один уровень.

const (
	iconPitch = 47.5 // шаг значков
	iconSize  = 47
	iconTop   = 73
)

//go:embed pictures/haste.png
var hastePNG []byte

// runner — силуэт человечка: 1 там, где он, 0 на фоне.
var runner = func() (m [iconSize][iconSize]float64) {
	img, err := png.Decode(bytes.NewReader(hastePNG))
	if err != nil {
		panic(err)
	}
	for y := range m {
		for x := range m[y] {
			v, _, _, _ := img.At(x, y).RGBA()
			m[y][x] = float64(v) / 0xffff
		}
	}
	return
}()

func hasteArea(size image.Point) image.Rectangle {
	return image.Rect(0, iconTop, 27*iconSize, iconTop+iconSize).Intersect(image.Rectangle{Max: size})
}

// readHaste возвращает уровень Haste, 0 если его нет, и -1, если значок есть, а число не прочиталось.
func readHaste(img *image.RGBA) int {
	n, _ := findHaste(img)
	return n
}

// findHaste говорит ещё и где значок.
func findHaste(img *image.RGBA) (int, image.Rectangle) {
	b := img.Bounds()
	if b.Dy() < iconSize {
		return 0, image.Rectangle{}
	}
	for i := 0; ; i++ {
		x := b.Min.X + int(iconPitch*float64(i)+.5)
		if x+iconSize > b.Max.X {
			return 0, image.Rectangle{}
		}
		tile := image.Rect(x, b.Min.Y, x+iconSize, b.Min.Y+iconSize)
		if likeRunner(img, tile) > .75 {
			return iconNumber(img, tile), tile
		}
	}
}

// likeRunner сравнивает значок с силуэтом построчно. Верх значка темнеет, пока время уходит, и человечек там светлее фона,
// а внизу темнее, поэтому знак сходства не важен.
func likeRunner(img *image.RGBA, tile image.Rectangle) float64 {
	sum, all := 0.0, 0.0
	for y := 3; y < 44; y++ {
		n := iconSize
		if y >= 26 { // справа внизу число
			n = 22
		}
		var row [iconSize]float64
		var mr, mm float64
		for x := range n {
			c := at(img, tile.Min.X+x, tile.Min.Y+y)
			row[x] = .299*float64(c.r) + .587*float64(c.g) + .114*float64(c.b)
			mr, mm = mr+row[x]/float64(n), mm+runner[y][x]/float64(n)
		}
		var rr, vv, rm float64
		for x := range n {
			dr, dm := row[x]-mr, runner[y][x]-mm
			rr, vv, rm = rr+dr*dr, vv+dm*dm, rm+dr*dm
		}
		if vv < .8 {
			continue
		}
		if all += vv; rr/float64(n) > 36 {
			sum += math.Abs(rm) / math.Sqrt(rr*vv) * vv
		}
	}
	return sum / all
}

// iconNumber читает число в правом нижнем углу значка: белые цифры в чёрной обводке после знака «x».
func iconNumber(img *image.RGBA, tile image.Rectangle) int {
	if !resized.Load() {
		return iconDigits(img, tile, 200, 0)
	}
	n := -1
	for _, from := range []int{200, 215, 185} { // при другом масштабе цифры мельче: лучше не понять, чем спутать 3 и 6
		if v := iconDigits(img, tile, from, 1.2); v > 1 {
			return v
		} else if from == 200 {
			n = v
		}
	}
	return n
}

// iconDigits: во сколько раз цифра должна быть похожа больше, чем любая другая, говорит sure.
func iconDigits(img *image.RGBA, tile image.Rectangle, from int, sure float64) int {
	n, found := 0, false
	for _, g := range glyphs(img, tile, from) {
		b := g.box
		if b.Min.X <= tile.Min.X || b.Max.X >= tile.Max.X || b.Max.Y >= tile.Max.Y || b.Min.Y < tile.Min.Y+22 || b.Dy() < 9 {
			continue
		}
		if b.Dy() < 13 { // сам «x» и просветы в силуэте ниже цифр
			continue
		}
		found = true
		best, next, char := 9.0, 9.0, byte('1')
		if b.Dx() > 4 {
			for _, s := range glyphSamples() {
				d := g.far(s)
				if s.char == '/' {
					continue
				}
				if d < best {
					if s.char != char {
						next = best
					}
					best, char = d, s.char
				} else if s.char != char {
					next = min(next, d)
				}
			}
			if best > .25 || next < best*sure {
				return -1
			}
		}
		n = n*10 + int(char-'0')
	}
	switch {
	case !found:
		return 1
	case n < 2 || n > 10:
		return -1
	}
	return n
}

const paceEvery = 45 * time.Millisecond

// pace — с какой скоростью персонаж бежит сейчас, студов в секунду. Смотрит почти без пауз, пока персонаж идёт.
func (e *Engine) pace() float64 {
	now := e.g.Now()
	if now.Sub(e.paceAt) < paceEvery && e.speed > 0 {
		return e.speed
	}
	w := e.whole.Load()
	if w != nil && w == e.paceOn && now.Sub(w.at) < wideFresh && e.speed > 0 { // на этом снимке скорость уже прочитана
		return e.speed
	}
	e.paceAt, e.paceOn = now, w
	menu, ok := e.movespeed()
	e.lookHaste()
	was, guess, since, old := e.meter.lag, e.meter.guess, e.meter.since, e.meter.menu
	v := e.meter.read(now, menu, e.haste, e.Config().Speed)
	if v != e.speed && e.speed > 0 {
		from := e.hasteAt // скорость поменялась вместе со значком, а поверил ему макрос позже
		if guess && !e.meter.guess && e.meter.menu == old {
			from = since // значок обманул, и всё это время скорость была прежней
		}
		if now.Sub(from) < lateMax {
			e.lates = append(e.lates, late{from, now, v - e.speed})
		}
	}
	if e.meter.lag != was {
		e.note(fmt.Sprintf("Меню показало новую скорость на %d мс позже значка", e.meter.lag.Milliseconds()))
	}
	if e.speed != v || e.seen != ok {
		if math.Abs(v-e.speed) > .5 {
			e.note(fmt.Sprintf("Скорость %.1f, в меню %.1f, Haste %d", v, menu, e.haste))
		}
		e.speed, e.seen = v, ok
		haste := int(e.haste)
		e.set(func(s *State) { s.Speed, s.Haste = v, haste })
	}
	return v
}

const lateMax = 700 * time.Millisecond

// late: с from до to макрос считал, что персонаж бежит на diff студов в секунду медленнее, чем на самом деле.
type late struct {
	from, to time.Time
	diff     float64
}

// lateBy — сколько студов из-за этого не посчитано с того времени, как нажаты нынешние клавиши.
func (e *Engine) lateBy(since time.Time) (studs float64) {
	for _, l := range e.lates {
		if l.from.Before(since) {
			l.from = since
		}
		if l.to.After(l.from) {
			studs += l.diff * l.to.Sub(l.from).Seconds()
		}
	}
	e.lates = nil
	return studs
}

// lookHaste обновляет уровень Haste по значку.
func (e *Engine) lookHaste() {
	size, ok := e.g.Window()
	if !ok {
		return
	}
	img, err := e.glimpse(hasteArea(size))
	if err != nil {
		return
	}
	n := readHaste(img)
	if n != e.icon {
		e.icon, e.hasteAt = n, e.paceAt
	}
	switch {
	case n > 0:
		e.haste, e.noHaste = level(n), 0
	case n < 0:
		e.haste, e.noHaste = max(e.haste, 1), 0
	default: // значок мог на мгновение чем-то закрыться
		if e.noHaste++; e.noHaste >= 6 {
			e.haste = 0
		}
	}
}

type level int

func (l level) speed() float64 { return 1 + .1*float64(l) }

// Pace — с этого времени дорога записана с такой скоростью. В старых записях есть только уровень Haste.
type Pace struct {
	Ms    int     `json:"ms"`
	Haste level   `json:"haste"`
	Speed float64 `json:"speed,omitempty"`
}

// paceAt — скорость при записи в этот момент; base — обычная скорость из настроек.
func paceAt(list []Pace, ms, base float64) float64 {
	v := base
	for _, p := range list {
		if float64(p.Ms) <= ms {
			if v = p.Speed; v == 0 {
				v = base * p.Haste.speed()
			}
		}
	}
	return v
}

type span struct{ from, to float64 }

// flights — когда персонаж летит. На полёт с пушки и на глайдере Haste не действует, время там менять нельзя.
// Глайдер раскрывается вторым прыжком в воздухе и складывается следующим; если после него долго ничего не нажато, персонаж приземлился.
func flights(evs []Event) (out []span) {
	air, cannon := -1.0, false
	jump := -9999
	held := map[Key]bool{}
	idle := 0 // с какого времени не нажата ходьба
	land := func(ms int) {
		if air >= 0 {
			out = append(out, span{air, float64(ms)})
		}
		air, cannon = -1, false
	}
	for i, ev := range evs {
		wait := 600
		if cannon {
			if wait = 2500; isWalk(ev.Key) && ev.Down && !glides(evs[i:]) { // без глайдера пушка несёт около двух секунд
				wait = 1500
			}
		}
		if air >= 0 && len(held) == 0 && ev.Ms-idle > wait && ev.Key != KeySpace {
			land(ev.Ms)
		}
		switch {
		case isWalk(ev.Key) && ev.Down:
			held[ev.Key] = true
		case isWalk(ev.Key):
			if delete(held, ev.Key); len(held) == 0 {
				idle = ev.Ms
			}
		case ev.Key == KeyE && ev.Down:
			if air < 0 {
				air = float64(ev.Ms)
			}
			cannon, idle = true, ev.Ms
		case ev.Key == KeySpace && ev.Down:
			switch double := ev.Ms-jump < 600; {
			case double:
				if air < 0 {
					air = float64(ev.Ms)
				}
				cannon = false
			case air >= 0 && !cannon:
				land(ev.Ms)
			}
			jump, idle = ev.Ms, ev.Ms
		}
	}
	if air >= 0 {
		out = append(out, span{air, math.Inf(1)})
	}
	return out
}

// glides — раскроют ли ещё глайдер в этом же полёте.
func glides(evs []Event) bool {
	jump := -9999
	for _, ev := range evs {
		if ev.Ms-evs[0].Ms > 3000 {
			break
		}
		if ev.Key == KeySpace && ev.Down {
			if ev.Ms-jump < 600 {
				return true
			}
			jump = ev.Ms
		}
	}
	return false
}

func flying(list []span, ms float64) bool {
	for _, s := range list {
		if ms >= s.from && ms < s.to {
			return true
		}
	}
	return false
}

// gait — с какой скоростью макрос считал шаги: по ней видно, почему персонаж куда-то не дошёл.
func (e *Engine) gait() string {
	return fmt.Sprintf("Скорость %.1f, в меню %.1f, Haste %d", e.speed, e.meter.menu, e.haste)
}
