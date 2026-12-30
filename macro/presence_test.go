//go:build kit

package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

type shownActivity struct {
	Cmd  string `json:"cmd"`
	ID   string `json:"client_id"`
	Args struct {
		Pid      int       `json:"pid"`
		Activity *activity `json:"activity"`
	} `json:"args"`
}

// fakePresence отвечает как Discord: на приветствие, на пинг посреди разговора и на каждый статус.
func fakePresence(c net.Conn, got chan<- shownActivity, evt string) {
	for {
		op, b, err := takeFrame(c)
		if err != nil {
			return
		}
		var v shownActivity
		json.Unmarshal(b, &v)
		if op == opHello {
			putFrame(c, opFrame, []byte(`{"cmd":"DISPATCH","evt":"READY","data":{}}`))
			continue
		}
		got <- v
		putFrame(c, opPing, []byte(`{}`))
		if op, _, _ := takeFrame(c); op != opPong {
			return
		}
		putFrame(c, opFrame, []byte(`{"cmd":"SET_ACTIVITY","evt":`+evt+`,"data":{"name":"Tabby Macro"}}`))
	}
}

func TestPresence(t *testing.T) {
	s, now, on, dials, open := State{Mode: "idle"}, time.Unix(1_800_000_000, 0), true, 0, true
	got := make(chan shownActivity, 20)
	var srv net.Conn
	p := &Presence{state: func() State { return s }, on: func() bool { return on }, now: func() time.Time { return now }, note: func(string) {}}
	p.dial = func() (io.ReadWriteCloser, error) {
		if dials++; !open {
			return nil, errors.New("закрыт")
		}
		a, b := net.Pipe()
		srv = b
		go fakePresence(b, got, "null")
		return a, nil
	}
	step := func(d time.Duration) *shownActivity {
		t.Helper()
		now = now.Add(d)
		p.step()
		select {
		case v := <-got:
			return &v
		default:
			return nil
		}
	}
	if step(5*time.Second) != nil || dials != 0 {
		t.Fatal("макрос стоит, а программа ищет Discord")
	}
	s.Mode, s.Field, s.FieldMax = "run", "Pine Tree", 600
	v := step(5 * time.Second)
	from := now.Unix()
	if v == nil || v.Args.Activity == nil || v.Args.Pid == 0 || v.Args.Activity.Name != "Tabby Macro" || v.Args.Activity.Details != "Фармит Pine Tree" || v.Args.Activity.State != "" || v.Args.Activity.Times.Start != from {
		t.Fatalf("на поле: %+v", v)
	}
	if step(5*time.Second) != nil {
		t.Fatal("ничего не изменилось, а статус отправлен снова")
	}
	s.Made = 1_200_000_000
	if v = step(5 * time.Second); v == nil || v.Args.Activity.State != "Собрано мёда: 1,2 млрд" || v.Args.Activity.Times.Start != from {
		t.Fatalf("мёд: %+v", v)
	}
	if step(presenceKeep) == nil {
		t.Fatal("статус не повторился")
	}
	srv.Close() // Discord перезапустили
	step(presenceKeep)
	if v = step(presenceWait); v == nil || v.Args.Activity == nil {
		t.Fatal("после перезапуска Discord статус не вернулся")
	}
	on = false // выключили в настройках
	if v = step(5 * time.Second); v == nil || v.Args.Activity != nil {
		t.Fatalf("статус не убран: %+v", v)
	}
	n := dials
	if step(presenceKeep) != nil || dials != n {
		t.Fatal("выключен, а с Discord говорит")
	}
	on, open = true, false
	for range 12 { // минута без Discord
		step(5 * time.Second)
	}
	if dials-n > 3 {
		t.Fatalf("Discord закрыт, а искали его %d раз", dials-n)
	}
	open = true
	step(presenceWait)
	s = State{Mode: "idle"}
	if v = step(5 * time.Second); v == nil || v.Args.Activity != nil || p.c != nil {
		t.Fatalf("после остановки статус остался: %+v", v)
	}
}

// Отказ Discord не ломает работу и не повторяется каждые пять секунд.
func TestPresenceRefused(t *testing.T) {
	now, notes := time.Unix(1_800_000_000, 0), 0
	got := make(chan shownActivity, 20)
	p := &Presence{state: func() State { return State{Mode: "run"} }, on: func() bool { return true }, now: func() time.Time { return now }, note: func(string) { notes++ }}
	p.dial = func() (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		go fakePresence(b, got, `"ERROR"`)
		return a, nil
	}
	for range 13 {
		p.step()
		now = now.Add(5 * time.Second)
	}
	if len(got) != 3 || notes != 1 {
		t.Fatalf("за минуту попыток %d, записей в журнале %d", len(got), notes)
	}
}

func TestDoing(t *testing.T) {
	english.Store(true)
	defer english.Store(false)
	for _, c := range []struct {
		s  State
		en string
	}{
		{State{Mode: "run", Field: "Rose", FieldMax: 60}, "Farming Rose"},
		{State{Mode: "run", Field: "Rose", FieldMax: 60, Phase: "pause"}, "Paused"},
		{State{Mode: "run", Field: "Rose", At: stField}, "Heading to Rose"},
		{State{Mode: "run", Field: "Rose", At: stHome}, "Returning to the hive"},
		{State{Mode: "run", Field: "Rose", At: stHome, Honey: 9}, "Converting honey"},
		{State{Mode: "run", Errand: "planters", Field: "Rose"}, "Tending planters"},
		{State{Mode: "run", Errand: "collect"}, "Collecting rewards"},
		{State{Mode: "run", Errand: "quests"}, "Doing quests"},
		{State{Mode: "run"}, "Getting ready to farm"},
		{State{Mode: "try"}, "Testing paths"},
	} {
		if a := presenceOf(c.s, time.Unix(1, 0)); a == nil || a.Details != c.en {
			t.Errorf("%+v: %+v, нужно %q", c.s, a, c.en)
		}
	}
	if a := presenceOf(State{Mode: "run", Made: 214_600_000_000}, time.Unix(1, 0)); a.State != "Honey made: 214.6B" {
		t.Error(a.State)
	}
}
