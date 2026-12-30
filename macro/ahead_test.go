//go:build kit

package main

import (
	"image"
	"strings"
	"testing"
	"time"
)

// aheadWatch смотрит на остров всё время, пока макрос играет, и сверяет «Дальше» с тем, что он потом сделал.
type aheadWatch struct {
	Game
	e           *Engine
	now, next   string
	odd         bool // после неудачи: круг пошёл не так, как собирался
	good, wrong int
	misses      []string
	lines       map[string]bool
}

func (w *aheadWatch) Send(k Key, down bool) { w.look(); w.Game.Send(k, down) }
func (w *aheadWatch) Capture(r image.Rectangle) (*image.RGBA, error) {
	w.look()
	return w.Game.Capture(r)
}

// aheadTitle — каким заголовком начнётся обещанное дело.
func aheadTitle(next string) string {
	for _, p := range [][2]string{{"сдать мёд", "Сдаю мёд"}, {"сдать шар", "Сдаю шар"}, {"фарм ", "Фармлю "}, {"посмотреть журнал", "Смотрю журнал квестов"}, {"покормить", "Кормлю пчёл"}} {
		if strings.HasPrefix(next, p[0]) {
			return p[1]
		}
	}
	for _, p := range [][2]string{{"поле ", "Иду на "}, {"собрать ", "Собираю "}, {"поставить ", "Ставлю "}, {"сходить к ", "Квест "}, {"бить ", "Бью "}} {
		if rest, ok := strings.CutPrefix(next, p[0]); ok {
			return p[1] + rest
		}
	}
	return next
}

func aheadKept(next, title string) bool {
	if f, ok := strings.CutPrefix(next, "квест или поле "); ok {
		return title == "Иду на "+f || strings.HasPrefix(title, "Квест ") || strings.HasPrefix(title, "Бью ") || title == "Кормлю пчёл"
	}
	return strings.HasPrefix(title, aheadTitle(next))
}

func (w *aheadWatch) look() {
	s := w.e.State()
	if s.Mode != "run" {
		return
	}
	title, sub := runNow(s)
	w.lines[title+" | "+sub] = true
	next := ""
	if len(s.Next) > 0 {
		next = s.Next[0]
	}
	switch title {
	case "Возвращаюсь в улей", "Начинаю", s.Field: // дорога между делами обещанного не меняет
		w.odd = w.odd || s.Homing && w.now != "" && strings.HasPrefix(w.now, "Фармлю") || s.Hitch != ""
	default:
		if title != w.now && w.now != "" && w.next != "" {
			if aheadKept(w.next, title) {
				w.good++
			} else if !w.odd {
				w.wrong++
				w.misses = append(w.misses, w.now+" → обещал «"+w.next+"», а вышло «"+title+"»")
			}
		}
		if title != w.now {
			w.odd = false
		}
		w.now = title
	}
	w.next = next
}

// Рюкзак наполняется ровно: через сколько он полный, видно заранее, а после бонуса счёт начинается заново.
func TestBagPace(t *testing.T) {
	var p bagPace
	at, v := time.Unix(1e9, 0), .1
	for i := range 60 {
		d, ok := p.eta(at, v, 1)
		if want := time.Duration((1 - v) / .01 * float64(time.Second)); ok != (i >= 20) || ok && (d-want).Abs() > time.Second {
			t.Fatalf("через %d с: %v %v, нужно %v", i, d, ok, want)
		}
		at, v = at.Add(time.Second), v+.01
	}
	if _, ok := p.eta(at, .2, 1); ok {
		t.Error("рюкзак стал больше, а прежний счёт остался")
	}
}

// Уходит с поля по тому, что наступит раньше: время, шар или рюкзак.
func TestLeaving(t *testing.T) {
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	cfg := e.Config()
	cfg.Balloon, cfg.BalloonMin = "timer", 10
	e.balloonAt = s.Now().Add(-4 * time.Minute)
	for _, c := range []struct {
		gone, most, bag time.Duration
		ok              bool
		in              time.Duration
		why             string
	}{
		{time.Minute, 5 * time.Minute, 0, false, 4 * time.Minute, "time"},
		{time.Minute, 20 * time.Minute, 0, false, 6 * time.Minute, "balloon"},
		{time.Minute, 20 * time.Minute, 2 * time.Minute, true, 2 * time.Minute, "bag"},
		{6 * time.Minute, 5 * time.Minute, 0, false, 0, "time"},
	} {
		if in, why := e.leaving(cfg, c.gone, c.most, c.bag, c.ok); in != c.in || why != c.why {
			t.Errorf("%+v: %v %s", c, in, why)
		}
	}
	e.balloonAt = s.Now().Add(-time.Hour) // шар ждёт давно, но первые 45 секунд с поля не уходит
	if in, why := e.leaving(cfg, 15*time.Second, 5*time.Minute, 0, false); in != 30*time.Second || why != "balloon" {
		t.Error(in, why)
	}
}

// Во время работы остров всегда говорит, что происходит, и никогда не показывает прошлое дело.
func TestRunNow(t *testing.T) {
	base := State{Mode: "run", Field: "Rose", RunSec: 60, Bag: .5}
	for want, f := range map[string]func(*State){
		"Фармлю Rose|Ещё 2:00, рюкзак 50%":           func(s *State) { s.FieldMax, s.LeaveIn, s.LeaveWhy = 600, 120, "time" },
		"Фармлю Rose|Заканчиваю рисунок, рюкзак 50%": func(s *State) { s.FieldMax, s.Leaving = 600, true },
		"Сдаю мёд|Рюкзак 50%":                        func(s *State) { s.Selling, s.At = true, stHome },
		"Сдаю шар|Ещё 0:30, осталось 5 млрд":         func(s *State) { s.Selling, s.Full, s.Honey, s.Balloon, s.BalloonEta = true, true, 3, 5e9, 30 },
		"Возвращаюсь в улей|Ресетом, жду персонажа":  func(s *State) { s.Homing, s.Task = true, "Wealth Clock" },
		"Иду на Rose|Обхожу препятствие":             func(s *State) { s.At, s.Hitch = stField, "Обхожу препятствие" },
		"Пауза|Стою на месте":                        func(s *State) { s.Phase, s.Paused, s.FieldMax = "pause", true, 600 },
	} {
		s := base
		f(&s)
		if title, sub := runNow(s); title+"|"+sub != want {
			t.Errorf("%q, нужно %q", title+"|"+sub, want)
		}
	}
}
