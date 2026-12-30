package main

import (
	"errors"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// Плантеры: макрос сам ставит их, помнит, когда какой вырастет, собирает и подбирает добычу.
// Порядок действий, дороги (natro/paths/gtp-*.ahk), таблицы и расчёт времени взяты из Natro Macro (GPL-3.0).

type planterKind struct {
	id   string // так же называются образцы надписей
	name string
	rare bool // тратится за один раз, без спроса не ставим
}

var planterKinds = []planterKind{
	{"PlasticPlanter", "Plastic", false},
	{"CandyPlanter", "Candy", false},
	{"BlueClayPlanter", "Blue Clay", false},
	{"RedClayPlanter", "Red Clay", false},
	{"TackyPlanter", "Tacky", false},
	{"PesticidePlanter", "Pesticide", false},
	{"HeatTreatedPlanter", "Heat-Treated", false},
	{"HydroponicPlanter", "Hydroponic", false},
	{"PetalPlanter", "Petal", false},
	{"PlanterOfPlenty", "Planter Of Plenty", false},
	{"PaperPlanter", "Paper", true},
	{"TicketPlanter", "Ticket", true},
}

func planterName(id string) string {
	for _, k := range planterKinds {
		if k.id == id {
			return k.name
		}
	}
	return id
}

type nectarKind struct {
	name   string
	color  int
	fields []string
}

var nectars = []nectarKind{
	{"Comforting", 0x7E9EB3, []string{"Dandelion", "Bamboo", "Pine Tree"}},
	{"Motivating", 0x937DB3, []string{"Stump", "Spider", "Mushroom", "Rose"}},
	{"Satisfying", 0xB398A7, []string{"Pineapple", "Sunflower", "Pumpkin"}},
	{"Refreshing", 0x78B375, []string{"Coconut", "Strawberry", "Blue Flower"}},
	{"Invigorating", 0xB35951, []string{"Pepper", "Mountain Top", "Clover", "Cactus"}},
}

func nectarOf(field string) string {
	for _, n := range nectars {
		if slices.Contains(n.fields, field) {
			return n.name
		}
	}
	return ""
}

func nectarFields(name string) []string {
	for _, n := range nectars {
		if n.name == name {
			return n.fields
		}
	}
	return nil
}

func planterFitOf(field, id string) planterFit {
	for _, f := range planterFits[field] {
		if f.id == id {
			return f
		}
	}
	return planterFit{id, 1, 1, 6}
}

// --- настройки ---

type NectarGoal struct {
	Name string `json:"name"`
	Min  int    `json:"min"` // меньше стольких процентов не опускать, 0 — этот нектар не нужен
}

type PlanterStep struct {
	Planter string `json:"planter"`
	Field   string `json:"field"`
}

type PlanterSet struct {
	On     bool             `json:"on"`
	Mode   string           `json:"mode"`   // auto — по нектарам, own — как расставил человек
	Kinds  []string         `json:"kinds"`  // какие плантеры можно ставить
	Fields []string         `json:"fields"` // на какие поля
	Goals  []NectarGoal     `json:"goals"`  // нектары, первый самый важный
	Most   int              `json:"most"`   // сколько плантеров держать сразу
	Hours  int              `json:"hours"`  // через сколько часов собирать: 0 — сам решит, -1 — когда вырастет полностью
	Loot   bool             `json:"loot"`   // подбирать добычу
	Own    [3][]PlanterStep `json:"own"`    // по кругу для каждого из трёх мест
}

const planterSteps = 9

func planterDefaults() PlanterSet {
	p := PlanterSet{Mode: "auto", Most: 3, Loot: true,
		Goals:  []NectarGoal{{"Comforting", 70}, {"Motivating", 80}, {"Satisfying", 80}, {"Refreshing", 80}, {"Invigorating", 40}},
		Fields: []string{"Blue Flower", "Cactus", "Clover", "Dandelion", "Pepper", "Pine Tree", "Pineapple", "Rose", "Spider", "Strawberry", "Sunflower"}}
	for _, k := range planterKinds {
		if !k.rare {
			p.Kinds = append(p.Kinds, k.id)
		}
	}
	return p
}

func isPlanter(id string) bool {
	return slices.ContainsFunc(planterKinds, func(k planterKind) bool { return k.id == id })
}

func (p *PlanterSet) fix() {
	if p.Mode != "own" {
		p.Mode = "auto"
	}
	uniq := func(list []string, ok func(string) bool) []string {
		out := []string{}
		for _, v := range list {
			if ok(v) && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
		return out
	}
	p.Kinds = uniq(p.Kinds, isPlanter)
	p.Fields = uniq(p.Fields, func(f string) bool { return nectarOf(f) != "" })
	goals := []NectarGoal{}
	for _, g := range append(slices.Clone(p.Goals), planterDefaults().Goals...) {
		if nectarFields(g.Name) != nil && !slices.ContainsFunc(goals, func(x NectarGoal) bool { return x.Name == g.Name }) {
			g.Min = clamp(g.Min, 0, 100)
			goals = append(goals, g)
		}
	}
	p.Goals = goals
	p.Most = clamp(p.Most, 1, 3)
	p.Hours = clamp(p.Hours, -1, 24)
	for i := range p.Own {
		p.Own[i] = slices.DeleteFunc(slices.Clone(p.Own[i]), func(s PlanterStep) bool { return !isPlanter(s.Planter) || nectarOf(s.Field) == "" })
		if len(p.Own[i]) > planterSteps {
			p.Own[i] = p.Own[i][:planterSteps]
		}
		if p.Own[i] == nil {
			p.Own[i] = []PlanterStep{}
		}
	}
}

func (p PlanterSet) clone() PlanterSet {
	p.Kinds, p.Fields, p.Goals = slices.Clone(p.Kinds), slices.Clone(p.Fields), slices.Clone(p.Goals)
	for i := range p.Own {
		p.Own[i] = slices.Clone(p.Own[i])
	}
	return p
}

// --- что стоит на полях ---

// PlanterSlot — один поставленный плантер.
type PlanterSlot struct {
	Planter string    `json:"planter"`
	Field   string    `json:"field"`
	Nectar  string    `json:"nectar"`
	Placed  time.Time `json:"placed"`
	Ready   time.Time `json:"ready"` // когда идти собирать
	Percent float64   `json:"percent"`
	Misses  int       `json:"misses"` // сколько раз его не нашёл
	Middle  bool      `json:"middle"` // стоит посреди поля, к нему ведёт обычная дорога
	Found   bool      `json:"found"`  // поставил человек: где именно на поле и сколько он уже растёт, неизвестно
}

func (s PlanterSlot) free() bool { return s.Planter == "" }

// patience: сколько раз искать. Одноразовый в инвентарь не вернётся, и если его собрал человек, спросить больше не у кого.
func (s PlanterSlot) patience() int {
	if s.Found || oneTime(s.Planter) {
		return foundMisses
	}
	return planterMisses
}

// planterBook хранится на диске: плантеры растут и пока программа закрыта.
type planterBook struct {
	Slots   [3]PlanterSlot       `json:"slots"`
	Step    [3]int               `json:"step"`    // какой шаг у места следующий, когда расставил человек
	Last    map[string]string    `json:"last"`    // последнее поле каждого нектара
	Missing map[string]time.Time `json:"missing"` // плантера в инвентаре не было
	Taken   map[string]time.Time `json:"taken"`   // на поле уже стоит плантер, о котором макрос не знает
	Middle  map[string]bool      `json:"middle"`  // на этих полях дорога к плантеру не попадает на поле, ставить посередине
	Rest    time.Time            `json:"rest"`    // до этого времени новых не ставить
	Stray   string               `json:"stray"`   // игра сказала, что стоит плантер, о котором макрос не знает: поле или «?»
}

const (
	planterForget = 3 * time.Hour // потом ещё раз посмотрит, не появился ли плантер в инвентаре
	planterMisses = 5
	foundMisses   = 2 // отмеченный человеком или одноразовый дольше не ищет
)

func (b *planterBook) fix() {
	if b.Last == nil {
		b.Last = map[string]string{}
	}
	if b.Missing == nil {
		b.Missing = map[string]time.Time{}
	}
	if b.Middle == nil {
		b.Middle = map[string]bool{}
	}
	if b.Taken == nil {
		b.Taken = map[string]time.Time{}
	}
}

func (b *planterBook) placed() (n int) {
	for _, s := range b.Slots {
		n += btoi(!s.free())
	}
	return
}

func (b *planterBook) out(id string) bool {
	return slices.ContainsFunc(b.Slots[:], func(s PlanterSlot) bool { return s.Planter == id })
}

func (b *planterBook) busy(field string, now time.Time) bool {
	return slices.ContainsFunc(b.Slots[:], func(s PlanterSlot) bool { return s.Field == field }) || now.Before(b.Taken[field])
}

// free: место освободилось, плантер снова в инвентаре, новые ставить можно.
func (b *planterBook) free(i int) {
	delete(b.Missing, b.Slots[i].Planter)
	b.Slots[i], b.Rest, b.Stray = PlanterSlot{}, time.Time{}, ""
}

// adopt записывает плантер, который поставил человек. Макрос сразу идёт на него посмотреть.
func (b *planterBook) adopt(id, field string, now time.Time) error {
	i := slices.IndexFunc(b.Slots[:], PlanterSlot.free)
	switch {
	case !isPlanter(id) || nectarOf(field) == "":
		return errors.New("выбери плантер и поле")
	case i < 0:
		return errors.New("три плантера уже отмечены, больше игра не даёт")
	case b.out(id):
		return errors.New("этот плантер уже отмечен")
	case slices.ContainsFunc(b.Slots[:], func(s PlanterSlot) bool { return s.Field == field }):
		return errors.New("на этом поле плантер уже отмечен")
	}
	delete(b.Missing, id)
	delete(b.Taken, field)
	b.Stray = ""
	b.Slots[i] = PlanterSlot{Planter: id, Field: field, Nectar: nectarOf(field), Placed: now, Ready: now, Middle: true, Found: true}
	return nil
}

func (b *planterBook) gone(id string, now time.Time) bool { return now.Before(b.Missing[id]) }

// expected — сколько процентов нектара дадут плантеры, которые уже стоят.
func (b *planterBook) expected(nectar string) (sum float64) {
	for _, s := range b.Slots {
		if s.Nectar == nectar {
			sum += s.Percent
		}
	}
	return
}

// nextField — следующее поле этого нектара после прошлого.
func (b *planterBook) nextField(p PlanterSet, nectar string, now time.Time) string {
	free := []string{}
	for _, f := range nectarFields(nectar) {
		if slices.Contains(p.Fields, f) && !b.busy(f, now) {
			free = append(free, f)
		}
	}
	if len(free) == 0 {
		return ""
	}
	all := nectarFields(nectar)
	last := slices.Index(all, b.Last[nectar])
	for i := range all {
		if f := all[(last+1+i)%len(all)]; slices.Contains(free, f) {
			return f
		}
	}
	return free[0]
}

// nextPlanter — лучший для этого поля из тех, что есть.
func (b *planterBook) nextPlanter(p PlanterSet, field string, now time.Time) string {
	for _, f := range planterFits[field] {
		if slices.Contains(p.Kinds, f.id) && !b.out(f.id) && !b.gone(f.id, now) {
			return f.id
		}
	}
	return ""
}

// planterJob — что поставить.
type planterJob struct {
	slot, step     int
	planter, field string
	nectar         string
}

// next решает, что ставить дальше. have — сколько сейчас процентов каждого нектара.
func (b *planterBook) next(p PlanterSet, have map[string]float64, now time.Time) (planterJob, bool) {
	if b.placed() >= p.Most || now.Before(b.Rest) {
		return planterJob{}, false
	}
	if p.Mode == "own" {
		for i, s := range b.Slots {
			steps := p.Own[i]
			if !s.free() || len(steps) == 0 {
				continue
			}
			// если этого плантера нет или поле занято, идёт следующий шаг
			for n := range steps {
				at := (b.Step[i] + n) % len(steps)
				if st := steps[at]; !b.out(st.Planter) && !b.gone(st.Planter, now) && !b.busy(st.Field, now) {
					return planterJob{i, at, st.Planter, st.Field, nectarOf(st.Field)}, true
				}
			}
		}
		return planterJob{}, false
	}
	slot := slices.IndexFunc(b.Slots[:], PlanterSlot.free)
	if p.Mode != "auto" || slot < 0 {
		return planterJob{}, false
	}
	job := func(nectar string) (planterJob, bool) {
		f := b.nextField(p, nectar, now)
		if f == "" {
			return planterJob{}, false
		}
		id := b.nextPlanter(p, f, now)
		return planterJob{slot, 0, id, f, nectar}, id != ""
	}
	// сначала по важности те, которых меньше, чем хочет человек, потом тот, которого меньше всего
	goals := []NectarGoal{}
	for _, g := range p.Goals {
		if g.Min > 0 {
			goals = append(goals, g)
		}
	}
	total := func(g NectarGoal) float64 { return have[g.Name] + b.expected(g.Name) }
	for _, g := range goals {
		if total(g) < float64(g.Min) {
			if j, ok := job(g.Name); ok {
				return j, true
			}
		}
	}
	slices.SortStableFunc(goals, func(a, c NectarGoal) int {
		switch d := total(a) - total(c); {
		case d < 0:
			return -1
		case d > 0:
			return 1
		}
		return 0
	})
	for _, g := range goals {
		if j, ok := job(g.Name); ok {
			return j, true
		}
	}
	return planterJob{}, false
}

// put записывает поставленный плантер и считает, когда его собирать.
func (b *planterBook) put(p PlanterSet, j planterJob, have float64, now time.Time) {
	fit := planterFitOf(j.field, j.planter)
	est := b.expected(j.nectar) + have // без этого плантера
	hours := fit.hours
	switch {
	case p.Hours > 0:
		hours = min(hours, float64(p.Hours))
	case p.Hours == 0 && p.Mode == "auto":
		goal := est
		for _, g := range p.Goals {
			if g.Name == j.nectar {
				goal = max(goal, float64(g.Min))
			}
		}
		bonus := fit.nectar * fit.speed
		full := max(.25, max(0, 100-est)/fit.nectar*.24/fit.speed)
		auto := full
		if bonus < 1.2 {
			auto = min(full, .5)
		} else if goal > est && est <= 90 {
			auto = fit.hours
			if est > 0 {
				auto = (goal - est + 100/est*bonus) / fit.nectar * .24 / fit.speed
			}
		}
		hours = min(fit.hours, auto+auto/bonus, full+full/bonus)
	}
	grow := time.Duration(hours * float64(time.Hour))
	ready := now.Add(grow)
	if p.Hours >= 0 { // те, что поспевают почти вместе, собираются за один поход
		for i := range b.Slots {
			if s := &b.Slots[i]; i != j.slot && !s.free() && s.Ready.After(ready) && s.Ready.Before(ready.Add(10*time.Minute)) {
				s.Ready = ready
			}
		}
	}
	b.Slots[j.slot] = PlanterSlot{Planter: j.planter, Field: j.field, Nectar: j.nectar, Placed: now, Ready: ready,
		Percent: math.Round(grow.Seconds()*fit.nectar/864*10) / 10, Middle: b.Middle[j.field]}
	b.Last[j.nectar] = j.field
	delete(b.Missing, j.planter)
	if n := len(p.Own[j.slot]); p.Mode == "own" && n > 0 {
		b.Step[j.slot] = (j.step + 1) % n
	}
}

// over: нектара уже столько, что больше не поместится, пора собирать.
func (b *planterBook) over(p PlanterSet, have map[string]float64, now time.Time) {
	if p.Mode != "auto" || p.Hours != 0 {
		return
	}
	for i := range b.Slots {
		s := &b.Slots[i]
		v, est := have[s.Nectar], b.expected(s.Nectar)
		if !s.free() && now.Sub(s.Placed) > 15*time.Minute && s.Ready.After(now) && (v > 99 || v > 90 && v+est > 110 || v+est > 120) {
			s.Ready = now
		}
	}
}

func (b *planterBook) due(now time.Time) int {
	return slices.IndexFunc(b.Slots[:], func(s PlanterSlot) bool { return !s.free() && !now.Before(s.Ready) })
}

func (s Store) planterPath() string { return filepath.Join(s.dir, "плантеры.json") }

// --- работа ---

// planterEye — что макрос помнит о плантерах, пока работает.
type planterEye struct {
	pct    int // масштаб интерфейса игры
	text   int // в каком размере нашлись названия
	have   map[string]float64
	haveAt time.Time
	flat   bool // список уже без сетки
	loaded bool
	book   planterBook
}

func (e *Engine) planters() *planterBook {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.planter.loaded {
		readJSON(e.store.planterPath(), &e.planter.book)
		e.planter.loaded = true
		e.planter.book.fix()
	}
	return &e.planter.book
}

// writePlanters меняет записи: их в это время может читать меню.
func (e *Engine) writePlanters(f func(b *planterBook)) {
	b := e.planters()
	e.mu.Lock()
	f(b)
	err := save(e.store.planterPath(), b)
	e.mu.Unlock()
	if err != nil {
		e.note("Не записал плантеры на диск: " + err.Error())
	}
}

// PlanterView — плантеры для меню.
type PlanterView struct {
	Slots  [3]PlanterSlot     `json:"slots"`
	Have   map[string]float64 `json:"have"`
	Absent []string           `json:"absent"` // не нашёл в инвентаре
	Stray  string             `json:"stray"`  // стоит плантер, о котором макрос не знает: поле или «?», если поле неизвестно
}

func (e *Engine) PlanterView() PlanterView {
	b := e.planters()
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.g.Now()
	v := PlanterView{Slots: b.Slots, Have: map[string]float64{}, Absent: []string{}}
	for k, x := range e.planter.have {
		v.Have[k] = x
	}
	for _, k := range planterKinds {
		if b.gone(k.id, now) && !b.out(k.id) {
			v.Absent = append(v.Absent, k.id)
		}
	}
	if b.placed() < 3 {
		v.Stray = b.Stray
	}
	return v
}

// PlanterEdit: now — собрать при первой возможности, clear — забыть, человек собрал сам, seek — снова искать в инвентаре.
func (e *Engine) PlanterEdit(slot int, what string) error {
	if what != "seek" && (slot < 0 || slot > 2 || e.planters().Slots[slot].free()) {
		return errors.New("здесь нет плантера")
	}
	e.writePlanters(func(b *planterBook) {
		switch what {
		case "now":
			b.Slots[slot].Ready = e.g.Now()
		case "clear":
			b.free(slot)
		case "seek":
			clear(b.Missing)
			clear(b.Taken)
			b.Rest, b.Stray = time.Time{}, ""
		}
	})
	return nil
}

// PlanterAdopt: человек сказал, какой плантер у него уже стоит и где.
func (e *Engine) PlanterAdopt(id, field string) (err error) {
	e.writePlanters(func(b *planterBook) { err = b.adopt(id, field, e.g.Now()) })
	return err
}

// errPlanter: с этим плантером сейчас не вышло, но макрос может работать дальше.
var errPlanter = fmt.Errorf("с плантером не получилось%w", errErrand)

func init() {
	enlist(errand{id: "planters", name: "Плантеры", due: planterDue, run: planterTrip})
}

// planterNews узнаёт, сколько сейчас нектара. Значки видно от улья, поэтому ходить никуда не нужно.
func (e *Engine) planterNews(cfg Config) {
	now := e.g.Now()
	if now.Sub(e.planter.haveAt) < 30*time.Second {
		return
	}
	if have := e.seeNectars(); have != nil {
		e.mu.Lock()
		e.planter.have, e.planter.haveAt = have, now
		e.mu.Unlock()
	}
	b := e.planters()
	e.mu.Lock()
	b.over(cfg.Planters, e.planter.have, now)
	e.mu.Unlock()
}

func planterDue(e *Engine, cfg Config, now time.Time) bool {
	if !cfg.Planters.On {
		return false
	}
	e.planterNews(cfg)
	b := e.planters()
	if b.due(now) >= 0 {
		return true
	}
	_, ok := b.next(cfg.Planters, e.planter.have, now)
	return ok
}

// planterTrip — один поход: собрать поспевший плантер или поставить новый.
func planterTrip(e *Engine, cfg Config) (home bool, err error) {
	field := e.State().Field
	defer e.set(func(s *State) { s.Field = field })
	b := e.planters()
	if i := b.due(e.g.Now()); i >= 0 {
		if err = e.harvest(cfg, i); errandFault(err) {
			e.missed(i, false)
		}
		return false, err
	}
	j, ok := b.next(cfg.Planters, e.planter.have, e.g.Now())
	if !ok {
		return true, nil
	}
	return e.plant(cfg, j)
}

// missed: плантер не нашёлся. back — он лежит в инвентаре, значит, на поле его нет.
func (e *Engine) missed(i int, back bool) {
	was := e.planters().Slots[i]
	e.writePlanters(func(b *planterBook) {
		s := &b.Slots[i]
		if s.Misses++; back || s.Misses >= s.patience() {
			b.free(i)
		}
	})
	if !back && was.Misses+1 >= was.patience() {
		e.say("Не нашёл %s на %s, больше его не ищу", planterName(was.Planter), was.Field)
	}
}

// planterWay ведёт к плантеру. У Natro они стоят в углу поля, middle — посередине, туда ведёт обычная дорога.
func (e *Engine) planterWay(cfg Config, field string, middle bool) error {
	kind := "gtp"
	if middle {
		kind = "gtf"
	}
	name, err := natroRoad(kind, field)
	if err != nil {
		return err
	}
	e.set(func(s *State) { s.Field = field })
	e.passed = nil
	if err := e.natroRun(name, e.natroVars(cfg)); err != nil {
		return err
	}
	return e.sleep(natroLand)
}

// plant ставит плантер. Сначала находит его в инвентаре, чтобы не ходить зря.
func (e *Engine) plant(cfg Config, j planterJob) (home bool, err error) {
	name := planterName(j.planter)
	e.say("Ищу в инвентаре плантер %s", name)
	e.begun(cfg, "plant "+j.field, "Ставлю плантер на "+j.field, "Ищу его в инвентаре")
	if err := e.openBag(); err != nil {
		return false, err
	}
	if _, ok, err := e.findPlanter(j.planter); err != nil {
		return false, err
	} else if !ok {
		e.say("Плантера %s в инвентаре нет", name)
		return true, nil // уже записан как пропавший, дальше выберется другой. От улья ещё не уходил
	}
	e.say("Иду ставить %s на %s", name, j.field)
	if err := e.planterWay(cfg, j.field, e.planters().Middle[j.field]); err != nil {
		return false, err
	}
	e.keep("ставлю плантер на " + fileName(j.field) + ".png")
	e.act("Ставлю " + name)
	at, ok, err := e.findPlanter(j.planter)
	if err != nil {
		return false, err
	} else if !ok {
		return false, fmt.Errorf("%w: %s пропал из инвентаря по дороге", errPlanter, name)
	}
	yes := image.Point{}
	for try := 0; try < 10; try++ {
		if err := e.drag(at); err != nil {
			return false, err
		}
		if yes, ok, err = e.waitButton("yes", 900*time.Millisecond); err != nil {
			return false, err
		} else if ok {
			break
		}
		if w := e.redWord(); w != wordNone {
			return false, e.refused(j, w)
		}
		if at, ok = e.seeInBag(j.planter); !ok { // исчез из списка, а окна нет: оно могло запоздать
			if yes, ok, err = e.waitButton("yes", 3*time.Second); err != nil {
				return false, err
			}
			break
		}
	}
	if !ok {
		e.keep("нет кнопки Yes.png")
		return false, fmt.Errorf("%w: не увидел кнопку Yes", errPlanter)
	}
	e.keep("кнопка Yes.png")
	if err := e.click(yes); err != nil {
		return false, err
	}
	e.aside()
	for range 10 {
		if err := e.sleep(120 * time.Millisecond); err != nil {
			return false, err
		}
		if w := e.redWord(); w != wordNone {
			return false, e.refused(j, w)
		}
	}
	if _, still := e.button("yes"); still {
		e.keep("кнопка Yes не нажалась.png")
		return false, fmt.Errorf("%w: кнопка Yes не нажалась", errPlanter)
	}
	e.keep("плантер на " + fileName(j.field) + ".png")
	e.writePlanters(func(b *planterBook) { b.put(cfg.Planters, j, e.planter.have[j.nectar], e.g.Now()) })
	e.say("Поставил %s на %s, собирать через %s", name, j.field, hoursText(e.planters().Slots[j.slot].Ready.Sub(e.g.Now())))
	return false, nil
}

func hoursText(d time.Duration) string {
	m := int(math.Ceil(d.Minutes()))
	if m < 60 {
		return fmt.Sprintf("%d мин", m)
	}
	return fmt.Sprintf("%d ч %d мин", m/60, m%60)
}

// refused: игра не дала поставить и сказала почему.
func (e *Engine) refused(j planterJob, w planterWord) error {
	e.keep("плантер не поставился.png")
	now := e.g.Now()
	switch w {
	case wordThree:
		if e.planters().placed() >= 3 {
			e.say("Игра говорит, что стоят уже три плантера. Новых пока не ставлю")
			e.writePlanters(func(b *planterBook) { b.Rest = now.Add(time.Hour) })
			return nil
		}
		if _, _, _, ok := e.seePlate(); ok { // лишний стоит прямо здесь
			if done, err := e.unknown(e.Config(), j.field); done || err != nil {
				return err
			}
		}
		e.say("Три плантера уже стоят, но не все поставил я. Отметь остальные на вкладке «Плантеры» или подожди, поищу сам")
		e.writePlanters(func(b *planterBook) { // в следующий раз пойдёт на другое поле и посмотрит там
			b.Rest, b.Taken[j.field] = now.Add(30*time.Minute), now.Add(4*time.Hour)
			if b.Stray == "" {
				b.Stray = "?"
			}
		})
		return nil
	case wordAlready:
		if done, err := e.unknown(e.Config(), j.field); done || err != nil {
			return err
		}
		e.say("На %s уже стоит плантер, но поставил его не я. Отметь его на вкладке «Плантеры», и я его соберу", j.field)
		e.writePlanters(func(b *planterBook) { b.Taken[j.field], b.Stray = now.Add(time.Hour), j.field })
		return nil
	}
	e.writePlanters(func(b *planterBook) { // дорога промахнулась мимо поля: дальше ставит посередине, а если и там не вышло, другое поле
		if b.Middle[j.field] {
			delete(b.Middle, j.field)
			b.Taken[j.field] = now.Add(time.Hour)
		} else {
			b.Middle[j.field] = true
		}
	})
	e.say("Игра не считает, что персонаж на поле %s, попробую иначе", j.field)
	return nil
}

// planterStale: плантер, который ждёт сбора дольше, макрос сначала ищет в инвентаре.
const planterStale = 6 * time.Hour

// harvest идёт к плантеру, собирает его и подбирает добычу.
func (e *Engine) harvest(cfg Config, i int) error {
	s := e.planters().Slots[i]
	name := planterName(s.Planter)
	e.begun(cfg, "reap "+s.Field, "Собираю плантер на "+s.Field, "Смотрю, есть ли он")
	rounds, stale := seekRounds, e.g.Now().Sub(s.Ready) > planterStale
	if stale { // запись старая, его могли собрать без макроса: заглянуть в инвентарь быстрее, чем искать на поле
		e.say("%s пора было собрать давно, сначала смотрю в инвентаре", name)
		if err := e.openBag(); err != nil {
			return err
		}
		if _, ok, err := e.findPlanter(s.Planter); err != nil {
			return err
		} else if ok {
			e.say("%s лежит в инвентаре, на %s его нет", name, s.Field)
			e.missed(i, true)
			return nil
		}
		rounds = 0
	}
	e.say("Иду собирать %s на %s", name, s.Field)
	e.act("Иду к нему")
	if err := e.planterWay(cfg, s.Field, s.Middle); err != nil {
		return err
	}
	e.act("Ищу его на поле")
	sign, ok, err := e.seekPot(e.inside(s.Field, s.Middle), rounds)
	if err != nil {
		return err
	}
	if ok {
		if sign.id != "" && sign.id != s.Planter { // человек ошибся, когда отмечал, или переставил сам
			e.say("На %s стоит не %s, а %s", s.Field, name, planterName(sign.id))
			e.writePlanters(func(b *planterBook) {
				if !b.out(sign.id) {
					b.Slots[i].Planter = sign.id
				}
			})
		}
		return e.reap(cfg, i, sign)
	}
	e.keep("не нашёл плантер на " + fileName(s.Field) + ".png")
	if stale { // в инвентаре его нет, у поля тоже: дальше искать незачем
		e.mishap("errand", false, "Плантеры: старая запись, плантера нет ни в инвентаре, ни на поле")
		e.say("Не нашёл %s на %s, больше его не ищу", name, s.Field)
		e.missed(i, true)
		return nil
	}
	if err := e.openBag(); err != nil {
		return err
	}
	if _, ok, err := e.findPlanter(s.Planter); err != nil {
		return err
	} else if ok {
		e.say("%s лежит в инвентаре, на %s его нет", name, s.Field)
		e.missed(i, true)
		return nil
	}
	return fmt.Errorf("%w: не нашёл его на поле", errPlanter)
}

// regrow: плантер ещё не вырос, новое время считается по плашке над ним.
func (e *Engine) regrow(i int, grown float64) error {
	s := e.planters().Slots[i]
	hours := planterFitOf(s.Field, s.Planter).hours
	left := max(10*time.Minute, time.Duration(hours*.1*float64(time.Hour)))
	if grown > .02 {
		left = max(3*time.Minute, time.Duration((1-grown)*hours*float64(time.Hour)))
		e.note(fmt.Sprintf("Плантер вырос на %.0f%%", grown*100))
	}
	e.writePlanters(func(b *planterBook) { b.Slots[i].Ready = e.g.Now().Add(left) })
	e.say("%s ещё не вырос, приду через %s", planterName(s.Planter), hoursText(left))
	return nil
}

// loot обходит место вокруг плантера и подбирает то, что из него выпало.
func (e *Engine) loot() error {
	e.say("Подбираю добычу")
	e.act("Подбираю добычу")
	if err := e.sleep(time.Second); err != nil {
		return err
	}
	n := &natroWalk{e: e, at: e.g.Now()}
	e.rested()
	defer e.releaseAll()
	for _, k := range []Key{KeyS, KeyD} {
		if err := n.key(k, true); err != nil {
			return err
		}
	}
	_, err := n.walkTill(7*natroTile, nil)
	n.key(KeyS, false)
	n.key(KeyD, false)
	if err != nil {
		return err
	}
	for range 5 {
		for _, s := range []struct {
			k     Key
			tiles float64
		}{{KeyW, 9}, {KeyA, 1.5}, {KeyS, 9}, {KeyA, 1.5}} {
			if err := n.go1(s.k, s.tiles*natroTile); err != nil {
				return err
			}
		}
	}
	return nil
}

func percent(pct int) string { return strconv.FormatFloat(float64(pct)/125, 'f', 2, 64) + " раза" }
