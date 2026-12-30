package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Дорога уходит в каталог вместе со стенками, которые макрос на ней выучил. Файл упоров настоящий, после первого круга
// Pine Tree в игре: на красной стенке у Rose макрос тогда стоял и думал.
func TestTeach(t *testing.T) {
	oldRoads(t)
	s := Store{t.TempDir()}
	for from, to := range map[string]string{"testdata/teach/упоры.json": "упоры.json", "testdata/roads/1798315281435.json": "маршруты/1798315281435.json"} {
		b, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(s.dir, to)), 0o755)
		if err := os.WriteFile(filepath.Join(s.dir, to), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.route("1798315281435")
	if err != nil {
		t.Fatal(err)
	}
	if r.Watched || len(r.Walls) > 0 {
		t.Fatal("в записи стенок быть не должно", r.Walls)
	}
	s.teach(r)
	if !r.Watched || !r.PartSeen || !slices.Equal(r.Walls, []Wall{{4, 18476}, {16, 33993}}) || !slices.Equal(r.PartWalls, []Wall{{0, 1873}}) {
		t.Fatal(r.Watched, r.PartSeen, r.Walls, r.PartWalls)
	}
	if again, err := s.route("1798315281435"); err != nil || again.Watched {
		t.Fatal("сама запись меняться не должна", err)
	}
	other := *r
	other.ID, other.Watched, other.Walls = "5", false, nil // о других дорогах ничего не известно
	if s.teach(&other); other.Watched || len(other.Walls) > 0 {
		t.Fatal(other.Walls)
	}
}
