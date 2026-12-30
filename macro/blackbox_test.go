//go:build kit

package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type boxSim struct{ *sim }

func (b boxSim) Thumb(w int) (*image.RGBA, error) {
	return image.NewRGBA(image.Rect(0, 0, w, w/2)), nil
}

func TestBlackBox(t *testing.T) {
	s := newSim()
	e := newEngine(boxSim{s}, Store{t.TempDir()})
	e.box.on, e.box.dir = true, filepath.Join(e.store.dir, "чёрный ящик")
	s.x, s.z = 5000, 5000
	e.pace()
	r := &Route{ID: "7", Name: "Сосны", Ms: 60000, Events: []Event{{100, KeyW, true}, {59000, KeyW, false}}, Back: true}
	n := 0
	s.spy = func() { n++ }
	if err := e.play(r); err != nil {
		t.Fatal(err)
	}
	for range 60 {
		e.snapSmall(boxSim{s})
		s.Sleep(boxEvery)
	}
	e.press(KeyW, true)
	for range 3 { // об одном и том же пишется один раз
		e.spill("пришёл не в тот угол")
	}
	e.box.busy.Wait()
	files, _ := filepath.Glob(e.box.dir + "/*")
	if len(files) != 1 || !strings.HasSuffix(files[0], "пришёл не в тот угол.zip") {
		t.Fatal(files)
	}
	z, err := zip.OpenReader(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	shots, text, road := 0, false, ""
	for _, f := range z.File {
		w, _ := f.Open()
		switch {
		case strings.HasPrefix(f.Name, "0"):
			shots++
		case f.Name == "что было.txt":
			b := make([]byte, 1<<16)
			k, _ := w.Read(b)
			text = strings.Contains(string(b[:k]), "нажал w")
		case f.Name == "данные.json":
			var v struct{ Road *Route }
			if err := json.NewDecoder(w).Decode(&v); err != nil {
				t.Fatal(err)
			}
			road = v.Road.ID
		}
	}
	if shots < 38 || shots > 42 || !text || road != "7" {
		t.Fatal(shots, text, road)
	}
}

// Место на диске ограничено, а чужие файлы в папке остаются.
func TestBoxTidy(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, size int) { os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o644) }
	put("моё.zip", 1)
	for i := range 20 {
		put(time.Unix(int64(1e9+i*60), 0).Format("2006-01-02 15-04-05 ")+fmt.Sprint(i)+".zip", 4<<20)
	}
	tidyFiles(dir, boxFiles, boxBytes)
	left, _ := filepath.Glob(dir + "/*")
	if len(left) != 8 { // семь по 4 МБ и чужой
		t.Fatal(len(left), left)
	}
}
