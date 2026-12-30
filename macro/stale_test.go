package main

import (
	"os"
	"testing"
)

// Выученное старой версией откладывается один раз, дороги и зоны остаются.
func TestForget(t *testing.T) {
	s := Store{t.TempDir()}
	for _, p := range []string{s.wallsPath(), s.snagsPath(), s.zonesPath()} {
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if found, err := s.forget(); err != nil || !found {
		t.Fatal(found, err)
	}
	for p, want := range map[string]bool{s.wallsPath(): false, s.snagsPath(): false, s.wallsPath() + ".старый": true, s.zonesPath(): true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Error(p, err)
		}
	}
	if err := os.WriteFile(s.wallsPath(), []byte("{}"), 0o644); err != nil { // новое, уже правильное
		t.Fatal(err)
	}
	if found, err := s.forget(); err != nil || found {
		t.Fatal("отложил второй раз", err)
	}
	if _, err := os.Stat(s.wallsPath()); err != nil {
		t.Error(err)
	}
	if found, err := (Store{t.TempDir()}).forget(); err != nil || found { // первый запуск
		t.Error(found, err)
	}
}
