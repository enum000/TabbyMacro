package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Где лежат данные макроса. До 0.23.2 папка создавалась рядом с программой, и новая версия, открытая из другого места, начинала
// с нуля. Теперь место одно на весь компьютер, а прежняя папка при первом запуске переносится туда копией и остаётся как была.

const dataName = "Данные макроса"

// homeDir — постоянное место данных. Пусто, если Windows его не назвала.
func homeDir() string {
	c, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(c, "TabbyMacro", dataName)
}

// dataPlace решает, где работать: dir — папка данных, from — прежняя папка, которую туда надо перенести.
func dataPlace(exe string) (dir, from string) {
	if v := os.Getenv("FLOZMACRO_DIR"); v != "" {
		return v, ""
	}
	beside := filepath.Join(filepath.Dir(exe), dataName)
	dir = homeDir()
	if dir == "" {
		return beside, ""
	}
	if exists(Store{dir}.cfgPath()) {
		return dir, ""
	}
	return dir, oldData(beside, oldPlaces(exe))
}

// oldPlaces — папки, где люди обычно держат программу.
func oldPlaces(exe string) []string {
	out := []string{filepath.Dir(filepath.Dir(exe)), os.TempDir()} // из архива программа открывается во временной папке
	home, err := os.UserHomeDir()
	if err != nil {
		return out
	}
	for _, base := range []string{home, os.Getenv("OneDrive")} {
		if base != "" {
			for _, n := range []string{"Downloads", "Desktop", "Documents"} {
				out = append(out, filepath.Join(base, n))
			}
		}
	}
	return out
}

const lived = 4 << 10 // журнал такой длины бывает у того, кто уже работал, а не просто открыл программу

// oldData ищет прежнюю папку с настройками. Та, что лежит рядом с программой, важнее всех, если ею пользовались. Из остальных
// берётся последняя, в которой макрос работал, и только потом просто последняя.
func oldData(beside string, places []string) string {
	type found struct {
		dir  string
		used bool
		at   time.Time
	}
	look := func(dir string) (f found, ok bool) {
		s, err := os.Stat(Store{dir}.cfgPath())
		if err != nil {
			return f, false
		}
		f = found{dir: dir, at: s.ModTime()}
		if j, err := os.Stat(filepath.Join(dir, "журнал.txt")); err == nil {
			f.used = j.Size() > lived
			if j.ModTime().After(f.at) {
				f.at = j.ModTime()
			}
		}
		f.used = f.used || exists(filepath.Join(dir, "журнал старый.txt"))
		return f, true
	}
	near, ok := look(beside)
	if ok && near.used {
		return beside
	}
	var all []found
	if ok {
		all = append(all, near)
	}
	end := time.Now().Add(2 * time.Second) // медленный диск не должен держать запуск
	var walk func(dir string, deep int)
	walk = func(dir string, deep int) {
		list, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, d := range list {
			if !d.IsDir() || time.Now().After(end) {
				continue
			}
			if p := filepath.Join(dir, d.Name()); d.Name() == dataName {
				if f, ok := look(p); ok {
					all = append(all, f)
				}
			} else if deep > 1 && !strings.HasPrefix(d.Name(), ".") {
				walk(p, deep-1)
			}
		}
	}
	for _, p := range places {
		walk(p, 3)
	}
	if len(all) == 0 {
		return ""
	}
	return slices.MaxFunc(all, func(a, b found) int {
		if a.used != b.used {
			if a.used {
				return 1
			}
			return -1
		}
		return a.at.Compare(b.at)
	}).dir
}

// heavy — что остаётся в прежней папке: скачанные версии уже не нужны, а снимки для обучения занимают до 1 ГБ.
var heavy = []string{"обновление", "для обучения"}

// moveIn переносит данные копией. Настройки ложатся последними: пока их нет, перенос не закончен и в следующий раз начнётся заново.
func moveIn(from, dir string) error {
	cfg := filepath.Base(Store{dir}.cfgPath())
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if slices.Contains(heavy, rel) {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		if rel == cfg || !d.Type().IsRegular() || strings.HasSuffix(rel, ".tmp") {
			return nil
		}
		return copyOld(p, filepath.Join(dir, rel))
	})
	if err != nil {
		return err
	}
	return copyOld(filepath.Join(from, cfg), filepath.Join(dir, cfg))
}

// copyOld копирует файл вместе со временем: по нему макрос отличает новое от старого.
func copyOld(from, to string) (err error) {
	for range 5 { // антивирус отпускает файл не сразу
		if err = copyFile(from, to); err == nil {
			if s, e := os.Stat(from); e == nil {
				os.Chtimes(to, s.ModTime(), s.ModTime())
			}
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}
