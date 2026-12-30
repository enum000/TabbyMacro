package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Журнал не растёт без конца, а последние записи не пропадают.
func TestJournalSize(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e := newEngine(newSim(), Store{dir})
	line := strings.Repeat("ш", 50000)
	for range 100 {
		e.note(line)
	}
	e.note("конец")
	now, err := os.Stat(filepath.Join(dir, "журнал.txt"))
	old, err2 := os.Stat(filepath.Join(dir, "журнал старый.txt"))
	if err != nil || err2 != nil || now.Size() > logMost || old.Size() > logMost+200000 {
		t.Fatal(now, old, err, err2)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "журнал.txt")); !strings.HasSuffix(string(b), "конец\n") {
		t.Error("последняя запись пропала")
	}
}
