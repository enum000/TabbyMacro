package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Здесь вход и каталог соединяются с окном программы.

// always работает и без входа: войти, закрыть программу, остановить макрос, сменить язык.
var always = []string{"/api/login", "/api/login/cancel", "/api/login/again", "/api/quit", "/api/stop", "/api/lang", "/api/update", "/api/update/page"}

// live — всё, что окно получает сразу, как только оно поменялось.
type live struct {
	State
	Access  AccessView `json:"access"`
	Game    string     `json:"game"`    // что с игрой: none, min, open
	Catalog int        `json:"catalog"` // номер перемены: стал другим — пора скачать /api/catalog
	News    []string   `json:"news"`    // последние новости каталога
	Trial   Trial      `json:"trial"`   // чужой путь, который сейчас проверяют

	Update   UpdateView  `json:"update"`
	Planters PlanterView `json:"planters"`
	Quests   QuestView   `json:"quests"`
}

func (a *App) now() live {
	l := live{Access: a.a.view(), Game: a.where(), Update: a.up.view()}
	if l.Access.Status != "ok" {
		l.State = State{Mode: "idle", Bag: -1, Log: []string{}}
		return l
	}
	l.State = a.e.State()
	l.Planters = a.e.PlanterView()
	l.Quests = a.e.QuestView()
	l.Catalog, l.News, l.Trial = a.c.state()
	return l
}

// open готовит вход. Дальше всё решает сервер.
func (a *App) open() error {
	if devOpen && hubAddr == "" {
		a.a = &Access{hub: &Hub{}, v: AccessView{Status: "ok", Me: Me{ID: "0", Name: "Floz", Rank: Rank{true, true, true}}}, again: make(chan struct{}, 1)}
		a.c = newCatalog(a.e, a.a)
		return nil
	}
	h, err := newHub(hubAddr, hubKey)
	if err != nil {
		return err
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	a.a = newAccess(h, filepath.Join(dir, "TabbyMacro", "вход.dat"))
	a.c = newCatalog(a.e, a.a)
	return nil
}

// start показывает остров и начинает следить за входом. Остров появляется после первого входа.
func (a *App) start() {
	if a.a.hub.key == nil {
		a.runIsland()
		return
	}
	var once sync.Once
	a.a.lost = func() { a.e.Stop(); a.e.Wait() }
	a.a.got = func() { once.Do(a.runIsland); a.c.refresh() }
	a.a.news = a.c.hear
	go a.c.run()
	go a.a.run()
	a.u = newUsage(a.e, a.a)
	go a.u.loop()
}

// invite ведёт на сервер в Discord, участникам которого открыт макрос.
const invite = "https://discord.gg/bsscommunity"

func (a *App) beta(post func(string, func([]byte) (any, error))) {
	do := func(path string, f func() error) {
		post(path, func([]byte) (any, error) { return nil, f() })
	}
	do("/api/update", a.up.now)
	do("/api/update/page", a.up.page)
	do("/api/login", a.a.login)
	do("/api/login/cancel", func() error { a.a.cancel(); return nil })
	do("/api/login/again", func() error { a.a.recheck(); return nil })
	do("/api/login/join", func() error { return openBrowser(invite) })
	do("/api/logout", func() error {
		if a.a.hub.http == nil {
			return errNoHub
		}
		a.a.logout()
		return nil
	})
	type ask struct {
		Path   string `json:"path"`
		N      int    `json:"n"`
		Field  string `json:"field"`
		Hive   int    `json:"hive"`
		Works  bool   `json:"works"`
		Stars  int    `json:"stars"`
		Text   string `json:"text"`
		Status string `json:"status"`
	}
	with := func(path string, f func(ask) error) {
		post(path, func(b []byte) (any, error) {
			var q ask
			if json.Unmarshal(b, &q) != nil {
				return nil, errors.New("непонятный запрос")
			}
			return nil, f(q)
		})
	}
	with("/api/catalog/take", func(q ask) error { return a.c.Take(q.Path, q.N) })
	with("/api/catalog/try", func(q ask) error { return a.c.Try(q.Path, q.N) })
	with("/api/catalog/offer", func(q ask) error { return a.c.Offer(q.Field, q.Hive, q.Text) })
	with("/api/catalog/review", func(q ask) error { return a.c.Review(q.Path, q.N, q.Works, q.Stars, q.Text) })
	with("/api/catalog/decide", func(q ask) error { return a.c.Decide(q.Path, q.N, q.Status, q.Text) })
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
