package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// oldFolder делает прежнюю папку данных: с журналом длины log, последний раз открытую ago назад.
func oldFolder(t *testing.T, dir string, hive, log int, ago time.Duration) {
	t.Helper()
	c := defaults()
	c.Hive = hive
	os.MkdirAll(dir, 0o755)
	if err := save(Store{dir}.cfgPath(), c); err != nil {
		t.Fatal(err)
	}
	j := filepath.Join(dir, "журнал.txt")
	os.WriteFile(j, []byte(strings.Repeat("x", log)), 0o644)
	at := time.Now().Add(-ago)
	os.Chtimes(j, at, at)
	os.Chtimes(Store{dir}.cfgPath(), at, at)
}

func placeHome(t *testing.T) (work string) {
	work = t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, filepath.Join(work, "дом"))
	}
	for _, k := range []string{"XDG_CACHE_HOME", "LOCALAPPDATA"} {
		t.Setenv(k, filepath.Join(work, "данные"))
	}
	for _, k := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(k, filepath.Join(work, "temp"))
	}
	t.Setenv("OneDrive", "")
	t.Setenv("FLOZMACRO_DIR", "")
	return work
}

// TestDataPlace: новая версия находит прежние данные, откуда бы её ни открыли, а вторая работает уже в постоянной папке.
func TestDataPlace(t *testing.T) {
	work := placeHome(t)
	down := filepath.Join(work, "дом", "Downloads")
	exe := filepath.Join(work, "temp", "Temp1_архив", "TabbyMacro.exe")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	if dir, from := dataPlace(exe); from != "" || dir != homeDir() {
		t.Fatal("нашёл данные там, где их нет:", dir, from)
	}
	main := filepath.Join(down, dataName)
	oldFolder(t, main, 4, 200<<10, time.Hour)
	oldFolder(t, filepath.Join(down, "Macro", "Релиз 0.23.0", dataName), 2, 200<<10, 5*time.Hour)
	oldFolder(t, filepath.Join(down, "Macro", "Релиз 0.23.1", dataName), 1, 100, time.Minute) // только открыли
	dir, from := dataPlace(exe)
	if from != main {
		t.Fatal("взял не ту папку:", from)
	}
	beside := filepath.Join(down, "Macro", "Релиз 0.23.0")
	if _, from := dataPlace(filepath.Join(beside, "TabbyMacro.exe")); from != filepath.Join(beside, dataName) {
		t.Fatal("после обновления взял не свою папку:", from)
	}
	// пользовались только что открытой: другой нет
	lone := filepath.Join(work, "один", dataName)
	oldFolder(t, lone, 3, 10, 0)
	if got := oldData(lone, nil); got != lone {
		t.Fatal("новичок потерял настройки:", got)
	}

	for _, f := range []string{"плантеры.json", "чёрный ящик/a.zip", "память/x.bin", "обновление/новая.exe", "для обучения/1.png"} {
		os.MkdirAll(filepath.Dir(filepath.Join(main, f)), 0o755)
		os.WriteFile(filepath.Join(main, f), []byte(f), 0o644)
	}
	// перенос оборвался: настроек на новом месте ещё нет, значит начнётся заново
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "плантеры.json"), []byte("обрывок"), 0o644)
	if _, again := dataPlace(exe); again != main {
		t.Fatal("оборванный перенос принял за готовый:", again)
	}
	if err := moveIn(main, dir); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]bool{"плантеры.json": true, "чёрный ящик/a.zip": true, "память/x.bin": true, "обновление/новая.exe": false, "для обучения/1.png": false} {
		b, _ := os.ReadFile(filepath.Join(dir, f))
		if (string(b) == f) != want {
			t.Errorf("%s: %q", f, b)
		}
		if !exists(filepath.Join(main, f)) {
			t.Error("из прежней папки пропало:", f)
		}
	}
	if (Store{dir}).config().Hive != 4 {
		t.Error("настройки не те")
	}
	a, _ := os.Stat(Store{dir}.cfgPath())
	b, _ := os.Stat(Store{main}.cfgPath())
	if !a.ModTime().Equal(b.ModTime()) {
		t.Error("время файла потерялось")
	}
	if d, from := dataPlace(filepath.Join(beside, "TabbyMacro.exe")); from != "" || d != dir {
		t.Fatal("переносит второй раз поверх новых настроек:", d, from)
	}
}

// Не вышло перенести: настройки не должны появиться на новом месте, иначе прежние больше не возьмутся.
func TestMoveBroken(t *testing.T) {
	work := placeHome(t)
	from := filepath.Join(work, "старая", dataName)
	oldFolder(t, from, 5, 9000, 0)
	os.WriteFile(filepath.Join(from, "плантеры.json"), []byte("{}"), 0o644)
	dir := homeDir()
	os.MkdirAll(filepath.Join(dir, "плантеры.json", "мешает"), 0o755)
	if moveIn(from, dir) == nil || exists(Store{dir}.cfgPath()) {
		t.Fatal("неудачный перенос принят за готовый")
	}
}

// Данные и программа на разных дисках: переименовать нельзя, обновление всё равно должно встать.
func TestReplaceDisks(t *testing.T) {
	other, err := os.MkdirTemp("/dev/shm", "диск")
	if err != nil {
		t.Skip("второго диска нет")
	}
	defer os.RemoveAll(other)
	from, to := filepath.Join(t.TempDir(), "новая.exe"), filepath.Join(other, "TabbyMacro.exe")
	os.WriteFile(from, []byte("новая"), 0o644)
	os.WriteFile(to, []byte("старая"), 0o755)
	if err := replace(from, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != "новая" || exists(from) {
		t.Fatal("файл не поменялся")
	}
}
