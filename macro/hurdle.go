package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Проверка обхода. Человек ставит персонажа лицом к забору или камню и жмёт кнопку: макрос несколько раз ходит прямо
// туда и обратно и после каждого круга сам смотрит по земле, вернулся ли на то же место. Ни ресета, ни записи не нужно.

const (
	hurdleRounds = 3
	hurdleWay    = 42.0 // студов в одну сторону
	hurdleMiss   = 4.5  // на столько можно промахнуться за круг: столько прощает следующий упор или угол
	hurdleSee    = 12.0 // дальше этого место, с которого начинал, не узнать
)

// HurdleRow — один круг туда и обратно.
type HurdleRow struct {
	Met  int      `json:"met"`  // сколько раз упёрся
	Ok   int      `json:"ok"`   // сколько раз обошёл
	How  []string `json:"how"`  // чем
	Late float64  `json:"late"` // на сколько секунд это дольше, чем просто идти
	Miss float64  `json:"miss"` // на сколько студов не попал обратно, -1 — не понял по картинке
}

func (r HurdleRow) good() bool { return r.Met > 0 && r.Ok == r.Met && r.Miss <= hurdleMiss }

type Hurdle struct {
	Of   int         `json:"of"`
	Good int         `json:"good"`
	Rows []HurdleRow `json:"rows"`
	Text string      `json:"text"` // чем кончилось
}

func (s Store) hurdlePath() string { return filepath.Join(s.dir, "проверка обхода.json") }

func (s Store) hurdle() *Hurdle {
	b, err := os.ReadFile(s.hurdlePath())
	h := new(Hurdle)
	if err != nil || json.Unmarshal(b, h) != nil {
		return nil
	}
	return h
}

// strayed — где от персонажа место, на котором был снят a: сколько студов вправо и вперёд.
func strayed(a, b *ground) (x, y float64, sure bool) {
	if a == nil || b == nil || a.eye != b.eye {
		return 0, 0, false
	}
	from := a.dots(0, 0)
	best := sameGround(from, b.dots(0, 0))
	try := func(u, v float64) {
		if s := sameGround(from, b.dots(u, v)); s > best {
			x, y, best = u, v, s
		}
	}
	for u := -hurdleSee; u <= hurdleSee; u += .9 {
		for v := -hurdleSee; v <= hurdleSee; v += .9 {
			try(u, v)
		}
	}
	for _, d := range []float64{.45, .25} {
		u, v := x, y
		for _, q := range [][2]float64{{d, 0}, {-d, 0}, {0, d}, {0, -d}} {
			try(u+q[0], v+q[1])
		}
	}
	return x, y, best >= groundSure
}

// hurdleRoad — дорога прямо по одной клавише. Записанной её считать нельзя: ни в памяти, ни на карте её нет.
func hurdleRoad(k Key, speed float64) *Route {
	ms := int(hurdleWay / speed * 1000)
	return &Route{Name: "Проверка обхода", Back: true, Hive: 1, Watched: true, bare: true, Ms: ms, Haste: []Pace{{Speed: speed}},
		Events: []Event{{0, k, true}, {ms, k, false}}}
}

// Hurdles запускает проверку обхода с того места, где стоит персонаж.
func (e *Engine) Hurdles() error {
	if !e.Config().Dodge {
		return errors.New("сначала включи в настройках «Обходить препятствия»")
	}
	return e.begin("try", func() error {
		h := &Hurdle{Of: hurdleRounds}
		show := func() {
			y := *h
			y.Rows = append([]HurdleRow{}, h.Rows...)
			e.set(func(s *State) { s.Hurdle = &y })
		}
		end := func(ok bool, text string) error {
			h.Text = text
			show()
			if err := save(e.store.hurdlePath(), h); err != nil {
				e.note("Не смог записать проверку обхода: " + err.Error())
			}
			e.g.Beep(ok)
			e.say("%s", text)
			return nil
		}
		show()
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Field, s.Stuck = "Проверка обхода", 0 })
		e.say("Ставлю камеру")
		if err := e.camera(); err != nil {
			return err
		}
		if err := e.openStats(); err != nil {
			return err
		}
		var start *ground
		for range hurdleRounds {
			h.Rows = append(h.Rows, HurdleRow{How: []string{}, Miss: -1})
			row := &h.Rows[len(h.Rows)-1]
			if err := e.sleep(700 * time.Millisecond); err != nil {
				return err
			}
			if start == nil {
				start = e.groundNow(camPitch)
			}
			for _, k := range []Key{KeyW, KeyS} {
				if k == KeyW {
					e.say("Круг %d из %d: иду вперёд", len(h.Rows), h.Of)
				} else {
					e.say("Круг %d из %d: возвращаюсь", len(h.Rows), h.Of)
				}
				r, t0 := hurdleRoad(k, e.Config().Speed), e.g.Now()
				e.passed = nil
				err := e.play(r)
				for _, p := range e.passed {
					row.Met += len(p.snags)
					for _, c := range p.cures {
						row.How = append(row.How, string(c))
						if c != "" {
							row.Ok++
						}
					}
				}
				row.Late += max(0, (e.g.Now().Sub(t0) - time.Duration(hurdleWay/e.pace()*float64(time.Second))).Seconds())
				if errors.Is(err, errStuck) {
					e.lessonsDone("не дошёл")
					return end(false, "Не смог обойти. Снимки сохранены, по ним будет видно, что помешало")
				}
				if err != nil {
					return err
				}
				if err := e.sleep(500 * time.Millisecond); err != nil {
					return err
				}
			}
			right, ahead, sure := strayed(start, e.groundNow(camPitch))
			if sure {
				row.Miss = math.Round(math.Hypot(right, ahead)*10) / 10
			}
			if row.Met == 0 && len(h.Rows) == 1 {
				return end(false, "Препятствия на пути не было. Встань к нему ближе и лицом прямо на него")
			} else if row.Met == 0 {
				return end(false, "Обошёл, но на следующем круге прошёл мимо препятствия. Выбери пошире")
			}
			switch {
			case row.good() && row.Miss >= 0:
				h.Good++
				e.lessonsDone("дошёл")
			case row.Miss < 0:
				e.lessonsDone("неизвестно")
				return end(false, "Обошёл, но на своё место не вернулся: по земле его не узнаю")
			default:
				e.lessonsDone("не дошёл")
			}
			show()
			// следующий круг с того же места, иначе промахи сложатся
			for _, m := range []struct {
				keys  []Key
				studs float64
			}{{wayKeys(right, 0), math.Abs(right)}, {wayKeys(0, ahead), math.Abs(ahead)}} {
				if sure && m.studs > .5 {
					if _, err := e.stride(m.keys, m.studs, false); err != nil {
						return err
					}
				}
			}
			e.releaseAll()
		}
		if h.Good == h.Of {
			return end(true, "Обходит уверенно: все круги прошёл и вернулся на место")
		}
		return end(false, "Обходит, но не каждый раз возвращается точно на место")
	})
}
