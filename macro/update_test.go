package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeReleases — страница выпусков для проверки.
type fakeReleases struct {
	*httptest.Server
	priv  ed25519.PrivateKey
	pub   string
	mu    sync.Mutex
	paper []byte
	prog  []byte
	loads int
}

func newReleases(t *testing.T) *fakeReleases {
	pub, priv, _ := ed25519.GenerateKey(nil)
	f := &fakeReleases{priv: priv, pub: base64.StdEncoding.EncodeToString(pub)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/releases/latest/download/update.txt" && f.paper != nil:
			w.Write(f.paper)
		case r.URL.Path == "/releases/download/v9/TabbyMacro.exe":
			f.loads++
			w.Write(f.prog)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeReleases) put(ver string, prog []byte) {
	sum := sha256.Sum256(prog)
	b, _ := json.Marshal(Release{App: title, Version: ver, Tag: "v9", File: "TabbyMacro.exe", Size: int64(len(prog)), Sum: hex.EncodeToString(sum[:])})
	f.mu.Lock()
	f.prog, f.paper = prog, append([]byte(base64.StdEncoding.EncodeToString(ed25519.Sign(f.priv, b))+"\n"), b...)
	f.mu.Unlock()
}

func (f *fakeReleases) updater(t *testing.T) *Updater {
	was, key := updateBase, updateKey
	updateBase, updateKey = f.URL+"/releases", f.pub
	defer func() { updateBase, updateKey = was, key }()
	return newUpdater(t.TempDir(), "нет такой")
}

func TestNewVersion(t *testing.T) {
	for _, v := range []struct {
		a, b string
		want bool
	}{{"0.23.0", "0.22.6", true}, {"0.22.10", "0.22.9", true}, {"0.22.5.1", "0.22.5", true}, {"0.22.5", "0.22.5.0", false}, {"0.22.6", "0.22.6", false}, {"0.9", "0.22", false}, {"1.0-бета", "0.1", false}, {"", "0.1", false}} {
		if newVersion(v.a, v.b) != v.want {
			t.Errorf("%q новее %q: нужно %v", v.a, v.b, v.want)
		}
	}
	if _, ok := parts(version); !ok {
		t.Errorf("версию %q обновление не поймёт", version)
	}
}

// TestUpdateLoad: берёт только новую, подписанную и целую версию, и второй раз её не качает.
func TestUpdateLoad(t *testing.T) {
	f := newReleases(t)
	u := f.updater(t)
	if err := u.round(); err == nil {
		t.Error("страница пуста, а ошибки нет")
	}
	f.put(version, []byte("та же"))
	if err := u.round(); err != nil || u.view().Status != "" {
		t.Error("та же версия:", err, u.view())
	}
	f.put("0.1", []byte("старая"))
	if err := u.round(); err != nil || u.view().Status != "" {
		t.Error("старая версия:", err, u.view())
	}
	f.put("99.0", []byte("новая программа"))
	good := f.paper
	f.paper = bytes.Replace(good, []byte("99.0"), []byte("99.1"), 1)
	if err := u.round(); err != errPaper || f.loads != 0 {
		t.Error("поправленный update.txt:", err)
	}
	f.paper = good
	f.prog = []byte("чужая программа")
	if err := u.round(); err == nil || exists(u.fresh()) || u.view().Status != "have" {
		t.Error("чужая программа:", err, u.view())
	}
	f.prog = []byte("новая программа")
	u.auto = func() bool { return false }
	n := f.loads
	if err := u.round(); err != nil || u.view().Status != "have" || f.loads != n {
		t.Error("качает без спроса:", err, u.view())
	}
	u.auto = func() bool { return true }
	if err := u.round(); err != nil || u.view().Status != "ready" || !u.pending() {
		t.Error("не скачал:", err, u.view())
	}
	n = f.loads
	u.round()
	u.v = UpdateView{On: true} // программу открыли заново
	if err := u.round(); err != nil || u.view().Status != "ready" || f.loads != n {
		t.Error("качает второй раз:", err, u.view(), f.loads-n)
	}
	u.busy = func() bool { return true }
	if u.now() == nil {
		t.Error("обновляется во время фарма")
	}
	os.WriteFile(badPath(u.dir), []byte("99.0"), 0o644)
	if u.pending() || u.round() != nil || u.view().Status != "" {
		t.Error("снова берёт версию, которая не открылась:", u.view())
	}
	f.put("99.0.1", []byte("исправленная"))
	if err := u.round(); err != nil || u.view().Status != "ready" {
		t.Error("исправленную не взял:", err, u.view())
	}
}

// TestUpdateSwap: настоящие программы. С UPDATE_WINE=1 это программы для Windows, открытые в Wine. Прежняя качает новую, меняет файл и открывает её; сломанная новая возвращает прежнюю.
func TestUpdateSwap(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip()
	}
	if answers() != "" {
		t.Skip("порт занят")
	}
	f := newReleases(t)
	src, _ := os.ReadFile("main.go")
	work := t.TempDir()
	here, _ := os.Getwd()
	build := func(ver, extra string) string {
		s := strings.Replace(string(src), `version = "`+version+`"`, `version = "`+ver+`"`, 1)
		s = strings.Replace(s, "\thome := ", extra+"\thome := ", 1)
		m, o, out := filepath.Join(work, ver+".go"), filepath.Join(work, ver+".json"), filepath.Join(work, ver)
		os.WriteFile(m, []byte(s), 0o644)
		b, _ := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(here, "main.go"): m}})
		os.WriteFile(o, b, 0o644)
		c := exec.Command("go", "build", "-tags", "kit", "-overlay", o, "-ldflags", "-X main.updateBase="+f.URL+"/releases -X main.updateKey="+f.pub, "-o", out, ".")
		if os.Getenv("UPDATE_WINE") != "" {
			c.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64")
		}
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
		return out
	}
	wine := os.Getenv("UPDATE_WINE") != ""
	old, good, broken := build("1.0", ""), build("1.1", ""), build("1.2", "\tos.Exit(3)\n")
	dir := filepath.Join(work, "моя папка")
	os.Mkdir(dir, 0o755)
	exe := filepath.Join(dir, "TabbyMacro.exe")
	copyFile(old, exe)
	t.Setenv("FLOZMACRO_NOWINDOW", "1")
	t.Setenv("FLOZMACRO_DIR", "")
	post := func(path string) string {
		res, err := http.Post("http://"+addr+"/api/"+path, "application/json", strings.NewReader("{}"))
		if err != nil {
			return err.Error()
		}
		defer res.Body.Close()
		var v struct{ Error string }
		json.NewDecoder(res.Body).Decode(&v)
		return v.Error
	}
	t.Cleanup(func() { post("quit") })
	seen := func() UpdateView {
		c := http.Client{Timeout: 2 * time.Second}
		res, err := c.Get("http://" + addr + "/api/live")
		if err != nil {
			return UpdateView{}
		}
		defer res.Body.Close()
		var l struct{ Update UpdateView }
		b := make([]byte, 256<<10)
		n, _ := res.Body.Read(b)
		json.Unmarshal(bytes.TrimSpace(bytes.TrimPrefix(b[:n], []byte("data: "))), &l)
		return l.Update
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatal(what, "не дождался:", answers(), fmt.Sprintf("%+v", seen()))
	}
	run := func() {
		c := exec.Command(exe)
		if wine {
			c = exec.Command("wine", exe)
		}
		c.Dir = dir
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		go c.Wait()
	}
	read := func(p string) []byte { b, _ := os.ReadFile(p); return b }

	b, _ := os.ReadFile(good)
	f.put("1.1", b)
	run()
	until("скачать", func() bool { return seen().Status == "ready" })
	if e := post("update"); e != "" {
		t.Fatal(e)
	}
	until("новая по кнопке", func() bool { return answers() == "1.1" })
	if v := seen(); v.From != "1.0" {
		t.Errorf("не сказал, что обновился: %+v", v)
	}
	if !bytes.Equal(read(exe), b) {
		t.Error("файл не новый")
	}
	helper := filepath.Join(dir, "Данные макроса", "обновление", "прежняя.exe")
	until("убрать прежнюю", func() bool { return !exists(helper) })

	// Сломанная: скачалась, человек закрыл программу и открыл снова.
	x, _ := os.ReadFile(broken)
	f.put("1.2", x)
	time.Sleep(6 * time.Second) // помощник от прошлого раза ещё следит
	post("quit")
	until("закрыться", func() bool { return answers() == "" })
	run()
	until("скачать сломанную", func() bool { return seen().Status == "ready" })
	post("quit")
	until("закрыться", func() bool { return answers() == "" })
	run()
	until("вернуть прежнюю", func() bool { return seen().Bad == "1.2" })
	if answers() != "1.1" || !bytes.Equal(read(exe), b) {
		t.Error("вернулась не та версия:", answers())
	}
	time.Sleep(3 * time.Second)
	if v := seen(); v.Status != "" {
		t.Errorf("снова предлагает сломанную: %+v", v)
	}
}
