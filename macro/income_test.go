//go:build kit

package main

import (
	"image"
	"testing"
	"time"
)

func TestReadHoney(t *testing.T) {
	for name, want := range map[string]int64{"field": 44268847160253, "hive": 44269013445412} {
		img := load(t, "honey/"+name+".png")
		size := img.Bounds().Size()
		var eye bagEye
		if _, ok := eye.see(img.SubImage(bagStrip(size)).(*image.RGBA), size); !ok {
			t.Fatal("рюкзак не найден")
		}
		got, ok := readHoney(crop(img, honeyBox(eye.rect)))
		if !ok || got != want {
			t.Errorf("%s: прочитано %d %v, нужно %d", name, got, ok, want)
		}
	}
}

func TestIncome(t *testing.T) {
	now := time.Now()
	var i income
	for k, n := range []int64{1e12, 1e12 + 5e8, 9e14, 1e12 + 1e9, 1e12 + 1e9, 9e11, 9e11 + 1e9} {
		i.see(n, now.Add(time.Duration(k)*time.Minute))
	}
	// 9e14 — ошибка чтения, 9e11 — человек потратил мёд
	if i.made != 5e8 {
		t.Errorf("собрано %d", i.made)
	}
}

// Мёд в час считается за целые круги: рюкзак, который ещё не сдан, число не портит, а затянувшийся круг и ошибки чтения учитываются.
func TestIncomeRate(t *testing.T) {
	now := time.Now()
	var i income
	honey := int64(5e12)
	read := func() {
		for range 2 {
			now = now.Add(2 * time.Second)
			i.see(honey, now)
		}
	}
	near := func(what string, want float64) {
		t.Helper()
		if got := float64(i.perHour(now)); got < want*.97 || got > want*1.03 {
			t.Errorf("%s: %.3g вместо %.3g", what, got, want)
		}
	}
	read()
	now = now.Add(30 * time.Second)
	honey += 3e9 // это было в рюкзаке до запуска
	read()
	i.sale(now, false)
	circle := func() {
		now = now.Add(11 * time.Minute)
		if i.rest.IsZero() && i.perHour(now) != 0 {
			t.Error("число раньше первой сдачи")
		}
		honey += 10e9
		now = now.Add(time.Minute)
		i.sale(now, true)
		read() // последний мёд прочитался уже после сдачи
	}
	circle()
	near("после первого круга", 50e9)
	now = now.Add(9 * time.Minute)
	near("посреди второго", 50e9)
	now = now.Add(-9 * time.Minute)
	for range 3 {
		circle()
	}
	near("четыре круга", 50e9)
	was := i.made
	full := honey
	honey = full / 10 // потерялась цифра
	read()
	honey = full * 10 // появилась лишняя
	read()
	honey = full
	read()
	if i.made != was {
		t.Errorf("ошибка чтения добавила %d", i.made-was)
	}
	now = now.Add(48 * time.Minute)
	if got := i.perHour(now); got > 32e9 {
		t.Errorf("час без мёда, а число прежнее: %.3g", float64(got))
	}
}
