package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Настройки прежней версии: очередь и минуты остаются, рисунки новые, прежний файл и записанные дороги целы.
func TestSettle16(t *testing.T) {
	dir := t.TempDir()
	s := Store{dir}
	os.MkdirAll(s.routeDir(), 0o755)
	road := filepath.Join(s.routeDir(), "77.json")
	os.WriteFile(road, []byte(`{"id":"77","name":"Rose","events":[]}`), 0o644)
	was := []byte(`{"hive":4,"field":"Rose","many":true,"routes":["77","55"],"pattern":"smart","size":3,"speed":33,"perField":{"Rose":{"pattern":"snake","size":2,"min":7}}}`)
	os.WriteFile(s.cfgPath(), was, 0o644)
	if !settle16(dir, "") {
		t.Fatal("не перевёл")
	}
	var c Config
	b, _ := os.ReadFile(s.cfgPath())
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.Hive != 4 || c.Speed != 33 || !c.Many || len(c.Routes) != 1 || c.Pattern != "natro" || c.Size != 0 || c.PerField["Rose"] != (FieldSet{Min: 7}) {
		t.Fatalf("%+v", c)
	}
	if r, err := s.route(c.Routes[0]); err != nil || r.Name != "Rose" {
		t.Fatal(r, err)
	}
	if now, _ := os.ReadFile(oldCfgPath(dir)); string(now) != string(was) {
		t.Fatal("прежние настройки не сохранились")
	}
	if !exists(road) || settle16(dir, "") {
		t.Fatal("второй раз переводить нельзя")
	}
}

// Пробная сборка новее: улей и поле берутся из неё.
func TestSettle16Trial(t *testing.T) {
	dir, trial := t.TempDir(), t.TempDir()
	os.WriteFile(Store{dir}.cfgPath(), []byte(`{"hive":5,"field":"Pumpkin"}`), 0o644)
	os.WriteFile(Store{trial}.cfgPath(), []byte(`{"hive":6,"field":"Pepper","pattern":"natro","routes":["9013"]}`), 0o644)
	os.Chtimes(Store{dir}.cfgPath(), time.Unix(1e9, 0), time.Unix(1e9, 0))
	if !settle16(dir, trial) || settle16(dir, trial) {
		t.Fatal("не перевёл")
	}
	var c Config
	readJSON(Store{dir}.cfgPath(), &c)
	if c.Hive != 6 || c.Field != "Pepper" || !c.Built {
		t.Fatalf("%+v", c)
	}
}

func TestNatroSwap(t *testing.T) {
	e := &Engine{natroMiss: map[string]int{"Stump": 2, "Rose": 3, "Sunflower": 5}}
	for field, want := range map[string]bool{"Stump": false, "Rose": true, "Sunflower": false, "Clover": false} {
		if e.natroSwap(Config{}, field) != want {
			t.Error(field)
		}
	}
}
