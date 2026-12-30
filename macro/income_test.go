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
