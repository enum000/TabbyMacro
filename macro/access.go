package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Вход. Пока сервер не подтвердит роль в Discord, у программы нет набора (kit.go) и макрос не запускается.

type AccessView struct {
	Status string `json:"status"` // check — проверяю, login — нужно войти, wait — жду браузер, no — не пустили, ok
	Code   string `json:"code"`
	Text   string `json:"text"`
	Off    bool   `json:"off"` // сервера сейчас не видно, работаем по пропуску
	Me     Me     `json:"me"`
}

// saved — что остаётся на диске между запусками. Файл шифрует Windows, на другом компьютере он не откроется.
type saved struct {
	Token, Device, Ticket, Build string
	Kit                          []byte
	Me                           Me
}

type Access struct {
	hub  *Hub
	path string
	now  func() time.Time
	lost func()        // доступ закрыт: остановить макрос
	got  func()        // доступ открыт
	news func(hubNews) // что-то новое в каталоге

	mu    sync.Mutex
	v     AccessView
	keep  saved
	wait  struct{ state, proof string }
	stop  context.CancelFunc // прервать соединение с новостями
	again chan struct{}      // проверить доступ прямо сейчас
}

func newAccess(h *Hub, path string) *Access {
	a := &Access{hub: h, path: path, now: time.Now, lost: func() {}, got: func() {}, news: func(hubNews) {}, v: AccessView{Status: "check"}, again: make(chan struct{}, 1)}
	if b, err := os.ReadFile(path); err == nil {
		if b, err = unprotect(b); err == nil {
			json.Unmarshal(b, &a.keep)
		}
	}
	if a.keep.Device == "" {
		b := make([]byte, 16)
		rand.Read(b)
		a.keep = saved{Device: hex.EncodeToString(b)}
	}
	h.device, h.token = a.keep.Device, a.keep.Token
	return a
}

func (a *Access) view() AccessView { a.mu.Lock(); defer a.mu.Unlock(); return a.v }

func (a *Access) ok() bool { return a.view().Status == "ok" }

func (a *Access) me() Me { return a.view().Me }

// owner: это создатель макроса. Супер-чек есть только у него.
func (a *Access) owner() bool { return a.ok() && a.me().Rank.Owner }

// gate не даёт макросу начать работу без входа.
func (a *Access) gate() error {
	if !a.ok() {
		return errors.New("сначала войди через Discord")
	}
	return nil
}

func (a *Access) write() {
	b, _ := json.Marshal(a.keep)
	if b, err := protect(b); err == nil {
		os.MkdirAll(filepath.Dir(a.path), 0o700)
		if os.WriteFile(a.path+".tmp", b, 0o600) == nil {
			os.Rename(a.path+".tmp", a.path)
		}
	}
}

// show закрывает программу на экране входа.
func (a *Access) show(v AccessView) {
	a.mu.Lock()
	was := a.v.Status
	a.v = v
	stop := a.stop
	a.mu.Unlock()
	if was == "ok" {
		if stop != nil {
			stop()
		}
		a.lost()
		closeKit()
	}
}

// refuse: сервер ответил и не пустил. Ключ и набор больше не нужны.
func (a *Access) refuse(e hubError) {
	a.mu.Lock()
	if e.Code != "version" { // после обновления вход останется прежним
		a.keep = saved{Device: a.keep.Device}
		a.hub.token = ""
		a.write()
	}
	a.mu.Unlock()
	v := AccessView{Status: "no", Code: e.Code, Text: e.Text}
	if e.Code == "login" {
		v = AccessView{Status: "login"}
	}
	a.show(v)
}

// final: после такого ответа ждать нечего, доступа нет.
func final(err error) (hubError, bool) {
	var e hubError
	if errors.As(err, &e) {
		switch e.Code {
		case "login", "norole", "nomember", "version":
			return e, true
		}
	}
	return e, false
}

// enter сверяет доступ с сервером, а без связи открывает программу по пропуску.
func (a *Access) enter() error {
	a.mu.Lock()
	k := a.keep
	a.mu.Unlock()
	if k.Token == "" {
		a.show(AccessView{Status: "login"})
		return nil
	}
	var in struct {
		Me     Me     `json:"me"`
		Ticket string `json:"ticket"`
	}
	err := a.hub.post("enter", nil, &in)
	if err == nil && (k.Build != version || len(k.Kit) == 0) {
		k.Kit = nil
		if err = a.hub.post("kit", nil, &k.Kit); err == nil {
			k.Build = version
		}
	}
	if e, no := final(err); no {
		a.refuse(e)
		return err
	}
	off := err != nil
	if off {
		t, ok := a.hub.open(k.Ticket, a.now())
		if !ok || k.Build != version || len(k.Kit) == 0 {
			a.show(AccessView{Status: "no", Code: "offline", Text: err.Error()})
			return err
		}
		k.Me.Rank = t.Rank
	} else {
		k.Me, k.Ticket = in.Me, in.Ticket
	}
	if theKit.Load() == nil || !a.ok() {
		if e := openKit(k.Kit); e != nil {
			a.mu.Lock()
			a.keep.Kit = nil // скачаем заново
			a.mu.Unlock()
			a.show(AccessView{Status: "no", Code: "offline", Text: e.Error()})
			return e
		}
	}
	a.mu.Lock()
	if a.keep.Token != k.Token { // пока спрашивали, человек вышел
		a.mu.Unlock()
		return nil
	}
	fresh := a.v.Status != "ok"
	a.keep, a.v = k, AccessView{Status: "ok", Off: off, Me: k.Me}
	if !off {
		a.write()
	}
	a.mu.Unlock()
	if fresh {
		a.got()
	}
	return err
}

// run следит за доступом, пока программа открыта.
func (a *Access) run() {
	for wait := 5 * time.Second; ; {
		if a.view().Status != "wait" {
			err := a.enter()
			if err == nil && a.ok() {
				wait = 5 * time.Second
				ctx, stop := context.WithTimeout(context.Background(), 6*time.Hour) // и пропуск за это время обновится
				a.mu.Lock()
				a.stop = stop
				a.mu.Unlock()
				err = a.hub.listen(ctx, func(n hubNews) {
					if n.Kind == "rank" {
						a.enter()
					}
					a.news(n)
				})
				stop()
				if e, no := final(err); no {
					a.refuse(e)
				}
			}
		}
		if a.view().Status != "ok" && a.view().Code != "offline" { // ждём человека, а не сеть
			<-a.again
			wait = 5 * time.Second
			continue
		}
		select {
		case <-a.again:
		case <-time.After(wait):
			wait = min(wait*2, time.Minute)
		}
	}
}

func (a *Access) recheck() {
	select {
	case a.again <- struct{}{}:
	default:
	}
}

// login открывает Discord в браузере человека.
func (a *Access) login() error {
	if a.ok() {
		return nil
	}
	var q struct{ URL, State, Proof string }
	if err := a.hub.post("login/start", map[string]string{"device": a.hub.device}, &q); err != nil {
		return err
	}
	a.mu.Lock()
	a.wait.state, a.wait.proof = q.State, q.Proof
	a.v = AccessView{Status: "wait"}
	a.mu.Unlock()
	return openBrowser(q.URL)
}

// cancel возвращает на экран входа, если человек закрыл браузер.
func (a *Access) cancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.v.Status == "wait" {
		a.wait.state = ""
		a.v = AccessView{Status: "login"}
	}
}

func (a *Access) logout() {
	a.hub.post("logout", nil, nil)
	a.refuse(hubError{Code: "login"})
}

// done — сюда Discord возвращает человека после входа.
func (a *Access) done(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a.mu.Lock()
	state, proof := a.wait.state, a.wait.proof
	ok := state != "" && q.Get("state") == state
	if ok {
		a.wait.state = ""
	}
	a.mu.Unlock()
	say := func(title, text string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Write([]byte(`<!doctype html><html lang="ru"><meta charset="utf-8"><title>Tabby Macro</title><style>body{margin:0;height:100vh;display:grid;place-content:center;justify-items:center;gap:8px;background:#101216;color:#eceef3;font:16px "Segoe UI",sans-serif;text-align:center}h1{font-size:22px;margin:8px 0 0}p{margin:0;color:#a4abbc}</style><img src="/img/app.png" width="64" height="64" alt=""><h1>` + html.EscapeString(tr(title)) + `</h1><p>` + html.EscapeString(tr(text)) + `</p></html>`))
	}
	if !ok {
		say("Этот вход уже не действует", "Вернись в Tabby Macro и нажми «Войти» ещё раз.")
		return
	}
	if q.Get("code") == "" {
		a.show(AccessView{Status: "login"})
		say("Вход отменён", "Вернись в Tabby Macro, если передумаешь.")
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if err := a.hub.post("login/finish", map[string]string{"state": state, "proof": proof, "code": q.Get("code")}, &in); err != nil {
		v := AccessView{Status: "no", Text: err.Error()}
		var e hubError
		if errors.As(err, &e) {
			v.Code = e.Code
		}
		a.show(v)
		say("Войти не получилось", err.Error()+".")
		return
	}
	a.mu.Lock()
	a.keep.Token, a.hub.token = in.Token, in.Token
	a.v = AccessView{Status: "check"}
	a.write()
	a.mu.Unlock()
	a.recheck()
	say("Готово", "Можно закрыть эту вкладку и вернуться в Tabby Macro.")
}
