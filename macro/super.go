package main

import (
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Супер-чек проверяет в игре всё, что умеет макрос: дороги и поля, сдачу мёда, токены, плантеры, сбор и квесты. Каждая
// проверка короткая: на поле стоит, только пока не пойдёт пыльца, плантер забирает через минуту. «Работает» ставится, только
// если это видно на экране. Отчёт пишется на диск после каждого шага, поэтому остановка его не портит.

const (
	superFarm  = 25 * time.Second // короткий заход на поле: хватает, чтобы пошла пыльца
	superLong  = 4 * time.Minute  // и длинный, чтобы было что сдавать
	superBag   = 5                // столько процентов рюкзака для этого хватит
	superDraw  = 18 * time.Second // один рисунок ходьбы
	superPot   = time.Minute      // через сколько забирать плантер
	superTired = 5                // столько неудач подряд ещё до всякой проверки, и дальше идти незачем
)

// SuperSet — что проверять и как долго.
type SuperSet struct {
	Groups []string `json:"groups"` // пусто — всё
	Min    int      `json:"min"`    // сколько минут: 0 — один проход, -1 — пока не остановят
	Rest   bool     `json:"rest"`   // только то, что в прошлом отчёте не проверено или не вышло
	Spend  bool     `json:"spend"`  // можно тратить: мёд на Memory Match, gumdrop, ягоду и пропуск к муравьям
}

// SuperRow — одна строка отчёта.
type SuperRow struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Name  string `json:"name"`
	Img   string `json:"img"`
	OK    int    `json:"ok"`    // сколько раз сработало
	Bad   int    `json:"bad"`   // сколько раз нет
	Later int    `json:"later"` // сколько раз проверить не вышло: рано, закрыто, никого нет
	Skip  bool   `json:"skip"`  // не проверяется
	Now   bool   `json:"now"`   // прямо сейчас
	Note  string `json:"note"`
	Shot  bool   `json:"shot"` // есть снимок неудачи
	Shut  bool   `json:"shut"` // место в игре ещё не открыто, проверить его нельзя
}

// state — одним словом: ok, bad, some (через раз), later, skip или пусто, если очередь не дошла.
func (r SuperRow) state() string {
	switch {
	case r.OK > 0 && r.Bad > 0:
		return "some"
	case r.Bad > 0:
		return "bad"
	case r.OK > 0:
		return "ok"
	case r.Later > 0:
		return "later"
	case r.Skip:
		return "skip"
	}
	return ""
}

// proven: ещё раз проверять незачем.
func (r SuperRow) proven() bool { return r.state() == "ok" || r.Shut }

type SuperPot struct {
	Planter string `json:"planter"`
	Field   string `json:"field"`
}

type Super struct {
	SuperSet
	At    time.Time  `json:"at"`
	Sec   int        `json:"sec"`
	Round int        `json:"round"`
	Done  int        `json:"done"` // сколько шагов этого прохода сделано
	Of    int        `json:"of"`
	End   string     `json:"end"` // чем кончилось, пусто — ещё идёт или программу закрыли
	Rows  []SuperRow `json:"rows"`
	Pot   *SuperPot  `json:"pot,omitempty"` // плантер, который проверка поставила и ещё не забрала
}

var superGroups = []struct{ id, name string }{{"main", "Основа"}, {"fields", "Поля"}, {"planters", "Плантеры"}, {"collect", "Сбор"}, {"quests", "Квесты"}}

func (s Store) superPath() string {
	return filepath.Join(s.dir, "супер-чек", "отчёт.json")
}

func (s Store) superShot(id string) string {
	return filepath.Join(s.dir, "супер-чек", fileName(id)+".jpg")
}

func (s Store) super() *Super {
	x := new(Super)
	if readJSON(s.superPath(), x); len(x.Rows) == 0 {
		return nil
	}
	for i := range x.Rows {
		x.Rows[i].Now = false
	}
	return x
}

// prove отмечает, что нужное видно на экране. В обычной работе не делает ничего.
func (e *Engine) prove(what string) {
	if e.proofs != nil {
		e.proofs[what] = true
	}
}

// superStep — один шаг: отметки ставит сам. rows — какие строки в это время подсвечены.
type superStep struct {
	rows []string
	due  func() bool // nil — всегда
	run  func() error
}

type superRun struct {
	e    *Engine
	cfg  Config
	x    *Super
	home bool // стоит у своего улья, рюкзак сдан
	main string
}

// SuperCheck запускает проверку.
func (e *Engine) SuperCheck(want SuperSet) error {
	cfg := e.Config()
	if _, err := e.store.road(cfg.Hive); err != nil {
		return err
	}
	want.Groups = slices.DeleteFunc(slices.Clone(want.Groups), func(id string) bool {
		return !slices.ContainsFunc(superGroups, func(g struct{ id, name string }) bool { return g.id == id })
	})
	if len(want.Groups) == 0 {
		for _, g := range superGroups {
			want.Groups = append(want.Groups, g.id)
		}
	}
	want.Min = clamp(want.Min, -1, 7*24*60)
	return e.begin("run", func() error {
		e.set(func(s *State) { s.Saved = 0 })
		e.slotAt, e.from, e.noTurn, e.farmed = [7]time.Time{}, nil, false, false
		e.mu.Lock()
		if e.balloonAt.IsZero() {
			e.balloonAt = e.g.Now()
		}
		e.mu.Unlock()
		// Настройки человека не меняются: проверка работает со своей копией.
		cfg.Balloon, cfg.Collect.Ants, cfg.Tokens, cfg.Planters.Loot = "never", false, true, true
		c := &superRun{e: e, cfg: cfg, main: "Pine Tree"}
		if p := e.plan(cfg); len(p) > 0 {
			c.main = p[0].Name
		}
		e.set(func(s *State) { s.Check = "super" })
		c.x = &Super{SuperSet: want, At: e.g.Now(), Rows: superRows(want, cfg)}
		if was := e.store.super(); was != nil {
			c.x.Pot = was.Pot
			for i, r := range c.x.Rows {
				if j := slices.IndexFunc(was.Rows, func(o SuperRow) bool { return o.ID == r.ID }); want.Rest && j >= 0 && was.Rows[j].proven() {
					c.x.Rows[i] = was.Rows[j]
				}
			}
		}
		os.RemoveAll(filepath.Dir(e.store.superPath()))
		wasBad, wasMiss := e.natroBad, e.natroMiss
		defer func() {
			e.natroBad, e.natroMiss, e.proofs, e.examFor, e.examBag = wasBad, wasMiss, nil, 0, 0
		}()
		err := e.ready()
		if err == nil {
			err = c.rounds()
		}
		for i := range c.x.Rows {
			c.x.Rows[i].Now = false
		}
		switch {
		case err == nil:
			c.x.End = "Проверка закончена"
		case errors.Is(err, errStop):
			c.x.End = "Остановлена раньше"
		default:
			c.x.End = upperFirst(err.Error())
		}
		c.show()
		if err != nil {
			return err
		}
		n := map[string]int{}
		for _, r := range c.x.Rows {
			n[r.state()]++
		}
		e.g.Beep(true)
		e.say("Супер-чек закончен: работает %d, не работает %d, через раз %d", n["ok"], n["bad"], n["some"])
		return nil
	})
}

// superPaid: за это место игра берёт мёд или предмет.
func superPaid(k collectKind) bool { return k.board || k.ID == glueID }

func superRows(want SuperSet, cfg Config) []SuperRow {
	var rows []SuperRow
	add := func(group, id, name, img string) {
		if slices.Contains(want.Groups, group) {
			rows = append(rows, SuperRow{ID: id, Group: group, Name: name, Img: img})
		}
	}
	skip := func(id, why string) {
		for i := range rows {
			if rows[i].ID == id {
				rows[i].Skip, rows[i].Note = true, why
			}
		}
	}
	const pay = "Тратит предметы, это выключено"
	add("main", "reset", "Ресет и свой улей", "hive")
	add("main", "bag", "Рюкзак на экране", "bag")
	add("main", "speed", "Скорость из меню игры", "haste")
	add("main", "sell", "Сдача мёда", "honey")
	add("main", "tokens", "Сбор токенов", "ticket")
	add("main", "smart", "Умный рисунок", "dandelion")
	add("main", "sprinkler", "Спринклер", "sprinkler")
	add("main", "patterns", "Остальные рисунки ходьбы", "tool")
	add("main", "balloon", "Сдача шара", "balloon")
	add("main", "saved", "Обход препятствий", "cannon")
	if cfg.Sprinkler == 0 {
		skip("sprinkler", "Выключен в настройках")
	}
	for _, f := range fieldNames {
		add("fields", "field "+f, f, strings.ReplaceAll(strings.ToLower(f), " ", "-"))
	}
	add("planters", "nectar", "Нектары на экране", "nectar-comforting")
	add("planters", "plant", "Поставить плантер", "PlasticPlanter")
	add("planters", "reap", "Забрать через минуту", "HydroponicPlanter")
	for _, k := range collectKinds {
		id := "collect " + k.ID
		add("collect", id, k.title(), k.Img)
		if k.ID == glueID && !want.Spend {
			skip(id, pay)
		}
	}
	add("collect", "ants", "Испытание муравьёв", "ant-pass")
	add("quests", "log", "Журнал квестов", "treat")
	for _, g := range questGivers {
		add("quests", "giver "+g.id, g.title, strings.ReplaceAll(strings.ToLower(g.title), " ", "-"))
	}
	add("quests", "mob", "Бой с мобом", "tool")
	add("quests", "feed", "Кормление пчёл", "blueberry")
	if !want.Spend {
		skip("ants", pay)
		skip("feed", pay)
	}
	return rows
}

// --- отчёт ---

func (c *superRun) row(id string) *SuperRow {
	for i := range c.x.Rows {
		if c.x.Rows[i].ID == id {
			return &c.x.Rows[i]
		}
	}
	return nil
}

func (c *superRun) has(id string) bool { r := c.row(id); return r != nil && !r.Skip }

func (c *superRun) show() {
	c.x.Sec = int(c.e.g.Now().Sub(c.x.At).Seconds())
	y := *c.x
	y.Rows = slices.Clone(c.x.Rows)
	c.e.set(func(s *State) { s.Super = &y })
	if err := save(c.e.store.superPath(), c.x); err != nil {
		c.e.note("Не записал супер-чек: " + err.Error())
	}
}

func (c *superRun) ok(id, format string, a ...any) {
	if r := c.row(id); r != nil {
		r.OK++
		if r.Bad == 0 { // причина прошлой неудачи важнее
			r.Note = fmt.Sprintf(format, a...)
		}
		c.done(r, "работает")
	}
}

func (c *superRun) bad(id, format string, a ...any) {
	if r := c.row(id); r != nil {
		r.Bad++
		r.Note = upperFirst(fmt.Sprintf(format, a...))
		r.Shot = c.shot(id) || r.Shot
		c.done(r, "НЕ РАБОТАЕТ")
		c.e.spill("супер-чек")
	}
}

func (c *superRun) later(id, format string, a ...any) {
	if r := c.row(id); r != nil {
		r.Later++
		if r.OK+r.Bad == 0 {
			r.Note = upperFirst(fmt.Sprintf(format, a...))
		}
		c.done(r, "проверить не вышло")
	}
}

func (c *superRun) done(r *SuperRow, word string) {
	c.e.note(fmt.Sprintf("Супер-чек, %s: %s. %s", r.Name, word, r.Note))
	c.show()
}

// shot сохраняет вид игры в момент неудачи.
func (c *superRun) shot(id string) bool {
	size, ok := c.e.g.Window()
	if !ok {
		return false
	}
	img, err := c.e.g.Capture(image.Rectangle{Max: size})
	if err != nil {
		return false
	}
	p := c.e.store.superShot(id)
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return false
	}
	f, err := os.Create(p)
	if err != nil {
		return false
	}
	defer f.Close()
	return jpeg.Encode(f, lessen(img, within(size, 1280, 960)), &jpeg.Options{Quality: 82}) == nil
}

// --- порядок ---

func (c *superRun) over() bool {
	return c.x.Min > 0 && c.e.g.Now().Sub(c.x.At) >= time.Duration(c.x.Min)*time.Minute
}

func (c *superRun) rounds() error {
	for c.x.Round = 1; ; c.x.Round++ {
		steps := c.steps()
		if c.x.Round > 1 { // сначала то, что в прошлый раз не вышло
			trouble := func(s superStep) int {
				for _, id := range s.rows {
					if r := c.row(id); r != nil && r.Bad > 0 {
						return 0
					}
				}
				return 1
			}
			slices.SortStableFunc(steps, func(a, b superStep) int { return trouble(a) - trouble(b) })
		}
		c.x.Done, c.x.Of = 0, len(steps)
		ran := 0
		for _, s := range steps {
			if c.over() {
				return nil
			}
			if s.due == nil || s.due() {
				ran++
				if err := c.step(s); err != nil {
					return err
				}
			}
			c.x.Done++
			c.show()
		}
		if c.x.Min == 0 {
			return c.again(steps)
		}
		if ran == 0 { // всё, что выбрано, ещё не готово
			c.e.say("Всё проверено, жду, пока снова будет что проверять")
			if err := c.e.sleep(time.Minute); err != nil {
				return err
			}
		}
	}
}

// again: в быстрой проверке то, что не вышло, пробует ещё раз. Так видно, сломано оно или просто не повезло.
func (c *superRun) again(steps []superStep) error {
	steps = slices.DeleteFunc(steps, func(s superStep) bool {
		return !slices.ContainsFunc(s.rows, func(id string) bool {
			r := c.row(id)
			return r.Bad > 0 && r.OK == 0 && r.Group != "collect" // на сборе вторая попытка уже была
		})
	})
	if len(steps) == 0 {
		return nil
	}
	c.x.Round++
	c.x.Done, c.x.Of = 0, len(steps)
	for _, s := range steps {
		if err := c.step(s); err != nil {
			return err
		}
		c.x.Done++
		c.show()
	}
	return nil
}

// step делает один шаг и после любой неудачи, которую можно пережить, идёт дальше.
func (c *superRun) step(s superStep) error {
	e := c.e
	for i := range c.x.Rows {
		c.x.Rows[i].Now = slices.Contains(s.rows, c.x.Rows[i].ID)
	}
	c.show()
	defer func() {
		for i := range c.x.Rows {
			c.x.Rows[i].Now = false
		}
	}()
	score := func() (n int) {
		for _, id := range s.rows {
			if r := c.row(id); r != nil {
				n += r.OK + r.Bad + r.Later
			}
		}
		return
	}
	for lost := 0; ; {
		if err := c.ready(); err != nil {
			return err
		}
		e.proofs = map[string]bool{}
		was := score()
		err := s.run()
		e.releaseAll()
		e.examFor, e.examBag, e.fieldDeath, e.farmed, e.from = 0, 0, false, false, nil
		if err == nil {
			return nil
		}
		c.home = false
		switch {
		case errors.Is(err, errStop):
			return err
		case errors.Is(err, errFocus):
			if lost++; lost > 10 {
				return errors.New("окно Roblox всё время теряется")
			}
			if err := e.awaitGame(); err != nil {
				return err
			}
			if score() == was { // шаг не успел ничего показать, поэтому начинает его заново
				continue
			}
			return nil
		}
		if _, ok := e.g.Window(); !ok {
			return errors.New("окно Roblox закрылось")
		}
		if score() == was {
			c.bad(s.rows[0], "%v", err)
		}
		return nil
	}
}

// ready: персонаж у своего улья с пустым рюкзаком, камера ровно. Если он уже там, ничего не делает.
func (c *superRun) ready() error {
	e := c.e
	if c.home {
		return nil
	}
	for n := 1; ; n++ {
		err := func() error {
			if n == 1 && c.x.Round == 1 && c.x.Done == 0 && e.loaded() && e.hiveHint() != noHint { // ресет опустошил бы рюкзак
				if err := e.convert(c.cfg, false); err != nil {
					return err
				}
			}
			e.say("Возвращаюсь к улью")
			if err := e.reset(c.cfg); err != nil {
				return err
			}
			return e.convert(c.cfg, false)
		}()
		switch {
		case err == nil:
			c.home = true
			return nil
		case errors.Is(err, errStop):
			return err
		case errors.Is(err, errFocus):
			if err := e.awaitGame(); err != nil {
				return err
			}
		default:
			c.bad("reset", "%v", err)
			if _, ok := e.g.Window(); !ok || n >= superTired {
				return err
			}
			if err := e.sleep(2 * time.Second); err != nil {
				return err
			}
		}
	}
}

// steps — один проход. Сначала понемногу от каждой темы, потом поля, сбор и квесты вперемешку: если остановить раньше,
// проверено будет всё подряд, а не одни поля.
func (c *superRun) steps() []superStep {
	var first, last []superStep
	put := func(list *[]superStep, run func() error, rows ...string) {
		if c.x.Rest && c.x.Round == 1 && !slices.ContainsFunc(rows, func(id string) bool { return c.has(id) && !c.row(id).proven() }) {
			return
		}
		if rows = slices.DeleteFunc(rows, func(id string) bool { return !c.has(id) }); len(rows) > 0 {
			*list = append(*list, superStep{rows: rows, run: run})
		}
	}
	put(&first, c.start, "reset", "bag", "speed")
	put(&first, c.long, "sell", "tokens", "smart", "sprinkler", "field "+c.main)
	put(&first, c.pots, "plant", "reap", "nectar")
	put(&first, c.log, "log")

	var fields, collect, quests []superStep
	for _, f := range fieldNames {
		if f != c.main || !c.has("sell") {
			put(&fields, func() error { return c.field(f) }, "field "+f)
		}
	}
	for _, k := range collectKinds {
		id := "collect " + k.ID
		if n := len(collect); true {
			put(&collect, func() error { return c.collect(k) }, id)
			if len(collect) > n {
				collect[n].due = func() bool { // уже забрал: пока раздатчик отдыхает, ходить незачем
					r := c.row(id)
					return r.OK+r.Later == 0 || r.Bad > 0 && r.OK == 0 || superPaid(k) && !c.x.Spend || !c.e.g.Now().Before(c.e.State().Collect[k.ID].Next)
				}
			}
		}
	}
	for _, g := range questGivers {
		put(&quests, func() error { return c.giver(g) }, "giver "+g.id)
	}
	put(&quests, c.mob, "mob")
	put(&quests, c.feed, "feed")
	put(&last, c.ants, "ants")
	put(&last, c.patterns, "patterns")
	put(&last, c.balloon, "balloon", "saved")
	return append(append(first, mixed(fields, collect, quests)...), last...)
}

// mixed перемешивает списки так, чтобы все кончались одновременно.
func mixed(lists ...[]superStep) (out []superStep) {
	at := make([]int, len(lists))
	for {
		best := -1
		for i, l := range lists {
			if at[i] < len(l) && (best < 0 || (2*at[i]+1)*len(lists[best]) < (2*at[best]+1)*len(l)) {
				best = i
			}
		}
		if best < 0 {
			return out
		}
		out = append(out, lists[best][at[best]])
		at[best]++
	}
}

// --- основа ---

func (c *superRun) start() error {
	e := c.e
	c.ok("reset", "Появился у улья, надпись вижу")
	if _, ok := e.look(); ok && e.blind.IsZero() && !e.readAt.IsZero() && e.fits > 0 {
		c.ok("bag", "Помещается %s", big(e.fits))
	} else if ok {
		c.bad("bag", "полоску вижу, а число не читается")
	} else {
		c.bad("bag", "не вижу полоску Pollen вверху экрана")
	}
	// Строка в меню игры читается не каждый кадр, поэтому одного взгляда мало.
	seen, err := e.till(0, 3*time.Second, func() bool { e.pace(); return e.seen })
	if err != nil {
		return err
	}
	if seen {
		c.ok("speed", "Сейчас %.1f", e.speed)
	} else {
		c.bad("speed", "Movespeed в меню игры не прочитал")
	}
	return nil
}

// visit — от улья на поле, немного фарма и обратно к улью. there — пыльца пошла, back — стоит у своего улья. why — что не вышло.
func (c *superRun) visit(cfg Config, name string, stay time.Duration, bag int64, more func() error) (there, back, died bool, why string, err error) {
	e := c.e
	clear(e.natroMiss)
	if e.natroBad[name] > 1 { // проверка каждый раз идёт домой пешком, а не ресетом
		e.natroBad[name] = 1
	}
	e.from, e.passed, e.rescues, e.full = nil, nil, 0, false
	e.set(func(s *State) { s.Field = name })
	e.vigil = vigil{}
	c.home = false
	soft := func(err error) bool {
		return pathFault(err) || errandFault(err)
	}
	e.examFor, e.examBag = stay, bag
	out := func() error {
		if err := e.natroOut(cfg, name); err != nil {
			return err
		}
		if err := e.natroPlace(cfg, name); err != nil {
			return err
		}
		e.say("Проверяю поле: %s", name)
		e.vigil = vigil{on: true, field: true}
		if err := e.farm(cfg, name); err != nil {
			return err
		}
		if more != nil {
			return more()
		}
		return nil
	}
	err = out()
	e.examFor, e.examBag = 0, 0
	there = e.proofs["pollen"] || err == nil && e.full // рюкзак мог наполниться раньше, чем это заметили
	if errors.Is(err, errKnocked) || err == nil && e.fieldDeath {
		return there, false, true, "персонаж погиб на поле", nil
	} else if err != nil {
		if !soft(err) {
			return there, false, false, "", err
		}
		return there, false, false, err.Error(), nil
	}
	if !there {
		return false, false, false, "стою, а пыльца не прибавляется", nil
	}
	e.farmed = true
	here, selling, err := e.guarded(func() (bool, bool, error) { return e.natroHome(cfg, name) }, func(place) (bool, bool, error) { return false, false, nil })
	if err != nil {
		if !soft(err) {
			return true, false, false, "", err
		}
		return true, false, false, "дорога домой: " + err.Error(), nil
	}
	if e.reborn {
		return true, false, true, "персонаж погиб по дороге домой", nil
	}
	if !here {
		return true, false, false, "по дороге домой не нашёл свой улей", nil
	}
	was, _ := e.look()
	own := selling || e.hiveHint() != noHint
	if err := e.convert(cfg, selling); errors.Is(err, errHive) {
		if !own {
			return true, false, false, "остановился не у своего улья", nil
		}
		c.bad("sell", "%v", err)
		return true, false, false, "улей не принял пыльцу", nil
	} else if err != nil {
		return true, false, false, "", err
	}
	if v, ok := e.look(); ok && was >= .01 && v < .01 { // рюкзак был не пустой, а теперь пуст
		e.prove("sold")
	} else if !own && e.hiveHint() == noHint { // сдавать было нечего, и надписи своего улья нет
		return true, false, false, "пришёл к ульям, но надпись не от своего улья", nil
	}
	c.home = true
	return true, true, false, "", nil
}

func (c *superRun) fieldMark(name string, there, back, died bool, why string) {
	id := "field " + name
	switch {
	case there && back:
		c.ok(id, "Дошёл, пыльца пошла, вернулся к улью")
	case died:
		c.later(id, "%s", why)
	case there:
		c.bad(id, "до поля дошёл. Обратно: %s", why)
	default:
		if n := questGate[name]; n > c.cfg.Quests.Bees {
			why += fmt.Sprintf(". Сюда пускают с %d пчёлами", n)
		}
		c.bad(id, "не вышло: %s", why)
	}
}

func (c *superRun) field(name string) error {
	there, back, died, why, err := c.visit(c.cfg, name, superFarm, 0, nil)
	if err != nil {
		return err
	}
	c.fieldMark(name, there, back, died, why)
	return nil
}

// drawn — те же настройки, но с другим рисунком на этом поле.
func (c *superRun) drawn(field, pattern string) Config {
	cfg := c.cfg.clone()
	f := cfg.PerField[field]
	f.Pattern = pattern
	cfg.PerField[field] = f
	return cfg
}

// long — настоящий круг: набрать пыльцы, вернуться и сдать.
func (c *superRun) long() error {
	e := c.e
	sum := func() (n int) {
		for _, v := range e.State().Tokens {
			n += v
		}
		return
	}
	before := sum()
	there, back, died, why, err := c.visit(c.drawn(c.main, "smart"), c.main, superLong, superBag, nil)
	if err != nil {
		return err
	}
	c.fieldMark(c.main, there, back, died, why)
	if there {
		c.ok("smart", "Пыльца прибавлялась")
		if n := sum() - before; e.finder == nil {
			c.later("tokens", "в этой сборке их некому искать")
		} else if n > 0 {
			c.ok("tokens", "Собрал %d", n)
		} else {
			c.bad("tokens", "на %s не собрал ни одного", c.main)
		}
	} else {
		for _, id := range []string{"smart", "tokens"} {
			c.later(id, "не дошёл до поля")
		}
	}
	if c.has("sprinkler") {
		if e.posts == nil {
			c.later("sprinkler", "в этой сборке его некому искать")
		} else if e.proofs["post"] {
			c.ok("sprinkler", "Стоит на поле, вижу его")
		} else if there {
			c.bad("sprinkler", "на поле его не увидел. Проверь слот в настройках")
		} else {
			c.later("sprinkler", "не дошёл до поля")
		}
	}
	switch {
	case e.proofs["sold"]:
		c.ok("sell", "Рюкзак опустел у улья")
	case back:
		c.later("sell", "за это время набралось меньше одного процента рюкзака")
	default:
		c.later("sell", "не вернулся к улью с пыльцой")
	}
	return nil
}

// patterns проходит на одном поле все рисунки по очереди.
func (c *superRun) patterns() error {
	e := c.e
	var ids []string
	for id := range natroPatterns() {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	did := 0                                            // первые did рисунков уже проверены
	for trip := 0; trip < 6 && did < len(ids); trip++ { // рюкзак наполнился: сдаёт и продолжает с того же рисунка
		if err := c.ready(); err != nil {
			return err
		}
		delete(e.proofs, "pollen")
		first := did
		more := func() error {
			for did++; did < len(ids) && !e.full; did++ {
				delete(e.proofs, "pollen")
				e.say("Проверяю рисунок %s", natroPatternName(ids[did]))
				if err := e.farm(c.drawn(c.main, ids[did]), c.main); err != nil {
					return err
				}
				if e.full && !e.proofs["pollen"] { // этот рисунок показать себя не успел
					return nil
				}
				if !e.proofs["pollen"] {
					return errLost
				}
			}
			return nil
		}
		there, _, died, why, err := c.visit(c.drawn(c.main, ids[first]), c.main, superDraw, 0, more)
		switch {
		case err != nil:
			return err
		case died:
			c.later("patterns", "%s", why)
			return nil
		case !there: // не вернулся домой — это уже про дорогу, рисунки тут ни при чём
			c.bad("patterns", "%s: %s", natroPatternName(ids[min(did, len(ids)-1)]), why)
			return nil
		}
	}
	if did < len(ids) {
		c.later("patterns", "проверил %d из %d, рюкзак наполняется слишком быстро", did, len(ids))
	} else {
		c.ok("patterns", "Прошёл все: %d", len(ids))
	}
	return nil
}

// balloon сдаёт шар до конца. Он последний: большой шар сдаётся долго.
func (c *superRun) balloon() error {
	e := c.e
	if st := e.State(); c.has("saved") {
		if st.Saved > 0 {
			c.ok("saved", "Застревал: %d, вернулся на дорогу сам: %d", st.Stuck, st.Saved)
		} else {
			c.later("saved", "по дороге ничего не мешало")
		}
	}
	if !c.has("balloon") {
		return nil
	}
	cfg := c.cfg
	cfg.Balloon, e.farmed = "always", true
	c.home = false
	if err := e.convert(cfg, false); err != nil {
		return err
	}
	switch {
	case e.proofs["deflated"]:
		c.ok("balloon", "Число на шаре уменьшалось")
	case e.proofs["balloon"]:
		c.bad("balloon", "шар вижу, а пыльца в нём не уменьшается")
	default:
		c.later("balloon", "шара над ульем не видно, сдавать нечего")
	}
	c.home = true
	return nil
}

// --- плантеры ---

var superPots = []string{"Pine Tree", "Dandelion", "Blue Flower", "Sunflower"}

func (c *superRun) pots() error {
	e := c.e
	if c.has("nectar") {
		if have := e.seeNectars(); len(have) > 0 {
			c.ok("nectar", "Вижу: %d", len(have))
		} else {
			c.later("nectar", "значков нектара сейчас нет")
		}
	}
	planted := false // ставил прямо сейчас, и результат ещё не записан
	if c.pot() < 0 {
		c.x.Pot = nil
		ok, sure, err := c.plant()
		if err == nil && !ok {
			c.later("reap", "плантер не поставлен")
		}
		if err != nil || !ok {
			return err
		}
		if planted = !sure; sure {
			c.ok("plant", "%s стоит на %s", planterName(c.x.Pot.Planter), c.x.Pot.Field)
		}
		if err := c.ready(); err != nil {
			return err
		}
	}
	i := c.pot()
	name, field := planterName(c.x.Pot.Planter), c.x.Pot.Field
	if left := superPot - e.g.Now().Sub(e.planters().Slots[i].Placed); left > 0 {
		e.say("Плантер стоит, забираю через минуту")
		if err := e.sleep(left); err != nil {
			return err
		}
	}
	cfg := c.cfg.clone()
	cfg.Planters.Mode, cfg.Planters.Hours = "auto", 1 // собирать, даже если ещё растёт
	why := ""
	for try := 0; try < 2; try++ {
		if err := c.ready(); err != nil {
			return err
		}
		if i = c.pot(); i < 0 {
			break
		}
		c.home = false
		err := e.harvest(cfg, i)
		if e.proofs["reap"] {
			c.x.Pot = nil
			if planted {
				c.ok("plant", "%s стоял на %s", name, field)
			}
			c.ok("reap", "%s снова в инвентаре", name)
			if err != nil && !errandFault(err) {
				return err
			}
			return nil
		}
		switch {
		case err == nil:
			why = e.State().Text
		case errandFault(err):
			why = err.Error()
			e.releaseAll()
		default:
			return err
		}
	}
	if c.pot() < 0 {
		c.x.Pot = nil
	} else {
		why += ". " + fmt.Sprintf("%s остался на %s", name, field)
	}
	if planted {
		c.bad("plant", "на поле его не видно")
	}
	c.bad("reap", "%s", why)
	return nil
}

// pot — место, которое занимает плантер проверки, или -1.
func (c *superRun) pot() int {
	p := c.x.Pot
	if p == nil {
		return -1
	}
	return slices.IndexFunc(c.e.planters().Slots[:], func(s PlanterSlot) bool { return s.Planter == p.Planter && s.Field == p.Field })
}

// plant ставит один плантер. sure — его плашка видна на поле.
func (c *superRun) plant() (ok, sure bool, err error) {
	e := c.e
	b := e.planters()
	slot := slices.IndexFunc(b.Slots[:], PlanterSlot.free)
	if slot < 0 {
		c.later("plant", "три плантера уже стоят, свободного места нет")
		return false, false, nil
	}
	fields := slices.DeleteFunc(append([]string{c.main}, superPots...), func(f string) bool { return nectarOf(f) == "" || b.busy(f, e.g.Now()) })
	fields = slices.Compact(fields)
	kinds := slices.DeleteFunc(slices.Clone(c.cfg.Planters.Kinds), func(id string) bool { return oneTime(id) || b.out(id) })
	if len(fields) == 0 || len(kinds) == 0 {
		c.later("plant", "нет свободного плантера или поля")
		return false, false, nil
	}
	e.writePlanters(func(b *planterBook) {
		for _, id := range kinds { // мог появиться с прошлого раза
			delete(b.Missing, id)
		}
	})
	tries := 0
	for _, id := range kinds {
		if b.gone(id, e.g.Now()) { // весь инвентарь уже просмотрен, и этого там нет
			continue
		}
		field := fields[min(tries, len(fields)-1)]
		if err := c.ready(); err != nil {
			return false, false, err
		}
		home, err := e.plant(c.cfg, planterJob{slot: slot, planter: id, field: field, nectar: nectarOf(field)})
		if home && err == nil { // в инвентаре его нет
			continue
		}
		c.home = false
		if err != nil {
			if !errandFault(err) {
				return false, false, err
			}
			if tries++; tries == 2 {
				c.bad("plant", "%v", err)
				return false, false, nil
			}
			e.releaseAll()
			continue
		}
		if s := b.Slots[slot]; s.Planter == id && s.Field == field && !s.Found {
			c.x.Pot = &SuperPot{id, field}
			c.show()
			_, _, _, sure = e.seePlate()
			for i := 0; i < 10 && !sure; i++ {
				if err := e.sleep(200 * time.Millisecond); err != nil {
					return false, false, err
				}
				_, _, _, sure = e.seePlate()
			}
			return true, sure, nil
		}
		if !b.Slots[slot].free() { // там стоял чужой плантер, и макрос его записал
			c.later("plant", "на %s уже стоял плантер", field)
			return false, false, nil
		}
		if tries++; tries == 2 {
			c.later("plant", "%s", e.State().Text)
			return false, false, nil
		}
	}
	c.later("plant", "в инвентаре нет ни одного многоразового плантера")
	return false, false, nil
}

// --- сбор ---

func (c *superRun) collect(k collectKind) error {
	e, id := c.e, "collect "+k.ID
	cfg := c.cfg
	cfg.OnFoot = cfg.OnFoot && !k.Gun
	was := e.State().Collect[k.ID]
	e.markCollect(func(m map[string]CollectMark) { v := m[k.ID]; v.Misses = 0; m[k.ID] = v })
	why := "подсказки на месте нет"
	for try := 0; try < 2; try++ { // вторая попытка идёт пешком, так же, как в обычной работе
		if err := c.ready(); err != nil {
			return err
		}
		c.home = false
		end, see, err := collectMiss, noHint, error(nil)
		if superPaid(k) && !c.x.Spend {
			see, err = c.peek(cfg, k, try > 0)
		} else {
			end, err = e.collectTrip(cfg, k)
		}
		on := ""
		if try > 0 {
			on = ". Со второй попытки"
		}
		switch {
		case end == collectGot: // забрал, а что потом случилось с добычей, уже не важно
			c.ok(id, "Дошёл и забрал%s", on)
			if err != nil && !errandFault(err) {
				return err
			}
			return nil
		case err != nil && !errandFault(err):
			return err
		case see != noHint:
			c.ok(id, "Дошёл. Не открывал: это платно%s", on)
			return nil
		case end == collectEarly:
			// до места дошёл, а забрать пока нельзя
			if e.State().Collect[k.ID].Enough {
				if r := c.row(id); r != nil {
					r.Shut = true
				}
				c.later(id, "Дорога работает, но у тебя уже 10, больше игра не даёт")
				return nil
			}
			if e.State().Collect[k.ID].Shut {
				if r := c.row(id); r != nil {
					r.Shut = true
				}
				c.later(id, "Дорога работает, но место в игре ещё закрыто: сначала нужен квест")
				return nil
			}
			if left := e.State().Collect[k.ID].Next.Sub(e.g.Now()); left > 0 {
				c.later(id, "Дорога работает, забрать можно через %s", hoursText(left))
			} else {
				c.later(id, "Дорога работает, забрать пока нельзя")
			}
			return nil
		}
		if err != nil {
			why = err.Error()
		}
	}
	c.bad(id, "%s", why)
	e.markCollect(func(m map[string]CollectMark) { m[k.ID] = was }) // неудачи проверки обычной работе не мешают
	return nil
}

// peek только доходит до места и смотрит, есть ли подсказка.
func (c *superRun) peek(cfg Config, k collectKind, other bool) (hiveHint, error) {
	e := c.e
	e.say("Иду: %s", k.title())
	defer e.want("hint")()
	e.passed = nil
	cfg.OnFoot = cfg.OnFoot || other && !k.Gun
	if err := e.natroRun(k.road(), e.natroVars(cfg)); err != nil {
		return noHint, err
	}
	see, err := e.collectSign(1200 * time.Millisecond)
	if err == nil && see == noHint && !k.dear {
		see, err = e.collectSearch()
	}
	return see, err
}

func (c *superRun) ants() error {
	c.home = false
	did, err := c.e.antChallenge(c.cfg)
	if errandFault(err) {
		c.bad("ants", "%v", err)
		return nil
	} else if err != nil {
		return err
	}
	if did {
		c.ok("ants", "Вошёл, испытание прошло до конца")
	} else {
		c.later("ants", "не пускает: пропусков нет или рано")
	}
	return nil
}

// --- квесты ---

func (c *superRun) log() error {
	c.home = false
	if err := c.e.readQuests(c.cfg); errandFault(err) {
		c.bad("log", "%v", err)
		return nil
	} else if err != nil {
		return err
	}
	c.home = true
	c.ok("log", "Прочитал, квестов: %d", len(c.e.quests().Quests))
	return nil
}

func (c *superRun) giver(g questGiver) error {
	e, id := c.e, "giver "+g.id
	b := e.quests()
	wait, vain := b.Wait[g.id], b.Vain[g.id]
	c.home = false
	err := e.questTalk(c.cfg, g.id)
	switch {
	case e.proofs["talk"]:
		c.ok(id, "Дошёл и поговорил")
	case err != nil && !errandFault(err):
		return err
	case e.proofs["giver"]:
		c.bad(id, "подсказку вижу, а разговор не открылся")
	case err != nil:
		c.bad(id, "%v", err)
	default:
		c.bad(id, "не дошёл")
	}
	if !e.proofs["talk"] {
		e.writeQuests(func(b *questLog) { b.Wait[g.id], b.Vain[g.id] = wait, vain })
	}
	if err != nil && !errandFault(err) {
		return err
	}
	return nil
}

func (c *superRun) mob() error {
	e := c.e
	went := 0
	for _, m := range questMobs {
		for _, f := range m.fields {
			if questGate[f] > c.cfg.Quests.Bees || went == 4 {
				continue
			}
			went++
			if err := c.ready(); err != nil {
				return err
			}
			c.home = false
			err := e.questKill(c.cfg, m.name, f)
			if err != nil && !errandFault(err) {
				return err
			}
			switch {
			case e.proofs["won"]:
				c.ok("mob", "Победил на %s", f)
				return nil
			case e.proofs["foe"]:
				c.bad("mob", "на %s моба увидел, но не победил", f)
				return nil
			}
			break // на каждого моба одно поле
		}
	}
	c.later("mob", "мобов сейчас нет, они ещё не появились")
	return nil
}

func (c *superRun) feed() error {
	c.home = false
	err := c.e.feed("Blueberry", 1)
	switch {
	case c.e.proofs["fed"]:
		c.ok("feed", "Скормил одну чернику")
	case errandFault(err):
		c.bad("feed", "%v", err)
		return nil
	case err == nil:
		c.later("feed", "в инвентаре нет черники")
	}
	return err
}
