package main

import (
	"errors"
	"time"
)

// errand — дело, ради которого макрос отходит от фарма: плантеры, сбор по таймеру, квесты. Каждое живёт в своём файле и
// встаёт в круг через enlist. Круг такой: сдал пыльцу, сделал дела, которым пришло время, пошёл на поле.
type errand struct {
	id   string // как вкладка: planters, collect, quests
	name string // для журнала: «Плантеры»
	// due: есть ли что делать прямо сейчас. Зовётся часто, поэтому только считает и ничего не нажимает.
	due func(e *Engine, cfg Config, now time.Time) bool
	// run делает один поход. Начинает у своего улья, пустой рюкзак, камера как после ресета. Отвечает, стоит ли снова
	// у улья, а если нет, туда вернёт ресет. Сам отмечает, что сделано: иначе due сразу позовёт опять.
	run func(e *Engine, cfg Config) (home bool, err error)
}

// errandOrder — кто за кем. Плантеры первые: созревший плантер зря занимает место. Квесты последние: от них зависит, на
// какое поле идти дальше.
var errandOrder = []string{"planters", "collect", "quests"}

var errands = map[string]errand{}

func enlist(d errand) { errands[d.id] = d }

const (
	errandsMost = 10 * time.Minute // дольше подряд от фарма не отрывают, остальное после следующего поля
	errandWait  = 5 * time.Minute  // после неудачи столько не пробует, потом вдвое дольше
	errandLong  = time.Hour
)

// slip — дело не вышло: сколько раз подряд и когда пробовать снова.
type slip struct {
	n    int
	till time.Time
}

// doErrands делает дела, которым пришло время. Персонаж стоит у улья и должен стоять там же, когда всё кончится.
func (e *Engine) doErrands(cfg Config) error {
	began := e.g.Now()
	e.errandsFrom = began
	defer e.set(func(s *State) { s.Errand, s.Task, s.Act = "", "", "" })
	for _, id := range errandOrder {
		d, ok := errands[id]
		for ok {
			now := e.g.Now()
			if now.Sub(began) >= errandsMost {
				return nil
			}
			if now.Before(e.slips[id].till) || !d.due(e, cfg, now) {
				break
			}
			e.set(func(s *State) { s.Errand = id })
			home, err := d.run(e, cfg)
			e.releaseAll()
			e.job, e.sells = "", !home
			e.set(func(s *State) {
				if s.Task, s.Act = "", ""; err == nil {
					s.At = 0
				}
			})
			e.foresee(cfg, onErrand)
			switch {
			case err == nil:
				delete(e.slips, id)
			case !errandFault(err):
				return err
			default:
				e.slipped(id)
				e.spill(d.name + ": " + err.Error())
				e.mishap("errand", false, d.name+": "+err.Error())
				e.say("%s: не вышло, %v. Попробую позже", d.name, err)
				home = false
			}
			if home {
				continue
			}
			if err := e.reset(cfg); err != nil {
				return err
			}
			if err := e.convert(cfg, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// errandFault: не вышло само дело, а макрос может работать дальше. Остальное (стоп, чужое окно, улей) решает круг.
func errandFault(err error) bool {
	for _, own := range []error{errStuck, errLost, errCannon, errOff, errKnocked, errAskew, errErrand} {
		if errors.Is(err, own) {
			return true
		}
	}
	return false
}

// errErrand — неудача самого дела. Заворачивать так: fmt.Errorf("не нашёл раздатчик%w", errErrand).
var errErrand = errors.New("")

func (e *Engine) slipped(id string) {
	if e.slips == nil {
		e.slips = map[string]slip{}
	}
	s := e.slips[id]
	s.n++
	s.till = e.g.Now().Add(min(errandWait<<min(s.n-1, 6), errandLong))
	e.slips[id] = s
}

// wishField: на какое поле идти вместо того, что стоит в очереди. nil — по очереди. Ставят квесты.
var wishField func(e *Engine, cfg Config) *Route
