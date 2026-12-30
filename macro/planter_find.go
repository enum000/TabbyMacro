package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"
)

// Как найти плантер на поле. Над каждым висит плашка «Candy Planter (97.2%)»: она видна сквозь стены, и по ней понятно, куда
// идти и сколько он вырос. А рядом с плантером игра показывает подсказку «Harvest the Candy Planter», у растущего с припиской
// «(It's still growing)». E нажимается только у такой: 28 декабря макрос нажал её у принтера стикеров и решил, что собрал.

// potPlate — плашка над плантером.
type potPlate struct {
	at    image.Rectangle
	grown float64 // от 0 до 1
}

var plateColors = [...]rgb{hexRGB(0x86d570), hexRGB(0x567848), hexRGB(0x1fe744)} // выросло, осталось, вырос совсем

// readPlates ищет плашки. Сверху и снизу у них есть ровные полоски без букв, а ширина всегда в семь раз больше высоты.
func readPlates(img *image.RGBA) (out []potPlate) {
	const least = 36
	b := img.Bounds()
	kind := func(x, y int) int {
		c := at(img, x, y)
		if c.g < 110 || c.g-c.b < 40 { // почти все точки отсеиваются здесь
			return -1
		}
		for i, p := range plateColors {
			if sameColor(c, p, 4) {
				return i
			}
		}
		return -1
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
	next:
		for x := b.Min.X; x < b.Max.X; x++ {
			if (x-b.Min.X)%8 != 0 || kind(x, y) < 0 { // уже 36 точек плашек не бывает, хватит каждой восьмой
				continue
			}
			x0, x1, miss := x, x+1, 0
			for x0 > b.Min.X && kind(x0-1, y) >= 0 {
				x0--
			}
			n := [3]int{}
			for i := x0; i < b.Max.X && miss < 3; i++ { // на границе цветов край сглажен
				if k := kind(i, y); k >= 0 {
					n[k]++
					x1, miss = i+1, 0
				} else {
					miss++
				}
			}
			x = x1
			w := x1 - x0
			if w < least {
				continue
			}
			for _, p := range out {
				if image.Pt((x0+x1)/2, y).In(p.at.Inset(-2)) {
					continue next
				}
			}
			if y > b.Min.Y && (kind(x0+w/4, y-1) >= 0 || kind(x0+w/2, y-1) >= 0 || kind(x1-w/4, y-1) >= 0) { // это не верх, а середина чьей-то полоски
				continue
			}
			h := 1
			for y+h < b.Max.Y && h < w && kind(x0+1, y+h) >= 0 && kind(x1-2, y+h) >= 0 {
				h++
			}
			if ratio := float64(w) / float64(h); ratio < 5.4 || ratio > 9.5 {
				continue
			}
			t0, t1 := x1, x0 // от какой до какой точки буквы: у моба такая же полоска, но в ней короткое «HP: 165»
			for i := x0; i < x1; i++ {
				for j := y + h/3; j < y+h-h/3; j++ {
					if kind(i, j) < 0 {
						t0, t1 = min(t0, i), max(t1, i+1)
					}
				}
			}
			if (t1-t0)*100 < w*62 {
				continue
			}
			p := potPlate{image.Rect(x0, y, x1, y+h), 1}
			if n[2]*2 < w {
				p.grown = min(.999, float64(n[0])/float64(n[0]+n[1]))
			}
			out = append(out, p)
		}
	}
	return
}

const plateHigh = 10.0 // плашка висит на столько студов выше земли

// seePlate — ближайшая к персонажу плашка: на сколько студов она правее и дальше него.
func (e *Engine) seePlate() (p potPlate, right, ahead float64, ok bool) {
	size, open := e.g.Window()
	if !open {
		return
	}
	img, err := e.g.Capture(image.Rectangle{Max: size})
	if err != nil {
		return
	}
	near := math.Inf(1)
	for _, q := range readPlates(img) {
		mid := q.at.Min.Add(q.at.Max).Div(2)
		r, a, seen := lens{size, camPitch}.ground(float64(mid.X), float64(mid.Y), plateHigh)
		if d := math.Hypot(r, a); seen && d < near {
			p, right, ahead, near, ok = q, r, a, d, true
		}
	}
	return
}

// --- подсказка ---

// potSign — что написано на синей подсказке.
type potSign struct {
	pot     bool   // это плантер
	id      string // какой, если такой знаком
	growing bool   // ещё растёт
	text    string
}

const signCost = .4 // хуже этого буквы не сошлись

// signText читает подсказку игры. Она полупрозрачная, поэтому белым считается только совсем белое.
func signText(img *image.RGBA, pct int) (string, bool) {
	b := img.Bounds()
	mid := (b.Min.X + b.Max.X) / 2
	r := image.Rect(mid-131*pct/125, b.Min.Y, mid+218*pct/125, b.Max.Y).Intersect(b)
	blue := func(y int) bool {
		n, all := 0, 0
		for x := r.Min.X; x < r.Max.X; x += 2 {
			c := at(img, x, y)
			n += btoi(c.b >= 150 && c.b-c.r >= 60 && c.b-c.g >= 35 || c.min() >= 200)
			all++
		}
		return n*100 >= all*70
	}
	top, rows := 0, 0
	for y, from := r.Min.Y, r.Min.Y; y < r.Max.Y; y++ {
		if !blue(y) {
			from = y + 1
		} else if y+1-from > rows {
			top, rows = from, y+1-from
		}
	}
	if rows < 30*pct/125 {
		return "", false
	}
	r.Min.Y, r.Max.Y = top+2, top+rows-2
	ink := image.NewRGBA(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			v := uint8(95 + clamp((at(img, x, y).min()-165)*145/85, 0, 145))
			ink.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	text, cost := questText(ink, r, true, timerSize*1.06*float64(pct)/100, .14)
	return text, text != "" && cost <= signCost
}

// plain убирает из надписи то, что читалка путает: «Harvest» выходит и как «llarvesl».
func plain(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer(" ", "", "h", "ii", "l", "i", "t", "i", "1", "i", "!", "i", ":", "i", "'", "", "(", "i", ")", "i", "j", "i", "f", "i", ".", "", ",", "", "-", "").Replace(s)
	return s
}

// apart — сколько букв надо поменять, чтобы text начинался с want. rest — сколько букв после этого осталось.
func apart(text, want string) (diff, rest int) {
	row := make([]int, len(text)+1)
	for i := range row {
		row[i] = i
	}
	for i := range len(want) {
		was := row[0]
		row[0] = i + 1
		for j := range len(text) {
			c := min(row[j+1]+1, row[j]+1, was+btoi(want[i] != text[j]))
			was, row[j+1] = row[j+1], c
		}
	}
	at := 0
	for j, v := range row {
		if v <= row[at] {
			at = j
		}
	}
	return row[at], len(text) - at
}

func parseSign(text string) potSign {
	s, p := potSign{text: text}, plain(text)
	if d, _ := apart(p, plain("Harvest")); d > 3 {
		return s
	}
	head := plain("Harvest the ")
	best := 100
	for _, k := range append([]planterKind{{name: "Sticker"}}, planterKinds...) { // Sticker Planter макрос не ставит, но и с Ticket не путает
		name := k.name
		if k.id != "PlanterOfPlenty" {
			name += " Planter"
		}
		want := head + plain(name)
		if d, rest := apart(p, want); d*100/len(want) < best {
			best, s.id, s.growing = d*100/len(want), k.id, rest >= 6
		}
	}
	if s.pot = strings.Contains(p, plain("lante")) || best <= 28; best > 28 { // незнакомый, например Sticker Planter
		s.id, s.growing = "", strings.Contains(p, plain("till")+"g") || strings.Contains(p, "row")
	}
	return s
}

// sign читает подсказку, у которой стоит персонаж.
func (e *Engine) sign() (s potSign, seen bool) {
	size, ok := e.g.Window()
	if !ok || !e.home() {
		return s, false
	}
	img, err := e.g.Capture(image.Rect(size.X/2-250, 40, size.X/2+250, 170).Intersect(image.Rectangle{Max: size}))
	if err != nil {
		return s, false
	}
	text, ok := signText(img, e.uiScale())
	if !ok {
		return s, true
	}
	return parseSign(text), true
}

// potHere ждёт подсказку плантера. other — здесь подсказка чего-то другого.
func (e *Engine) potHere(d time.Duration) (s potSign, other bool, err error) {
	defer e.want("hint")()
	for end := e.g.Now().Add(d); ; {
		seen := false
		if s, seen = e.sign(); s.pot {
			return s, false, nil
		}
		other = seen
		if !e.g.Now().Before(end) {
			return s, other, nil
		}
		if err := e.sleep(80 * time.Millisecond); err != nil {
			return s, other, err
		}
	}
}

// --- поиск ---

// potInside: дороги авторов к плантеру кончаются в углу поля. Здесь — на сколько студов середина поля правее и дальше этого угла.
// Нужно, только если плашки не видно: тогда макрос идёт к середине и смотрит оттуда. Полей, где угол неизвестен, здесь нет.
var potInside = map[string]spotXY{
	"Sunflower": {60, -36}, "Dandelion": {-37, -57}, "Mushroom": {-57, -33}, "Blue Flower": {27, -70}, "Clover": {40, -52}, "Strawberry": {0, -38},
	"Spider": {29, -22}, "Bamboo": {29, -70}, "Pineapple": {42, -22}, "Cactus": {-56, -8}, "Pumpkin": {-57, -19}, "Pine Tree": {-52, -32}, "Rose": {-16, 40},
}

func (e *Engine) inside(field string, middle bool) spotXY {
	if middle {
		return spotXY{}
	}
	return potInside[field]
}

// seekRounds — сколько отрезков в спирали поиска. Больше нельзя: на небольшом поле персонаж уходит за край.
const seekRounds = 10

const plateSteps = 22 // столько раз подходит к плашке, потом сдаётся

// seekPot доводит персонажа до плантера: сначала по плашке, а если её не видно, к середине поля и потом по спирали, пока не
// покажется. middle — где середина.
func (e *Engine) seekPot(middle spotXY, rounds int) (s potSign, ok bool, err error) {
	s, other, err := e.potHere(700 * time.Millisecond)
	if err != nil || s.pot {
		return s, s.pot, err
	}
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	defer e.releaseAll()
	if other {
		e.note("Рядом чужая подсказка: " + s.text)
	}
	// step идёт и останавливается у подсказки. Чужую проходит мимо.
	step := func(keys []Key, studs float64, hop bool) (bool, error) {
		defer func() {
			for _, k := range keys {
				n.key(k, false)
			}
		}()
		for left := studs; left > .5; {
			n.at = e.g.Now()
			for _, k := range keys {
				if err := n.key(k, true); err != nil {
					return false, err
				}
			}
			if hop {
				if err := n.tap(KeySpace, 1); err != nil {
					return false, err
				}
				hop = false
			}
			from := e.g.Now()
			saw, err := n.walkTill(left, func() bool {
				here := e.home()
				if !here {
					other = false
				}
				return here && !other
			})
			if err != nil || !saw {
				return false, err
			}
			left -= e.g.Now().Sub(from).Seconds() * e.pace()
			for _, k := range keys {
				n.key(k, false)
			}
			if s, other, err = e.potHere(300 * time.Millisecond); err != nil || s.pot {
				return s.pot, err
			}
			if !other { // проскочил
				return false, nil
			}
			e.note("Прохожу мимо чужой подсказки: " + s.text)
		}
		return false, nil
	}
	told, steps, side := false, 0, 1.0
	// follow идёт за плашкой, пока видит её
	follow := func() (bool, error) {
		was, stuck := math.Inf(1), 0
		for ; steps < plateSteps; steps++ {
			_, right, ahead, seen := e.seePlate()
			if !seen {
				return false, nil
			}
			if !told {
				told = true
				e.say("Вижу плашку плантера, иду к ней")
			}
			far := math.Hypot(right, ahead)
			if far < 2.5 { // дошёл, а подсказки нет: он выше или ниже, или это плантер другого игрока
				if s, _, err := e.potHere(600 * time.Millisecond); err != nil || s.pot {
					return s.pot, err
				}
				stuck += 2
			} else if far > was-1 {
				stuck++
			} else {
				stuck = 0
			}
			if was = far; stuck >= 7 {
				return false, nil
			}
			keys, studs := []Key{}, min(far, 24)
			if math.Abs(right) > far*.38 {
				keys = append(keys, map[bool]Key{true: KeyD, false: KeyA}[right > 0])
			}
			if math.Abs(ahead) > far*.38 {
				keys = append(keys, map[bool]Key{true: KeyW, false: KeyS}[ahead > 0])
			}
			if stuck > 0 && stuck%2 == 0 { // упёрся: обходит то с одной стороны, то с другой
				keys, studs = turnKeys(keys, int(2*side)), 8*float64(stuck)/2
				side = -side
			}
			if ok, err := step(keys, studs, stuck > 0); ok || err != nil {
				return ok, err
			}
			if err := e.sleep(120 * time.Millisecond); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	if ok, err = follow(); ok || err != nil {
		return s, ok, err
	}
	e.say("Подсказки у плантера не видно, ищу его рядом")
	for range 2 { // к середине в два захода
		if middle == (spotXY{}) {
			break
		}
		for _, leg := range []struct {
			k     Key
			studs float64
		}{{map[bool]Key{true: KeyD, false: KeyA}[middle.x > 0], math.Abs(middle.x) / 2}, {map[bool]Key{true: KeyW, false: KeyS}[middle.y > 0], math.Abs(middle.y) / 2}} {
			if ok, err = step([]Key{leg.k}, leg.studs, false); ok || err != nil {
				return s, ok, err
			}
		}
		if ok, err = follow(); ok || err != nil {
			return s, ok, err
		}
	}
	turns := []Key{KeyW, KeyD, KeyS, KeyA}
	for i := range rounds {
		if ok, err = step([]Key{turns[i%4]}, float64(3*(i/2+1))*natroTile, false); ok || err != nil {
			return s, ok, err
		}
		if ok, err = follow(); ok || err != nil {
			return s, ok, err
		}
	}
	return s, false, nil
}

// --- собрать ---

// reap собирает плантер, у подсказки которого стоит персонаж. Собранным он считается, только когда его плашка пропала с поля
// или он сам появился в инвентаре.
func (e *Engine) reap(cfg Config, i int, s potSign) error {
	slot := e.planters().Slots[i]
	name := planterName(slot.Planter)
	e.keep("у плантера на " + fileName(slot.Field) + ".png")
	full := slot.Found || cfg.Planters.Hours < 0 || cfg.Planters.Hours == 0 && cfg.Planters.Mode == "own" // ждать, пока вырастет
	near := func() (float64, bool) {
		p, right, ahead, ok := e.seePlate()
		return p.grown, ok && math.Hypot(right, ahead) < 14
	}
	grown, plate := near()
	if s.growing && full {
		return e.regrow(i, grown)
	}
	if err := e.tap(KeyE); err != nil {
		return err
	}
	yes, asked := image.Point{}, false
	for range 30 { // если плантер ещё растёт, игра переспросит
		if yes, asked = e.button("yes"); asked {
			break
		}
		if s, _ := e.sign(); !s.pot {
			break
		}
		if err := e.sleep(100 * time.Millisecond); err != nil {
			return err
		}
	}
	if !asked {
		var err error
		if yes, asked, err = e.waitButton("yes", 800*time.Millisecond); err != nil {
			return err
		}
	}
	if asked {
		e.keep("плантер ещё растёт.png")
		if full {
			no, ok := e.button("no")
			if !ok {
				return fmt.Errorf("%w: не увидел кнопку No", errPlanter)
			}
			if err := e.click(no); err != nil {
				return err
			}
			e.aside()
			return e.regrow(i, grown)
		}
		if err := e.click(yes); err != nil {
			return err
		}
		e.aside()
	}
	for clear, end := 0, e.g.Now().Add(4*time.Second); clear < 3; {
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return err
		}
		s, _ := e.sign()
		if _, still := near(); s.pot || still {
			clear = 0
		} else {
			clear++
		}
		if clear < 3 && !e.g.Now().Before(end) {
			e.keep("плантер остался стоять.png")
			return fmt.Errorf("%w: нажал E, а он остался стоять", errPlanter)
		}
	}
	if !plate && !oneTime(slot.Planter) { // плашки не было видно и раньше, поэтому смотрит в инвентарь
		if err := e.openBag(); err != nil {
			return err
		}
		if _, ok, err := e.findPlanter(slot.Planter); err != nil {
			return err
		} else if !ok {
			return fmt.Errorf("%w: нажал E, а в инвентаре его нет", errPlanter)
		}
	}
	e.writePlanters(func(b *planterBook) { b.free(i) })
	e.prove("reap")
	e.say("Собрал %s на %s", name, slot.Field)
	if !cfg.Planters.Loot {
		return e.sleep(time.Second)
	}
	return e.loot()
}

// oneTime: такой плантер после сбора в инвентарь не возвращается.
func oneTime(id string) bool {
	for _, k := range planterKinds {
		if k.id == id {
			return k.rare
		}
	}
	return false
}

// unknown: игра не дала поставить, потому что здесь стоит плантер, которого нет в записях. Макрос подходит к нему, узнаёт по
// подсказке, какой это, и дальше он такой же, как свои.
func (e *Engine) unknown(cfg Config, field string) (bool, error) {
	e.say("На %s стоит плантер, которого нет в моих записях. Иду посмотреть", field)
	s, ok, err := e.seekPot(e.inside(field, e.planters().Middle[field]), seekRounds)
	if err != nil || !ok || s.id == "" {
		return false, err
	}
	slot := -1
	e.writePlanters(func(b *planterBook) {
		delete(b.Taken, field)
		if err := b.adopt(s.id, field, e.g.Now()); err == nil {
			for i, x := range b.Slots {
				if x.Planter == s.id {
					slot = i
				}
			}
		}
	})
	if slot < 0 {
		return false, nil
	}
	e.say("Это %s, записал", planterName(s.id))
	return true, e.reap(cfg, slot, s)
}
