package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// Статус в профиле Discord: «Играет в Tabby Macro», чем макрос занят и сколько мёда собрал. Программа говорит с Discord, который
// открыт на этом же компьютере, через его канал. В интернет сама ничего не шлёт. Нет Discord — ничего не происходит.

const (
	discordApp   = "1585059301897146370" // номер приложения, не секрет: он есть в каждой ссылке для входа
	presenceTick = 5 * time.Second       // чаще Discord не принимает: 5 раз за 20 секунд
	presenceKeep = time.Minute           // Discord могли перезапустить, поэтому и прежний статус иногда повторяется
	presenceWait = 30 * time.Second      // Discord закрыт: когда искать его снова
)

const ( // виды сообщений в канале Discord
	opHello = iota
	opFrame
	opClose
	opPing
	opPong
)

type presenceTimes struct {
	Start int64 `json:"start"`
}

type presenceArt struct {
	Image string `json:"large_image"`
	Text  string `json:"large_text"`
}

// activity — то, что видно в профиле. Имя нужно своё: приложение в Discord общее с ботом и называется как он.
type activity struct {
	Name    string        `json:"name"`
	Type    int           `json:"type"` // 0 — «Играет в»
	Details string        `json:"details"`
	State   string        `json:"state,omitempty"`
	Times   presenceTimes `json:"timestamps"`
	Art     presenceArt   `json:"assets"`
}

// doing — чем макрос занят, словами для друзей человека. Пусто — макрос стоит.
func doing(s State) string {
	switch {
	case s.Mode == "idle":
		return ""
	case s.Mode != "run":
		return "Проверяет дороги"
	case s.Phase == "pause":
		return "На паузе"
	case s.Errand == "planters":
		return "Ухаживает за плантерами"
	case s.Errand == "collect":
		return "Собирает награды"
	case s.Errand == "quests":
		return "Выполняет квесты"
	case s.FieldMax > 0 && s.Field != "":
		return "Фармит " + s.Field
	case s.Honey > 0:
		return "Сдаёт мёд"
	case s.At >= stWall:
		return "Возвращается в улей"
	case s.Field != "":
		return "Идёт на " + s.Field
	}
	return "Готовится к фарму"
}

func presenceOf(s State, start time.Time) *activity {
	what := doing(s)
	if what == "" {
		return nil
	}
	a := &activity{Name: title, Details: tr(what), Times: presenceTimes{start.Unix()},
		Art: presenceArt{"https://cdn.discordapp.com/app-icons/" + discordApp + "/e5977c0ea61e860cb53ef1b5edcc1946.png?size=512", title + " " + version}}
	if s.Mode == "run" && s.Made > 0 {
		a.State = tr("Собрано мёда: " + big(s.Made))
	}
	return a
}

// Presence держит статус. Всё делает один поток, и ответа Discord он ждёт в стороне от макроса.
type Presence struct {
	state func() State
	on    func() bool
	dial  func() (io.ReadWriteCloser, error)
	now   func() time.Time
	note  func(string)

	c     io.ReadWriteCloser
	run   bool
	start time.Time
	last  string // что сейчас в профиле
	sent  time.Time
	retry time.Time
	told  bool // в журнале уже есть, что статус появился
	n     int
}

func newPresence(e *Engine, ok func() bool) *Presence {
	return &Presence{state: e.State, on: func() bool { return ok() && e.Config().Discord }, dial: dialDiscord, now: time.Now, note: e.note}
}

func (p *Presence) loop() {
	for range time.Tick(presenceTick) {
		p.step()
	}
}

func (p *Presence) step() {
	s, now := p.state(), p.now()
	if run := s.Mode != "idle"; run != p.run {
		if p.run = run; run {
			p.start = now
		}
	}
	var a *activity
	if p.on() {
		a = presenceOf(s, p.start)
	}
	if a == nil && p.last == "" || p.c == nil && now.Before(p.retry) {
		return
	}
	b, _ := json.Marshal(a)
	if string(b) == p.last && now.Sub(p.sent) < presenceKeep {
		return
	}
	if p.c == nil && a == nil { // связь пропала, и Discord убрал статус сам
		p.last = ""
		return
	}
	if err := p.show(b); err != nil {
		p.drop()
		p.retry = now.Add(presenceWait)
		return
	}
	p.last, p.sent = string(b), now
	if a == nil {
		p.last = ""
		p.drop() // пока макрос стоит, связь не нужна
	}
}

func (p *Presence) drop() {
	if p.c != nil {
		p.c.Close()
		p.c = nil
	}
}

func (p *Presence) show(what json.RawMessage) error {
	if p.c == nil {
		c, err := p.dial()
		if err != nil {
			return err
		}
		p.c = c
		if _, err := p.ask(opHello, map[string]any{"v": 1, "client_id": discordApp}); err != nil {
			return err
		}
	}
	p.n++
	got, err := p.ask(opFrame, map[string]any{"cmd": "SET_ACTIVITY", "nonce": fmt.Sprint(p.n), "args": map[string]any{"pid": os.Getpid(), "activity": what}})
	if err == nil && !p.told {
		p.told = true
		p.note(fmt.Sprintf("Статус в Discord показан, название: %q", got.Data.Name))
	}
	return err
}

type presenceReply struct {
	Evt  string `json:"evt"`
	Data struct {
		Name    string `json:"name"`
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"data"`
}

// ask шлёт одно сообщение и ждёт ответ: читать и писать в канал Windows одновременно нельзя.
func (p *Presence) ask(op uint32, v any) (r presenceReply, err error) {
	b, err := json.Marshal(v)
	if err != nil {
		return r, err
	}
	if err := putFrame(p.c, op, b); err != nil {
		return r, err
	}
	for {
		op, b, err := takeFrame(p.c)
		switch {
		case err != nil:
			return r, err
		case op == opPing:
			if err := putFrame(p.c, opPong, b); err != nil {
				return r, err
			}
		case op == opClose:
			return r, errors.New("Discord закрыл связь")
		case op == opFrame:
			if err := json.Unmarshal(b, &r); err != nil {
				return r, err
			}
			if r.Evt == "ERROR" {
				if !p.told { // один раз на запуск, иначе журнал заполнится
					p.told = true
					p.note(fmt.Sprintf("Discord не принял статус: %d %s", r.Data.Code, r.Data.Message))
				}
				return r, errors.New("Discord не принял статус")
			}
			return r, nil
		}
	}
}

func putFrame(w io.Writer, op uint32, b []byte) error {
	f := binary.LittleEndian.AppendUint32(nil, op)
	f = binary.LittleEndian.AppendUint32(f, uint32(len(b)))
	_, err := w.Write(append(f, b...))
	return err
}

func takeFrame(r io.Reader) (op uint32, b []byte, err error) {
	var h [8]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return
	}
	n := binary.LittleEndian.Uint32(h[4:])
	if n > 1<<20 {
		return 0, nil, errors.New("слишком длинный ответ Discord")
	}
	b = make([]byte, n)
	_, err = io.ReadFull(r, b)
	return binary.LittleEndian.Uint32(h[:4]), b, err
}
