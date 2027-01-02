package main

import (
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Квесты: макрос читает журнал, сам выбирает поле под задание, бьёт мобов, кормит пчёл и ходит сдавать готовое.
// Дороги к квестодателям (natro/paths/gtq-*.ahk), списки квестов и порядок взяты из Natro Macro (GPL-3.0).

// QuestTask — одно задание квеста.
type QuestTask struct {
	Do   string  `json:"do"`   // gather, any, kill, ants, boost, feed; пусто — не понял
	What string  `json:"what"` // поле, цвет пыльцы, моб, ягода
	N    int     `json:"n"`    // сколько ягод скормить
	Text string  `json:"text"` // как написано в игре
	Done bool    `json:"done"`
	Part float64 `json:"part"` // сделано, от 0 до 1
	sure bool    // прочитано точно, таблица не нужна
}

// Quest — квест, который сейчас взят.
type Quest struct {
	Name  string      `json:"name"`
	Tasks []QuestTask `json:"tasks"`
}

func (q *Quest) done() bool {
	return q != nil && len(q.Tasks) > 0 && !slices.ContainsFunc(q.Tasks, func(t QuestTask) bool { return !t.Done })
}

type QuestSet struct {
	On     bool     `json:"on"`
	Givers []string `json:"givers"` // чьи квесты делать
	Mobs   bool     `json:"mobs"`   // ходить за мобами
	Min    int      `json:"min"`    // сколько минут стоять на поле ради квеста
	Bees   int      `json:"bees"`   // сколько пчёл в улье: от этого зависит, куда пускают
}

func questDefaults() QuestSet {
	return QuestSet{Givers: []string{"polar", "black", "bucko", "riley", "brown", "honey"}, Mobs: true, Min: 5, Bees: 25}
}

func (q *QuestSet) fix() {
	list := []string{}
	for _, g := range questGivers {
		if slices.Contains(q.Givers, g.id) {
			list = append(list, g.id)
		}
	}
	q.Givers = list
	if q.Min == 0 {
		q.Min = questDefaults().Min
	}
	if q.Bees == 0 {
		q.Bees = questDefaults().Bees
	}
	q.Min, q.Bees = clamp(q.Min, 1, 600), clamp(q.Bees, 1, 50)
}

func (q QuestSet) clone() QuestSet { q.Givers = slices.Clone(q.Givers); return q }

// --- что взято и что пора делать ---

const (
	questVain = 15 * time.Minute // сходил к квестодателю, а ничего не изменилось
	questLong = 2 * time.Hour
	questRest = 30 * time.Minute // покормил, а задание не отметилось
	questIdle = 30 * time.Minute // столько фармит, а задание не сдвинулось: займётся другим
)

// questWent — поход на поле ради задания: что было написано в журнале перед ним.
type questWent struct {
	giver, field, mark string
	bees               int
	at                 time.Time
	most               time.Duration // дольше поход не длится: остальное макрос стоял или был выключен
}

// questLog хранится на диске: перерыв у медведя идёт и пока программа закрыта.
type questLog struct {
	Quests map[string]*Quest        `json:"quests"`
	Wait   map[string]time.Time     `json:"wait"` // раньше этого времени не ходить: квестодатель, «моб поле», ягода
	Vain   map[string]int           `json:"vain"` // сколько раз подряд сходил зря
	Read   time.Time                `json:"read"` // когда журнал прочитан
	Count  int                      `json:"count"`
	stale  bool                     // с прошлого чтения что-то делал
	talked map[string]string        // с кем только что говорил и какой квест тогда был
	went   questWent                // последний поход на поле
	idle   map[string]time.Duration // сколько уже фармил это поле, а задание не сдвинулось
}

func (b *questLog) fix() {
	if b.Quests == nil {
		b.Quests = map[string]*Quest{}
	}
	if b.Wait == nil {
		b.Wait = map[string]time.Time{}
	}
	if b.Vain == nil {
		b.Vain = map[string]int{}
	}
	b.talked, b.idle, b.stale = map[string]string{}, map[string]time.Duration{}, true
}

func (b *questLog) ready(key string, now time.Time) bool { return !now.Before(b.Wait[key]) }

// took записывает прочитанный журнал.
func (b *questLog) took(got map[string]*Quest, now time.Time) (fresh []string) {
	for id, was := range b.talked {
		q := got[id]
		if q != nil && !q.done() { // взял новый
			delete(b.Vain, id)
			if g, _ := questGiverOf(id); g.rest == 0 {
				delete(b.Wait, id)
			}
			fresh = append(fresh, id)
			if was != "" {
				b.Count++
			}
		} else if g, _ := questGiverOf(id); g.rest == 0 || q.done() { // ни сдать, ни взять
			b.Vain[id]++
			b.Wait[id] = now.Add(max(time.Duration(g.rest)*time.Minute, min(questVain<<min(b.Vain[id]-1, 4), questLong)))
		}
	}
	clear(b.talked)
	b.moved(got, now)
	b.Quests, b.Read, b.stale = got, now, false
	return
}

// mark — что в журнале у заданий, ради которых ходят на это поле. Число в тексте меняется и там, где полоска ещё стоит.
func (q *Quest) mark(field string, bees int) string {
	s := q.Name
	for _, t := range q.Tasks {
		if t.Do == "gather" && (t.What == field || questColorField(t.What, bees) == field) {
			s += fmt.Sprint("|", t.Done, t.Part, t.Text)
		}
	}
	return s
}

func questStuck(giver, field string) string { return "поле " + giver + " " + field }

// moved: помог ли последний поход. Если задание давно стоит, его очередь отдаётся другим, чтобы не ходить на одно поле вечно.
func (b *questLog) moved(got map[string]*Quest, now time.Time) {
	w := b.went
	b.went = questWent{}
	q := got[w.giver]
	if w.field == "" || q == nil {
		return
	}
	key := questStuck(w.giver, w.field)
	if q.mark(w.field, w.bees) != w.mark {
		delete(b.idle, key)
		delete(b.Vain, key)
		delete(b.Wait, key)
		return
	}
	if b.idle[key] += min(now.Sub(w.at), w.most); b.idle[key] >= questIdle { // после перерыва хватит и одного похода зря
		b.Vain[key]++
		b.Wait[key] = now.Add(min(questVain<<min(b.Vain[key]-1, 4), questLong))
	}
}

// questJob — следующее дело.
type questJob struct {
	kind  string // read, talk, feed, ants, boost, kill
	giver string
	what  string // ягода, цвет, моб
	field string
	n     int
}

func (j questJob) key() string {
	switch j.kind {
	case "kill":
		return j.what + " " + j.field
	case "talk":
		return j.giver
	}
	return j.kind + " " + j.what
}

// next решает, что делать сейчас. Поле под сбор пыльцы выбирает goal: туда идёт обычный круг.
func (b *questLog) next(s QuestSet, can func(kind string) bool, now time.Time) (questJob, bool) {
	if !s.On || len(s.Givers) == 0 {
		return questJob{}, false
	}
	if b.stale {
		return questJob{kind: "read"}, true
	}
	for _, id := range s.Givers {
		q := b.Quests[id]
		if q == nil || q.done() {
			if b.ready(id, now) {
				return questJob{kind: "talk", giver: id}, true
			}
			continue
		}
		for _, t := range q.Tasks {
			if t.Done {
				continue
			}
			switch t.Do {
			case "feed", "ants", "boost":
				if j := (questJob{kind: t.Do, giver: id, what: t.What, n: t.N}); can(t.Do) && b.ready(j.key(), now) {
					return j, true
				}
			case "kill":
				if !s.Mobs {
					continue
				}
				for _, m := range questMobs {
					if t.What != "All" && t.What != m.name {
						continue
					}
					for _, f := range m.fields {
						if j := (questJob{kind: "kill", giver: id, what: m.name, field: f}); questGate[f] <= s.Bees && b.ready(j.key(), now) {
							return j, true
						}
					}
				}
			}
		}
	}
	return questJob{}, false
}

// goal — чей квест и на каком поле делать сейчас. Поле, названное прямо, важнее цвета: цвет часто набирается по дороге.
func (b *questLog) goal(s QuestSet, now time.Time) (giver, field string) {
	if !s.On {
		return "", ""
	}
	for _, id := range s.Givers {
		q, color := b.Quests[id], ""
		if q == nil {
			continue
		}
		for _, t := range q.Tasks {
			if t.Done || t.Do != "gather" {
				continue
			}
			if questColors[t.What] == nil {
				if questGate[t.What] <= s.Bees && b.ready(questStuck(id, t.What), now) {
					return id, t.What
				}
			} else if f := questColorField(t.What, s.Bees); color == "" && b.ready(questStuck(id, f), now) {
				color = f
			}
		}
		if color != "" {
			return id, color
		}
	}
	return "", ""
}

func (s Store) questPath() string { return filepath.Join(s.dir, "квесты.json") }

// questEye — что макрос помнит о квестах, пока работает.
type questEye struct {
	loaded bool
	book   questLog
	field  string // поле, на котором он сейчас ради квеста
	giver  string
}

func (e *Engine) quests() *questLog {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.quest.loaded {
		readJSON(e.store.questPath(), &e.quest.book)
		e.quest.loaded = true
		e.quest.book.fix()
	}
	return &e.quest.book
}

// writeQuests меняет записи: их в это время может читать меню.
func (e *Engine) writeQuests(f func(b *questLog)) {
	b := e.quests()
	e.mu.Lock()
	f(b)
	err := save(e.store.questPath(), b)
	e.mu.Unlock()
	if err != nil {
		e.note("Не записал квесты на диск: " + err.Error())
	}
}

// QuestView — квесты для меню.
type QuestView struct {
	Quests map[string]*Quest `json:"quests"`
	Wait   map[string]int64  `json:"wait"` // когда снова идти к квестодателю, мс
	Read   int64             `json:"read"` // 0 — журнал ещё не читал
	Count  int               `json:"count"`
	Giver  string            `json:"giver"` // чей квест делает
	Field  string            `json:"field"`
	Hands  []string          `json:"hands"` // какие особые задания макрос умеет делать сам
}

func (e *Engine) QuestView() QuestView {
	b := e.quests()
	e.mu.Lock()
	defer e.mu.Unlock()
	v := QuestView{Quests: map[string]*Quest{}, Wait: map[string]int64{}, Count: b.Count, Hands: []string{}}
	for kind := range questHands {
		v.Hands = append(v.Hands, kind)
	}
	slices.Sort(v.Hands)
	if !b.Read.IsZero() {
		v.Read = b.Read.UnixMilli()
	}
	for id, q := range b.Quests {
		if q != nil {
			c := *q
			c.Tasks = slices.Clone(q.Tasks)
			v.Quests[id] = &c
		}
	}
	for _, g := range questGivers {
		if t := b.Wait[g.id]; t.After(e.g.Now()) {
			v.Wait[g.id] = t.UnixMilli()
		}
	}
	if e.st.Mode == "run" {
		v.Giver, v.Field = b.goal(e.cfg.Quests, e.g.Now())
	}
	return v
}

// --- дело в круге ---

// questHands — задания, которые делает вкладка «Сбор»: муравьи и бустеры. Работают, даже если там они выключены.
var questHands = map[string]func(e *Engine, cfg Config, what string) (did bool, err error){}

func questCan(kind string) bool { return kind == "feed" || questHands[kind] != nil }

func init() {
	questHands["ants"] = func(e *Engine, cfg Config, _ string) (bool, error) { return e.antChallenge(cfg) }
	questHands["boost"] = (*Engine).collectNow
	enlist(errand{
		id: "quests", name: "Квесты",
		due: func(e *Engine, cfg Config, now time.Time) bool {
			b := e.quests()
			e.mu.Lock()
			defer e.mu.Unlock()
			_, ok := b.next(cfg.Quests, questCan, now)
			return ok
		},
		run: (*Engine).questTrip,
	})
	wishField = (*Engine).questField
}

// questField — на какое поле идти ради квеста. После поля журнал надо прочитать заново.
func (e *Engine) questField(cfg Config) *Route {
	b := e.quests()
	if !cfg.Quests.On {
		e.quest.field, e.quest.giver = "", ""
		return nil
	}
	var giver, field string
	now := e.g.Now()
	e.writeQuests(func(b *questLog) {
		giver, field = b.goal(cfg.Quests, now)
		b.stale, b.went = true, questWent{}
		if field != "" {
			b.went = questWent{giver, field, b.Quests[giver].mark(field, cfg.Quests.Bees), cfg.Quests.Bees, now, time.Duration(cfg.Quests.Min)*time.Minute + 10*time.Minute}
		}
	})
	e.quest.giver, e.quest.field = giver, field
	if field == "" {
		return nil
	}
	r := e.fieldRoute(field)
	if r == nil {
		e.quest.field = ""
		return nil
	}
	g, _ := questGiverOf(giver)
	e.say("Квест %s «%s»: иду на %s", g.title, b.Quests[giver].Name, field)
	return r
}

// questMinutes — сколько стоять на поле, если пришёл ради квеста, иначе 0.
func (e *Engine) questMinutes(cfg Config, field string) int {
	if cfg.Quests.On && field != "" && e.quest.field == field {
		return cfg.Quests.Min
	}
	return 0
}

// questTrip делает одно дело. Начинает у своего улья.
func (e *Engine) questTrip(cfg Config) (home bool, err error) {
	b := e.quests()
	e.mu.Lock()
	j, ok := b.next(cfg.Quests, questCan, e.g.Now())
	e.mu.Unlock()
	if !ok {
		return true, nil
	}
	e.begun(cfg, "quest "+j.kind+j.key(), j.now(), "")
	wait := func(d time.Duration) {
		e.writeQuests(func(b *questLog) { b.Wait[j.key()] = e.g.Now().Add(d); b.stale = true })
	}
	switch j.kind {
	case "read":
		return true, e.readQuests(cfg)
	case "talk":
		return false, e.questTalk(cfg, j.giver)
	case "feed":
		wait(questRest)
		return false, e.feed(j.what, j.n)
	case "ants", "boost":
		wait(questRest)
		did, err := questHands[j.kind](e, cfg, j.what)
		if err == nil && !did {
			e.say("%s", map[string]string{"ants": "К муравьям сейчас не попасть, попробую позже", "boost": "Бустер ещё не готов, попробую позже"}[j.kind])
		}
		return false, err
	case "kill":
		for _, m := range questMobs { // пробовать снова, когда он появится, даже если сейчас не дошёл
			if m.name == j.what {
				wait(time.Duration(m.again) * time.Second)
			}
		}
		return false, e.questKill(cfg, j.what, j.field)
	}
	return true, nil
}

// --- журнал ---

func (e *Engine) questIcon() image.Point { return image.Pt(e.scaled(85), e.scaled(125)) }

// questsOpen: значок журнала белый и крупный, пока он открыт.
func (e *Engine) questsOpen() bool {
	c, r := e.questIcon(), e.scaled(21)
	img, err := e.g.Capture(image.Rectangle{Min: c.Sub(image.Pt(r, r)), Max: c.Add(image.Pt(r, r))})
	if err != nil {
		return false
	}
	white, n := 0, 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y += 2 {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x += 2 {
			n++
			white += btoi(at(img, x, y).min() >= 250)
		}
	}
	return white*2 >= n
}

func (e *Engine) openQuests() error {
	for try := 0; !e.questsOpen(); try++ {
		if try == 4 {
			e.keep("журнал квестов не открылся.png")
			return fmt.Errorf("журнал квестов не открылся%w", errErrand)
		}
		if err := e.click(e.questIcon()); err != nil {
			return err
		}
		e.aside()
		if _, err := e.till(200*time.Millisecond, 700*time.Millisecond, e.questsOpen); err != nil {
			return err
		}
	}
	return nil
}

// wheelQuests только крутит колесо. Когда журнал остановится, скажет slid.
func (e *Engine) wheelQuests(way, times int) error {
	r, ok := e.bagArea()
	if !ok || !e.g.Focused() {
		return errFocus
	}
	e.g.Point(image.Pt(e.scaled(30), r.Min.Y+e.scaled(60))) // над самим журналом, иначе колесо двигает камеру
	for range times {
		e.g.Wheel(way)
		if err := e.sleep(40 * time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

// sameLog: журнал не сдвинулся: плашки на тех же местах и буквы в них те же.
func sameLog(a, b *image.RGBA, pct int) bool {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return false
	}
	pa, pb := questPlates(a, pct), questPlates(b, pct)
	if len(pa) != len(pb) || len(pa) == 0 {
		return false
	}
	diff, n := 0, 0
	for i, p := range pa {
		if p.r != pb[i].r || p.kind != pb[i].kind {
			return false
		}
		for y := p.r.Min.Y + 2; y < p.r.Max.Y-2; y += 2 {
			for x := p.r.Min.X; x < p.r.Max.X; x += 2 {
				n++
				diff += btoi((at(a, x, y).max() < 110) != (at(b, x, y).max() < 110))
			}
		}
	}
	return diff*100 < n
}

// questPage — квесты, которые видны на одном снимке. known говорит, у чьего квеста сколько заданий уже прочитано.
func questPage(img *image.RGBA, pct int, known map[string]*Quest) (got map[string]*Quest, titles []string) {
	got = map[string]*Quest{}
	k := float64(pct) / 100
	// Буквы читаются дольше всего, поэтому сначала все названия разом, а потом все задания нужных квестов.
	type head struct {
		g     []questPlate
		r     image.Rectangle
		title string
		cost  float64
	}
	var heads []head
	for _, g := range questGroups(img, pct) {
		if r, light, ok := questHeadOf(img, g[0], pct); ok && light { // праздничные квесты на зелёных полосах макрос не ведёт
			heads = append(heads, head{g: g, r: r})
		}
	}
	together(len(heads), func(i int) {
		h := &heads[i]
		h.title, h.cost = questText(img, h.r, false, questTitleSize*k, .4)
	})
	type line struct {
		r    image.Rectangle
		text string
	}
	type sheet struct {
		id, name string
		g        []questPlate
		from     int // где в lines начинаются его задания
	}
	var lines []line
	var sheets []sheet
	for _, h := range heads {
		if h.title == "" || h.cost > .6 {
			continue
		}
		id, name := questNamed(h.title)
		titles = append(titles, h.title)
		if id == "" {
			continue
		}
		if q := known[id]; q != nil && len(q.Tasks) >= len(h.g) {
			continue
		}
		sheets = append(sheets, sheet{id, name, h.g, len(lines)})
		for _, p := range h.g {
			lines = append(lines, line{r: p.r.Inset(2)})
		}
	}
	together(len(lines), func(i int) {
		lines[i].text, _ = questText(img, lines[i].r, false, questTaskSize*k, .16)
	})
	for _, s := range sheets {
		q := &Quest{Name: s.name}
		plan := questPlan(questLists[s.id][s.name])
		for i, p := range s.g {
			t := questTask(lines[s.from+i].text)
			if s.id == "honey" {
				t.Do, t.What = "any", ""
			} else if i < len(plan) && (t.Do == "" || t.Do == "any" && !t.sure && plan[i].Do != "any") {
				t.Do, t.What = plan[i].Do, plan[i].What
			}
			t.Done, t.Part = p.kind == boxDone, p.part
			q.Tasks = append(q.Tasks, t)
		}
		got[s.id] = q
	}
	return
}

const (
	questPages = 70
	questBlank = 15                     // столько снимков подряд без единой плашки
	questSlide = 260 * time.Millisecond // за сколько журнал точно останавливается
)

// readQuests открывает журнал, пролистывает его сверху донизу и запоминает квесты.
func (e *Engine) readQuests(cfg Config) error {
	e.say("Смотрю журнал квестов")
	e.act("Листаю страницы")
	if err := e.openQuests(); err != nil {
		return err
	}
	pct := e.uiScale()
	shot := func() (*image.RGBA, error) {
		img, err := e.bagShot()
		if err != nil {
			return nil, fmt.Errorf("не вижу журнал квестов%w", errErrand)
		}
		return img, nil
	}
	same := func(a, b *image.RGBA) bool { return sameLog(a, b, pct) }
	old, err := shot()
	if err != nil {
		return err
	}
	for range 20 {
		if err := e.wheelQuests(1, 6); err != nil {
			return err
		}
		img, err := e.slid(old, shot, same, questSlide)
		if err != nil {
			return err
		}
		top := same(old, img)
		if old = img; top {
			break
		}
	}
	got, seen, plates, pages := map[string]*Quest{}, []string{}, 0, 0
	img := old
	old = nil
	for still, page := 0, 0; page < questPages; page++ {
		if same(old, img) {
			if still++; still == 2 {
				break
			}
		} else {
			still, old = 0, img
			plates += len(questPlates(img, pct))
			var now map[string]*Quest
			var titles []string
			page := img
			if err := e.brisk(func() { now, titles = questPage(page, pct, got) }); err != nil {
				return err
			}
			for id, q := range now {
				got[id] = q
			}
			for _, t := range titles {
				if !slices.Contains(seen, t) {
					seen = append(seen, t)
				}
			}
		}
		if pages = page + 1; plates == 0 && pages == questBlank { // плашек не узнаёт, листать дальше незачем
			break
		}
		if err := e.wheelQuests(-1, 2); err != nil {
			return err
		}
		if img, err = e.slid(old, shot, same, questSlide); err != nil {
			return err
		}
	}
	e.keep("журнал квестов.png")
	if plates == 0 {
		return fmt.Errorf("в журнале не вижу ни одного квеста%w", errErrand)
	}
	e.note(fmt.Sprintf("В журнале квестов (снимков %d): %s", pages, strings.Join(seen, "; ")))
	var fresh []string
	was, now := e.quests().went, e.g.Now()
	e.writeQuests(func(b *questLog) { fresh = b.took(got, now) })
	if key := questStuck(was.giver, was.field); was.field != "" && !e.quests().ready(key, now) {
		e.say("Задание на %s не двигается, вернусь к нему через %.0f мин", was.field, e.quests().Wait[key].Sub(now).Minutes())
	}
	for _, id := range fresh {
		g, _ := questGiverOf(id)
		e.say("Новый квест: %s «%s»", g.title, got[id].Name)
	}
	for _, id := range cfg.Quests.Givers {
		if q := got[id]; q != nil {
			e.note(fmt.Sprintf("Квест %s «%s»: %s", id, q.Name, q.text()))
		}
	}
	return e.openStats() // журнал закрыл статистику, по которой видно скорость
}

func (q *Quest) text() string {
	var out []string
	for _, t := range q.Tasks {
		s := strings.TrimSpace(t.Do + " " + t.What)
		if s == "" {
			s = "непонятно: " + t.Text
		}
		if t.Done {
			s += " готово"
		} else {
			s += fmt.Sprintf(" %.0f%%", t.Part*100)
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// --- разговор ---

// questTalk идёт к квестодателю, сдаёт готовый квест и берёт новый.
func (e *Engine) questTalk(cfg Config, id string) error {
	g, _ := questGiverOf(id)
	old := ""
	b := e.quests()
	if q := b.Quests[id]; q != nil {
		old = q.Name
	}
	e.say("Иду к %s", map[string]string{"polar": "Полярному медведю", "black": "Чёрному медведю", "brown": "Бурому медведю", "bucko": "Бако", "riley": "Райли", "honey": "Медовой пчеле"}[id])
	e.set(func(s *State) { s.Field = "" })
	for try := 0; ; try++ {
		e.passed = nil
		way := cfg
		way.OnFoot = cfg.OnFoot != (try > 0) // не дошёл одной дорогой, попробует другой
		if err := e.natroRun("paths/gtq-"+id+".ahk", e.natroVars(way)); err != nil {
			return err
		}
		if err := e.sleep(500 * time.Millisecond); err != nil {
			return err
		}
		if ok, err := e.stillHere(); err != nil {
			return err
		} else if ok {
			break
		}
		e.keep("не дошёл до " + g.title + ".png")
		if try == 1 {
			// чтобы неудача с одним не закрывала дорогу к остальным
			e.writeQuests(func(b *questLog) {
				b.Vain[id]++
				b.Wait[id] = e.g.Now().Add(min(questVain<<min(b.Vain[id]-1, 4), questLong))
			})
			e.say("До %s не дошёл, попробую позже", g.title)
			return nil
		}
		e.say("Не вижу, где поговорить с %s, пробую ещё раз", g.title)
		if err := e.reset(cfg); err != nil {
			return err
		}
	}
	e.prove("giver")
	e.act("Разговариваю")
	e.keep("у " + g.title + ".png")
	for range 2 { // первый раз сдаёт, второй раз берёт новый
		if !e.home() {
			break
		}
		if err := e.tap(KeyE); err != nil {
			return err
		}
		if ok, err := e.till(200*time.Millisecond, 2*time.Second, e.talking); err != nil {
			return err
		} else if ok {
			e.prove("talk")
		}
		if err := e.talkOver(); err != nil {
			return err
		}
	}
	e.aside()
	e.writeQuests(func(b *questLog) {
		b.talked[id], b.stale = old, true
		if g.rest > 0 {
			b.Wait[id] = e.g.Now().Add(time.Duration(g.rest) * time.Minute)
		}
	})
	return nil
}

// talking: внизу видно окно разговора.
func (e *Engine) talking() bool {
	size, ok := e.g.Window()
	if !ok {
		return false
	}
	img, err := e.g.Capture(talkArea(size))
	if err != nil {
		return false
	}
	_, ok = seeTalk(img)
	return ok
}

func talkArea(size image.Point) image.Rectangle {
	return image.Rect(size.X/2-50, size.Y*2/3, size.X/2+50, size.Y)
}

var errTalk = errors.New("разговор не кончается")

// talkOver прощёлкивает разговор, пока внизу видно синее окно.
func (e *Engine) talkOver() error {
	for i, gone := 0, 0; ; i++ {
		size, ok := e.g.Window()
		if !ok || !e.g.Focused() {
			return errFocus
		}
		if i == 300 {
			e.keep("разговор не кончается.png")
			return fmt.Errorf("%w%w", errTalk, errErrand)
		}
		img, err := e.g.Capture(talkArea(size))
		if err != nil {
			return err
		}
		at, ok := seeTalk(img)
		if !ok {
			if gone++; gone == 3 {
				return nil
			}
			if err := e.sleep(150 * time.Millisecond); err != nil {
				return err
			}
			continue
		}
		gone = 0
		if err := e.click(image.Pt(size.X/2, at)); err != nil {
			return err
		}
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return err
		}
	}
}

// seeTalk ищет окно разговора: тёмно-синий край, а под ним ярко-синее поле. Возвращает высоту, куда нажимать.
func seeTalk(img *image.RGBA) (int, bool) {
	b := img.Bounds()
	row := func(y int, c rgb) bool {
		n := 0
		for x := b.Min.X; x < b.Max.X; x += 2 {
			n += btoi(sameColor(at(img, x, y), c, 10))
		}
		return n*2*5 >= b.Dx()*3
	}
	dark, light := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		switch {
		case row(y, rgb{34, 87, 168}):
			if light > 0 {
				dark = 0
			}
			dark, light = dark+1, 0
		case dark >= 8 && row(y, rgb{50, 131, 255}):
			if light++; light >= 8 {
				return y - 8 - 15, true
			}
		default:
			dark, light = 0, 0
		}
	}
	return 0, false
}

// --- мобы ---

// questKill приходит на поле, ждёт, пока пчёлы убьют моба, и подбирает добычу. Засчиталось ли, покажет журнал.
func (e *Engine) questKill(cfg Config, mob, field string) error {
	e.say("Иду на %s бить: %s", field, mob)
	e.set(func(s *State) { s.Field = field })
	if err := e.natroOut(cfg, field); err != nil {
		return err
	}
	e.act("Смотрю, есть ли он")
	saw := false
	for i := 0; i < 20 && !saw; i++ {
		if saw = e.seeFoe(); !saw {
			if err := e.sleep(150 * time.Millisecond); err != nil {
				return err
			}
		}
	}
	if !saw {
		e.keep("моба нет на " + fileName(field) + ".png")
		e.say("На %s сейчас никого, иду дальше", field)
		return nil
	}
	e.prove("foe")
	e.act("Пчёлы его бьют")
	e.keep("бью моба на " + fileName(field) + ".png")
	e.g.CenterMouse()
	if cfg.UseTool {
		if err := e.press(MouseL, true); err != nil {
			return err
		}
	}
	defer e.releaseAll()
	const most = 60 * time.Second
	from, seen := e.g.Now(), e.g.Now()
	for e.g.Now().Sub(from) < most && e.g.Now().Sub(seen) < 2500*time.Millisecond {
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return err
		}
		if e.home() { // у улья вверху подсказка: погиб
			e.say("Персонаж погиб на %s", field)
			return nil
		}
		if e.seeFoe() {
			seen = e.g.Now()
		}
	}
	if e.g.Now().Sub(seen) >= 2500*time.Millisecond { // полоска над мобом пропала, а персонаж жив
		e.prove("won")
	}
	return e.loot()
}

func (e *Engine) seeFoe() bool {
	size, ok := e.g.Window()
	if !ok {
		return false
	}
	img, err := e.g.Capture(image.Rectangle{Max: size})
	return err == nil && foeBar(img)
}

// foeBar: над мобом полоска здоровья, ярко-зелёная, а потерянная часть тёмно-красная.
func foeBar(img *image.RGBA) bool {
	b := img.Bounds()
	const wide, tall = 12, 4
	one := func(x, y int) bool {
		c := at(img, x, y)
		return sameColor(c, rgb{0x1f, 0xe7, 0x44}, 6) || sameColor(c, rgb{0x6b, 0x13, 0x1a}, 6)
	}
	for y := b.Min.Y; y < b.Max.Y-tall; y += tall / 2 {
		run := 0
		for x := b.Min.X; x < b.Max.X; x += 2 {
			if run++; !one(x, y) || !one(x, y+tall/2) {
				run = 0
			}
			if run*2 >= wide {
				return true
			}
		}
	}
	return false
}

// --- кормление ---

// feed достаёт ягоды из инвентаря, несёт их на середину окна, где улей, и отдаёт n штук.
func (e *Engine) feed(food string, n int) error {
	if n <= 0 || n > 1000 {
		n = 25
	}
	e.say("Кормлю пчёл: %s, %d", food, n)
	bad := func(why string) error { return fmt.Errorf("%s%w", why, errErrand) }
	if err := e.openBag(); err != nil {
		if errors.Is(err, errPlanter) {
			return bad("инвентарь не открылся")
		}
		return err
	}
	from, ok, err := e.findPlanter(food)
	if errors.Is(err, errPlanter) {
		return bad("не вижу инвентарь")
	} else if err != nil {
		return err
	} else if !ok {
		e.say("В инвентаре нет ягод: %s", food)
		return nil
	}
	for try := 0; try < 10; try++ {
		if err := e.offer(from, try*10); err != nil {
			return err
		}
		at, ok := image.Point{}, false
		for i := 0; i < 12 && !ok; i++ {
			if err := e.sleep(100 * time.Millisecond); err != nil {
				return err
			}
			at, ok = e.feedButton()
		}
		if !ok {
			if from, ok = e.seeInBag(food); !ok {
				break
			}
			continue
		}
		e.keep("кормлю пчёл.png")
		if err := e.click(at.Add(image.Pt(e.scaled(110), 0))); err != nil { // поле с числом правее кнопки
			return err
		}
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return err
		}
		for _, c := range fmt.Sprint(n) {
			if err := e.tap(Key(string(c))); err != nil {
				return err
			}
			if err := e.sleep(60 * time.Millisecond); err != nil {
				return err
			}
		}
		if err := e.sleep(700 * time.Millisecond); err != nil {
			return err
		}
		if err := e.click(at); err != nil {
			return err
		}
		e.aside()
		if _, still := e.feedButton(); !still { // окошко закрылось, значит, ягоды приняты
			e.prove("fed")
		}
		return e.sleep(700 * time.Millisecond)
	}
	e.keep("нет кнопки Feed.png")
	return bad("не увидел кнопку Feed")
}

// feedButton — середина слова Feed в окошке, которое спрашивает, сколько скормить.
func (e *Engine) feedButton() (image.Point, bool) {
	size, ok := e.g.Window()
	if !ok {
		return image.Point{}, false
	}
	x, y := size.X*54/100, size.Y*46/100
	img, err := e.g.Capture(image.Rect(x-e.scaled(330), y-e.scaled(90), x+e.scaled(20), y+e.scaled(80)).Intersect(image.Rectangle{Max: size}))
	if err != nil {
		return image.Point{}, false
	}
	return seeFeed(img, e.uiScale())
}

func seeFeed(img *image.RGBA, pct int) (image.Point, bool) {
	like, at, _ := inkOf(img, img.Bounds(), false).find("feed", wordSizes(pct))
	if like < .66 {
		return image.Point{}, false
	}
	return img.Bounds().Min.Add(at.Min.Add(at.Max).Div(2)), true
}

// offer тащит ягоду из инвентаря на улей: он чуть выше середины окна, с каждым разом пробует ещё выше.
func (e *Engine) offer(from image.Point, up int) error {
	size, ok := e.g.Window()
	if !ok || !e.g.Focused() {
		return errFocus
	}
	to := image.Pt(size.X/2, size.Y*41/100-up)
	e.g.Point(from)
	if err := e.sleep(150 * time.Millisecond); err != nil {
		return err
	}
	if err := e.press(MouseL, true); err != nil {
		return err
	}
	defer e.press(MouseL, false)
	const steps = 10
	for i := 1; i <= steps; i++ {
		if err := e.sleep(25 * time.Millisecond); err != nil {
			return err
		}
		e.g.Point(from.Add(to.Sub(from).Mul(i).Div(steps)))
	}
	return e.sleep(150 * time.Millisecond)
}
