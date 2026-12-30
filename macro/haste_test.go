//go:build kit

package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"
)

// Снимки ряда значков из игры, в начале имени уровень Haste.
func TestReadHaste(t *testing.T) {
	files, _ := filepath.Glob("testdata/haste/*.png")
	if len(files) < 8 {
		t.Fatal("нет снимков")
	}
	for _, f := range files {
		want := int(filepath.Base(f)[0] - '0')
		if got := readHaste(load(t, "haste/"+filepath.Base(f))); got != want {
			t.Errorf("%s: %d", f, got)
		}
	}
}

func TestFlights(t *testing.T) {
	ev := func(ms int, k Key, d bool) Event { return Event{ms, k, d} }
	// пушка, глайдер, полёт вбок, глайдер сложен прыжком
	pine := []Event{ev(400, KeyD, true), ev(2000, KeyD, false), ev(2397, KeyE, true), ev(2489, KeyE, false), ev(3563, KeySpace, true), ev(3660, KeySpace, false),
		ev(3766, KeySpace, true), ev(3845, KeySpace, false), ev(3900, KeyD, true), ev(6217, KeyD, false), ev(6273, KeyS, true), ev(7725, KeyS, false),
		ev(10095, KeySpace, true), ev(10189, KeySpace, false), ev(11526, KeyW, true), ev(12002, KeyW, false)}
	for ms, want := range map[float64]bool{1000: false, 3000: true, 5000: true, 7000: true, 11600: false} {
		if flying(flights(pine), ms) != want {
			t.Errorf("%.0f: %v", ms, flights(pine))
		}
	}
	walk := []Event{ev(0, KeyW, true), ev(500, KeySpace, true), ev(600, KeySpace, false), ev(3000, KeyW, false)}
	if len(flights(walk)) != 0 {
		t.Error("простой прыжок принят за полёт", flights(walk))
	}
	list := []Pace{{Ms: 0}, {Ms: 500, Haste: 5}, {Ms: 900, Haste: 5, Speed: 44.8}}
	if paceAt(list, 700, 30) != 45 || paceAt(list, 950, 30) != 44.8 || paceAt(nil, 700, 30) != 30 {
		t.Error("скорость записи")
	}
}

// То, как значок рисует симуляция, читается так же, как в игре.
func TestDrawnHaste(t *testing.T) {
	for n := 1; n <= 10; n++ {
		img := image.NewRGBA(hasteArea(image.Pt(1280, 720)))
		drawHaste(img, n)
		if got := readHaste(img); got != n {
			t.Errorf("%d прочиталось как %d", n, got)
		}
	}
}

// Домой со Stump персонаж летит из жёлтой пушки без глайдера: приземлился, и дальше скорость снова считается.
func TestShotWithoutGlider(t *testing.T) {
	b, err := os.ReadFile("testdata/drawn/1798405779539.json")
	if err != nil {
		t.Fatal(err)
	}
	var r Route
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	air := flights(r.Events)
	if len(air) != 1 || air[0].from != 26673 || air[0].to != 29031 {
		t.Fatalf("полёт из пушки без глайдера: %v", air)
	}
	if flying(air, 30500) {
		t.Error("после приземления всё ещё летит")
	}
	glide := []Event{{0, KeyE, true}, {90, KeyE, false}, {1800, KeyD, true}, {2600, KeySpace, true}, {2650, KeySpace, false}, {2800, KeySpace, true}, {2850, KeySpace, false}, {6000, KeyD, false}, {9000, KeyW, true}}
	if air = flights(glide); len(air) != 1 || air[0].to != 9000 {
		t.Errorf("повернул раньше, чем раскрыл глайдер: %v", air)
	}
}
