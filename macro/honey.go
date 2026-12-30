package main

import (
	"image"
	"time"
)

// Ноль в рюкзаке ещё не конец: пчёлы доносят то, что взяли. Если после этого остаться, они начнут сдавать шар.
// Видно это по трём местам: растёт число Honey, надпись у улья красная, а число на шаре уменьшается.

const (
	honeyQuiet  = 6 * time.Second  // мёд столько не растёт, значит пчёлы закончили
	honeyStuck  = 20 * time.Second // то же, если остальное говорит, что они ещё работают
	balloonIdle = 45 * time.Second // то же, если в шаре ещё есть пыльца, а надпись красная: после ресета пчёлы раскачиваются долго
	balloonMost = time.Hour
	carryTime   = 8 * time.Second  // за сколько пчёлы доносят то, что взяли из рюкзака
	afterTime   = 12 * time.Second // шар уже пропал, а пчёлы ещё доносят мёд из него
)

type hiveWatch struct {
	hint    hiveHint
	hintAt  time.Time // с какого времени надпись такая
	busy    bool      // надпись хоть раз была красной
	honey   []bool
	honeyAt time.Time // когда число Honey менялось последний раз
	seen    bool      // число Honey вообще видно
	grew    bool
}

// is: надпись такая уже не меньше d.
func (w *hiveWatch) is(h hiveHint, now time.Time, d time.Duration) bool {
	return w.hint == h && now.Sub(w.hintAt) >= d
}

// honeyBox — серая часть плашки Honey: она стоит слева от Pollen и такая же по размеру.
func honeyBox(bag image.Rectangle) image.Rectangle {
	return bag.Sub(image.Pt(bag.Dx()*375/276, 0))
}

// honeyInk — жёлтые точки числа Honey.
func honeyInk(img *image.RGBA, r image.Rectangle) (ink []bool, n int) {
	r = r.Intersect(img.Bounds())
	ink = make([]bool, 0, r.Dx()*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := at(img, x, y)
			on := c.r >= 200 && c.g >= 170 && c.r-c.b >= 60 && c.r-c.g <= 70
			if on {
				n++
			}
			ink = append(ink, on)
		}
	}
	return ink, n
}

// watchHive смотрит, заняты ли ещё пчёлы.
func (e *Engine) watchHive(w *hiveWatch) {
	now := e.g.Now()
	if w.honeyAt.IsZero() {
		w.honeyAt = now
	}
	e.mu.Lock()
	bag := e.eye.rect
	e.mu.Unlock()
	if img, err := e.glimpse(honeyBox(bag)); err == nil && !bag.Empty() {
		ink, n := honeyInk(img, img.Bounds())
		if n >= 40 {
			if w.seen && differ(ink, w.honey) > 4 {
				w.honeyAt, w.grew = now, true
			}
			w.seen, w.honey = true, ink
		}
	}
	if h := e.hint(); h != w.hint || w.hintAt.IsZero() {
		w.hint, w.hintAt = h, now
	}
	w.busy = w.busy || w.hint == isSelling
}

// shift вычитает время, пока игру закрывало другое окно.
func (w *hiveWatch) shift(d time.Duration) {
	w.honeyAt, w.hintAt = later(w.honeyAt, d), later(w.hintAt, d)
}

func later(t time.Time, d time.Duration) time.Time {
	if t.IsZero() {
		return t
	}
	return t.Add(d)
}

// finishHoney ждёт, пока пчёлы доделают мёд. Шар они сдают только при full. t0 — когда началась сдача.
func (e *Engine) finishHoney(w *hiveWatch, t0 time.Time, full bool) error {
	defer e.want("honey")()
	defer e.set(func(s *State) { s.Honey, s.Full, s.Balloon, s.BalloonEta = 0, false, 0, 0 })
	from := e.g.Now()
	w.honeyAt = maxTime(w.honeyAt, from.Add(-honeyQuiet/2))
	e.keep("в рюкзаке ноль.png")
	if full {
		defer e.want("balloon")()
		e.say("Сдаю шар полностью")
	} else {
		e.say("В рюкзаке ноль, пчёлы доносят мёд")
	}
	e.set(func(s *State) { s.Full, s.Selling = full, true })
	e.foresee(e.Config(), atHive)
	var first, left, was, low int64 // пыльца в шаре: сначала, сейчас, при последнем нажатии E и самое маленькое число
	var firstAt, leftAt, readAt, pressAt time.Time
	idle := 0 // сколько нажатий подряд ничего не дали
	why := ""
	for why == "" {
		if err := e.sleep(250 * time.Millisecond); err != nil {
			return err
		}
		if d, err := e.awayFor(awayHive); err != nil {
			return err
		} else if d > 0 {
			w.shift(d)
			leftAt, pressAt = later(leftAt, d), later(pressAt, d)
		}
		e.look()
		e.watchHive(w)
		now := e.g.Now()
		wait, quiet := now.Sub(from), now.Sub(w.honeyAt)
		e.set(func(s *State) { s.Honey = int(wait.Seconds()) })
		if !full {
			switch {
			case w.busy && w.is(canSell, now, 1500*time.Millisecond) && quiet >= 1500*time.Millisecond:
				why = "надпись у улья снова синяя"
			case wait >= carryTime:
				why = "мёд из рюкзака донесён, шар по времени не сдаём"
			}
			continue
		}
		if now.Sub(readAt) >= time.Second {
			readAt = now
			if n, ok := e.balloonLeft(); ok {
				if left, leftAt = n, now; first == 0 {
					first, firstAt, was, low = n, now, n, n
				}
				// Пчёлы уже берут пыльцу из шара, а число Honey ещё стоит. 28 декабря макрос из-за этого бросил шар на 11,9 млрд.
				if n < low && n > low/2 {
					low, w.honeyAt = n, now
				}
				eta := 0
				if sec := now.Sub(firstAt).Seconds(); sec >= 5 && left < first {
					eta = int(float64(left)/(float64(first-left)/sec)) + int(afterTime.Seconds())
				}
				e.set(func(s *State) { s.Balloon, s.BalloonEta = left, eta })
			}
		}
		seen := first > 0
		gone := time.Duration(0) // сколько времени шара уже нет
		if seen && now.Sub(leftAt) >= 1500*time.Millisecond {
			gone = now.Sub(leftAt)
		}
		if gone > 0 {
			e.set(func(s *State) { s.Balloon, s.BalloonEta = 0, 0 })
		}
		resting := w.is(canSell, now, 1500*time.Millisecond) && quiet >= 2*time.Second
		switch {
		case gone >= afterTime && quiet >= 2*time.Second:
			why = "шар пропал и мёд больше не растёт"
		case seen && gone == 0 && left <= first/100 && resting && wait >= afterTime:
			why = "в шаре остались крохи"
		case seen && gone == 0 && (resting || quiet >= honeyStuck && w.hint != isSelling) && now.Sub(pressAt) >= 5*time.Second:
			// пчёлы остановились, а в шаре ещё есть пыльца
			if left < was-was/1000 {
				idle = 0
			}
			if idle++; idle > 3 {
				why = "шар перестал сдаваться"
				break
			}
			e.note("Сдача остановилась, а в шаре ещё " + big(left) + ". Жму E снова")
			was, pressAt = left, now
			if err := e.tap(KeyE); err != nil {
				return err
			}
			w.honeyAt = now
		case !seen && wait >= afterTime && w.seen && quiet >= honeyQuiet && w.hint != isSelling:
			why = "числа на шаре не видно, мёд больше не растёт"
		case !w.seen && !seen && !w.busy && wait >= afterTime:
			why = "ни мёда, ни шара на экране не видно"
		case quiet >= balloonIdle || quiet >= honeyStuck && gone == 0 && now.Sub(pressAt) >= honeyStuck && !(seen && left > first/100 && w.hint == isSelling):
			why = "мёд давно не растёт"
		case wait >= balloonMost:
			why = "вышло время"
		}
	}
	e.keep("после сдачи.png")
	if full {
		e.mu.Lock()
		e.balloonAt = e.g.Now()
		e.mu.Unlock()
		if first > 0 {
			e.prove("balloon")
			if left < first {
				e.prove("deflated")
			}
			e.note("В шаре было " + big(first) + ", осталось " + big(max(0, left)) + " по последнему числу")
		}
	}
	e.say("Мёд сдан за %.0f с", e.g.Now().Sub(t0).Seconds())
	e.note("Ждал после нуля " + itoa(int(e.g.Now().Sub(from).Seconds())) + " с, закончил: " + why)
	return nil
}

// balloonIn — через сколько пора сдавать шар; ok = false, если не по времени.
func (e *Engine) balloonIn(cfg Config) (time.Duration, bool) {
	if cfg.Balloon != "timer" {
		return 0, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return time.Duration(cfg.BalloonMin)*time.Minute - e.g.Now().Sub(e.balloonAt), true
}

// wholeBalloon: сдавать ли сейчас шар. Если до него осталось совсем чуть-чуть, второй раз с поля макрос не ходит.
func (e *Engine) wholeBalloon(cfg Config) bool {
	in, ok := e.balloonIn(cfg)
	return cfg.Balloon == "always" || ok && in <= balloonEarly(cfg)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
