//go:build kit

package main

import (
	"testing"
	"time"
)

// Хорошая дорога сдаёт экзамен на все попытки, плохая нет, и экзамен из-за неё не останавливается.
func TestExam(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	if err := takes(t, s, e, func() error { return e.Record("Мимо") }, func(d time.Duration) map[Key]bool {
		m := walk(d)
		m[KeyW] = false
		m[KeyA] = d > 4200*time.Millisecond && d < 6900*time.Millisecond // уходит с поля
		return m
	}); err != nil {
		t.Fatal(err)
	}
	s.bag, s.onField, s.resets = 0, 0, 0
	if err := e.Exam(false); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	st := e.State()
	if st.Error != "" || st.Exam == nil || st.Exam.N != 6 {
		t.Fatalf("%q %+v %v", st.Error, st.Exam, st.Log)
	}
	for _, r := range st.Exam.Rows {
		want := ExamRow{Field: r.Field, Tries: 3, Out: 3, Homes: 3, Back: 3}
		if r.Field == "Мимо" {
			want = ExamRow{Field: r.Field, Tries: 3, Reason: errLost.Error()}
		}
		if r != want {
			t.Errorf("%+v, а надо %+v", r, want)
		}
	}
	if x := e.store.exam(); x == nil || len(x.Rows) != 2 || e.examFor != 0 {
		t.Errorf("не сохранился: %+v", x)
	}
	t.Log(s.now.Sub(e.started), s.resets)
}
