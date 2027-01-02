//go:build kit

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBasics(t *testing.T) {
	dir, store := t.TempDir(), t.TempDir()
	put := func(path, body string, ago time.Duration) {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-ago)
		os.Chtimes(path, at, at)
	}
	bad := `<roblox><Item><Properties>
<bool name="PerformanceStatsVisible">true</bool><token name="ComputerCameraMovementMode">2</token>
<token name="ComputerMovementMode">2</token><bool name="CameraYInverted">true</bool><bool name="OnScreenProfilerEnabled">true</bool></Properties></Item></roblox>`
	good := `<bool name="PerformanceStatsVisible">false</bool><token name="ComputerCameraMovementMode">1</token><token name="ComputerMovementMode">0</token>`
	if got := basicTroubles(basicSettings(dir, store, filepath.Join(dir, "нет"))); len(got) != 0 {
		t.Error("файла нет, а говорит", got)
	}
	put(filepath.Join(dir, "GlobalBasicSettings_12.xml"), good, time.Hour)
	put(filepath.Join(store, "GlobalBasicSettings_13.xml"), bad, time.Minute)
	put(filepath.Join(dir, "GlobalBasicSettings_13_Studio.xml"), good, 0)
	if got := basicTroubles(basicSettings(dir, store)); len(got) != 5 {
		t.Error("самый новый файл плохой:", got)
	}
	put(filepath.Join(dir, "GlobalBasicSettings_13.xml"), good, 0)
	if got := basicTroubles(basicSettings(dir, store)); len(got) != 0 {
		t.Error("новый файл хороший:", got)
	}
	put(filepath.Join(dir, "GlobalBasicSettings_14.xml"), "\x00 не xml", -time.Minute)
	if got := basicTroubles(basicSettings(dir, store)); len(got) != 0 {
		t.Error("непонятный файл:", got)
	}
}
