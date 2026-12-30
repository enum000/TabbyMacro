package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Каталог путей: кто-то записал, тестеры проверили, создатель принял, остальные взяли себе.
// Путь до поля это этапы 2, 3 и 4. Этапы 1 и 5, между ульем и пушкой, у всех одинаковые: программа берёт их сама.

type Catalog struct {
	e *Engine
	a *Access

	mu    sync.Mutex
	raw   json.RawMessage // последний ответ сервера, его показывает окно
	list  []catalogPath
	rev   int // растёт с каждой переменой, по нему окно понимает, что пора обновиться
	news  []string
	trial Trial
	ask   chan struct{}
}

// Trial — проверка чужого пути: сколько раз прошли и сколько раз дошли.
type Trial struct {
	Path   string `json:"path"`
	N      int    `json:"n"`
	Field  string `json:"field"`
	Tries  int    `json:"tries"`
	Passed int    `json:"passed"`
	Going  bool   `json:"going"`
	Error  string `json:"error"`
}

type catalogPath struct {
	ID       string `json:"id"`
	Field    string `json:"field"`
	Hive     int    `json:"hive"`
	Name     string `json:"name"`
	Versions []struct {
		N      int    `json:"n"`
		Status string `json:"status"`
	} `json:"versions"`
}

func newCatalog(e *Engine, a *Access) *Catalog {
	c := &Catalog{e: e, a: a, ask: make(chan struct{}, 1)}
	e.gate, e.ended, e.ran, e.told = a.gate, c.ended, c.ran, c.told
	e.chief = func() bool { return a.me().Rank.Owner }
	os.RemoveAll(e.store.trialDir()) // осталось, если программу закрыли посреди проверки
	return c
}

// hear — новость с сервера. Каталог скачивается заново, но не чаще раза в секунду.
func (c *Catalog) hear(n hubNews) {
	if n.Text != "" {
		c.mu.Lock()
		if c.news = append(c.news, n.Text); len(c.news) > 20 {
			c.news = c.news[len(c.news)-20:]
		}
		c.rev++
		c.mu.Unlock()
	}
	if n.Rev > 0 || n.Kind != "" {
		c.refresh()
	}
}

func (c *Catalog) refresh() {
	select {
	case c.ask <- struct{}{}:
	default:
	}
}

func (c *Catalog) run() {
	for range c.ask {
		if err := c.load(); err != nil && c.a.ok() {
			time.AfterFunc(20*time.Second, c.refresh)
		}
		time.Sleep(time.Second)
	}
}

func (c *Catalog) load() error {
	if !c.a.ok() {
		return nil
	}
	var raw json.RawMessage
	if err := c.a.hub.post("catalog", nil, &raw); err != nil {
		return err
	}
	var v struct {
		Paths []catalogPath
		Spots []Spot
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	c.mu.Lock()
	c.raw, c.list = raw, v.Paths
	c.rev++
	c.mu.Unlock()
	c.e.common.Store(sortSpots(v.Spots))
	return c.hives()
}

func (c *Catalog) state() (rev int, news []string, t Trial) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rev, slices.Clone(c.news), c.trial
}

// view — каталог для окна. mine говорит, какие пути сейчас стоят у человека.
func (c *Catalog) view() any {
	c.mu.Lock()
	raw := c.raw
	c.mu.Unlock()
	if raw == nil {
		raw = json.RawMessage("null")
	}
	mine := map[string]string{}
	for _, r := range c.e.store.fields() {
		mine[r.Name] = r.From
	}
	return map[string]any{"catalog": raw, "mine": mine}
}

// bring скачивает путь и проверяет, что в нём только ходьба.
func (c *Catalog) bring(id string, n int) ([]Route, error) {
	c.mu.Lock()
	i := slices.IndexFunc(c.list, func(p catalogPath) bool { return p.ID == id })
	var p catalogPath
	if i >= 0 {
		p = c.list[i]
	}
	c.mu.Unlock()
	if i < 0 {
		return nil, errors.New("такого пути в каталоге уже нет")
	}
	var v struct{ Routes []Route }
	if err := c.a.hub.post("take", map[string]any{"path": id, "n": n}, &v); err != nil {
		return nil, err
	}
	if err := checkRoutes(v.Routes, p.Field, p.Hive); err != nil {
		return nil, err
	}
	for j := range v.Routes {
		r := &v.Routes[j]
		r.From, r.By = fmt.Sprintf("%s-%d", id, n), p.Name
		if p.Hive > 0 {
			r.Name = fmt.Sprintf("Улей %d", p.Hive)
			if r.Back {
				r.Name = fmt.Sprintf("От угла к улью %d", p.Hive)
			}
		}
	}
	return v.Routes, nil
}

// Take ставит путь себе. Прежняя запись остаётся в папке с пометкой «.старый».
func (c *Catalog) Take(id string, n int) error {
	if c.e.State().Mode != "idle" {
		return errors.New("сначала останови макрос")
	}
	rs, err := c.bring(id, n)
	if err != nil {
		return err
	}
	return c.put(rs)
}

func (c *Catalog) put(rs []Route) error {
	if _, err := c.e.keepRoad(rs[0]); err != nil {
		return err
	}
	if _, err := c.e.store.put(&rs[1], c.e.g.Now()); err != nil {
		return err
	}
	c.e.set(func(s *State) { s.Rev++ })
	return nil
}

// hives берёт общие дороги между ульем и пушкой. Запись создателя не трогает.
func (c *Catalog) hives() error {
	if c.e.State().Mode != "idle" {
		return nil
	}
	c.mu.Lock()
	list := c.list
	c.mu.Unlock()
	out, home := c.e.store.roads(), c.e.store.homes()
	for _, p := range list {
		if p.Hive == 0 || len(p.Versions) == 0 || p.Versions[0].Status != "ready" {
			continue
		}
		a, okA := out[p.Hive]
		b, okB := home[p.Hive]
		from := fmt.Sprintf("%s-%d", p.ID, p.Versions[0].N)
		if !c.e.shared() && (okA && a.From == "" || okB && b.From == "") || okA && okB && a.From == from && b.From == from {
			continue
		}
		rs, err := c.bring(p.ID, p.Versions[0].N)
		if err != nil {
			return err
		}
		if err := c.put(rs); err != nil {
			return err
		}
		c.e.note(fmt.Sprintf("Взял общую дорогу улья %d", p.Hive))
	}
	return nil
}

// Offer отправляет свой путь в каталог.
func (c *Catalog) Offer(field string, hive int, note string) error {
	var a, b Route
	var okA, okB bool
	if hive > 0 {
		field = ""
		a, okA = c.e.store.roads()[hive]
		b, okB = c.e.store.homes()[hive]
	} else {
		for _, r := range c.e.store.fields() {
			if r.Name == field {
				a, okA = r, true
			}
		}
		b, okB = c.e.store.backs()[field]
	}
	if !okA || !okB {
		return errors.New("сначала запиши путь целиком, туда и обратно")
	}
	if a.From != "" && b.From != "" {
		return errors.New("этот путь взят из каталога, он там уже есть")
	}
	base := c.e.Config().Speed
	var rs []Route
	for _, id := range []string{a.ID, b.ID} {
		r, err := c.e.store.route(id)
		if err != nil {
			return err
		}
		c.e.store.teach(r)
		r.ID, r.From, r.By = "", "", ""
		r.Haste, r.PartHaste = absolute(r.Haste, base), absolute(r.PartHaste, base)
		if len(r.Part) == 0 {
			r.PartHaste = nil
		}
		rs = append(rs, *r)
	}
	if err := checkRoutes(rs, field, hive); err != nil {
		return err
	}
	if err := c.a.hub.post("offer", map[string]any{"Field": field, "Hive": hive, "Note": note, "Routes": rs}, nil); err != nil {
		return err
	}
	c.refresh()
	return nil
}

// teach дописывает в дорогу стенки, которые макрос на ней уже выучил. Тогда у других он не будет в первый раз заглядывать
// вбок и проверять, стенка это или камень.
func (s Store) teach(r *Route) {
	add := func(road *Route, list *[]Wall, seen *bool) {
		if road == nil || *seen {
			return
		}
		if walls, ok := s.learnt(road); ok {
			for _, w := range walls {
				if !slices.Contains(*list, w) {
					*list = append(*list, w)
				}
			}
			*seen = true
		}
	}
	add(r, &r.Walls, &r.Watched)
	if r.Back && len(r.Part) > 0 {
		add(partRoute(r), &r.PartWalls, &r.PartSeen)
	}
}

// absolute записывает настоящую скорость, чтобы у человека с другой скоростью дорога прошла так же.
func absolute(list []Pace, base float64) []Pace {
	if len(list) == 0 {
		list = []Pace{{}}
	}
	out := slices.Clone(list)
	for i := range out {
		if out[i].Haste = max(0, out[i].Haste); out[i].Speed <= 0 {
			out[i].Speed = base * (1 + .1*float64(out[i].Haste))
		}
	}
	return out
}

// Try проверяет чужой путь: от улья на поле, немного походить по нему и вернуться. Свои дороги остаются на месте.
func (c *Catalog) Try(id string, n int) error {
	if c.e.State().Mode != "idle" {
		return errors.New("сначала останови макрос")
	}
	rs, err := c.bring(id, n)
	if err != nil {
		return err
	}
	dir := c.e.store.trialDir()
	os.RemoveAll(dir)
	at := time.Now().UnixMilli()
	for i := range rs {
		rs[i].ID, rs[i].Made = fmt.Sprint(at+int64(i)), c.e.g.Now()
		if err := save(filepath.Join(dir, rs[i].ID+".json"), rs[i]); err != nil {
			return err
		}
	}
	c.mu.Lock()
	if c.trial.Path != id || c.trial.N != n {
		c.trial = Trial{Path: id, N: n, Field: rs[0].Name}
	}
	c.trial.Going, c.trial.Error = true, ""
	c.rev++
	c.mu.Unlock()
	if rs[0].Hive > 0 {
		err = c.e.TryStage(stHome, "")
	} else {
		err = c.e.Try(rs[1].ID)
	}
	if err != nil { // проверка даже не началась
		os.RemoveAll(dir)
		c.mu.Lock()
		c.trial.Going = false
		c.rev++
		c.mu.Unlock()
	}
	return err
}

// ended зовёт движок, когда закончил работу.
func (c *Catalog) ended(mode string, at int, err error) {
	c.mu.Lock()
	t := &c.trial
	if mode != "try" || !t.Going {
		c.mu.Unlock()
		if mode != "try" {
			c.refresh() // пока макрос работал, общие дороги не обновлялись
		}
		return
	}
	os.RemoveAll(c.e.store.trialDir())
	t.Going = false
	blame := pathFault(err)
	if err == nil {
		t.Passed++
	}
	if err == nil || blame {
		t.Tries++
	}
	if err != nil && !errors.Is(err, errStop) {
		t.Error = err.Error()
	}
	id, n, stage := t.Path, t.N, 0
	if err != nil {
		if stage = at; stage == 0 {
			stage = stWall
		}
	}
	c.rev++
	c.mu.Unlock()
	c.e.set(func(s *State) { s.Last, s.LastID, s.Rev = "", "", s.Rev+1 }) // спрашивает о пути сам каталог
	if err == nil || blame {
		go c.a.hub.post("runs", map[string]any{"path": id, "n": n, "ok": err == nil, "stage": stage}, nil)
	}
}

func (c *Catalog) Review(id string, n int, works bool, stars int, text string) error {
	c.mu.Lock()
	t := c.trial
	c.mu.Unlock()
	if t.Path != id || t.N != n || t.Tries == 0 {
		return errors.New("сначала проверь путь: нажми «Проверить» и дождись конца")
	}
	return c.after(c.a.hub.post("review", map[string]any{"path": id, "n": n, "works": works, "stars": stars, "text": text, "hive": c.e.Config().Hive, "tries": t.Tries, "passed": t.Passed}, nil))
}

func (c *Catalog) Decide(id string, n int, status, text string) error {
	return c.after(c.a.hub.post("decide", map[string]any{"path": id, "n": n, "status": status, "text": text}, nil))
}

func (c *Catalog) after(err error) error {
	if err == nil {
		c.refresh()
	}
	return err
}

// --- статистика ---

type runData struct {
	OK     bool  `json:"ok"`
	Stage  int   `json:"stage"`
	Tokens int   `json:"tokens"`
	Honey  int64 `json:"honey"`
	Sec    int   `json:"sec"`
	Snags  int   `json:"snags"` // сколько раз застревал, но выбрался или нет
}

// ran отправляет, как прошёл круг по дороге из каталога.
func (c *Catalog) ran(from string, r runData) {
	id, v, _ := strings.Cut(from, "-")
	n := 0
	fmt.Sscan(v, &n)
	go c.a.hub.post("runs", struct {
		Path string `json:"path"`
		N    int    `json:"n"`
		runData
	}{id, n, r}, nil)
}

type tally struct {
	tokens, sec, snags int
	honey              int64
}

func (e *Engine) tally() (t tally) {
	s := e.State()
	for _, n := range s.Tokens {
		t.tokens += n
	}
	t.sec, t.honey, t.snags = s.FarmSec, s.Made, s.Stuck
	return
}

// pathFault: виновата ли в ошибке сама дорога, а не окно игры или улей.
func pathFault(err error) bool {
	return errors.Is(err, errLost) || errors.Is(err, errCannon) || errors.Is(err, errOff) || errors.Is(err, errFar) || errors.Is(err, errStuck)
}

func (e *Engine) report(r *Route, was tally, err error) {
	if e.ran == nil || r.From == "" || err != nil && !pathFault(err) {
		return
	}
	now := e.tally()
	d := runData{OK: err == nil, Tokens: now.tokens - was.tokens, Honey: now.honey - was.honey, Sec: now.sec - was.sec, Snags: now.snags - was.snags}
	if err != nil {
		if d.Stage = e.State().At; d.Stage == 0 { // дошёл, но не на поле
			d.Stage = stField
		}
	}
	e.ran(r.From, d)
}

// --- проверка чужих дорог, такая же, как на сервере ---

const longest = 6 * 60 * 1000

func checkEvents(evs []Event, ms int, cannon bool) bool {
	if len(evs) == 0 || len(evs) > 5000 || ms <= 0 || ms > longest {
		return false
	}
	last := 0
	for _, ev := range evs {
		ok := isWalk(ev.Key) || ev.Key == KeySpace || ev.Key == KeyShift || ev.Key == KeyLeft || ev.Key == KeyRight || ev.Key == KeyWall || cannon && ev.Key == KeyE
		if !ok || ev.Ms < last || ev.Ms > ms {
			return false
		}
		last = ev.Ms
	}
	return true
}

func checkPace(list []Pace) bool {
	return len(list) > 0 && len(list) <= 3000 && !slices.ContainsFunc(list, func(p Pace) bool {
		return !(p.Speed >= 10 && p.Speed <= 400) || p.Haste < -1 || p.Haste > 100 || p.Ms < 0 || p.Ms > longest
	})
}

func checkWalls(list []Wall) bool {
	return len(list) <= 200 && !slices.ContainsFunc(list, func(w Wall) bool { return w.Leg < 0 || w.Leg > 5000 || w.Ms < 0 || w.Ms > longest })
}

func checkRoutes(rs []Route, field string, hive int) error {
	bad := errors.New("путь записан с ошибкой, запиши его ещё раз")
	if len(rs) != 2 || rs[0].Back || !rs[1].Back {
		return bad
	}
	for i, r := range rs {
		if r.Hive != hive || !checkEvents(r.Events, r.Ms, hive == 0 && i == 0) || !checkPace(r.Haste) || !checkWalls(r.Walls) || !checkWalls(r.PartWalls) || abs(r.Turn) > 64 || abs(r.Cannon) > 1 || hive == 0 && r.Name != field {
			return bad
		}
		if part := hive == 0 && i == 1; part != (len(r.Part) > 0) || part && (!checkEvents(r.Part, r.PartMs, false) || !checkPace(r.PartHaste)) {
			return bad
		}
	}
	return nil
}
