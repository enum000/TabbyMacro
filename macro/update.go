package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Обновление. В каждом выпуске рядом с программой лежит update.txt: подпись и сведения о версии. Макрос верит только этой
// подписи, поэтому подменить программу по дороге нельзя. Новая версия качается сама, а ставится при следующем запуске или по
// кнопке, во время работы никогда. Подписывает выпуск программа из папки release.

var (
	// updateBase — страница выпусков, https://github.com/имя/репозиторий/releases. Вписывается при сборке, см. build.sh.
	// Пусто: сборка для разработки, сама не обновляется.
	updateBase string
	// updateKey — открытый ключ подписи выпусков.
	updateKey = "WGl3Ue6HcG4O3Ycs3J6nyVTiH1P1y7serHnceSYnCgA="
)

const (
	updateEvery = 3 * time.Hour
	updateMost  = 200 << 20 // больше программа не бывает
	envSwap     = "TABBY_SWAP"
	envFrom     = "TABBY_FROM"
	envBad      = "TABBY_BAD"
)

// Release — что написано в update.txt.
type Release struct {
	App     string `json:"app"`
	Version string `json:"version"`
	Tag     string `json:"tag"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	Sum     string `json:"sha256"`
}

// UpdateView — что об обновлении знает меню.
type UpdateView struct {
	Status  string `json:"status"` // пусто — новой версии нет, have — вышла, load — качаю, ready — можно ставить, swap — ставлю
	Version string `json:"version"`
	Done    int    `json:"done"`   // сколько процентов скачано
	Error   string `json:"error"`  // почему не вышло
	From    string `json:"from"`   // с какой версии только что обновились
	Bad     string `json:"bad"`    // эта версия не открылась, вернулась прежняя
	On      bool   `json:"on"`     // сборка умеет обновляться
	Newest  bool   `json:"newest"` // сверился со страницей выпусков, новее нет
}

type Updater struct {
	base, dir, exe string
	old            string // папка обновлений из прежнего места: оттуда нас могла поставить старая версия
	key            ed25519.PublicKey
	http           *http.Client
	auto           func() bool // качать ли без спроса
	busy           func() bool // макрос работает
	exit           func()
	note           func(string)

	mu    sync.Mutex
	v     UpdateView
	rel   Release
	want  bool // человек нажал «Обновить»: поставить, как только скачается
	again chan struct{}
}

func newUpdater(dir, exe string) *Updater {
	key, _ := base64.StdEncoding.DecodeString(updateKey)
	u := &Updater{base: updateBase, dir: filepath.Join(dir, "обновление"), exe: exe, key: key, http: &http.Client{Timeout: 20 * time.Minute},
		auto: func() bool { return true }, busy: func() bool { return false }, exit: func() {}, note: func(string) {}, again: make(chan struct{}, 1)}
	u.v = UpdateView{On: u.base != "" && len(key) == ed25519.PublicKeySize, From: os.Getenv(envFrom), Bad: os.Getenv(envBad)}
	os.Unsetenv(envFrom)
	os.Unsetenv(envBad)
	return u
}

func (u *Updater) view() UpdateView {
	if u == nil {
		return UpdateView{}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.v
}

func (u *Updater) set(f func(v *UpdateView)) { u.mu.Lock(); f(&u.v); u.mu.Unlock() }

func (u *Updater) fresh() string  { return filepath.Join(u.dir, "новая.exe") }
func (u *Updater) paper() string  { return filepath.Join(u.dir, "update.txt") }
func (u *Updater) helper() string { return filepath.Join(u.dir, "прежняя.exe") }
func badPath(dir string) string   { return filepath.Join(dir, "не открылась.txt") }

var startedLine = regexp.MustCompile(`Tabby Macro (\d+(?:\.\d+)+) `)

// lastVersion — какая версия работала с этими данными в прошлый раз, по журналу. Новую могли поставить и руками, а не обновлением.
func lastVersion(dir string) string {
	for _, name := range []string{"журнал.txt", "журнал старый.txt"} {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		if m := startedLine.FindAllSubmatch(b, -1); m != nil {
			return string(m[len(m)-1][1])
		}
	}
	return ""
}

// arrived: программа стала новее, чем в прошлый раз. Об этом скажет меню.
func (u *Updater) arrived(was string) {
	u.set(func(v *UpdateView) {
		if v.From == "" && v.Bad == "" && newVersion(version, was) {
			v.From = was
		}
	})
}

// newVersion: версия a новее b. Непонятная версия новее не бывает.
func newVersion(a, b string) bool {
	x, okX := parts(a)
	y, okY := parts(b)
	if !okX || !okY {
		return false
	}
	for i := range max(len(x), len(y)) {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}

func parts(v string) (out []int, ok bool) {
	for _, s := range strings.Split(v, ".") {
		n, err := strconv.ParseUint(s, 10, 31)
		if err != nil {
			return nil, false
		}
		out = append(out, int(n))
	}
	return out, true
}

var errPaper = errors.New("подпись новой версии не сошлась")

// read проверяет update.txt: первая строка — подпись, дальше сведения.
func (u *Updater) read(b []byte) (r Release, err error) {
	line, body, ok := bytes.Cut(b, []byte("\n"))
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(line)))
	if !ok || err != nil || len(u.key) != ed25519.PublicKeySize || !ed25519.Verify(u.key, body, sig) {
		return r, errPaper
	}
	plain := func(s string) bool { return s != "" && !strings.ContainsAny(s, `/\?#%`) && s != ".." }
	if json.Unmarshal(body, &r) != nil || r.App != title || !plain(r.Tag) || !plain(r.File) || r.Size <= 0 || r.Size > updateMost {
		return Release{}, errPaper
	}
	return r, nil
}

func (u *Updater) get(ctx context.Context, url string) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", "TabbyMacro")
	q.Header.Set("Cache-Control", "no-cache")
	res, err := u.http.Do(q)
	if err != nil {
		return nil, errors.New("нет связи со страницей новых версий")
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("страница новых версий ответила %d", res.StatusCode)
	}
	return res, nil
}

// look узнаёт, вышла ли новая версия.
func (u *Updater) look() error {
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	res, err := u.get(ctx, u.base+"/latest/download/update.txt")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return errors.New("нет связи со страницей новых версий")
	}
	r, err := u.read(b)
	if err != nil {
		return err
	}
	bad, _ := os.ReadFile(badPath(u.dir))
	if !newVersion(r.Version, version) || string(bad) == r.Version {
		u.set(func(v *UpdateView) { v.Status, v.Version, v.Error, v.Newest = "", "", "", string(bad) != r.Version })
		return nil
	}
	u.mu.Lock()
	same := u.v.Status == "ready" && u.rel == r
	u.rel, u.v.Version, u.v.Error, u.v.Newest = r, r.Version, "", false
	if !same {
		u.v.Status = "have"
	}
	u.mu.Unlock()
	if same {
		return nil
	}
	if err := os.MkdirAll(u.dir, 0o755); err != nil {
		return errors.New("не смог записать новую версию на диск")
	}
	if err := os.WriteFile(u.paper(), b, 0o644); err != nil {
		return errors.New("не смог записать новую версию на диск")
	}
	if sumOf(u.fresh()) == r.Sum { // скачали в прошлый раз
		u.set(func(v *UpdateView) { v.Status = "ready" })
	}
	return nil
}

func sumOf(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// load качает новую версию рядом и сверяет её.
func (u *Updater) load() (err error) {
	u.mu.Lock()
	r := u.rel
	u.v.Status, u.v.Done, u.v.Error = "load", 0, ""
	u.mu.Unlock()
	defer func() {
		if err != nil {
			u.set(func(v *UpdateView) { v.Status = "have" })
		}
	}()
	res, err := u.get(context.Background(), u.base+"/download/"+r.Tag+"/"+r.File)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	part := u.fresh() + ".tmp"
	f, err := os.Create(part)
	if err != nil {
		return errors.New("не смог записать новую версию на диск")
	}
	h, buf, got := sha256.New(), make([]byte, 128<<10), int64(0)
	for got <= r.Size {
		n, e := res.Body.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			got += int64(n)
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				os.Remove(part)
				return errors.New("не смог записать новую версию на диск")
			}
			u.set(func(v *UpdateView) { v.Done = int(min(got*100/r.Size, 100)) })
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			f.Close()
			os.Remove(part)
			return errors.New("новая версия скачалась не до конца")
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(part)
		return errors.New("не смог записать новую версию на диск")
	}
	if got != r.Size || hex.EncodeToString(h.Sum(nil)) != r.Sum {
		os.Remove(part)
		return errors.New("новая версия скачалась с ошибкой")
	}
	if os.Rename(part, u.fresh()) != nil {
		return errors.New("не смог записать новую версию на диск")
	}
	u.set(func(v *UpdateView) { v.Status = "ready" })
	u.note("Скачал версию " + r.Version)
	return nil
}

// round — одна проверка: узнать, скачать, если можно, и поставить, если просили.
func (u *Updater) round() error {
	if err := u.look(); err != nil {
		return err
	}
	u.mu.Lock()
	st, want := u.v.Status, u.want
	u.mu.Unlock()
	if st == "have" && (want || u.auto()) {
		if err := u.load(); err != nil {
			return err
		}
		st = "ready"
	}
	u.mu.Lock()
	want, u.want = u.want, false // могли нажать, пока качалось
	u.mu.Unlock()
	if st == "ready" && want && !u.busy() {
		return u.install()
	}
	return nil
}

func (u *Updater) loop() {
	if !u.view().On {
		return
	}
	u.clean()
	last := ""
	for wait := 10 * time.Minute; ; {
		err := u.round()
		next := updateEvery
		if err != nil {
			u.mu.Lock()
			if u.v.Status != "" || u.want { // о неудачной проверке, которой человек не ждал, говорить незачем
				u.v.Error = err.Error()
			}
			u.want = false
			u.mu.Unlock()
			if last != err.Error() {
				last = err.Error()
				u.note("Обновление: " + last)
			}
			next, wait = wait, min(wait*2, updateEvery)
		} else {
			last, wait = "", 10*time.Minute
		}
		select {
		case <-u.again:
		case <-time.After(next):
		}
	}
}

// clean убирает прежнюю версию: первые секунды она ещё следит, открылась ли новая.
func (u *Updater) clean() {
	os.Remove(u.fresh() + ".tmp")
	left := []string{u.helper()}
	if u.old != "" {
		left = append(left, filepath.Join(u.old, filepath.Base(u.helper())))
	}
	for range 40 {
		left = slices.DeleteFunc(left, func(p string) bool { return !exists(p) || os.Remove(p) == nil })
		if len(left) == 0 {
			return
		}
		time.Sleep(time.Second)
	}
}

// now — человек нажал «Обновить».
func (u *Updater) now() error {
	if !u.view().On {
		return errors.New("эта сборка сама не обновляется")
	}
	if u.busy() {
		return errors.New("сначала останови макрос")
	}
	u.mu.Lock()
	st := u.v.Status
	u.want = st != "ready" && st != "swap"
	u.v.Error = ""
	u.mu.Unlock()
	switch st {
	case "ready":
		if err := u.install(); err != nil {
			u.set(func(v *UpdateView) { v.Error = err.Error() })
			return err
		}
	case "load", "swap":
	default:
		u.recheck()
	}
	return nil
}

func (u *Updater) recheck() {
	select {
	case u.again <- struct{}{}:
	default:
	}
}

// page открывает в браузере, что нового в версии.
func (u *Updater) page() error {
	u.mu.Lock()
	tag := u.rel.Tag
	u.mu.Unlock()
	if u.base == "" {
		return errors.New("эта сборка сама не обновляется")
	}
	if tag == "" {
		return openBrowser(u.base + "/latest")
	}
	return openBrowser(u.base + "/tag/" + tag)
}

// pending: в прошлый раз скачали новую версию, её можно ставить до того, как откроется окно.
func (u *Updater) pending() bool {
	if !u.view().On || u.v.Bad != "" {
		return false
	}
	b, err := os.ReadFile(u.paper())
	if err != nil {
		return false
	}
	r, err := u.read(b)
	bad, _ := os.ReadFile(badPath(u.dir))
	if err != nil || !newVersion(r.Version, version) || string(bad) == r.Version || !exists(u.fresh()) {
		return false
	}
	u.mu.Lock()
	u.rel = r
	u.mu.Unlock()
	return true
}

// install отдаёт дело копии этой программы: она дождётся, пока эта закроется, и поменяет файл.
func (u *Updater) install() (err error) {
	u.mu.Lock()
	r := u.rel
	if u.v.Status == "swap" {
		u.mu.Unlock()
		return nil
	}
	u.v.Status = "swap"
	u.mu.Unlock()
	defer func() {
		if err != nil {
			u.set(func(v *UpdateView) { v.Status = "have" })
		}
	}()
	if sumOf(u.fresh()) != r.Sum {
		os.Remove(u.fresh())
		return errors.New("скачанная версия испортилась, скачаю её заново")
	}
	if copyFile(u.exe, u.helper()) != nil {
		return errors.New("не смог подготовить обновление")
	}
	job, _ := json.Marshal(swapJob{Exe: u.exe, New: u.fresh(), Dir: u.dir, From: version, To: r.Version, Sum: r.Sum, PID: os.Getpid()})
	if _, err := launch(u.helper(), filepath.Dir(u.exe), envSwap+"="+string(job)); err != nil {
		return errors.New("не смог подготовить обновление")
	}
	u.note("Ставлю версию " + r.Version)
	u.exit()
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(to + ".tmp")
		return err
	}
	return os.Rename(to+".tmp", to)
}

func launch(exe, dir string, env ...string) (*exec.Cmd, error) {
	c := exec.Command(exe)
	c.Dir = dir
	for _, e := range os.Environ() { // служебные слова прошлого запуска дальше не передаём
		if n, _, _ := strings.Cut(e, "="); n != envSwap && n != envFrom && n != envBad {
			c.Env = append(c.Env, e)
		}
	}
	c.Env = append(c.Env, env...)
	return c, c.Start()
}

// swapJob — что поручено копии.
type swapJob struct {
	Exe, New, Dir, From, To, Sum string
	PID                          int
}

// swapped: эта программа запущена не для работы, а чтобы поменять файл.
func swapped() bool {
	s := os.Getenv(envSwap)
	if s == "" {
		return false
	}
	var j swapJob
	if json.Unmarshal([]byte(s), &j) == nil {
		j.run(answers)
	}
	return true
}

// answers — версия программы, которая сейчас открыта, или пусто.
func answers() string {
	c := http.Client{Timeout: 2 * time.Second}
	res, err := c.Get("http://" + addr + "/api/all")
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	json.NewDecoder(res.Body).Decode(&v)
	return v.Version
}

const swapPatience = 90 * time.Second // сколько ждать, что новая версия откроется: антивирус может долго её смотреть

func (j swapJob) run(answers func() string) {
	for end := time.Now().Add(time.Minute); answers() != "" && time.Now().Before(end); {
		time.Sleep(200 * time.Millisecond)
	}
	back := func(bad bool) {
		var env []string
		if bad {
			os.WriteFile(badPath(j.Dir), []byte(j.To), 0o644)
			env = append(env, envBad+"="+j.To)
		}
		launch(j.Exe, filepath.Dir(j.Exe), env...)
	}
	if answers() != "" { // прежняя так и не закрылась: ничего не трогаем
		return
	}
	if sumOf(j.New) != j.Sum {
		back(false)
		return
	}
	put := func(f func() error) (err error) { // файл закрытой программы Windows отпускает не сразу
		for range 100 {
			if err = f(); err == nil {
				return nil
			}
			time.Sleep(200 * time.Millisecond)
		}
		return err
	}
	if put(func() error { return replace(j.New, j.Exe) }) != nil {
		back(true)
		return
	}
	os.Chmod(j.Exe, 0o755)
	if c, err := launch(j.Exe, filepath.Dir(j.Exe), envFrom+"="+j.From); err == nil && alive(c, j.To, answers) {
		os.Remove(filepath.Join(j.Dir, "update.txt"))
		return
	}
	self, err := os.Executable()
	if err == nil {
		err = put(func() error { return copyFile(self, j.Exe) })
	}
	if err == nil {
		back(true)
	}
}

// replace ставит файл на место другого. Данные и программа бывают на разных дисках, там переименовать нельзя, только скопировать.
func replace(from, to string) error {
	err := os.Rename(from, to)
	if err == nil || filepath.VolumeName(from) == filepath.VolumeName(to) && !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if err = copyFile(from, to); err == nil {
		os.Remove(from)
	}
	return err
}

// alive: новая версия открылась и проработала несколько секунд. Если человек сам сразу её закрыл, это тоже хорошо.
func alive(c *exec.Cmd, want string, answers func() string) bool {
	gone := make(chan error, 1)
	go func() { gone <- c.Wait() }()
	seen, end := time.Time{}, time.Now().Add(swapPatience)
	for time.Now().Before(end) {
		select {
		case err := <-gone:
			return err == nil && !seen.IsZero()
		case <-time.After(300 * time.Millisecond):
		}
		if answers() != want {
			seen = time.Time{}
		} else if seen.IsZero() {
			seen = time.Now()
		} else if time.Since(seen) > 5*time.Second {
			return true
		}
	}
	c.Process.Kill()
	<-gone
	return false
}
