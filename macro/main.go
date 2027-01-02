package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	title   = "Tabby Macro"
	version = "0.23.17"
	// kitVersion — с какой версии набор (kit.go) не менялся. Сервер хранит набор под этим именем, поэтому новой версии с тем же набором ничего на сервере не нужно.
	kitVersion = "0.23.6"
	addr       = "127.0.0.1:47831"
)

//go:embed web
var web embed.FS

type App struct {
	e  *Engine
	a  *Access
	c  *Catalog
	u  *Usage   // что сказать серверу о работе, nil в сборке создателя
	up *Updater // новые версии, см. update.go

	mu   sync.Mutex
	live int
	seen bool
	gone time.Time

	hosted atomic.Bool   // меню в своём окне, а не в браузере
	island bool          // остров живёт, без него программа закрывается вместе с окном
	quit   chan struct{} // закрыть программу
}

// exit закрывает программу.
func (a *App) exit() {
	select {
	case a.quit <- struct{}{}:
	default:
	}
}

// where — что с игрой: none (закрыта), min (свёрнута), open.
func (a *App) where() string {
	if g, ok := a.e.g.(interface{ Where() string }); ok {
		return g.Where()
	}
	return "open"
}

func (a *App) showWindow() {
	if !raiseWindow() {
		a.openWindow("http://" + addr + "/")
	}
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func (a *App) all() map[string]any {
	return map[string]any{"config": a.e.Config(), "routes": a.e.store.fields(), "roads": a.e.store.roads(), "backs": a.e.store.backs(), "homes": a.e.store.homes(), "state": a.e.State(), "version": version, "hub": hubAddr, "dir": a.e.store.dir, "fields": fieldNames, "tokenKinds": tokenKinds, "natro": natroView(a.e.Config()), "collectKinds": collectKinds}
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	files, _ := fs.Sub(web, "web")
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /words.js", func(w http.ResponseWriter, r *http.Request) {
		serveWords(w, r)
		fmt.Fprintf(w, "\nconst greeted = %t\n", a.e.Config().Greeted)
	})
	mux.HandleFunc("GET /api/all", func(w http.ResponseWriter, r *http.Request) {
		if !a.a.ok() { // версию спрашивает и другая копия программы
			reply(w, map[string]any{"version": version, "hub": hubAddr, "dir": a.e.store.dir, "access": a.a.view()})
			return
		}
		reply(w, a.all())
	})
	mux.HandleFunc("GET /login/done", a.a.done)
	mux.HandleFunc("GET /api/catalog", func(w http.ResponseWriter, r *http.Request) {
		if !a.a.ok() {
			http.Error(w, "нет", http.StatusForbidden)
			return
		}
		reply(w, a.c.view())
	})
	mux.HandleFunc("GET /api/live", a.liveState)
	mux.HandleFunc("GET /api/shot", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, filepath.Join(a.e.store.dir, "проверка.png"))
	})
	post := func(path string, f func(body []byte) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if !a.a.ok() && !slices.Contains(always, path) {
				reply(w, map[string]string{"error": "сначала войди через Discord"})
				return
			}
			body := make([]byte, 0, 4096)
			buf := make([]byte, 4096)
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			for {
				n, err := r.Body.Read(buf)
				body = append(body, buf[:n]...)
				if err != nil {
					break
				}
			}
			v, err := f(body)
			if err != nil {
				reply(w, map[string]string{"error": err.Error()})
				return
			}
			if v == nil {
				v = map[string]bool{"ok": true}
			}
			reply(w, v)
		})
	}
	type route struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Hive int    `json:"hive"`
	}
	arg := func(b []byte) (r route, err error) { err = json.Unmarshal(b, &r); return }
	post("/api/start", func([]byte) (any, error) { return nil, a.e.Start() })
	post("/api/again", func([]byte) (any, error) { return nil, a.e.Again() })
	post("/api/exam", func(b []byte) (any, error) {
		var want struct {
			Chosen bool `json:"chosen"` // только поля, которые сейчас выбраны для фарма
		}
		if len(b) > 0 {
			if err := json.Unmarshal(b, &want); err != nil {
				return nil, err
			}
		}
		return nil, a.e.Exam(want.Chosen)
	})
	post("/api/super", func(b []byte) (any, error) {
		if !a.a.owner() {
			return nil, errors.New("супер-чек есть только у создателя макроса")
		}
		var want SuperSet
		if err := json.Unmarshal(b, &want); err != nil {
			return nil, err
		}
		return nil, a.e.SuperCheck(want)
	})
	mux.HandleFunc("GET /api/super/shot", func(w http.ResponseWriter, r *http.Request) {
		if !a.a.owner() {
			http.Error(w, "нет", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, a.e.store.superShot(r.URL.Query().Get("id")))
	})
	post("/api/hurdle", func([]byte) (any, error) { return nil, a.e.Hurdles() })
	post("/api/stop", func([]byte) (any, error) { a.e.Stop(); return nil, nil })
	post("/api/pause", func([]byte) (any, error) { a.e.Pause(); return nil, nil })
	post("/api/finish", func([]byte) (any, error) { a.e.Finish(); return nil, nil })
	post("/api/dismiss", func([]byte) (any, error) { a.e.Dismiss(); return nil, nil })
	post("/api/look", func([]byte) (any, error) {
		c := a.e.Look()
		if a.hosted.Load() && a.e.State().Mode == "idle" { // снимали игру, она вышла вперёд: вернуть окно с ответом
			raiseWindow()
		}
		return c, nil
	})
	post("/api/folder", func([]byte) (any, error) { openFolder(a.e.store.dir); return nil, nil })
	post("/api/config", func(b []byte) (any, error) {
		c := a.e.Config()
		full := c.BagFull
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, errors.New("настройки не прочитались")
		}
		if c.BagFull != full {
			a.e.note(fmt.Sprintf("В меню поменяли, когда идти в улей: было %d%%, стало %d%%", full, c.BagFull))
		}
		if err := a.e.SetConfig(c); err != nil {
			return nil, fmt.Errorf("настройки не сохранились: %w", err)
		}
		return a.all(), nil
	})
	post("/api/lang", func(b []byte) (any, error) {
		var v struct {
			Lang string `json:"lang"`
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		return nil, a.e.setLang(v.Lang)
	})
	post("/api/planter", func(b []byte) (any, error) {
		var v struct {
			Slot int    `json:"slot"`
			What string `json:"what"`
			PlanterStep
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		err := error(nil)
		if v.What == "stands" {
			err = a.e.PlanterAdopt(v.Planter, v.Field)
		} else {
			err = a.e.PlanterEdit(v.Slot, v.What)
		}
		if err != nil {
			return nil, err
		}
		return a.e.PlanterView(), nil
	})
	post("/api/collect", func([]byte) (any, error) { a.e.CollectAll(); return nil, nil })
	post("/api/record", func(b []byte) (any, error) {
		r, err := arg(b)
		if err != nil {
			return nil, err
		}
		return nil, a.e.Record(r.Name)
	})
	post("/api/road", func(b []byte) (any, error) {
		r, err := arg(b)
		if err != nil {
			return nil, err
		}
		return nil, a.e.RecordRoad(r.Hive)
	})
	post("/api/all", func(b []byte) (any, error) { // поле целиком за один проход
		var r struct {
			Name  string `json:"name"`
			Whole bool   `json:"whole"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		return nil, a.e.RecordAll(r.Name, r.Whole)
	})
	post("/api/farm", func(b []byte) (any, error) {
		r, err := arg(b)
		if err != nil {
			return nil, err
		}
		return nil, a.e.Farm(r.Name)
	})
	a.beta(post)
	post("/api/quit", func([]byte) (any, error) { a.exit(); return nil, nil })
	post("/api/back", func(b []byte) (any, error) { // дорога домой: с поля, а без названия только от угла к улью
		r, err := arg(b)
		if err != nil {
			return nil, err
		}
		if r.Name == "" {
			return nil, a.e.RecordHome()
		}
		return nil, a.e.RecordBack(r.Name)
	})
	post("/api/stage", func(b []byte) (any, error) { // один этап: проверить или переписать
		var r struct {
			Stage int    `json:"stage"`
			Name  string `json:"name"`
			Redo  bool   `json:"redo"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		if r.Redo {
			return nil, a.e.Redo(r.Stage, r.Name)
		}
		return nil, a.e.TryStage(r.Stage, r.Name)
	})
	post("/api/try", func(b []byte) (any, error) {
		r, err := arg(b)
		if err != nil {
			return nil, err
		}
		return nil, a.e.Try(r.ID)
	})
	post("/api/delete", func(b []byte) (any, error) {
		r, err := arg(b)
		if err != nil {
			return nil, err
		}
		if natroOnly {
			return nil, errNatro
		}
		p, err := a.e.store.routePath(r.ID)
		if err != nil {
			return nil, err
		}
		gone, err := a.e.store.route(r.ID)
		if err != nil {
			return nil, err
		}
		// не стираем совсем: файл можно вернуть, убрав .удалён
		if err := os.Rename(p, p+".удалён"); err != nil {
			return nil, errors.New("не смог удалить маршрут")
		}
		if back, ok := a.e.store.backs()[gone.Name]; ok && gone.Hive == 0 && !gone.Back { // дорога домой без поля не нужна
			if p, err := a.e.store.routePath(back.ID); err == nil {
				os.Rename(p, p+".удалён")
			}
		}
		c := a.e.Config()
		left := []string{}
		for _, id := range c.Routes {
			if id != r.ID {
				left = append(left, id)
			}
		}
		c.Routes = left
		if err := a.e.SetConfig(c); err != nil {
			return nil, err
		}
		return a.all(), nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// чужой сайт в браузере не должен управлять макросом
		o := r.Header.Get("Origin")
		if r.Host != addr || (o != "" && o != "http://"+addr) {
			http.Error(w, "нет", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// liveState держит открытое соединение и шлёт состояние; пока оно есть, программа работает.
func (a *App) liveState(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	a.mu.Lock()
	a.live++
	a.seen = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.live--
		a.gone = time.Now()
		a.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	last, was, beat := "", "-", time.Now()
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		b, _ := json.Marshal(a.now())
		s := string(b)
		mode := a.e.State().Mode
		// пока человек в игре, меню за ней не видно: каждое изменение заставляло бы браузер зря перерисовывать страницу
		behind := mode == was && time.Since(beat) < time.Second && a.e.g.Focused()
		if s != last && !behind || time.Since(beat) > 3*time.Second {
			if _, err := fmt.Fprintf(w, "data: %s\n\n", s); err != nil {
				return
			}
			fl.Flush()
			last, was, beat = s, mode, time.Now()
		}
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
	}
}

// hotkeys: F1 старт (только когда впереди Roblox), F2 конец записи, F3 стоп, F4 снимок.
func (a *App) hotkeys() {
	was, keys := map[Key]bool{}, []Key{KeyF1, KeyF2, KeyF3, KeyF4}
	tapped := a.e.g.Pressed
	if g, ok := a.e.g.(interface{ Tapped(Key) bool }); ok {
		tapped = g.Tapped
	}
	for _, k := range keys { // нажатое до запуска не считается
		tapped(k)
	}
	for range time.Tick(20 * time.Millisecond) {
		for _, k := range keys {
			short := tapped(k)
			p := a.e.g.Pressed(k)
			if (p || short) && !was[k] {
				switch k {
				case KeyF1:
					if a.e.g.Focused() && a.e.State().Mode == "idle" {
						if err := a.e.Start(); err != nil {
							a.e.say("Не запустился: %v", err)
							a.e.set(func(s *State) { s.Error = err.Error() })
							a.e.g.Beep(false)
						}
					}
				case KeyF4:
					if a.e.g.Focused() {
						go a.e.Snap()
					}
				case KeyF2: // во время записи «я на месте», во время фарма пауза
					a.e.Finish()
					a.e.Pause()
				case KeyF3:
					a.e.Stop()
				}
			}
			was[k] = p
		}
	}
}

func (a *App) waitForExit() {
	start, t := time.Now(), time.NewTicker(time.Second)
	defer t.Stop()
	for over := false; !over; {
		select {
		case <-a.quit:
			over = true
		case <-t.C:
			a.mu.Lock()
			over = (!a.island || !a.hosted.Load() && a.where() != "open") && (a.live == 0 && a.seen && time.Since(a.gone) > 10*time.Second || !a.seen && time.Since(start) > 5*time.Minute)
			a.mu.Unlock()
		}
	}
	a.e.Stop()
	a.e.Wait() // отпустить клавиши
	a.u.last()
}

// running — версия программы, которая уже открыта. Пусто, если порт занял кто-то другой. Та же версия из другой папки — это
// другие дороги и настройки: раньше вторая копия показывала окно первой и выходила.
func running(dir string) string {
	c := http.Client{Timeout: 2 * time.Second}
	res, err := c.Get("http://" + addr + "/api/all")
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var v struct {
		Version string `json:"version"`
		Hub     string `json:"hub"`
		Dir     string `json:"dir"`
	}
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&v) != nil {
		return ""
	}
	if v.Version != "" && v.Hub != hubAddr { // та же версия, но другая сборка: со входом или без
		return v.Version + " в другой сборке"
	}
	if v.Version != "" && !sameFolder(v.Dir, dir) {
		return v.Version + " из другой папки"
	}
	return v.Version
}

func sameFolder(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y) || strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// takeOver закрывает уже открытую другую версию программы и занимает её место.
func takeOver() (net.Listener, error) {
	c := http.Client{Timeout: 2 * time.Second}
	for _, path := range []string{"stop", "quit"} { // сначала остановить, чтобы отпустились клавиши
		if res, err := c.Post("http://"+addr+"/api/"+path, "application/json", strings.NewReader("{}")); err == nil {
			res.Body.Close()
		}
		time.Sleep(400 * time.Millisecond)
	}
	var err error
	for i := range 30 {
		if i == 10 { // старые версии не умеют закрываться по просьбе
			closeCopies()
		}
		var ln net.Listener
		if ln, err = net.Listen("tcp", addr); err == nil {
			closeWindows() // в них осталась страница старой версии
			return ln, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, err
}

func main() {
	if swapped() {
		return
	}
	home := "http://" + addr + "/"
	exe, err := os.Executable()
	if err != nil {
		fail("Не смог понять, где лежит программа: " + err.Error())
		return
	}
	dir, from := dataPlace(exe)
	lang := firstLang(dir)
	if from != "" {
		lang = firstLang(from)
	}
	english.Store(lang == "en") // и для ошибок ниже
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		switch v := running(dir); v {
		case "":
		case version:
			if !raiseWindow() {
				openPage(home)
			}
			return
		default:
			if ln, err = takeOver(); err != nil {
				fail("Уже открыта другая версия программы, " + v + ". Закрой её крестиком на острове и запусти эту ещё раз.")
				return
			}
		}
	}
	if err != nil {
		fail("Программа не смогла открыть своё окно: порт занят. Перезагрузи компьютер и попробуй снова.\n\n" + err.Error())
		return
	}
	var moved error
	if from != "" {
		if moved = moveIn(from, dir); moved != nil { // прежняя папка цела: работаем в ней, перенос повторится в следующий раз
			dir = from
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		dir = filepath.Join(filepath.Dir(exe), dataName)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fail("Не могу создать папку «Данные макроса» рядом с программой. Распакуй программу в обычную папку, например на рабочий стол.\n\n" + err.Error())
			return
		}
	}
	up := newUpdater(dir, exe)
	if (Store{dir}).config().Update && up.pending() { // вышедшую версию ставим сразу, пока человек ничего не начал
		up.exit = func() { ln.Close() }
		if up.install() == nil {
			return
		}
	}
	settled := settle16(dir, filepath.Join(filepath.Dir(exe), "Данные макроса Natro"))
	if from != "" && moved == nil {
		up.old = filepath.Join(from, "обновление")
	}
	first := !exists(Store{dir}.cfgPath())
	a := &App{e: newEngine(newFit(newGame()), Store{dir}), up: up, quit: make(chan struct{}, 1)}
	up.exit, up.note = a.exit, a.e.note
	up.auto = func() bool { return a.e.Config().Update }
	up.busy = func() bool { return a.e.State().Mode != "idle" }
	if first {
		if err := a.e.welcome(lang); err != nil {
			a.e.note("Настройки не сохранились: " + err.Error())
		}
	}
	if err := a.open(); err != nil {
		fail(upperFirst(err.Error()))
		return
	}
	a.e.finder = theTokens.find
	a.e.posts = sprinklers
	a.e.set(func(s *State) { s.Exam, s.Hurdle, s.Super = a.e.store.exam(), a.e.store.hurdle(), a.e.store.super() })
	a.e.box.on, a.e.box.dir = true, filepath.Join(dir, "чёрный ящик")
	a.e.samples.on, a.e.samples.dir = true, filepath.Join(dir, "для обучения")
	go a.e.study()
	door := "без входа"
	if hubAddr != "" {
		door = "со входом"
	}
	up.arrived(lastVersion(dir))
	if v := up.view().From; v != "" {
		a.e.note("Обновление установлено: было " + v + ", стало " + version)
	}
	a.e.note(fmt.Sprintf("Tabby Macro %s запущен, %s, набор %s", version, door, kitVersion)) // сборок две, и набор у них бывает разный
	if moved != nil {
		a.e.note("Не смог перенести данные в постоянную папку, работаю в прежней: " + moved.Error())
	} else if from != "" {
		a.e.note("Данные макроса теперь всегда в одной папке: " + dir + ". Перенёс их из " + from + ", прежняя папка осталась как была")
	}
	if settled {
		a.e.note("Дороги теперь вложены в программу. Прежние настройки лежат в файле «" + filepath.Base(oldCfgPath(dir)) + "», записанные дороги не тронуты")
	}
	if found, err := a.e.store.forget(); err != nil {
		a.e.note("Не смог отложить выученное прежней версией: " + err.Error())
	} else if found {
		a.e.note("Прежняя версия запомнила застревания неправильно, учу дороги заново")
	}
	go http.Serve(ln, a.routes())
	go a.hotkeys()
	if os.Getenv("FLOZMACRO_NOWINDOW") == "" {
		a.runTray()
		if err := a.openWindow(home); err != nil {
			fail("Не смог открыть окно. Открой в браузере адрес " + home)
		}
	}
	go newPresence(a.e, a.a.ok).loop()
	go a.watchBrowser()
	go up.loop()
	a.start()
	a.waitForExit()
	a.trayGone()
}

func oldCfgPath(dir string) string { return filepath.Join(dir, "настройки до 0.16.json") }

// settle16 переводит настройки прежних версий на вложенные дороги: очередь полей и минуты остаются, рисунки начинаются заново.
// Прежний файл сохраняет рядом, записанные дороги только читает. trial — папка пробной сборки на тех же дорогах: если её настройки
// новее, берёт их.
func settle16(dir, trial string) bool {
	path := Store{dir}.cfgPath()
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	c := defaults()
	c.Built = false // в прежнем файле этого нет
	if json.Unmarshal(b, &c) != nil || c.Built {
		return false
	}
	if !exists(oldCfgPath(dir)) && os.WriteFile(oldCfgPath(dir), b, 0o644) != nil {
		return false
	}
	if t, err := os.ReadFile(Store{trial}.cfgPath()); err == nil && newer(Store{trial}.cfgPath(), path) {
		n := defaults()
		if json.Unmarshal(t, &n) == nil {
			n.fix()
			return save(path, n) == nil
		}
	}
	var queue []string
	for _, id := range c.Routes {
		var r struct {
			Name string `json:"name"`
		}
		readJSON(filepath.Join(Store{dir}.routeDir(), filepath.Base(id)+".json"), &r)
		for _, n := range natroMade() {
			if n.Hive == 0 && !n.Back && (n.Name == r.Name || n.ID == id) && !slices.Contains(queue, n.ID) {
				queue = append(queue, n.ID)
			}
		}
	}
	c.Built, c.Routes, c.Pattern, c.Size = true, queue, "natro", 0
	for name, f := range c.PerField {
		c.PerField[name] = FieldSet{Min: f.Min}
	}
	if !slices.Contains(fieldNames, c.Field) {
		c.Field = ""
	}
	c.fix()
	return save(path, c) == nil
}

func newer(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && (errB != nil || x.ModTime().After(y.ModTime()))
}
