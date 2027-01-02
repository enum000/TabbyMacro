package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Некоторые настройки самого Roblox мешают макросу: статистика закрывает верх экрана, а в другом режиме камера поворачивается сама.
// Файл с настройками макрос только читает. Если его нет или в нём что-то незнакомое, макрос молчит.

// basicSettings — настройки Roblox из файла, который записан последним: старые версии оставляют свои файлы рядом.
func basicSettings(folders ...string) map[string]string {
	best, last := "", time.Time{}
	for _, dir := range folders {
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			name := strings.ToLower(f.Name())
			if !strings.HasPrefix(name, "globalbasicsettings_") || !strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, "_studio.xml") {
				continue
			}
			if info, err := f.Info(); err == nil && info.Size() < 4<<20 && info.ModTime().After(last) {
				best, last = filepath.Join(dir, f.Name()), info.ModTime()
			}
		}
	}
	if best == "" {
		return nil
	}
	text, err := os.ReadFile(best)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, m := range basicLine.FindAllSubmatch(text, -1) {
		out[string(m[1])] = strings.ToLower(strings.TrimSpace(string(m[2])))
	}
	return out
}

var basicLine = regexp.MustCompile(`<\w+ name="(\w+)">([^<]*)</`)

// basicFolders — где Roblox хранит эти настройки. У версии из магазина Windows своя папка.
func basicFolders() []string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return nil
	}
	out := []string{filepath.Join(local, "Roblox")}
	packs, _ := os.ReadDir(filepath.Join(local, "Packages"))
	for _, p := range packs {
		if strings.HasPrefix(strings.ToUpper(p.Name()), "ROBLOXCORPORATION.ROBLOX_") {
			out = append(out, filepath.Join(local, "Packages", p.Name(), "LocalState"))
		}
	}
	return out
}

// basicTroubles: что в этих настройках мешает, словами для человека.
func basicTroubles(s map[string]string) (out []string) {
	if s["PerformanceStatsVisible"] == "true" {
		out = append(out, "В Roblox включена статистика производительности, она закрывает верх экрана. Выключи её: Ctrl+Alt+F7")
	}
	if s["OnScreenProfilerEnabled"] == "true" {
		out = append(out, "В Roblox включён Micro Profiler, он закрывает часть экрана. Выключи его в настройках Roblox")
	}
	switch s["ComputerCameraMovementMode"] {
	case "2", "3", "4":
		out = append(out, "В настройках Roblox камера не Classic и может поворачиваться сама. Поставь Camera Mode: Classic")
	}
	if s["ComputerMovementMode"] == "2" {
		out = append(out, "В настройках Roblox ходьба мышкой. Поставь Movement Mode: Keyboard")
	}
	if s["CameraYInverted"] == "true" {
		out = append(out, "В настройках Roblox камера наклоняется наоборот. Выключи Camera Inverted")
	}
	return
}

// checkBasics предупреждает о таких настройках в начале работы. Запуску это не мешает: вдруг человек уже всё поменял, а файл старый.
func (e *Engine) checkBasics() {
	e.basics = basicTroubles(basicSettings(basicFolders()...))
	for _, t := range e.basics {
		e.say("%s", t)
	}
}
