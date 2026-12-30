package main

import (
	"os"
	"runtime/pprof"
	"testing"
	"time"
)

// Сколько ест программа, когда макрос стоит и когда фармит. Нужно окно с заголовком Roblox: LOAD=папка для профилей.
func TestLoad(t *testing.T) {
	dir := os.Getenv("LOAD")
	if dir == "" {
		t.Skip()
	}
	a := &App{e: newEngine(newGame(), Store{t.TempDir()})}
	if os.Getenv("LOAD_EYES") == "" {
		os.WriteFile(a.e.store.dir+"/окошко.json", []byte(`{"open":false,"x":1,"y":0.13}`), 0o644)
	}
	if os.Getenv("LOAD_TOKENS") == "" {
		os.WriteFile(a.e.store.dir+"/окошко токенов.json", []byte(`{"open":false,"x":0.2,"y":0.55,"w":420}`), 0o644)
	}
	_, g, _ := realGame(a.e.g)
	a.e.finder = theTokens.find
	if os.Getenv("LOAD_LEARN") != "" { // собирает и снимки для обучения
		a.e.samples.on, a.e.samples.dir = true, t.TempDir()
		a.e.box.on, a.e.box.dir = true, t.TempDir()
		go a.e.study()
	}
	a.runIsland()
	g.Focus()
	part := func(name string, d time.Duration) {
		time.Sleep(2 * time.Second)
		f, _ := os.Create(dir + "/" + name + ".prof")
		pprof.StartCPUProfile(f)
		c0, s0, p0, t0 := cpuSpent(), g.shots.Load(), g.dots.Load(), time.Now()
		time.Sleep(d)
		sec := time.Since(t0).Seconds()
		c, s, p := cpuSpent()-c0, g.shots.Load()-s0, g.dots.Load()-p0
		pprof.StopCPUProfile()
		f.Close()
		t.Logf("%s: процессор %.1f%% ядра, снимков %.1f в секунду, точек %.1f млн в секунду", name, 100*c.Seconds()/sec, float64(s)/sec, float64(p)/1e6/sec)
	}
	part("стоит", 8*time.Second)
	cfg := a.e.Config()
	cfg.Tokens = os.Getenv("LOAD_NET") != ""
	a.e.begin("run", func() error { return a.e.farm(cfg, "Pine Tree") })
	part("фармит", 12*time.Second)
	t.Log(a.e.State().Mode, a.e.State().Text, a.e.State().Error)
	a.e.Stop()
	a.e.Wait()
}
