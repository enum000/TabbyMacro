package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Ту же версию открыли из второй папки, а увидели окно первой: другие поля и другой улей.
func TestFolder(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "Macro", "Данные макроса"), filepath.Join(dir, "Проба", "Данные макроса")
	if err := os.MkdirAll(one, 0o755); err != nil {
		t.Fatal(err)
	}
	if !sameFolder(one, one+string(filepath.Separator)) || sameFolder(one, two) || sameFolder("", two) {
		t.Fatal("папки перепутаны")
	}
	if err := os.MkdirAll(two, 0o755); err != nil {
		t.Fatal(err)
	}
	if sameFolder(one, two) {
		t.Fatal("разные папки приняты за одну")
	}
	a := &App{e: newEngine(newSim(), Store{one})}
	if a.all()["dir"] != one {
		t.Fatal("программа не говорит, из какой она папки", a.all()["dir"])
	}
}

// Поле и улей, выбранные на островке, сразу видны и в меню: оно перечитывает всё, когда меняется Rev.
func TestIslandChoice(t *testing.T) {
	e := newEngine(newSim(), Store{t.TempDir()})
	was := e.State().Rev
	c := e.Config()
	c.Hive = 6
	if err := e.SetConfig(c); err != nil || e.State().Rev == was {
		t.Fatal("меню не узнает про новый улей", err)
	}
	was = e.State().Rev
	if err := e.Choose("Blue Flower"); err != nil || e.State().Rev == was {
		t.Fatal("меню не узнает про новое поле", err)
	}
	was = e.State().Rev
	c = e.Config()
	c.BagFull = 50
	if err := e.SetConfig(c); err != nil || e.State().Rev != was {
		t.Fatal("из-за ползунка меню перечитывать не надо", err)
	}
}
