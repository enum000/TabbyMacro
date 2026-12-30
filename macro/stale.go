package main

import (
	"os"
	"path/filepath"
	"slices"
)

// learnRev растёт, когда выясняется, что прежние версии запоминали неправильно.
// 1: до 0.15.23 ходьба по полу без рисунка принималась за стояние, и упоры с застреваниями писались там, где их нет.
const learnRev = 1

func (s Store) learnPath() string { return filepath.Join(s.dir, "выучено.json") }

// forget один раз откладывает выученное прежними версиями: дороги изучатся заново с первого прохода.
// Записи дорог, память о местах и зоны остаются. Отвечает, было ли что отложить.
func (s Store) forget() (bool, error) {
	var was struct {
		Rev int `json:"rev"`
	}
	readJSON(s.learnPath(), &was)
	if was.Rev >= learnRev {
		return false, nil
	}
	found := false
	for _, p := range []string{s.wallsPath(), s.snagsPath(), s.mendsPath(), s.slidesPath()} {
		switch err := os.Rename(p, p+".старый"); {
		case err == nil:
			found = true
		case !os.IsNotExist(err):
			return found, err
		}
	}
	was.Rev = learnRev
	return found, save(s.learnPath(), was)
}

// again: такая же зона здесь уже есть.
func (b *zoneBook) again(z Zone) bool {
	list, _ := b.list()
	return slices.ContainsFunc(list, func(o Zone) bool {
		return o.X0 <= z.X0 && o.Y0 <= z.Y0 && o.X1 >= z.X1 && o.Y1 >= z.Y1
	})
}
