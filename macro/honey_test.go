//go:build kit

package main

import (
	"image"
	"strings"
	"testing"
	"time"
)

// onRoads ставит персонажа на карту к улью 4 и возвращает макрос, который фармит Pine Tree. push сдвигает персонажа.
func onRoads(t *testing.T, set func(s *sim, push func(r, a float64))) (*sim, *Engine) {
	t.Helper()
	s := newSim()
	var m *onMap
	if set != nil {
		set(s, func(r, a float64) {
			m.b.At.R, m.b.At.A = m.b.At.R+r, m.b.At.A+a
			m.show()
		})
	}
	m = settle(t, s, drawnWorld(t), 4)
	e := newEngine(s, Store{t.TempDir()})
	c := e.Config()
	c.Learn, c.Hive, c.Field = "off", 4, "Pine Tree"
	if err := e.SetConfig(c); err != nil {
		t.Fatal(err)
	}
	return s, e
}

// sell прогоняет один круг с шаром у улья и возвращает, что получилось.
func sell(t *testing.T, mode string, balloon float64, set func(s *sim, push func(r, a float64))) (*sim, State) {
	t.Helper()
	s, e := onRoads(t, set)
	c := e.Config()
	c.Balloon = mode
	e.SetConfig(c)
	s.balloon = balloon
	given, spy := false, s.spy
	s.spy = func() { // ресет опустошает рюкзак, поэтому пыльца появляется уже у улья
		if !given && s.resets > 0 && s.dead.IsZero() {
			given, s.bag = true, .3
		}
		spy()
	}
	st := run(t, s, e, func(x State) bool { return strings.HasPrefix(x.Text, "Фармлю") })
	if st.Error != "" || s.unsold > 0 || !given {
		t.Fatalf("%v, осталось %.2f\n%s", st.Error, s.unsold, strings.Join(st.Log, "\n"))
	}
	return s, st
}

// Обычная сдача ждёт только рюкзак, шар остаётся. Полная ждёт, пока шар пропадёт и пчёлы всё донесут.
func TestHoneyAfterZero(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*sim, func(r, a float64)){
		"всё видно":      nil,
		"надпись одна":   func(s *sim, _ func(r, a float64)) { s.sameHint = true },
		"числа не видно": func(s *sim, _ func(r, a float64)) { s.hidden = true },
		"остановилась":   func(s *sim, _ func(r, a float64)) { s.halt = 50 },
		"мёд отстаёт":    func(s *sim, _ func(r, a float64)) { s.carry = 40 },
	} {
		s, st := sell(t, "never", 95, set)
		if s.quitEarly < 80 || s.quitEarly > 92 || s.hivePress != 1 {
			t.Errorf("%s, без шара: ушёл, когда шара оставалось на %.0f с, нажатий %d\n%s", name, s.quitEarly, s.hivePress, strings.Join(st.Log, "\n"))
		}
		s, st = sell(t, "always", 95, set)
		press := 1
		if name == "остановилась" {
			press = 2
		}
		if s.balloon+s.tail > 0 || s.hivePress != press {
			t.Errorf("%s, с шаром: осталось %.0f и %.0f с, нажатий %d\n%s", name, s.balloon, s.tail, s.hivePress, strings.Join(st.Log, "\n"))
		}
	}
}

// Во время сдачи персонажа столкнули с улья: макрос возвращается сам, без ресета.
func TestShovedOffHive(t *testing.T) {
	t.Parallel()
	for name, by := range map[string][2]float64{"вбок": {7, 0}, "наискосок": {-6, -5}, "дважды": {0, -8}} {
		left := 1
		if name == "дважды" {
			left = 2
		}
		s, st := sell(t, "never", 0, func(s *sim, push func(r, a float64)) {
			from := time.Time{}
			s.spy = func() {
				if !s.making || s.bag > .25 || s.bag < .02 {
					from = time.Time{}
					return
				}
				if from.IsZero() {
					from = s.now
				}
				if left > 0 && s.now.Sub(from) > 200*time.Millisecond {
					left--
					from = time.Time{}
					push(by[0], by[1])
				}
			}
		})
		if left > 0 || s.lost > 0 || s.resets != 1 && name != "дважды" { // после двух толчков может промахнуться мимо пушки, но рюкзак уже сдан
			t.Errorf("%s: толчков осталось %d, ресетов %d\n%s", name, left, s.resets, strings.Join(st.Log, "\n"))
		}
	}
}

// Шар раз в выбранное время: до этого макрос сдаёт только рюкзак, а потом сам уходит с поля и сдаёт всё.
func TestBalloonTimer(t *testing.T) {
	t.Parallel()
	s, e := onRoads(t, nil)
	c := e.Config()
	c.BalloonMin, c.BagFull, c.MaxMin = 6, 90, 600
	e.SetConfig(c)
	s.balloon = 60
	begin := s.now
	var fullAt []time.Duration
	was, kept := false, false
	st := run(t, s, e, func(x State) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		if x.Full && !was {
			fullAt = append(fullAt, s.now.Sub(begin))
		}
		if was && !x.Full && len(fullAt) == 1 {
			s.balloon = 30
		}
		was = x.Full
		kept = kept || x.Cycles >= 2 && len(fullAt) == 0 && s.balloon > 30
		return len(fullAt) == 2
	})
	if st.Error != "" || !kept || len(fullAt) != 2 || fullAt[0] < 5*time.Minute || fullAt[0] > 9*time.Minute || fullAt[1]-fullAt[0] < 5*time.Minute || fullAt[1]-fullAt[0] > 10*time.Minute {
		t.Fatalf("%v, обычная сдача шар не трогала: %v, шар сдавал в %v\n%s", st.Error, kept, fullAt, strings.Join(st.Log, "\n"))
	}
}

// На настоящих снимках число Honey видно, а надписи у улья и у пушки разные.
func TestHoneyOnScreen(t *testing.T) {
	hive, field := load(t, "honey/hive.png"), load(t, "honey/field.png")
	var ink [2][]bool
	for i, img := range []*image.RGBA{hive, field} {
		var eye bagEye
		size := image.Pt(1920, 1351)
		bag, ok := eye.see(img.SubImage(bagStrip(size)).(*image.RGBA), size)
		if !ok {
			t.Fatal("рюкзака не видно")
		}
		var n int
		if ink[i], n = honeyInk(img, honeyBox(bag.rect)); n < 300 {
			t.Errorf("снимок %d: жёлтых точек %d", i, n)
		}
	}
	if differ(ink[0], ink[1]) < 100 {
		t.Error("разные числа выглядят одинаково")
	}
}

// Выбранное поле можно поменять на ходу, а дальше макрос ходит только на него.
func TestPickField(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	if e.Config().Field != "Сосны" {
		t.Fatalf("записанное поле не выбрано: %+v", e.Config())
	}
	if err := takes(t, s, e, func() error { return e.Record("Розы") }, walk); err != nil {
		t.Fatal(err)
	}
	pick := func(name string, many bool) []string {
		c := e.Config()
		c.Field, c.Many = name, many
		if err := e.SetConfig(c); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range e.plan(e.Config()) {
			out = append(out, r.Name)
		}
		return out
	}
	if got := pick("Розы", false); len(got) != 1 || got[0] != "Розы" {
		t.Fatal(got)
	}
	if got := pick("Розы", true); len(got) != 2 {
		t.Fatal(got)
	}
	pick("Сосны", false)
	seen := map[string]bool{}
	st := run(t, s, e, func(x State) bool {
		if x.Cycles == 1 {
			pick("Розы", false)
		}
		if strings.HasPrefix(x.Text, "Фармлю") {
			seen[x.Text] = true
		}
		return x.Cycles >= 3
	})
	if st.Error != "" || !seen["Фармлю: Сосны"] || !seen["Фармлю: Розы"] {
		t.Fatal(st.Error, seen)
	}
	pick("Кактус", false)
	if err := e.Start(); err == nil || !strings.Contains(err.Error(), "Кактус") {
		t.Fatal(err)
	}
}

// Всё сразу становится мёдом: рюкзак пустой, но это не значит, что персонаж не на поле. А шар у улья всё равно надо забрать.
func TestInstantHoney(t *testing.T) {
	t.Parallel()
	s, e := onRoads(t, nil)
	c := e.Config()
	c.MaxMin, c.Balloon = 2, "always"
	e.SetConfig(c)
	s.instant, s.balloon, s.onField = true, 40, 0
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
	if st.Error != "" || s.onField < 210*time.Second || s.hivePress < 1 || s.hivePress > 2 || s.balloon > 0 || s.resets > 5 {
		t.Fatalf("на поле %v, нажатий у улья %d, шара осталось %.0f, ресетов %d\n%s", s.onField, s.hivePress, s.balloon, s.resets, strings.Join(st.Log, "\n"))
	}
}

// Персонажа на поле раз за разом убивают мобы: макрос возвращается и не бросает работу после третьего раза.
func TestKilledOnField(t *testing.T) {
	t.Parallel()
	s, e := onRoads(t, nil)
	c := e.Config()
	c.BagFull, c.MaxMin, c.Balloon = 100, 30, "never"
	e.SetConfig(c)
	deaths := 0
	s.instant, s.onField = true, 0
	st := run(t, s, e, func(State) bool {
		defer s.lock()()
		if s.onField > 100*time.Second {
			if deaths == 5 {
				return true
			}
			deaths++
			s.onField, s.dead = 0, s.now.Add(5*time.Second)
		}
		return false
	})
	if st.Error != "" || deaths < 5 {
		t.Fatalf("погиб %d раз, %q\n%s", deaths, st.Error, strings.Join(st.Log, "\n"))
	}
}

// Ползунок рюкзака передвинули, пока персонаж на поле: домой он идёт уже по новому числу.
func TestBagSliderOnField(t *testing.T) {
	t.Parallel()
	s, e := onRoads(t, nil)
	c := e.Config()
	c.BagFull, c.MaxMin, c.Balloon = 100, 600, "never"
	e.SetConfig(c)
	moved := false
	st := run(t, s, e, func(x State) bool {
		text := strings.Join(x.Log, "\n")
		if !moved && x.Bag > .05 && strings.Contains(text, "Фармлю") {
			moved = true
			c.BagFull = 60
			e.SetConfig(c)
		}
		return moved && strings.Contains(text, "Рюкзак полон")
	})
	if text := strings.Join(st.Log, "\n"); !strings.Contains(text, "Рюкзак полон на 6") {
		t.Fatal(text)
	}
}

// Улей делает мёд уже сразу после ресета, рюкзак почти пуст, и подсказка красная, а не синяя (настоящая игра, 0.15.25).
// Это тоже свой улей: второй ресет не нужен.
func TestResetWhileMaking(t *testing.T) {
	t.Parallel()
	s, e := onRoads(t, nil)
	s.balloon, s.bag, s.hivePress, s.resets = 600, .004, 0, 0
	s.going, s.making = true, true
	from := s.now
	st := run(t, s, e, func(x State) bool { return strings.HasPrefix(x.Text, "Фармлю") })
	if took := s.now.Sub(from).Seconds(); st.Error != "" || s.resets != 1 || s.hivePress != 0 || took > 41 { // ни рёбер, ни пола в этом рисунке нет, и до 6 с уходит на поиск наклона камеры и разворот
		t.Errorf("%s, ресетов %d, нажатий %d, %.0f с\n%s", st.Error, s.resets, s.hivePress, took, strings.Join(st.Log, "\n"))
	}
}

// Столкнули с улья сразу после ресета, ещё до первого нажатия E. Рюкзак полный, подсказки нет: ищет улей рядом, а не ждёт
// полминуты и не делает второй ресет.
func TestShovedBeforeSale(t *testing.T) {
	t.Parallel()
	for name, after := range map[string]time.Duration{
		"только появился":  0,
		"подсказку увидел": 3500 * time.Millisecond, // а E ещё не нажал
	} {
		shoved, up := false, time.Time{}
		s, st := sell(t, "never", 0, func(s *sim, push func(r, a float64)) {
			s.spy = func() {
				switch {
				case s.resets != 1 || !s.dead.IsZero() || shoved || s.hivePress > 0:
				case up.IsZero():
					up = s.now
				case s.now.Sub(up) > after:
					shoved = true
					push(7, 0)
				}
			}
		})
		if !shoved || s.resets != 1 {
			t.Errorf("%s: толкнули: %v, ресетов %d\n%s", name, shoved, s.resets, strings.Join(st.Log, "\n"))
		}
	}
}
