package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Дорога для плитки есть у каждого рисунка: без неё в меню вместо рисунка была бы одна точка.
func TestPatternShapes(t *testing.T) {
	all := patternShapes()
	for id := range natroPatterns() {
		if n := len(all[id]); n < 4 && id != "stationary" || n%2 != 0 {
			t.Errorf("%s: точек %d", id, n/2)
		}
	}
	if len(all["star"]) < 4 {
		t.Error("у звезды нет дороги")
	}
}

// Системных списков в меню быть не должно: для выбора есть drop.js.
func TestNoSystemLists(t *testing.T) {
	bad := regexp.MustCompile(`<select|'select'|<datalist|'datalist'`)
	for _, mask := range []string{"web/*.js", "web/*.html"} {
		files, _ := filepath.Glob(mask)
		for _, f := range files {
			if b, _ := os.ReadFile(f); bad.Match(b) {
				t.Errorf("%s: системный список, возьми pick или dropButton из drop.js", f)
			}
		}
	}
}
