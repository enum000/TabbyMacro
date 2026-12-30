package main

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Окно острова. Оно лежит поверх игры, не забирает у неё клавиатуру и не попадает в снимки макроса:
// само место выбрано так, чтобы не закрывать ни рюкзак, ни подсказку, ни середину, куда кликает макрос.

var (
	pRegisterClass  = user32.NewProc("RegisterClassExW")
	pCreateWindow   = user32.NewProc("CreateWindowExW")
	pDefProc        = user32.NewProc("DefWindowProcW")
	pGetMessage     = user32.NewProc("GetMessageW")
	pDispatch       = user32.NewProc("DispatchMessageW")
	pSetTimer       = user32.NewProc("SetTimer")
	pUpdateLayered  = user32.NewProc("UpdateLayeredWindow")
	pAffinity       = user32.NewProc("SetWindowDisplayAffinity")
	pSetWindowPos   = user32.NewProc("SetWindowPos")
	pSetCapture     = user32.NewProc("SetCapture")
	pReleaseCapture = user32.NewProc("ReleaseCapture")
	pGetCursorPos   = user32.NewProc("GetCursorPos")
	pLoadCursor     = user32.NewProc("LoadCursorW")
	pSetCursor      = user32.NewProc("SetCursor")
	pGetDpi         = user32.NewProc("GetDpiForWindow")
	pMetrics        = user32.NewProc("GetSystemMetrics")
)

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	iconSm                             uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	w, l    uintptr
	time    uint32
	pt      point
	private uint32
}

const (
	islandHigh = 172 // выше лежат полоска рюкзака и подсказка у улья, при масштабе uiBase
	tickMs     = 16
)

type island struct {
	a    *App
	g    *winGame
	fit  *fitGame // та же игра, как её видит макрос
	hwnd uintptr
	p    *painter

	view   islandView
	pl     plan
	my     myData
	rev    int
	readAt time.Time
	pick   string // открытый выбор: "more", "field", "hive" и другие, см. describe
	mode   string

	fx, fy float64 // середина и верх острова в долях окна игры
	x, y   int     // левый верхний угол вместе с тенью
	w, h   float64 // размер сейчас, пока он плавно меняется
	show   float64
	drawn  string
	seen   bool // окно показано
	n      int

	cursor  point
	pressed string
	drag    bool
	from    point
	fromX   int
	fromY   int
	lmb     bool
	eyes    *eyesWindow
	tokens  *tokensWindow
	trail   *trailWindow
	night   nightWatch

	nextRead int
	slow     bool
	calm     bool              // в прошлый раз ничего не менялось
	last     point             // где тогда была мышь
	area     []image.Rectangle // остров и окошки: пока мышь ходит мимо них, она не важна
}

const (
	calmMs    = 40 // когда ничего не происходит, остров просыпается реже
	calmTicks = 2  // и проверяет всё через раз
)

var theIsland *island

func (a *App) islandPath() string { return filepath.Join(a.e.store.dir, "остров.json") }

// runIsland создаёт окно и живёт вместе с программой.
func (a *App) runIsland() {
	fit, g, ok := realGame(a.e.g)
	if !ok {
		return
	}
	up := make(chan bool)
	go func() {
		runtime.LockOSThread()
		s := &island{a: a, g: g, fit: fit, fx: .5, rev: -1}
		var at [2]float64
		if b, err := os.ReadFile(a.islandPath()); err == nil && json.Unmarshal(b, &at) == nil {
			s.fx, s.fy = clamp(at[0], 0, 1), clamp(at[1], 0, 1)
		}
		theIsland = s
		if !s.create() {
			up <- false
			return
		}
		up <- true
		var m winMsg
		for {
			if v, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(v) <= 0 {
				return
			}
			pDispatch.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	a.mu.Lock()
	a.island = <-up
	a.mu.Unlock()
}

func (s *island) create() bool {
	name, _ := syscall.UTF16PtrFromString("TabbyMacroIsland")
	text, _ := syscall.UTF16PtrFromString("Остров")
	arrow, _, _ := pLoadCursor.Call(0, 32512)
	c := wndClass{proc: syscall.NewCallback(islandProc), cursor: arrow, name: name}
	c.size = uint32(unsafe.Sizeof(c))
	if v, _, _ := pRegisterClass.Call(uintptr(unsafe.Pointer(&c))); v == 0 {
		return false
	}
	// слоистое, поверх всех, не становится активным, без кнопки на панели задач
	const ex = 0x00080000 | 0x00000008 | 0x08000000 | 0x00000080
	s.hwnd, _, _ = pCreateWindow.Call(ex, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if s.hwnd == 0 {
		return false
	}
	pAffinity.Call(s.hwnd, 0x11) // не попадать в снимки экрана; на старых Windows просто не сработает
	pSetTimer.Call(s.hwnd, 1, tickMs, 0)
	s.eyes = openEyes(s)
	s.tokens = openTokensWindow(s)
	s.trail = openTrail(s)
	return true
}

func islandProc(h, m, w, l uintptr) uintptr {
	s := theIsland
	switch m {
	case 0x0113: // WM_TIMER
		s.tick()
		return 0
	case 0x0021: // WM_MOUSEACTIVATE: клик по острову не забирает окно у игры
		return 3
	case 0x0020: // WM_SETCURSOR
		id := 32512
		if b := s.hit(); b != "" {
			id = 32649
		}
		c, _, _ := pLoadCursor.Call(0, uintptr(id))
		pSetCursor.Call(c)
		return 1
	case 0x0201, 0x0203: // нажатие, в том числе второе подряд
		s.calm = false
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&s.cursor)))
		s.pressed, s.drag = s.hit(), false
		s.from, s.fromX, s.fromY = s.cursor, s.x, s.y
		pSetCapture.Call(h)
		return 0
	case 0x0200:
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&s.cursor)))
		if w&1 != 0 && s.pressed == "" && s.from != (point{}) {
			dx, dy := int(s.cursor.x-s.from.x), int(s.cursor.y-s.from.y)
			if s.drag = s.drag || abs(dx)+abs(dy) > 4; s.drag {
				s.dropAt(s.fromX+dx, s.fromY+dy)
			}
		}
		return 0
	case 0x0202:
		s.calm = false
		id, moved := s.pressed, s.drag // ReleaseCapture сразу пришлёт «мышь отобрали» и всё сбросит
		pReleaseCapture.Call()
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&s.cursor)))
		if moved {
			if b, err := json.Marshal([2]float64{s.fx, s.fy}); err == nil {
				os.WriteFile(s.a.islandPath(), b, 0o644)
			}
		} else if id != "" && s.hit() == id {
			s.act(id)
		}
		s.pressed, s.drag, s.from = "", false, point{}
		return 0
	case 0x0215: // мышь отобрали
		if l != h {
			s.pressed, s.drag, s.from = "", false, point{}
		}
		return 0
	}
	v, _, _ := pDefProc.Call(h, m, w, l)
	return v
}

// hit — кнопка под мышкой.
func (s *island) hit() string {
	if !s.seen || s.p == nil {
		return ""
	}
	x, y := (float64(int(s.cursor.x)-s.x))/s.p.scale-shadow, (float64(int(s.cursor.y)-s.y))/s.p.scale-shadow
	for _, b := range s.pl.hits {
		if b.has(x, y) {
			return b.id
		}
	}
	return ""
}

// act выполняет кнопку. Движок может отвечать не сразу, поэтому он вызывается отдельно от окна.
func (s *island) act(id string) {
	e, st := s.a.e, s.a.e.State()
	do := func(f func() error) {
		go func() {
			if err := f(); err != nil {
				e.set(func(s *State) { s.Error = err.Error() })
				e.g.Beep(false)
			}
		}()
	}
	switch {
	case id == "start" && st.Last == "tried" && st.LastHive == 0 && st.LastAt == 0:
		do(func() error { return e.Farm(st.LastName) })
	case id == "start":
		do(e.Start)
	case strings.HasPrefix(id, "whole:"):
		s.pick = ""
		do(func() error { return e.RecordAll(strings.TrimPrefix(id, "whole:"), true) })
	case id == "more":
		if s.pick == "more" {
			s.pick = ""
		} else {
			s.pick = "more"
		}
	case id == "pause":
		go e.Pause()
	case id == "stop":
		go e.Stop()
	case id == "finish":
		go e.Finish()
	case id == "pick":
		s.pick, s.rev = "field", -1
		go e.Dismiss()
	case id == "pickstages":
		s.pick, s.rev = "stages", -1
		go e.Dismiss()
	case strings.HasPrefix(id, "stages:"), strings.HasPrefix(id, "stage:"):
		s.pick = id
	case strings.HasPrefix(id, "redo:"):
		s.pick = ""
		n, field := stageOf(strings.TrimPrefix(id, "redo:"))
		do(func() error { return e.Redo(n, field) })
	case strings.HasPrefix(id, "check:"):
		s.pick = ""
		n, field := stageOf(strings.TrimPrefix(id, "check:"))
		do(func() error { return e.TryStage(n, field) })
	case id == "retry":
		do(e.Again)
	case id == "check":
		do(func() error { return e.TryStage(st.LastAt, st.LastName) })
	case id == "redo":
		n, field := st.LastAt, st.LastName
		if st.Mode != "idle" { // прямо посреди дороги: остановиться и записать этот же этап
			n, field = st.At, st.Field
		}
		do(func() error {
			e.Stop()
			e.Wait()
			return e.Redo(n, field)
		})
	case id == "pickhive":
		s.pick, s.rev = "hive", -1
	case id == "cancel":
		s.pick = ""
	case strings.HasPrefix(id, "hive:"):
		n := int(id[len(id)-1] - '0')
		s.pick, s.rev = "", -1
		if _, ok := s.my.roads[n]; !ok {
			do(func() error { return e.RecordRoad(n) })
			break
		}
		c := e.Config()
		c.Hive, s.my.hive = n, n
		do(func() error { return e.SetConfig(c) })
	case strings.HasPrefix(id, "field:"):
		s.pick, s.rev = "", -1
		name := strings.TrimPrefix(id, "field:")
		do(func() error {
			if err := e.Choose(name); err != nil || e.fieldRoute(name) != nil {
				return err
			}
			return e.RecordAll(name, false)
		})
	case id == "try":
		do(func() error { return e.Try(st.LastID) })
	case id == "again":
		if st.Whole {
			do(e.Again)
		} else if st.LastBack && st.LastHive > 0 {
			do(e.RecordHome)
		} else if st.LastBack {
			do(func() error { return e.RecordBack(st.LastName) })
		} else if st.LastHive > 0 {
			do(func() error { return e.RecordRoad(st.LastHive) })
		} else {
			do(func() error { return e.Record(st.LastName) })
		}
	case id == "back":
		s.pick = ""
		if name := s.my.noBack; name != "" {
			do(func() error { return e.RecordBack(name) })
		} else {
			do(e.RecordHome)
		}
	case id == "snap":
		s.pick = ""
		do(e.Snap)
	case id == "dismiss":
		go e.Dismiss()
	case id == "eyes":
		s.eyes.toggle()
	case id == "tokens":
		s.tokens.toggle()
	case id == "window":
		s.pick = ""
		go s.a.showWindow()
	case id == "exit":
		s.a.exit()
	}
}

func (s *island) dropAt(x, y int) {
	o, size, ok := s.frame()
	if !ok {
		return
	}
	w := float64(shadow*2+s.w) * s.p.scale
	s.fx = clamp((float64(x-int(o.x))+w/2)/float64(size.X), 0, 1)
	s.fy = clamp(float64(y-int(o.y))/float64(size.Y), 0, 1)
	s.place()
	s.move()
}

// frame — где живёт остров: окно игры, а без неё весь экран.
func (s *island) frame() (point, image.Point, bool) {
	if o, size, ok := s.g.client(); ok && size.X >= 400 && size.Y >= 300 {
		return o, size, true
	}
	w, _, _ := pMetrics.Call(0)
	h, _, _ := pMetrics.Call(1)
	return point{}, image.Pt(int(w), int(h)), w > 0 && h > 0
}

// top — выше этого места окошкам нельзя: там рюкзак и подсказки игры.
func (s *island) top() int { return s.fit.onScreen(image.Pt(0, islandHigh)).Y }

// clicks — куда макрос нажимает сам, в точках экрана.
func (s *island) clicks() []image.Point {
	size, ok := s.fit.Window()
	if !ok {
		return nil
	}
	spots := clickSpots(size)
	for i, p := range spots {
		spots[i] = s.fit.onScreen(p)
	}
	return spots
}

func (s *island) place() {
	o, size, ok := s.frame()
	if !ok {
		return
	}
	k := s.p.scale
	w, h, sh := int((s.w+2*shadow)*k), int((s.h+2*shadow)*k), int(shadow*k)
	top := s.top() - sh
	x := int(s.fx*float64(size.X)) - w/2
	y := max(top, int(s.fy*float64(size.Y)))
	x = max(-sh, min(x, size.X-w+sh))
	y = max(0, min(y, size.Y-h+sh))
	at := image.Rect(x, y, x+w, y+h)
	if s.a.e.State().Mode != "idle" { // туда, куда макрос кликает, острову нельзя
		at = dodge(at, image.Rect(-sh, top, size.X+sh, size.Y+sh), s.clicks())
	}
	s.x, s.y = int(o.x)+at.Min.X, int(o.y)+at.Min.Y
}

func (s *island) move() {
	pSetWindowPos.Call(s.hwnd, 0, uintptr(s.x), uintptr(s.y), 0, 0, 0x0001|0x0004|0x0010)
}

func foreground() uintptr { f, _, _ := pGetForeground.Call(); return f }

func (s *island) tick() {
	s.n++
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&s.cursor)))
	if s.calm && s.n%calmTicks != 0 && s.g.Pressed(MouseL) == s.lmb && (s.cursor == s.last || !s.over(s.cursor) && !s.over(s.last)) {
		return
	}
	s.calm, s.last = true, s.cursor
	defer func() {
		if s.calm != s.slow {
			s.slow = s.calm
			ms := uintptr(tickMs)
			if s.slow {
				ms = calmMs
			}
			pSetTimer.Call(s.hwnd, 1, ms, 0)
		}
	}()
	game := s.g.find()
	_, size, ok := s.g.client()
	open := game != 0 && ok && size.X >= 400 && size.Y >= 300
	if s.n >= s.nextRead || s.p == nil {
		s.nextRead = s.n + 5
		s.refresh(game, open)
	}
	st := s.a.e.State()
	if st.Mode != s.mode { // началось или закончилось дело: открытый выбор уже не к месту
		s.mode, s.pick = st.Mode, ""
	}

	// во время фарма левую кнопку держит макрос, и клик по острову сначала достаётся игре: ловим отпускание сами
	lmb := s.g.Pressed(MouseL)
	if s.lmb && !lmb && st.Mode == "run" && s.pressed == "" && s.hit() != "" {
		s.act(s.hit())
	}
	s.eyes.release(s.lmb && !lmb && st.Mode == "run")
	s.tokens.release(s.lmb && !lmb && st.Mode == "run")
	s.lmb = lmb

	fg := foreground()
	visible := open && (fg == game || fg == s.hwnd) // остров живёт только в игре, без неё вместо него программа
	visible = visible && !s.night.dark()
	extras := visible && open && !s.night.quiet()
	s.eyes.tick(extras)
	s.tokens.tick(extras)
	s.trail.tick(extras && s.a.e.Config().Trail)
	if !visible {
		if s.seen {
			pShowWindow.Call(s.hwnd, 0)
			s.seen, s.drawn, s.pick = false, "", ""
		}
		return
	}

	s.my.eyes, s.my.tokens = s.eyes.open, s.tokens.place.Open
	v := describe(st, s.my, open, s.pick)
	if v.key != s.view.key {
		s.show = 0
	}
	s.view, s.pl = v, s.p.layout(v)
	if s.w == 0 || !s.seen {
		s.w, s.h = s.pl.w, s.pl.h
	}
	ease := func(from, to float64) float64 {
		if math.Abs(to-from) < .6 {
			return to
		}
		return from + (to-from)*.28
	}
	s.w, s.h, s.show = ease(s.w, s.pl.w), ease(s.h, s.pl.h), min(1, s.show+.12)

	x, y := s.x, s.y
	s.place()
	now := 0.0
	if v.tone == yourTurn || v.tone == waiting { // дышит только тогда, когда нужен человек
		now = float64(s.n/3) * 3 * tickMs / 1000
	}
	hover := s.hit()
	was := v
	was.part = math.Round(v.part * 500)
	key := fmt.Sprint(was, s.w, s.h, s.show, now, hover, s.pressed, s.p.scale)
	if key != s.drawn {
		s.drawn, s.calm = key, false
		s.push(s.p.paint(v, s.pl, s.w, s.h, now, s.show, hover, s.pressed))
	} else if x != s.x || y != s.y {
		s.calm = false
		s.move()
	}
	if !s.seen {
		pShowWindow.Call(s.hwnd, 4) // показать, не забирая фокус
		s.seen = true
	}
	s.area = append(s.area[:0], s.boxes()...)
	if s.n%60 == 0 {
		pSetWindowPos.Call(s.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x0001|0x0002|0x0010)
	}
}

func (s *island) over(p point) bool {
	at := image.Pt(int(p.x), int(p.y))
	return slices.ContainsFunc(s.area, func(r image.Rectangle) bool { return at.In(r) })
}

// boxes — остров и открытые окошки на экране.
func (s *island) boxes() []image.Rectangle {
	k := s.p.scale
	list := []image.Rectangle{image.Rect(s.x, s.y, s.x+int((s.w+2*shadow)*k), s.y+int((s.h+2*shadow)*k))}
	if s.eyes.seen {
		list = append(list, image.Rect(s.eyes.x, s.eyes.y, s.eyes.x+s.eyes.w, s.eyes.y+s.eyes.h))
	}
	if s.tokens.seen {
		list = append(list, image.Rect(s.tokens.x, s.tokens.y, s.tokens.x+s.tokens.w, s.tokens.y+s.tokens.h))
	}
	return list
}

func (s *island) refresh(game uintptr, open bool) {
	scale := 1.0
	from := s.hwnd
	if open {
		from = game
	}
	if pGetDpi.Find() == nil {
		if d, _, _ := pGetDpi.Call(from); d >= 48 {
			scale = float64(d) / 96
		}
	}
	if s.p == nil || s.p.scale != scale {
		s.p, s.drawn = newPainter(scale), ""
	}
	if rev := s.a.e.State().Rev; rev != s.rev || time.Since(s.readAt) > 3*time.Second {
		s.rev, s.readAt = rev, time.Now()
		cfg := s.a.e.Config()
		s.my = myData{routes: s.a.e.store.fields(), roads: s.a.e.store.roads(), hive: cfg.Hive}
		backs := s.a.e.store.backs()
		_, ok := s.a.e.store.homes()[cfg.Hive]
		s.my.backs = map[string]bool{}
		for name := range backs {
			s.my.backs[name] = true
		}
		s.my.noHome = !ok
		s.my.field, s.my.many = cfg.Field, cfg.Many
		for _, r := range s.a.e.plan(cfg) {
			s.my.inCircle++
			if _, ok := backs[r.Name]; !ok && s.my.noBack == "" {
				s.my.noBack = r.Name
			}
		}
	}
}

// push отдаёт картинку Windows вместе с прозрачностью.
func (s *island) push(img *image.RGBA) { layered(s.hwnd, img, s.x, s.y) }

func layered(hwnd uintptr, img *image.RGBA, x, y int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	screen, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, screen)
	dc, _, _ := pCreateDC.Call(screen)
	defer pDeleteDC.Call(dc)
	bmp, px := newDIB(dc, w, h)
	if bmp == 0 {
		return
	}
	defer pDeleteObj.Call(bmp)
	for i := 0; i < len(px); i += 4 {
		px[i], px[i+1], px[i+2], px[i+3] = img.Pix[i+2], img.Pix[i+1], img.Pix[i], img.Pix[i+3]
	}
	old, _, _ := pSelect.Call(dc, bmp)
	defer pSelect.Call(dc, old)
	at, size, src := point{int32(x), int32(y)}, point{int32(w), int32(h)}, point{}
	blend := [4]byte{0, 0, 255, 1}
	pUpdateLayered.Call(hwnd, screen, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&size)), dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
}
