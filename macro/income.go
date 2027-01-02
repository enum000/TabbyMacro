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

	base int64         // сколько прибавилось до первого полного круга: это пыльца, собранная ещё до запуска
	sold int64         // сколько прибавилось к концу последней сдачи
	rest time.Time     // когда она кончилась
	long time.Duration // самый долгий круг от сдачи до сдачи

	firm   int64 // число до последнего большого скачка и сколько было собрано тогда
	firmed int64
	firmAt time.Time
}

const (
	soldTail = 15 * time.Second // столько после сдачи ещё дочитывается её мёд
	leapBack = 2 * time.Minute  // скачок, который за это время вернулся обратно, был ошибкой чтения
)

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
	switch leap := n > i.last+i.last/2 || n < i.last/2; {
	case !i.firmAt.IsZero() && now.Sub(i.firmAt) < leapBack && n >= i.firm && n-i.firm <= i.firm/50+1_000_000: // цифра терялась или появлялась лишняя
		i.made, i.last, i.sold, i.firmAt = i.firmed, i.firm, min(i.sold, i.firmed), time.Time{}
	case leap && (i.firmAt.IsZero() || now.Sub(i.firmAt) >= leapBack):
		i.firm, i.firmed, i.firmAt = i.last, i.made, now
	}
	if n > i.last {
		i.made += n - i.last
	}
	i.last = n
	if !i.rest.IsZero() && now.Sub(i.rest) < soldTail {
		i.sold = i.made
	}
	return true
}

// sale: сдача кончилась. farmed — сдавал то, что собрал сам в этом запуске.
func (i *income) sale(now time.Time, farmed bool) {
	switch {
	case i.from.IsZero():
	case farmed:
		at := i.rest
		if at.IsZero() {
			at = i.from
		}
		i.long, i.rest, i.sold = max(i.long, now.Sub(at)), now, i.made
	case i.rest.IsZero(): // в рюкзаке лежало то, что собрали до запуска
		i.from, i.base = now, i.made
	}
}

// perHour — мёд в час за целые круги, от сдачи до сдачи. Раньше он делился на всё время с запуска, вместе с рюкзаком, который ещё не
// сдан, и первые час или два выходил намного меньше настоящего. До первой сдачи числа нет. Если новый круг затянулся дольше самого
// долгого, лишнее время считается: значит, что-то идёт не так.
func (i *income) perHour(now time.Time) int64 {
	d := i.rest.Sub(i.from)
	if i.from.IsZero() || i.rest.IsZero() || d < time.Minute {
		return 0
	}
	d += max(0, now.Sub(i.rest)-i.long)
	return int64(float64(i.sold-i.base) / d.Hours())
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
