package main

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"path/filepath"
	"slices"
	"time"
)

// Сбор по таймеру: раздатчики, машины Beesmas, бустеры полей и Memory Match. Дороги (natro/paths/gtc-*.ahk и gtb-*.ahk),
// обход вокруг места (natro/loot), время ожидания и порядок взяты из Natro Macro (GPL-3.0).

type collectKind struct {
	ID    string        `json:"id"` // как в Natro: по нему называется файл дороги
	Name  string        `json:"name"`
	Note  string        `json:"note"`
	Img   string        `json:"img"`
	Group string        `json:"group"` // beesmas, daily, boost, match
	Every time.Duration `json:"-"`
	Hours float64       `json:"hours"`
	Gun   bool          `json:"gun"` // пешком туда дороги нет
	next  string        // куда можно зайти по пути, дорога лежит в loot
	dear  bool          // рядом похожая машина берёт тикеты: E только там, куда привела дорога
	board bool          // открывается доска Memory Match
	on    bool          // включено, пока человек не решил иначе
}

const (
	wreathID = "wreath"
	glueID   = "gluedis"
)

// collectKinds — в этом порядке и собирает. Бустеры последние: после них сразу на усиленное поле.
var collectKinds = func() []collectKind {
	min := time.Minute
	h := time.Hour
	list := []collectKind{
		{ID: "stockings", Name: "Носки", Note: "Beequip и ещё два подарка", Img: "stockings", Group: "beesmas", Every: h, on: true},
		{ID: "wreath", Name: "Медовый венок", Note: "По дороге на сдачу, пока рюкзак полный", Img: "wreath", Group: "beesmas", Every: 30 * min, on: true},
		{ID: "feast", Name: "Праздничный стол", Note: "Связь с пчёлами и лакомства", Img: "feast", Group: "beesmas", Every: 90 * min, on: true},
		{ID: "gingerbread", Name: "Пряничный домик", Note: "Пряничные мишки", Img: "gingerbread", Group: "beesmas", Every: 2 * h, on: true},
		{ID: "snowmachine", Name: "Снежная машина", Note: "Метель со снежинками", Img: "snow-machine", Group: "beesmas", Every: 2 * h, next: "honeystorm", on: true},
		{ID: "candles", Name: "Свечи", Note: "Воск и красные пчёлы в помощь", Img: "candles", Group: "beesmas", Every: 4 * h, on: true, dear: true},
		{ID: "samovar", Name: "Самовар", Note: "Нектар, honeysuckle и предметы", Img: "samovar", Group: "beesmas", Every: 6 * h, on: true},
		{ID: "lidart", Name: "Поделка Onett", Note: "Пчёлы в помощь, ягоды и Guiding Star", Img: "lid-art", Group: "beesmas", Every: 8 * h, on: true},
		{ID: "gummybeacon", Name: "Gummy Beacon", Note: "Осада Gummy Bear: goo и gumdrops", Img: "gummy-beacon", Group: "beesmas", Every: 8 * h, Gun: true, on: true},
		{ID: "wintermm", Name: "Зимний Memory Match", Note: "Открывает карточки за снежинки", Img: "memory-winter", Group: "beesmas", Every: 4 * h, board: true},

		{ID: "clock", Name: "Часы Wealth Clock", Note: "Тикеты и больше мёда с пыльцы", Img: "ticket", Group: "daily", Every: h, next: "stockings", on: true},
		{ID: "honeydis", Name: "Мёд", Note: "Honey Dispenser", Img: "honey", Group: "daily", Every: h, on: true},
		{ID: "treatdis", Name: "Лакомства", Note: "Treat Dispenser", Img: "treat", Group: "daily", Every: h, on: true},
		{ID: "blueberrydis", Name: "Черника", Note: "Blueberry Dispenser", Img: "blueberry", Group: "daily", Every: 4 * h, on: true, dear: true},
		{ID: "strawberrydis", Name: "Клубника", Note: "Strawberry Dispenser", Img: "strawberry-item", Group: "daily", Every: 4 * h, on: true, dear: true},
		{ID: "coconutdis", Name: "Кокосы", Note: "Нужна победа над Coconut Crab", Img: "coconut-item", Group: "daily", Every: 4 * h},
		{ID: glueID, Name: "Клей", Note: "Тратит одну gumdrop на вход", Img: "glue", Group: "daily", Every: 22 * h},
		{ID: "royaljellydis", Name: "Royal Jelly", Note: "По одному за каждый вид gifted пчёл", Img: "royal-jelly", Group: "daily", Every: 22 * h, Gun: true, on: true},
		{ID: "antpass", Name: "Пропуск к муравьям", Note: "Ant Pass, нужно 20 пчёл", Img: "ant-pass", Group: "daily", Every: 2 * h, on: true, dear: true},
		{ID: "robopass", Name: "Пропуск к Robo Bear", Note: "Robo Pass, нужно 30 пчёл", Img: "robo-pass", Group: "daily", Every: 22 * h, on: true, dear: true},
		{ID: "honeystorm", Name: "Honeystorm", Note: "Вызывает бурю и собирает мёд", Img: "honeystorm", Group: "daily", Every: 4 * h, on: true},

		{ID: "normalmm", Name: "Обычный", Note: "Стоит 25 тысяч мёда", Img: "memory-match", Group: "match", Every: 2 * h, board: true},
		{ID: "megamm", Name: "Mega", Note: "Стоит 500 тысяч мёда", Img: "memory-mega", Group: "match", Every: 4 * h, board: true},
		{ID: "extrememm", Name: "Extreme", Note: "Стоит 25 миллионов мёда", Img: "memory-extreme", Group: "match", Every: 8 * h, board: true},

		{ID: "blue", Name: "Синий", Note: "Одно из синих полей", Img: "blue-flower", Group: "boost", Every: 45 * min, dear: true},
		{ID: "red", Name: "Красный", Note: "Одно из красных полей", Img: "rose", Group: "boost", Every: 45 * min, dear: true},
		{ID: "mountain", Name: "На горе", Note: "Одно из белых и смешанных полей", Img: "mountain-top", Group: "boost", Every: 45 * min},
	}
	for i := range list {
		list[i].Hours = list[i].Every.Hours()
	}
	return list
}()

func collectKindOf(id string) (collectKind, bool) {
	i := slices.IndexFunc(collectKinds, func(k collectKind) bool { return k.ID == id })
	if i < 0 {
		return collectKind{}, false
	}
	return collectKinds[i], true
}

func (k collectKind) road() string {
	if k.Group == "boost" {
		return "paths/gtb-" + k.ID + ".ahk"
	}
	return "paths/gtc-" + k.ID + ".ahk"
}

// CollectSet — настройки сбора.
type CollectSet struct {
	On    bool            `json:"on"`
	Items map[string]bool `json:"items"`
	Boost string          `json:"boost"` // куда после бустера: mine — на усиленное поле, если оно среди моих, any — на любое, stay — поле не менять
	Ants  bool            `json:"ants"`  // с пропуском сразу на испытание муравьёв
}

func collectDefaults() CollectSet {
	c := CollectSet{}
	c.fix()
	return c
}

func (c *CollectSet) fix() {
	items := map[string]bool{}
	for _, k := range collectKinds {
		on, ok := c.Items[k.ID]
		items[k.ID] = on || !ok && k.on
	}
	c.Items = items
	if c.Boost != "any" && c.Boost != "stay" {
		c.Boost = "mine"
	}
}

func (c CollectSet) clone() CollectSet { c.Items = maps.Clone(c.Items); return c }

// CollectMark — что макрос помнит об одном месте. Хранится на диске: время в игре идёт и без макроса.
type CollectMark struct {
	Last   time.Time `json:"last"`   // когда взял
	Next   time.Time `json:"next"`   // когда идти снова
	Misses int       `json:"misses"` // сколько раз подряд не дошёл
	Early  int       `json:"early"`  // сколько раз подряд игра ответила красной подсказкой: рано или место ещё не открыто
	Got    int       `json:"got"`
	Shut   bool      `json:"shut,omitempty"`   // игра пишет, что место ещё не открыто, см. shutSign
	Enough bool      `json:"enough,omitempty"` // пропусков уже столько, что игра больше не даёт
}

func (s Store) collectPath() string { return filepath.Join(s.dir, "сбор.json") }

func (s Store) collected() map[string]CollectMark {
	out := map[string]CollectMark{}
	readJSON(s.collectPath(), &out)
	if out == nil {
		out = map[string]CollectMark{}
	}
	return out
}

// markCollect меняет запись. Карта каждый раз новая: прежнюю в это время может читать меню.
func (e *Engine) markCollect(f func(m map[string]CollectMark)) {
	e.mu.Lock()
	m := maps.Clone(e.st.Collect)
	if m == nil {
		m = map[string]CollectMark{}
	}
	f(m)
	e.st.Collect = m
	err := save(e.store.collectPath(), m)
	e.mu.Unlock()
	if err != nil {
		e.note("Не записал время сбора на диск: " + err.Error())
	}
}

const (
	collectSpare = 10 * time.Second // приходит чуть позже, чем раздатчик будет готов
	collectRetry = 30 * time.Minute // после двух неудач подряд, потом вдвое дольше
	boostGap     = 15 * time.Minute // усиление длится столько, поэтому следующий бустер не раньше
)

type collectEnd int

const (
	collectMiss collectEnd = iota
	collectEarly
	collectGot
)

func (e *Engine) collectDone(k collectKind, end collectEnd) {
	now := e.g.Now()
	e.markCollect(func(m map[string]CollectMark) {
		v := m[k.ID]
		v.Shut, v.Enough = false, false
		switch end {
		case collectGot:
			v = CollectMark{Last: now, Next: now.Add(k.Every + collectSpare), Got: v.Got + 1}
		case collectEarly:
			v.Misses = 0
			v.Early++
			v.Next = now.Add(min(k.Every, max(10*time.Minute, k.Every/4)*time.Duration(v.Early)))
		default:
			v.Misses++
			v.Next = now
			if v.Misses >= 2 { // первый раз пробует сразу ещё раз
				v.Next = now.Add(min(collectRetry<<min(v.Misses-2, 5), max(k.Every, 4*time.Hour)))
			}
		}
		m[k.ID] = v
	})
}

func (e *Engine) collectReady(cfg Config, k collectKind, now time.Time) bool {
	if !cfg.Collect.On || !cfg.Collect.Items[k.ID] || k.Gun && cfg.OnFoot {
		return false
	}
	return !now.Before(e.State().Collect[k.ID].Next)
}

// collectDue — куда идти сейчас. Венок не здесь: к нему ходят с полным рюкзаком, см. garland.
func (e *Engine) collectDue(cfg Config, now time.Time) (collectKind, bool) {
	if !cfg.Collect.On {
		return collectKind{}, false
	}
	marks := e.State().Collect
	var best collectKind
	found := false
	for _, k := range collectKinds {
		if k.ID == wreathID || !e.collectReady(cfg, k, now) {
			continue
		}
		if k.Group != "boost" {
			return k, true
		}
		for _, b := range collectKinds { // один бустер ещё действует
			if b.Group == "boost" && now.Sub(marks[b.ID].Last) < boostGap {
				return best, false
			}
		}
		if !found || marks[k.ID].Last.Before(marks[best.ID].Last) { // по очереди: чей был давнее
			best, found = k, true
		}
	}
	return best, found
}

func init() {
	enlist(errand{id: "collect", name: "Сбор",
		due: func(e *Engine, cfg Config, now time.Time) bool { _, ok := e.collectDue(cfg, now); return ok },
		run: func(e *Engine, cfg Config) (bool, error) {
			k, ok := e.collectDue(cfg, e.g.Now())
			if !ok {
				return true, nil
			}
			_, err := e.collectTrip(cfg, k)
			return false, err
		}})
}

func (k collectKind) title() string {
	switch k.Group {
	case "boost":
		return "Бустер «" + k.Name + "»"
	case "match":
		return "Memory Match «" + k.Name + "»"
	}
	return k.Name
}

// collectTrip идёт от улья к одному месту и берёт, что там есть, а потом заходит по пути к соседнему.
func (e *Engine) collectTrip(cfg Config, k collectKind) (collectEnd, error) {
	e.say("Иду: %s", k.title())
	e.begun(cfg, "collect "+k.ID, k.title(), "Иду к месту")
	defer e.releaseAll()
	e.passed = nil
	if n := e.State().Collect[k.ID].Misses; n%2 == 1 && !cfg.OnFoot && !k.Gun && k.ID != wreathID { // с пушки только что не попал: у почти всех мест есть и дорога пешком
		cfg.OnFoot = true
		e.note("Прошлый раз не дошёл, иду пешком")
	}
	if err := e.natroRun(k.road(), e.natroVars(cfg)); err != nil {
		return e.collectFell(k, err)
	}
	if k.ID == glueID {
		if ok, err := e.gummyLair(cfg); err != nil || !ok {
			return e.collectFell(k, err)
		}
	}
	end, err := e.collectHere(cfg, k)
	if err != nil {
		return end, err
	}
	if k.next == "" || end != collectGot {
		return end, nil
	}
	near, _ := collectKindOf(k.next)
	ready := e.collectReady(cfg, near, e.g.Now())
	if !ready && k.ID != "snowmachine" { // снежинки падают на ту же поляну, где буря, туда идёт в любом случае
		return end, nil
	}
	e.stage(0)
	e.act("Иду к соседнему месту")
	if err := e.natroRun("loot/"+k.ID+"-"+near.ID+".ahk", e.natroVars(cfg)); err != nil {
		return end, err
	}
	if !ready {
		return end, e.collectLoot(cfg, near)
	}
	e.say("По пути: %s", near.title())
	e.begun(cfg, "collect "+near.ID, near.title(), "")
	if other, err := e.collectHere(cfg, near); err != nil || other == collectGot || k.ID != "snowmachine" {
		return end, err
	}
	return end, e.collectLoot(cfg, near)
}

// collectFell: до места не дошёл. Когда макрос остановил человек или другое окно закрыло игру, дорога не виновата. 30 декабря
// остановка в полёте к часам посчиталась промахом, и в следующий раз макрос пошёл туда пешком.
func (e *Engine) collectFell(k collectKind, err error) (collectEnd, error) {
	if err == nil || errandFault(err) {
		e.collectDone(k, collectMiss)
	}
	return collectMiss, err
}

// gummyLair: дверь в логово Gummy Bear открывает gumdrop из инвентаря. Персонаж стоит перед ней, раздатчик внутри.
func (e *Engine) gummyLair(cfg Config) (bool, error) {
	if err := e.openBag(); err != nil {
		return false, err
	}
	at, ok, err := e.findPlanter("Gumdrops")
	if err != nil {
		return false, err
	}
	if ok {
		err = e.drag(at)
	} else {
		e.say("Клей: в инвентаре нет gumdrops")
	}
	if err2 := e.closeBag(); err != nil || err2 != nil || !ok {
		return false, errors.Join(err, err2)
	}
	if err := e.sleep(500 * time.Millisecond); err != nil {
		return false, err
	}
	return true, e.natroRun("loot/glue-door.ahk", e.natroVars(cfg))
}

func (e *Engine) closeBag() error {
	for try := 0; try < 3 && e.eggOpen(); try++ {
		if err := e.click(image.Pt(e.scaled(30), e.scaled(125))); err != nil {
			return err
		}
		e.aside()
		if _, err := e.till(150*time.Millisecond, 500*time.Millisecond, func() bool { return !e.eggOpen() }); err != nil {
			return err
		}
	}
	return nil
}

// atOther: видна подсказка, и это не свой улей. Там персонаж оказывается, если погиб или не ушёл.
func (e *Engine) atOther() hiveHint {
	h := e.hint()
	if h == noHint || e.hiveHint() != noHint {
		return noHint
	}
	return h
}

// collectHere: персонаж пришёл. Синяя подсказка — можно брать, красная — рано, никакой — ищет рядом.
func (e *Engine) collectHere(cfg Config, k collectKind) (collectEnd, error) {
	defer e.want("hint")()
	e.act("Смотрю, готово ли")
	see, err := e.collectSign(1200 * time.Millisecond)
	if err == nil && see == noHint && !k.dear {
		see, err = e.collectSearch()
	}
	if err != nil {
		return collectMiss, err
	}
	e.keep("сбор, " + fileName(k.Name) + ".png")
	switch see {
	case noHint:
		e.collectDone(k, collectMiss)
		if n := e.State().Collect[k.ID].Misses; n > 1 {
			e.say("%s: подсказки нет, загляну позже", k.title())
		} else {
			e.say("%s: подсказки нет, пробую ещё раз", k.title())
		}
		return collectMiss, nil
	case isSelling:
		if left, ok := e.collectLeft(k); ok {
			e.collectWait(k, left)
			e.say("%s: будет готово через %s", k.title(), hoursText(left))
			return collectEarly, nil
		}
		if e.collectShut(k) {
			if e.State().Collect[k.ID].Enough {
				e.say("%s: у тебя уже 10, больше игра не даёт", k.title())
			} else {
				e.say("%s: место ещё закрыто, сначала нужен квест", k.title())
			}
			return collectEarly, nil
		}
		e.collectDone(k, collectEarly)
		e.say("%s: пока не готово, зайду позже", k.title())
		return collectEarly, nil
	}
	e.act("Забираю")
	for try := 0; try < 2; try++ {
		if err := e.pressE(); err != nil {
			return collectMiss, err
		}
		if k.board {
			break
		}
		gone := false
		for range 15 {
			if gone = !e.home(); gone {
				break
			}
			if err := e.sleep(100 * time.Millisecond); err != nil {
				return collectMiss, err
			}
		}
		if gone {
			break
		}
	}
	if k.board {
		e.act("Открываю пары")
		ok, err := e.playMatch()
		if err != nil {
			return collectMiss, err
		}
		if !ok {
			e.collectDone(k, collectMiss)
			return collectMiss, nil
		}
	}
	e.collectDone(k, collectGot)
	e.say("Готово: %s", k.title())
	if k.Group == "boost" {
		return collectGot, e.boosted(k)
	}
	if err := e.collectLoot(cfg, k); err != nil {
		return collectGot, err
	}
	if k.ID == "antpass" && cfg.Collect.Ants {
		_, err := e.antFight(cfg)
		return collectGot, err
	}
	return collectGot, nil
}

func (e *Engine) pressE() error {
	if err := e.press(KeyE, true); err != nil {
		return err
	}
	err := e.sleep(100 * time.Millisecond)
	e.press(KeyE, false)
	return err
}

func (e *Engine) collectSign(d time.Duration) (hiveHint, error) {
	for end := e.g.Now().Add(d); ; {
		if h := e.atOther(); h != noHint {
			return h, nil
		}
		if !e.g.Now().Before(end) {
			return noHint, nil
		}
		if err := e.sleep(60 * time.Millisecond); err != nil {
			return noHint, err
		}
	}
}

// collectSearch: дорога кончилась мимо. Сначала проходит её конец обратно, вдруг проскочил, потом возвращается и обходит
// место по небольшой спирали.
func (e *Engine) collectSearch() (hiveHint, error) {
	if e.hint() != noHint { // это свой улей, искать нечего
		return noHint, nil
	}
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	defer e.releaseAll()
	var back []natroStep
	if e.trod != nil {
		for i, left := len(*e.trod)-1, collectBack; i >= 0 && left > 0; i-- {
			s := (*e.trod)[i]
			if s.yaw != e.yaw || len(s.keys) == 0 { // камеру повернули или летел: такое обратно не пройти
				break
			}
			s.studs = min(s.studs, left)
			left -= s.studs
			back = append(back, natroStep{turnKeys(s.keys, 4), s.yaw, s.studs})
		}
	}
	e.trod = nil
	for _, s := range back {
		if h, err := e.collectStep(n, s.keys, s.studs); err != nil || h != noHint {
			return h, err
		}
	}
	for i := len(back) - 1; i >= 0; i-- {
		if h, err := e.collectStep(n, turnKeys(back[i].keys, 4), back[i].studs); err != nil || h != noHint {
			return h, err
		}
	}
	for i := range 8 {
		if h, err := e.collectStep(n, []Key{[]Key{KeyW, KeyD, KeyS, KeyA}[i%4]}, float64(i/2+1)*natroTile*1.2); err != nil || h != noHint {
			return h, err
		}
	}
	return noHint, nil
}

const collectBack = 20.0

// collectStep идёт и смотрит на подсказку. Проскочил — понемногу возвращается.
func (e *Engine) collectStep(n *natroWalk, keys []Key, studs float64) (hiveHint, error) {
	n.at = e.g.Now()
	go1 := func(keys []Key, studs float64, stop func() bool) (bool, error) {
		defer func() {
			for _, k := range keys {
				n.key(k, false)
			}
		}()
		for _, k := range keys {
			if err := n.key(k, true); err != nil {
				return false, err
			}
		}
		return n.walkTill(studs, stop)
	}
	saw, err := go1(keys, studs, func() bool { return e.hint() != noHint })
	if err != nil || !saw {
		return noHint, err
	}
	for range 4 {
		if h, err := e.collectSign(400 * time.Millisecond); err != nil || h != noHint {
			return h, err
		}
		n.at = e.g.Now()
		if _, err := go1(turnKeys(keys, 4), .6*natroTile, nil); err != nil {
			return noHint, err
		}
	}
	return noHint, nil
}

// collectLoot подбирает то, что выпало вокруг.
func (e *Engine) collectLoot(cfg Config, k collectKind) error {
	e.act("Подбираю добычу")
	name := "loot/" + k.ID + ".ahk"
	if !natroHas(name) {
		return e.sleep(500 * time.Millisecond)
	}
	if k.ID == "honeystorm" && cfg.UseTool {
		if err := e.press(MouseL, true); err != nil {
			return err
		}
		defer e.press(MouseL, false)
	}
	return e.natroRun(name, e.natroVars(cfg))
}

// garland — к медовому венку: он превращает в мёд всю пыльцу из рюкзака, поэтому идти надо до сдачи. Персонаж стоит у
// улья и возвращается туда же. moved — рюкзак теперь пустой или почти пустой.
func (e *Engine) garland(cfg Config) (moved bool, err error) {
	k, _ := collectKindOf(wreathID)
	if !e.collectReady(cfg, k, e.g.Now()) {
		return false, nil
	}
	if v, ok := e.look(); !ok || v < .1 {
		return false, nil
	}
	if own, err := e.ownSoon(450 * time.Millisecond); !own || err != nil { // дорога к венку начинается у своего улья, с другого места промахнётся
		return false, err
	}
	e.set(func(s *State) { s.Errand = "collect" })
	defer func() {
		e.job = ""
		e.set(func(s *State) { s.Errand, s.Task, s.Act = "", "", "" })
	}()
	_, err = e.collectTrip(cfg, k)
	if err != nil && !errandFault(err) {
		return true, err
	}
	if err == nil { // даже если венка не нашёл: рюкзак полный, а ресет его опустошит
		if err = e.natroRun("loot/wreath-home.ahk", e.natroVars(cfg)); err != nil && !errandFault(err) {
			return true, err
		}
	}
	if err == nil {
		here, err := e.natroFind()
		if err != nil || here && e.hiveHint() != noHint {
			return true, err
		}
	}
	return true, e.reset(cfg)
}

// --- бустеры ---

// boostOn — какое поле сейчас усилено.
type boostOn struct {
	field string
	till  time.Time
}

var boostFields = map[string][]string{
	"blue":     {"Pine Tree", "Bamboo", "Blue Flower", "Stump"},
	"red":      {"Rose", "Strawberry", "Mushroom", "Pepper"},
	"mountain": {"Cactus", "Pumpkin", "Pineapple", "Spider", "Clover", "Dandelion", "Sunflower"},
}

// boosted отходит от бустера, чтобы его значок не закрывала таблица рекордов, и смотрит по значку, какое поле усилено.
func (e *Engine) boosted(k collectKind) error {
	e.act("Смотрю, какое поле усилено")
	till := e.g.Now().Add(boostGap)
	if err := e.natroRun("loot/"+k.ID+".ahk", e.natroVars(e.Config())); err != nil {
		return err
	}
	for range 10 {
		if size, ok := e.g.Window(); ok {
			if img, err := e.g.Capture(hasteArea(size)); err == nil {
				if f := readBoost(img, boostFields[k.ID]); f != "" {
					e.boost = boostOn{f, till}
					e.set(func(s *State) { s.Boost, s.BoostTill = f, till })
					e.say("Усилено поле: %s", f)
					return nil
				}
			}
		}
		if err := e.sleep(200 * time.Millisecond); err != nil {
			return err
		}
	}
	e.keep("какое поле усилено.png")
	e.say("Бустер сработал, но какое поле усилено, не разобрал")
	return nil
}

// boostRoute — усиленное поле вместо того, что по очереди, если человек так хочет.
func (e *Engine) boostRoute(cfg Config) *Route { return e.boostAt(cfg, e.g.Now()) }

func (e *Engine) boostAt(cfg Config, now time.Time) *Route {
	b := e.boost
	if !cfg.Collect.On || cfg.Collect.Boost == "stay" || b.field == "" || now.Add(2*time.Minute).After(b.till) {
		return nil
	}
	var route *Route
	mine := b.field == cfg.Field && !cfg.Many
	for _, r := range e.store.fields() {
		if r.Name == b.field {
			route = &r
			mine = mine || cfg.Many && slices.Contains(cfg.Routes, r.ID)
		}
	}
	if cfg.Collect.Boost == "mine" && !mine {
		return nil
	}
	return route
}

// --- для квестов ---

// collectNow берёт одно место сразу, даже если на вкладке «Сбор» оно выключено. Сам делает ресет, а в конце персонаж не у
// улья. did=false — не дошёл, или игра говорит, что рано.
func (e *Engine) collectNow(cfg Config, id string) (did bool, err error) {
	k, ok := collectKindOf(id)
	if !ok {
		return false, fmt.Errorf("не знаю такого места: %s%w", id, errErrand)
	}
	if k.Gun && cfg.OnFoot || e.g.Now().Before(e.State().Collect[id].Next) {
		return false, nil
	}
	if err := e.reset(cfg); err != nil {
		return false, err
	}
	cfg.Collect.Ants = false
	end, err := e.collectTrip(cfg, k)
	return end == collectGot, err
}

// antChallenge — испытание муравьёв от начала до конца. Бесплатный пропуск берёт по дороге, если он готов.
// did=false — пропусков нет.
func (e *Engine) antChallenge(cfg Config) (did bool, err error) {
	if err := e.reset(cfg); err != nil {
		return false, err
	}
	k, _ := collectKindOf("antpass")
	e.say("Иду к муравьям")
	e.task("Испытание муравьёв", "Иду к муравьям")
	defer e.releaseAll()
	if err := e.natroRun(k.road(), e.natroVars(cfg)); err != nil {
		return false, err
	}
	cfg.Collect.Ants = false
	if see, err := e.collectSign(1200 * time.Millisecond); err != nil {
		return false, err
	} else if see == canSell {
		if _, err := e.collectHere(cfg, k); err != nil {
			return false, err
		}
	}
	return e.antFight(cfg)
}

const antMost = 315 * time.Second // испытание длится пять минут

// antFight: персонаж стоит у раздатчика пропусков.
func (e *Engine) antFight(cfg Config) (bool, error) {
	e.task("Испытание муравьёв", "Захожу к муравьям")
	if err := e.natroRun("loot/ant-gate.ahk", e.natroVars(cfg)); err != nil {
		return false, err
	}
	if see, err := e.collectSign(time.Second); err != nil {
		return false, err
	} else if see != canSell {
		e.keep("вход к муравьям.png")
		e.say("К муравьям не пускает: пропусков нет или рано")
		return false, nil
	}
	if err := e.pressE(); err != nil {
		return false, err
	}
	began := e.g.Now()
	e.say("Испытание муравьёв, до пяти минут")
	e.act("Бой идёт до пяти минут")
	if err := e.natroRun("loot/ant-fight.ahk", e.natroVars(cfg)); err != nil {
		return true, err
	}
	if err := e.press(MouseL, true); err != nil {
		return true, err
	}
	defer e.press(MouseL, false)
	for e.g.Now().Sub(began) < antMost {
		if err := e.sleep(time.Second); err != nil {
			return true, err
		}
		if at, ok := e.keepButton(); ok { // игра предлагает новый амулет вместо прежнего
			e.press(MouseL, false)
			e.keep("амулет муравьёв.png")
			return true, e.keepAmulet(at)
		}
		if e.hiveHint() != noHint {
			e.say("Персонаж погиб, испытание кончилось")
			return true, nil
		}
	}
	return true, nil
}

// CollectAll: человек просит проверить всё включённое сейчас, не дожидаясь времени.
func (e *Engine) CollectAll() {
	cfg := e.Config()
	e.markCollect(func(m map[string]CollectMark) {
		for id, v := range m {
			if cfg.Collect.Items[id] {
				v.Next, v.Misses, v.Early = time.Time{}, 0, 0
				m[id] = v
			}
		}
	})
}
