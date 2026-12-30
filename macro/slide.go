package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
)

// Скольжение. Если персонаж идёт наискосок и упирается в забор, он не встаёт, а едет вдоль него. Упора не видно,
// а дорога уже сбита: вбок он идёт как надо, вперёд не идёт совсем. Макрос замечает это по земле и считает, сколько
// студов потеряно. Кончился забор — он доходит потерянное. Не кончается — обходит его как обычное препятствие.
//
// Человек тоже скользит вдоль стенок, и нарочно. Где это бывает на каждой дороге, макрос запоминает после прохода,
// который привёл куда надо, и там ничего не исправляет.

const (
	skidSure = 2   // столько взглядов подряд, и это точно скольжение
	skidLong = 5   // а после стольких пора обходить
	skidLost = 2.0 // меньше стольких студов исправлять незачем
)

type skid struct {
	n     int     // сколько взглядов подряд скользит
	over  bool    // только что кончилось
	jam   bool    // приехал в угол, дальше ехать некуда
	lost  float64 // сколько студов потеряно
	free  []Key   // куда едет
	stop  []Key   // куда не пускает
	since float64 // отметка, где началось

	base         *ground // опорный снимок
	went, passed float64 // сколько должен был пройти с тех пор в каждую сторону и сколько проехал вдоль
	kept         float64 // потеряно до опорного снимка
}

// skewed: земля больше похожа на сдвиг в одну сторону, чем наискосок. d — какой сдвиг наискосок похож больше всего.
func skewed(old, img *ground, dx, dy, d, want float64) bool {
	from, each := old.dots(0, 0), want*math.Sqrt2/2
	look := func(x, y float64) float64 { return sameGround(from, img.dots(-x, -y)) }
	straight := max(look(dx*d, dy*d), look(dx*want, dy*want))
	return max(look(math.Copysign(each, dx), 0), look(0, math.Copysign(each, dy))) > straight
}

// skate проверяет, не едет ли персонаж вдоль стенки. want — сколько студов он должен был пройти наискосок.
func (f *feeler) skate(old, img *ground, want, mark float64) {
	k, each := &f.skid, want*math.Sqrt2/2
	// вдоль free прошёл along, вдоль stop — across
	split := func(a *ground, fx, fy, sx, sy, far float64) (along, across float64, ok bool) {
		u, v, ok := gone(a, img, fx, fy, far)
		return u, (fx*u+fy*v)*sx + (fy*u-fx*v)*sy, ok
	}
	if k.n == 0 {
		x, y := math.Copysign(1, f.dx), math.Copysign(1, f.dy)
		for _, w := range [2][4]float64{{x, 0, 0, y}, {0, y, x, 0}} {
			along, across, ok := split(old, w[0], w[1], w[2], w[3], each)
			if ok && along > each*.6 && across < each*.4 && !old.blank(img, w[0], w[1], each) {
				*k = skid{n: 1, free: wayKeys(w[0], w[1]), stop: wayKeys(w[2], w[3]), since: mark, base: old, went: each}
				k.passed, k.lost = along, each-across
				return
			}
		}
		*k = skid{}
		return
	}
	fx, fy := way(k.free)
	sx, sy := way(k.stop)
	_, ahead, ok := split(old, fx, fy, sx, sy, each)
	k.went += each
	if along, across, sure := split(k.base, fx, fy, sx, sy, k.passed+each); sure {
		k.passed, k.lost = along, k.kept+k.went-across
	} else {
		k.lost += each
	}
	switch {
	case ok && ahead > each*.6: // снова идёт наискосок
		k.over, k.n = k.n >= skidSure || k.lost > skidLost+1.5, 0
	default:
		if k.n++; k.passed > groundR*.4 {
			k.base, k.kept, k.went, k.passed = img, k.lost, 0, 0
		}
	}
}

func (s Store) slidesPath() string { return filepath.Join(s.dir, "скольжения.json") }

func (e *Engine) allSlides() map[string][]Wall {
	if e.slides == nil {
		if b, err := os.ReadFile(e.store.slidesPath()); err != nil || json.Unmarshal(b, &e.slides) != nil || e.slides == nil {
			e.slides = map[string][]Wall{}
		}
	}
	return e.slides
}

// learnSlides: пройденные дороги привели куда надо, значит, скользить на них там и надо было.
func (e *Engine) learnSlides() {
	all, changed := e.allSlides(), false
	for _, p := range e.passed {
		list, ok := all[p.id]
		if p.id == "" || ok && len(p.slides) == 0 {
			continue
		}
		for _, w := range p.slides {
			if !expected(list, w.Leg, float64(w.Ms)) {
				list = append(slices.Clone(list), w)
			}
		}
		if list == nil {
			list = []Wall{}
		}
		all[p.id], changed = list, true
	}
	if changed {
		if err := save(e.store.slidesPath(), all); err != nil {
			e.note("Не смог запомнить стенки: " + err.Error())
		}
	}
}

// wrongSlide: скользить здесь персонаж не должен. Пока дорога не изучена, макрос вмешивается, только если она уже подвела.
func (e *Engine) wrongSlide(r *Route, leg int, since float64) bool {
	if !e.Config().Dodge || r.Hive > 0 && !r.Back && !e.outToo || r.anywhere || intoCorner(r, leg, since) || lastPush(r, leg) {
		return false
	}
	if r.bare {
		return true
	}
	list, known := e.allSlides()[r.ID]
	if !known {
		return e.fails[r.ID]%2 == 1
	}
	return !expected(list, leg, since)
}

// sliding решает, что делать со скольжением. moved — макрос прошёл что-то сам, pos уже поправлен.
func (e *Engine) sliding(r *Route, walls []Wall, eyes *feeler, leg int, pos *float64, base, left float64) (moved bool, err error) {
	k := eyes.skid
	eyes.skid.over = false
	if k.n < skidSure && !k.over {
		return false, nil
	}
	if !e.wrongSlide(r, leg, k.since) {
		road := &e.passed[len(e.passed)-1]
		if w := (Wall{leg, int(k.since)}); !slices.Contains(road.slides, w) {
			road.slides = append(road.slides, w)
		}
		return false, nil
	}
	if k.lost < skidLost {
		return false, nil
	}
	held := e.walkKeys(func(k Key) bool { return e.held[k] })
	back := func() error {
		for _, k := range []Key{KeyW, KeyA, KeyS, KeyD} {
			if err := e.press(k, slices.Contains(held, k)); err != nil {
				return err
			}
		}
		return nil
	}
	let := func() error {
		for _, k := range held {
			if err := e.press(k, false); err != nil {
				return err
			}
		}
		return nil
	}
	if k.over { // забор кончился: дойти потерянное
		e.note(fmt.Sprintf("Скользил вдоль препятствия, дохожу потерянные студы: %.0f", k.lost))
		if r.bare {
			e.remember(r, leg, k.since, "вдоль", true)
		}
		if err := let(); err != nil {
			return true, err
		}
		if _, err := e.stride(k.stop, k.lost, false); err != nil {
			return true, err
		}
		return true, back()
	}
	if k.n < skidLong && !k.jam && left > 200 {
		return false, nil
	}
	room, speed, _ := e.room(r, walls, leg, *pos, base) // сколько ещё идти наискосок
	rest := max(0, room) * math.Sqrt2 / 2
	if k.lost+rest < stuckMin {
		return false, nil
	}
	e.keep("застрял.png")
	stage := e.State().At
	e.say("Скольжу вдоль препятствия, обхожу")
	snag, sample := e.snag(r, leg, k.since), e.lessonStart(r, leg, k.since)
	far, how, ok, err := e.around(k.stop, k.lost+rest, k.free, snag, 0)
	if err != nil {
		return true, err
	}
	e.lessonEnd(sample, how, far, ok)
	e.stuck(stage, ok)
	e.remember(r, leg, k.since, how, ok)
	if !ok {
		e.keep("не обошёл.png")
		return true, errStuck
	}
	e.spill("обходил препятствие")
	if err := let(); err != nil {
		return true, err
	}
	for _, k := range k.stop {
		if err := e.press(k, false); err != nil {
			return true, err
		}
	}
	if far < k.lost {
		_, err = e.stride(k.stop, k.lost-far, false)
	} else if extra := min(far-k.lost, rest); extra > .5 { // вперёд уже прошёл больше, чем надо: столько же вбок
		_, err = e.stride(k.free, extra, false)
		*pos += extra * math.Sqrt2 / speed
	}
	if err != nil {
		return true, err
	}
	e.say("Обошёл, иду дальше")
	return true, back()
}
