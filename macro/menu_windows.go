package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// Окно меню: обычная программа со своей шапкой. Его двигают и меняют в размере где угодно, в том числе поверх игры.
// Когда Roblox свернули или закрыли, остров пропадает вместе с игрой, и вместо него выходит это окно.

const (
	menuClass = "TabbyMacroMenu"
	winW      = 980 // вместе с невидимыми краями, за которые тянут окно
	winH      = 760
	msgOpen   = 0x8001 // WM_APP+1: показать меню, просит и вторая копия программы
	msgDrag   = 0x8002
	msgMax    = 0x8003
	msgFail   = 0x8004
	msgLoaded = 0x8005
	timerWake = 4
	mostWakes = 40
)

var (
	dwmapi       = syscall.NewLazyDLL("dwmapi.dll")
	pExtractIcon = user32.NewProc("PrivateExtractIconsW")
	pDwmSet      = dwmapi.NewProc("DwmSetWindowAttribute")
	pBrush       = gdi32.NewProc("CreateSolidBrush")
	pFindWindow  = user32.NewProc("FindWindowW")
	pAllowFront  = user32.NewProc("AllowSetForegroundWindow")
	pGetWinRect  = user32.NewProc("GetWindowRect")
	pIsZoomed    = user32.NewProc("IsZoomed")
	pDestroy     = user32.NewProc("DestroyWindow")
	pKillTimer   = user32.NewProc("KillTimer")
	pTranslate   = user32.NewProc("TranslateMessage")
	pWorkArea    = user32.NewProc("SystemParametersInfoW")
	pMonitorOf   = user32.NewProc("MonitorFromRect")
	pSendMessage = user32.NewProc("SendMessageW")
	menuBack     = [3]byte{0x1b, 0x19, 0x16}
)

const (
	noSize, noMove, noOrder, noActivate, frameChanged, showIt, hideIt = 0x1, 0x2, 0x4, 0x10, 0x20, 0x40, 0x80
)

type menu struct {
	a    *App
	g    *winGame
	hwnd uintptr
	v    webview

	loaded bool // страница готова
	want   bool // меню надо показать, как только страница загрузится
	front  bool // показать вместе с передним планом
	where  string
	since  int     // сколько тиков игра в новом состоянии
	rect   winRect // где стоит окно
	failed bool
	wakes  int // сколько раз будили страницу, ожидая от неё первый кадр, -1: кадр уже был
}

var theMenu *menu

// realGame — настоящее окно игры и слой, через который на него смотрит макрос.
func realGame(g Game) (*fitGame, *winGame, bool) {
	fit, ok := g.(*fitGame)
	if !ok {
		raw, ok := g.(*winGame)
		return newFit(g), raw, ok
	}
	raw, ok := fit.raw.(*winGame)
	return fit, raw, ok
}

// Where — что с игрой: none (закрыта), min (свёрнута), open.
func (g *winGame) Where() string {
	if g.find() == 0 {
		return "none"
	}
	if _, size, ok := g.client(); !ok || size.X < 400 || size.Y < 300 {
		return "min"
	}
	return "open"
}

func (m *menu) rectPath() string { return filepath.Join(m.a.e.store.dir, "окно.json") }

// openWindow показывает меню своим окном. Без WebView2 оно открывается через браузер.
func (a *App) openWindow(url string) error {
	_, g, ok := realGame(a.e.g)
	if !ok {
		return openPage(url)
	}
	m := &menu{a: a, g: g, want: true, front: true, where: g.Where()}
	up := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		pCoInit.Call(0, 2)
		if err := m.create(url); err != nil {
			if m.hwnd != 0 {
				pDestroy.Call(m.hwnd)
			}
			up <- err
			return
		}
		a.hosted.Store(true)
		up <- nil
		var msg winMsg
		for {
			if v, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0); int32(v) <= 0 {
				return
			}
			pTranslate.Call(uintptr(unsafe.Pointer(&msg)))
			pDispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	if err := <-up; err != nil {
		a.e.note("Своё окно не открылось, показываю меню в браузере: " + err.Error())
		return openPage(url)
	}
	return nil
}

func (m *menu) create(url string) error {
	if dll, _ := webviewDLL(); dll == "" {
		return errNoWebView
	}
	theMenu = m
	name, _ := syscall.UTF16PtrFromString(menuClass)
	text, _ := syscall.UTF16PtrFromString(title)
	arrow, _, _ := pLoadCursor.Call(0, 32512)
	brush, _, _ := pBrush.Call(uintptr(menuBack[0]) | uintptr(menuBack[1])<<8 | uintptr(menuBack[2])<<16)
	c := wndClass{proc: syscall.NewCallback(menuProc), cursor: arrow, background: brush, name: name}
	if exe, err := os.Executable(); err == nil {
		path, _ := syscall.UTF16PtrFromString(exe)
		for i, to := range []*uintptr{&c.icon, &c.iconSm} { // большой и маленький значок ровно под масштаб экрана
			side, _, _ := pMetrics.Call([]uintptr{11, 49}[i])
			var id uint32
			pExtractIcon.Call(uintptr(unsafe.Pointer(path)), 0, side, side, uintptr(unsafe.Pointer(to)), uintptr(unsafe.Pointer(&id)), 1, 0)
		}
	}
	c.size = uint32(unsafe.Sizeof(c))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	// обычное окно с кнопкой на панели задач, края и тень рисует Windows, шапку рисует страница
	h, _, err := pCreateWindow.Call(0x00040000, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), 0x00CF0000, 0, 0, winW, winH, 0, 0, 0, 0)
	if h == 0 {
		return err
	}
	m.hwnd = h
	m.dwm(33, 2) // скруглённые углы в Windows 11
	m.dwm(20, 1) // тёмная рамка
	m.rect = m.firstRect()

	profile := os.TempDir()
	if dir, err := os.UserCacheDir(); err == nil {
		profile = dir
	}
	m.v = webview{hwnd: m.hwnd, said: m.said, ready: func() {}, broken: func(err error) {
		if !m.failed {
			m.failed = true
			m.a.e.note("Окно меню остановилось: " + err.Error())
			pPostMessage.Call(m.hwnd, msgFail, 0, 0)
		}
	}}
	// Движок, созданный в спрятанном окне, считает страницу невидимой и ничего не рисует до первого щелчка.
	// Поэтому окно выходит раньше него: сначала просто тёмное, через мгновение со страницей.
	m.put(0, m.rect, noOrder|noActivate|frameChanged)
	pShowWindow.Call(m.hwnd, 9)
	m.raise()
	pSetTimer.Call(m.hwnd, 1, 100, 0)
	pSetTimer.Call(m.hwnd, 3, 20000, 0) // если страница так и не ответила
	return m.v.open(filepath.Join(profile, "TabbyMacro", "Окно"), url, menuBack)
}

func (m *menu) dwm(attr, v uint32) {
	if pDwmSet.Find() == nil {
		pDwmSet.Call(m.hwnd, uintptr(attr), uintptr(unsafe.Pointer(&v)), 4)
	}
}

func dpiOf(h uintptr) float64 {
	if pGetDpi.Find() == nil {
		if d, _, _ := pGetDpi.Call(h); d >= 48 {
			return float64(d) / 96
		}
	}
	return 1
}

// firstRect — где окно стояло в прошлый раз, а в первый раз посередине экрана.
func (m *menu) firstRect() winRect {
	var r, area winRect
	if b, err := os.ReadFile(m.rectPath()); err == nil {
		var v [4]int32
		if json.Unmarshal(b, &v) == nil && v[2]-v[0] >= 400 && v[3]-v[1] >= 300 {
			r = winRect{v[0], v[1], v[2], v[3]}
			if on, _, _ := pMonitorOf.Call(uintptr(unsafe.Pointer(&r)), 0); on != 0 { // этот монитор ещё подключён
				return r
			}
		}
	}
	pWorkArea.Call(0x30, 0, uintptr(unsafe.Pointer(&area)), 0)
	return centred(area, dpiOf(m.hwnd))
}

// centred ставит окно посередине места и не даёт ему вылезти за край.
func centred(area winRect, k float64) winRect {
	aw, ah := area.r-area.l, area.b-area.t
	w, h := min(int32(winW*k), aw), min(int32(winH*k), ah)
	x, y := area.l+(aw-w)/2, area.t+(ah-h)/2
	return winRect{x, y, x + w, y + h}
}

func (m *menu) iconic() bool { v, _, _ := pIsIconic.Call(m.hwnd); return v != 0 }
func (m *menu) shown() bool {
	v, _, _ := pIsVisible.Call(m.hwnd)
	return v != 0 && !m.iconic()
}

func (m *menu) put(after uintptr, r winRect, flags uintptr) {
	pSetWindowPos.Call(m.hwnd, after, uintptr(r.l), uintptr(r.t), uintptr(r.r-r.l), uintptr(r.b-r.t), flags)
}

// show показывает окно там, где его оставили. front — человек сам его попросил, иначе оно никого не загораживает.
func (m *menu) show(front bool) {
	if !m.loaded {
		m.want, m.front = true, m.front || front
		return
	}
	seen, _, _ := pIsVisible.Call(m.hwnd)
	if seen == 0 {
		m.put(0, m.rect, noOrder|noActivate|frameChanged)
	}
	if front {
		if seen == 0 || m.iconic() {
			pShowWindow.Call(m.hwnd, 9)
		}
	} else if seen == 0 || m.iconic() { // вышло само: встаёт под окно, в котором человек сейчас сидит
		pShowWindow.Call(m.hwnd, 4)
		if f := foreground(); f != 0 && f != m.hwnd {
			pSetWindowPos.Call(m.hwnd, f, 0, 0, 0, 0, noSize|noMove|noActivate)
		}
	}
	if front {
		m.raise()
		m.v.focus()
	}
	m.v.fit()
	m.look()
	m.wake()
}

func (m *menu) raise() {
	sendKey(0x38, false, true)
	pSetForeground.Call(m.hwnd)
	sendKey(0x38, false, false)
	pSetWindowPos.Call(m.hwnd, 0, 0, 0, 0, 0, noSize|noMove) // выше остальных только сейчас, любой клик по другому окну его закроет
}

// wake просит страницу нарисовать кадр и повторяет, пока она не ответит «painted».
func (m *menu) wake() {
	m.wakes = 0
	m.v.wake()
	m.v.tell("shown")
	pSetTimer.Call(m.hwnd, timerWake, 250, 0)
}

// look говорит странице, какую шапку рисовать.
func (m *menu) look() {
	z, _, _ := pIsZoomed.Call(m.hwnd)
	is := "app"
	if z != 0 {
		is = "max"
	}
	if m.where == "open" { // остров в игре останется, поэтому крестик только прячет окно
		is += " game"
	}
	m.v.tell(is)
}

func (m *menu) tick() {
	where := m.g.Where()
	if where == m.where {
		m.since = 0
		return
	}
	if m.since++; m.since < 3 { // игра может мигнуть, пока запускается
		return
	}
	was := m.where
	m.where, m.since = where, 0
	if was == "open" { // остров исчез вместе с игрой, вместо него программа
		m.show(false)
		return
	}
	m.look()
}

// said — нажатия в шапке, которую рисует страница.
func (m *menu) said(s string) {
	switch s {
	case "ready":
		if !m.loaded {
			m.loaded = true
			pKillTimer.Call(m.hwnd, 3)
			if m.want { // не здесь: внутри события WebView2 нельзя менять фокус и передний план
				pPostMessage.Call(m.hwnd, msgLoaded, 0, 0)
			}
		}
		m.look()
	case "painted":
		pKillTimer.Call(m.hwnd, timerWake)
		if m.wakes > 0 {
			m.a.e.note(fmt.Sprintf("Окно меню нарисовалось не сразу, будил страницу раз: %d", m.wakes))
		}
		m.wakes = -1
	case "drag":
		pPostMessage.Call(m.hwnd, msgDrag, 0, 0)
	case "max":
		pPostMessage.Call(m.hwnd, msgMax, 0, 0)
	case "min":
		pPostMessage.Call(m.hwnd, 0x0112, 0xF020, 0)
	case "close":
		pPostMessage.Call(m.hwnd, 0x0010, 0, 0)
	}
}

func (m *menu) remember() {
	z, _, _ := pIsZoomed.Call(m.hwnd)
	if z != 0 || !m.shown() {
		return
	}
	pGetWinRect.Call(m.hwnd, uintptr(unsafe.Pointer(&m.rect)))
	if b, err := json.Marshal([4]int32{m.rect.l, m.rect.t, m.rect.r, m.rect.b}); err == nil {
		os.WriteFile(m.rectPath(), b, 0o644)
	}
}

func menuProc(h, msg, w, l uintptr) uintptr {
	m := theMenu
	if m.hwnd == 0 {
		m.hwnd = h
	}
	def := func() uintptr { v, _, _ := pDefProc.Call(h, msg, w, l); return v }
	switch msg {
	case 0x0083: // WM_NCCALCSIZE: шапки нет, остальные края обычные
		if w == 0 {
			return def()
		}
		r := (*winRect)(ptr(l))
		top := r.t
		def()
		r.t = top
		if z, _, _ := pIsZoomed.Call(h); z != 0 { // развёрнутое окно Windows ставит чуть выше экрана
			a, _, _ := pMetrics.Call(33)
			b, _, _ := pMetrics.Call(92)
			r.t += int32(a + b)
		}
		return 0
	case 0x0086: // WM_NCACTIVATE: не рисовать старую шапку
		v, _, _ := pDefProc.Call(h, msg, w, ^uintptr(0))
		return v
	case 0x0024: // WM_GETMINMAXINFO
		k := dpiOf(h)
		lo := (*[10]int32)(ptr(l))
		def()
		lo[6], lo[7] = int32(760*k), int32(560*k)
		return 0
	case 0x0113:
		switch w {
		case 1:
			m.tick()
		case 3:
			pKillTimer.Call(h, 3)
			if !m.loaded {
				m.v.broken(errNoWebView)
			}
		case timerWake:
			if m.wakes < 0 || !m.shown() {
				pKillTimer.Call(h, timerWake)
				return 0
			}
			if m.wakes++; m.wakes > mostWakes {
				pKillTimer.Call(h, timerWake)
				m.a.e.note("Окно меню так и не ответило, что нарисовалось")
				return 0
			}
			m.v.wake()
			m.v.tell("shown")
		}
		return 0
	case 0x0005: // WM_SIZE
		m.v.show(w != 1) // свёрнутое окно ничего не рисует
		if w != 1 {
			m.v.fit()
			m.look()
		}
		return 0
	case 0x0003:
		m.v.moved()
		return 0
	case 0x0232: // WM_EXITSIZEMOVE
		m.remember()
		return 0
	case 0x0007: // WM_SETFOCUS
		m.v.focus()
		return 0
	case 0x02E0: // WM_DPICHANGED
		m.put(0, *(*winRect)(ptr(l)), noOrder|noActivate)
		return 0
	case msgOpen:
		m.show(true)
		return 0
	case msgLoaded:
		if m.want {
			m.want = false
			// окно уже на экране: если человек за это время ушёл в другое, не выскакиваем поверх
			m.show(m.front && foreground() == m.hwnd)
		}
		return 0
	case msgDrag:
		pReleaseCapture.Call()
		pSendMessage.Call(h, 0x00A1, 2, 0)
		return 0
	case msgMax:
		if z, _, _ := pIsZoomed.Call(h); z != 0 {
			pShowWindow.Call(h, 9)
		} else {
			pShowWindow.Call(h, 3)
		}
		return 0
	case msgFail: // дальше меню живёт в браузере
		m.v.close()
		m.a.hosted.Store(false)
		pKillTimer.Call(h, 1)
		pDestroy.Call(h)
		go openPage("http://" + addr + "/")
		return 0
	case 0x0010: // WM_CLOSE: пока открыта игра, крестик прячет окно, а остров работает дальше
		m.remember()
		if m.where == "open" && m.a.a.ok() && !m.iconic() {
			pShowWindow.Call(h, 6)
		} else {
			m.a.exit()
		}
		return 0
	}
	return def()
}

// raiseWindow выводит вперёд уже открытое меню: этой копии программы или другой.
func raiseWindow() bool {
	name, _ := syscall.UTF16PtrFromString(menuClass)
	if h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(name)), 0); h != 0 {
		pAllowFront.Call(^uintptr(0))
		pPostMessage.Call(h, msgOpen, 0, 0)
		return true
	}
	return raiseBrowser()
}

// watchBrowser делает то же для меню в браузере: игра пропала с экрана — вместо острова выходит программа.
func (a *App) watchBrowser() {
	was, n := a.where(), 0
	for range time.Tick(200 * time.Millisecond) {
		now := a.where()
		if now == was {
			n = 0
			continue
		}
		if n++; n < 3 {
			continue
		}
		if was == "open" && !a.hosted.Load() {
			a.showWindow()
		}
		was, n = now, 0
	}
}
