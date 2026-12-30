//go:build kit

package main

import (
	"errors"
	"testing"
	"time"
)

func newTestUsage() (u *Usage, s *State, now *time.Time, got *[]usageAsk, fail *error) {
	s, now, got, fail = &State{Mode: "idle"}, new(time.Time), &[]usageAsk{}, new(error)
	*now = time.Unix(1_800_000_000, 0)
	u = &Usage{state: func() State { return *s }, ok: func() bool { return true }, now: func() time.Time { return *now }}
	u.post = func(_ string, v, _ any) error { *got = append(*got, v.(usageAsk)); return *fail }
	return
}

// Время, мёд и круги делятся по заходам на поля, а сбои доходят один раз.
func TestUsage(t *testing.T) {
	u, s, now, got, fail := newTestUsage()
	wait := func(sec int) {
		for range sec / 5 {
			*now = now.Add(usageTick)
			u.step()
		}
	}
	wait(600)
	if len(*got) != 0 {
		t.Fatal("макрос стоит, а программа что-то шлёт")
	}
	s.Mode, s.Field = "run", "Rose" // идёт на поле
	wait(35)
	s.FieldMax = 600
	wait(100)
	s.Made = 700
	s.Phase = "pause"
	wait(50)
	s.Phase = "macro"
	s.FieldMax, s.Cycles = 0, 1
	wait(30) // сдаёт
	s.Made = 1000
	s.Field, s.FieldMax = "Pine Tree", 600
	*fail = errNoLink
	u.oops(Trouble{Field: "Rose", Code: "death"})
	u.oops(Trouble{Field: "Rose", Code: "death"}) // его же заметила другая проверка
	wait(200)
	n := len(*got)
	*fail = nil
	wait(200)
	all, seen := []usageVisit{}, map[string]bool{}
	fails := 0
	for _, q := range (*got)[n-1:] { // первая из них не дошла и повторилась под тем же именем
		if !seen[q.Batch] {
			seen[q.Batch] = true
			all = append(all, q.Visits...)
			fails += len(q.Fails)
		}
	}
	last := (*got)[len(*got)-1]
	if fails != 1 || len(all) != 1 || all[0].Field != "Rose" && all[0].Field != "" || last.Open == nil || last.Open.Field != "Pine Tree" || !last.Run {
		t.Fatalf("сбоев %d, заходы %+v, сейчас %+v", fails, all, last)
	}
	s.Mode = "idle"
	wait(5)
	end := (*got)[len(*got)-1]
	if end.Run || end.Open != nil || len(end.Visits) != 1 || end.Visits[0].Farm < 380 || end.Visits[0].Farm > 400 {
		t.Fatalf("%+v", end)
	}
	var honey int64
	keys := map[int64]usageVisit{}
	for _, q := range *got {
		for _, v := range q.Visits {
			keys[v.Key] = v
		}
	}
	for _, v := range keys {
		honey += v.Honey
		if v.Field == "Rose" && (v.Farm < 95 || v.Farm > 105 || v.Sec < 125 || v.Sec > 135 || v.Cycles != 1) {
			t.Errorf("заход на Rose: %+v", v)
		}
	}
	if honey != 1000 || len(keys) != 3 {
		t.Errorf("мёда %d, заходов %d", honey, len(keys))
	}
	n = len(*got)
	wait(600)
	if len(*got) != n {
		t.Error("макрос стоит, а программа что-то шлёт")
	}
}

func TestUsageHides(t *testing.T) {
	u, _, _, _, _ := newTestUsage()
	u.oops(Trouble{Code: "stop", Text: `не записал файл C:\Users\Имя Фамилия\x.json: нет места`})
	if s := u.fails[0].Text; s != "не записал файл" {
		t.Error(s)
	}
	(*Usage)(nil).last() // у сборки создателя статистики нет
}

// Сбой во время работы доходит до статистики, а при проверке дороги нет.
func TestMishap(t *testing.T) {
	e, n := newEngine(newSim(), Store{t.TempDir()}), 0
	e.oops = func(Trouble) { n++ }
	e.mishap("stuck", true, "")
	e.set(func(s *State) { s.Mode = "run" })
	e.mishap("stuck", true, "")
	if n != 1 {
		t.Error(n)
	}
	e.gate = func() error { return errors.New("закрыто") }
}

// Сбой говорит, что макрос делал и на каком экране, а пути к файлам в него не попадают.
func TestMishapSteps(t *testing.T) {
	e := newEngine(newSim(), Store{t.TempDir()})
	var got []Trouble
	e.oops = func(x Trouble) { got = append(got, x) }
	e.mishap("errand", false, "до запуска не считается")
	e.set(func(s *State) { s.Mode, s.Field, s.Errand = "run", "Rose", "planters" })
	e.say("Первое")
	e.say("Иду собирать %s на %s", "Candy", "Rose")
	e.say(`Не записал C:\Users\Кто-то\файл`)
	e.mishap("errand", false, "Плантеры: не нашёл")
	if len(got) != 1 {
		t.Fatal(got)
	}
	x := got[0]
	if x.Field != "Rose" || x.Text != "Плантеры: не нашёл" || x.Step != "planters; Иду собирать Candy на Rose; Не записал" || x.Win == "" {
		t.Errorf("%+v", x)
	}
}
