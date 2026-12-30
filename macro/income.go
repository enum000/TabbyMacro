package main

import (
	"image"
	"image/color"
	"strconv"
	"time"
)

// Сколько мёда принёс макрос: число Honey вверху экрана читается теми же образцами, что и пыльца.

const (
	incomeEvery = 2 * time.Second
	graphEvery  = 30 * time.Second
	graphMost   = 60
)

type income struct {
	at    time.Time // когда смотрели последний раз
	guess int64     // прочитано один раз, ждёт подтверждения
	last  int64     // последнее подтверждённое число
	from  time.Time // с какого времени считаем
	made  int64     // сколько прибавилось; траты не вычитаются
	mark  int64     // сколько было на прошлой точке графика
	dotAt time.Time
}

// readHoney читает число Honey. Знаки жёлтые, поэтому сначала они переводятся в белые.
func readHoney(img *image.RGBA) (int64, bool) {
	b := img.Bounds()
	white := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := at(img, x, y)
			v := uint8(min(255, c.g*7/6))
			white.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	for _, from := range []int{165, 200, 185, 145} {
		if n, err := strconv.ParseInt(readText(white, b, glyphSamples(), from), 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}

// see принимает прочитанное число. Оно считается верным, когда следующее похоже на него.
func (i *income) see(n int64, now time.Time) bool {
	near := n >= i.guess && n-i.guess <= i.guess/50+1_000_000
	ok := i.guess > 0 && near
	i.guess = n
	if !ok {
		return false
	}
	if i.from.IsZero() {
		i.from, i.dotAt, i.last = now, now, n
	}
	if n > i.last {
		i.made += n - i.last
	}
	i.last = n
	return true
}

// perHour — мёд в час с начала работы. В первую минуту число слишком прыгает, поэтому его ещё нет.
func (i *income) perHour(now time.Time) int64 {
	d := now.Sub(i.from)
	if i.from.IsZero() || d < time.Minute {
		return 0
	}
	return int64(float64(i.made) / d.Hours())
}

// count смотрит на число Honey и обновляет счёт. bag — где полоска рюкзака.
func (e *Engine) count(bag image.Rectangle) {
	now := e.g.Now()
	if now.Sub(e.income.at) < incomeEvery || bag.Empty() {
		return
	}
	e.income.at = now
	img, err := e.glimpse(honeyBox(bag))
	if err != nil {
		return
	}
	n, ok := readHoney(img)
	if !ok || !e.income.see(n, now) {
		return
	}
	i := &e.income
	e.set(func(s *State) {
		s.Made, s.PerHour = i.made, i.perHour(now)
		if d := now.Sub(i.dotAt); d >= graphEvery {
			s.Graph = append(s.Graph, int64(float64(i.made-i.mark)/d.Hours()))
			if len(s.Graph) > graphMost {
				s.Graph = s.Graph[len(s.Graph)-graphMost:]
			}
			i.mark, i.dotAt = i.made, now
		}
	})
}
