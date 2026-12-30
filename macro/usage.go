package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Статистика для сервера: где макрос фармил, сколько мёда принёс и что не получилось. Уходит только после входа через Discord,
// в сборке создателя её нет. Снимков экрана, ника в Roblox и путей к файлам в ней нет, об этом сказано на экране входа.

const (
	usageTick = 5 * time.Second
	usageSend = 2 * time.Minute
	usageKeep = 200              // сколько заходов и сбоев ждут связи, самые старые пропадают
	usageOne  = 30 * time.Second // тот же сбой подряд замечают разные проверки
	usageOld  = 47 * time.Hour   // старше сервер не примет
	usageGap  = 6 * usageTick    // компьютер спал: это время макрос не работал
)

// Trouble — сбой. Коды: death, stuck, lost, nohome, nohive, nocannon, stop, errand (не вышло дело: плантер, сбор, квест) и left
// (макрос остановил человек). OK — обошлось без потери круга.
type Trouble struct {
	Ago   int    `json:"ago"`
	Field string `json:"field"`
	Code  string `json:"code"`
	OK    bool   `json:"ok"`
	Text  string `json:"text"`           // почему
	Step  string `json:"step"`           // что макрос делал: последние строки журнала
	Win   string `json:"win,omitempty"`  // размер окна игры
	Zoom  int    `json:"zoom,omitempty"` // масштаб экрана в Windows, проценты
	at    time.Time
}

// usageVisit — один заход: от прихода на поле до следующего поля, поэтому сдача мёда тоже в нём.
type usageVisit struct {
	Key    int64  `json:"key"`
	Ago    int    `json:"ago"`
	Field  string `json:"field"`
	Farm   int    `json:"farm"`
	Sec    int    `json:"sec"`
	Honey  int64  `json:"honey"`
	Cycles int    `json:"cycles"`

	at        time.Time
	farm, all time.Duration
}

type usageAsk struct {
	Batch  string       `json:"batch"`
	Run    bool         `json:"run"`
	Field  string       `json:"field"`
	Open   *usageVisit  `json:"open"`
	Visits []usageVisit `json:"visits"`
	Fails  []Trouble    `json:"fails"`
}

type Usage struct {
	state func() State
	ok    func() bool
	post  func(path string, v, to any) error
	now   func() time.Time

	mu     sync.Mutex
	open   *usageVisit
	run    bool
	farmed bool // на прошлой отметке был на поле
	field  string
	seen   time.Time
	made   int64
	cycles int
	visits []usageVisit
	fails  []Trouble
	key    int64

	line sync.Mutex // запросы идут по одному
	ask  *usageAsk  // отправлен, но ответа не было: повторяется слово в слово, чтобы сервер не посчитал дважды
	sent time.Time
}

func newUsage(e *Engine, a *Access) *Usage {
	u := &Usage{state: e.State, ok: a.ok, post: a.hub.post, now: time.Now}
	e.oops = u.oops
	return u
}

// mishap отмечает сбой во время обычной работы. Записи и проверки дорог не считаются.
func (e *Engine) mishap(code string, ok bool, text string) {
	if s := e.State(); e.oops != nil && s.Mode == "run" {
		t := Trouble{Field: s.Field, Code: code, OK: ok, Text: text, Step: lastSteps(s)}
		if size, ok := e.window(); ok {
			t.Win = fmt.Sprintf("%dx%d", size.X, size.Y)
		}
		if g, ok := e.g.(interface{ Zoom() int }); ok {
			t.Zoom = g.Zoom()
		}
		e.oops(t)
	}
}

// lastSteps — чем макрос был занят: дело и две последние строки журнала без времени. Текста с экрана в них нет.
func lastSteps(s State) string {
	list := []string{}
	if s.Errand != "" {
		list = append(list, s.Errand)
	}
	for _, l := range s.Log[max(len(s.Log)-2, 0):] {
		if _, t, ok := strings.Cut(l, "  "); ok {
			list = append(list, t)
		}
	}
	return noPath(strings.Join(list, "; "))
}

// noPath обрывает строку перед путём к файлу: в нём бывает имя человека.
func noPath(t string) string {
	if i := strings.Index(t, `:\`); i > 0 {
		return strings.TrimSpace(t[:i-1])
	}
	return t
}

func (u *Usage) oops(t Trouble) {
	t.Text = noPath(t.Text)
	u.mu.Lock()
	defer u.mu.Unlock()
	t.at = u.now()
	for i := len(u.fails) - 1; i >= 0 && t.at.Sub(u.fails[i].at) < usageOne; i-- {
		if u.fails[i].Code == t.Code && t.Code == "death" {
			return
		}
	}
	if u.fails = append(u.fails, t); len(u.fails) > usageKeep {
		u.fails = u.fails[1:]
	}
}

// look смотрит, чем занят макрос, и раскладывает время и мёд по заходам. true — работа только что началась или кончилась.
func (u *Usage) look() bool {
	s, now := u.state(), u.now()
	u.mu.Lock()
	defer u.mu.Unlock()
	run, gone := s.Mode == "run", now.Sub(u.seen)
	was := u.run
	u.seen, u.run = now, run
	if !run {
		u.close()
		u.field, u.farmed = "", false
		return was
	}
	farm := s.FieldMax > 0
	if !was {
		u.begin("", now)
		u.made, u.cycles, gone = 0, 0, 0
	}
	if gone > usageGap || s.Phase == "pause" {
		gone = 0
	}
	if s.Made < u.made || s.Cycles < u.cycles { // между отметками макрос успели перезапустить
		u.begin("", now)
		u.made, u.cycles, u.farmed = 0, 0, false
	}
	if farm && (!u.farmed || s.Field != u.open.Field) {
		u.begin(s.Field, now)
	}
	v := u.open
	v.Honey += s.Made - u.made
	v.Cycles += s.Cycles - u.cycles
	v.all += gone
	if farm {
		v.farm += gone
	}
	v.Farm, v.Sec = int(v.farm.Seconds()), int(v.all.Seconds())
	u.made, u.cycles, u.farmed, u.field = s.Made, s.Cycles, farm, s.Field
	return !was
}

func (u *Usage) begin(field string, now time.Time) {
	u.close()
	u.key = max(u.key+1, now.UnixMilli())
	u.open = &usageVisit{Key: u.key, Field: field, at: now}
}

func (u *Usage) close() {
	if v := u.open; v != nil && (v.Sec > 0 || v.Honey > 0) {
		if u.visits = append(u.visits, *v); len(u.visits) > usageKeep {
			u.visits = u.visits[1:]
		}
	}
	u.open = nil
}

// send отправляет накопленное. Без связи всё ждёт следующего раза.
func (u *Usage) send() {
	u.line.Lock()
	defer u.line.Unlock()
	u.sent = u.now()
	if !u.ok() {
		return
	}
	u.mu.Lock()
	now := u.now()
	if u.ask == nil {
		b := make([]byte, 8)
		rand.Read(b)
		u.ask = &usageAsk{Batch: hex.EncodeToString(b), Visits: u.visits, Fails: u.fails}
		u.visits, u.fails = nil, nil
	}
	q := usageAsk{Batch: u.ask.Batch, Run: u.run, Field: u.field, Visits: []usageVisit{}, Fails: []Trouble{}}
	ago := func(at time.Time) int { return max(int(now.Sub(at).Seconds()), 0) }
	for _, v := range u.ask.Visits {
		if v.Ago = ago(v.at); now.Sub(v.at) < usageOld {
			q.Visits = append(q.Visits, v)
		}
	}
	for _, t := range u.ask.Fails {
		if t.Ago = ago(t.at); now.Sub(t.at) < usageOld {
			q.Fails = append(q.Fails, t)
		}
	}
	if u.open != nil && now.Sub(u.open.at) < usageOld {
		v := *u.open
		v.Ago = ago(v.at)
		q.Open = &v
	}
	u.mu.Unlock()
	err := u.post("use", q, nil)
	var no hubError
	if err == nil || errors.As(err, &no) && no.Status == 400 { // непонятое сервер не поймёт и во второй раз
		u.ask = nil
	}
}

func (u *Usage) step() {
	if edge := u.look(); edge || u.busy() && u.now().Sub(u.sent) >= usageSend {
		u.send()
	}
}

// busy: есть что сказать.
func (u *Usage) busy() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.run || u.ask != nil || len(u.visits)+len(u.fails) > 0
}

func (u *Usage) loop() {
	for range time.Tick(usageTick) {
		u.step()
	}
}

// last досказывает последнее перед выходом, но программу не держит.
func (u *Usage) last() {
	if u == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if u.look() || u.busy() {
			u.send()
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
