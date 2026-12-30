package main

import (
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// Значок в трее, у часов. Живёт в своём потоке и со своим невидимым окном, поэтому работает и когда меню открыто в браузере.
// Щелчок открывает меню программы, правая кнопка предлагает остановить фарм или закрыть программу совсем.

const (
	trayClass = "TabbyMacroTray"
	trayMsg   = 0x8001 // WM_APP+1: мышь на значке
	trayWait  = 10 * time.Second

	trayOpen, trayStop, trayExit = 1, 2, 3
)

var (
	shell32       = syscall.NewLazyDLL("shell32.dll")
	pNotifyIcon   = shell32.NewProc("Shell_NotifyIconW")
	pRegisterMsg  = user32.NewProc("RegisterWindowMessageW")
	pLoadIcon     = user32.NewProc("LoadIconW")
	pCreatePopup  = user32.NewProc("CreatePopupMenu")
	pAppendMenu   = user32.NewProc("AppendMenuW")
	pDefaultItem  = user32.NewProc("SetMenuDefaultItem")
	pTrackPopup   = user32.NewProc("TrackPopupMenu")
	pDestroyPopup = user32.NewProc("DestroyMenu")
)

// trayData — NOTIFYICONDATAW.
type trayData struct {
	size                uint32
	hwnd                uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloon             uintptr
}

type tray struct {
	a       *App
	hwnd    uintptr
	icon    uintptr
	created uintptr // проводник запустился заново, и значок надо поставить ещё раз
	on      bool
	tip     string
	open    bool // меню значка уже открыто
}

var theTray *tray

func (a *App) runTray() {
	go func() {
		runtime.LockOSThread()
		t := &tray{a: a}
		theTray = t
		if !t.create() {
			a.e.note("Значок в трее не появился")
			return
		}
		var m winMsg
		for {
			if v, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(v) <= 0 {
				return
			}
			pDispatch.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
}

func (t *tray) create() bool {
	name, _ := syscall.UTF16PtrFromString(trayClass)
	again, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	t.created, _, _ = pRegisterMsg.Call(uintptr(unsafe.Pointer(again)))
	c := wndClass{proc: syscall.NewCallback(trayProc), name: name}
	c.size = uint32(unsafe.Sizeof(c))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	// окно не показывается никогда, но оно обычное: окнам только для сообщений Windows не говорит про новый проводник
	h, _, _ := pCreateWindow.Call(0x80, uintptr(unsafe.Pointer(name)), 0, 0x80000000, 0, 0, 0, 0, 0, 0, 0, 0)
	if h == 0 {
		return false
	}
	t.hwnd = h
	if exe, err := os.Executable(); err == nil {
		path, _ := syscall.UTF16PtrFromString(exe)
		side, _, _ := pMetrics.Call(49)
		var id uint32
		pExtractIcon.Call(uintptr(unsafe.Pointer(path)), 0, side, side, uintptr(unsafe.Pointer(&t.icon)), uintptr(unsafe.Pointer(&id)), 1, 0)
	}
	if t.icon == 0 { // без значка Windows оставит в трее пустое место
		t.icon, _, _ = pLoadIcon.Call(0, 32512)
	}
	t.refresh()
	pSetTimer.Call(h, 1, 1000, 0)
	return true
}

func (t *tray) notify(what uintptr) bool {
	d := trayData{hwnd: t.hwnd, id: 1, flags: 1 | 2 | 4, callback: trayMsg, icon: t.icon}
	d.size = uint32(unsafe.Sizeof(d))
	text, _ := syscall.UTF16FromString(t.tip)
	copy(d.tip[:len(d.tip)-1], text)
	v, _, _ := pNotifyIcon.Call(what, uintptr(unsafe.Pointer(&d)))
	return v != 0
}

// refresh ставит значок, если его ещё нет, и меняет подпись, когда макрос начал или закончил работать.
func (t *tray) refresh() {
	tip := tr(trayTip(t.a.e.State()))
	if t.on && tip == t.tip {
		return
	}
	t.tip = tip
	if t.on {
		t.notify(1)
	} else {
		t.on = t.notify(0) || t.notify(1) // Windows зовёт поставить значок заново и тогда, когда он на месте: например, сменился масштаб
	}
}

func trayProc(h, msg, w, l uintptr) uintptr {
	t := theTray
	switch {
	case msg == 0x0113: // WM_TIMER
		t.refresh()
		return 0
	case msg == trayMsg:
		switch l & 0xFFFF {
		case 0x0202: // левая кнопка
			go t.a.showWindow()
		case 0x0205: // правая
			t.menu()
		}
		return 0
	case msg == t.created && msg != 0:
		t.on = false
		t.refresh()
		return 0
	}
	v, _, _ := pDefProc.Call(h, msg, w, l)
	return v
}

func (t *tray) menu() {
	if t.open {
		return
	}
	t.open = true
	defer func() { t.open = false }()
	p, _, _ := pCreatePopup.Call()
	if p == 0 {
		return
	}
	defer pDestroyPopup.Call(p)
	add := func(id uintptr, text string) {
		s, _ := syscall.UTF16PtrFromString(tr(text))
		pAppendMenu.Call(p, 0, id, uintptr(unsafe.Pointer(s)))
	}
	add(trayOpen, "Открыть "+title)
	if t.a.e.State().Mode != "idle" {
		add(trayStop, "Остановить макрос")
	}
	pAppendMenu.Call(p, 0x800, 0, 0)
	add(trayExit, "Выключить полностью")
	pDefaultItem.Call(p, trayOpen, 0)
	var at point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	pSetForeground.Call(t.hwnd) // иначе меню не закроется от щелчка мимо
	id, _, _ := pTrackPopup.Call(p, 0x0100|0x0080|0x0002|0x0020, uintptr(at.x), uintptr(at.y), 0, t.hwnd, 0)
	pPostMessage.Call(t.hwnd, 0, 0, 0)
	switch id {
	case trayOpen:
		go t.a.showWindow()
	case trayStop:
		go t.a.e.Stop()
	case trayExit:
		go t.a.shutDown()
	}
}

// shutDown закрывает программу целиком, даже если фарм почему-то не останавливается.
func (a *App) shutDown() {
	a.e.note("Выключили через трей")
	if !a.hosted.Load() {
		closeWindows() // меню открыто в браузере, без программы эта страница не работает
	}
	a.exit()
	time.Sleep(trayWait)
	for _, k := range []Key{KeyW, KeyA, KeyS, KeyD, KeySpace, KeyShift, MouseL} { // чтобы персонаж не ушёл сам
		a.e.g.Send(k, false)
	}
	a.trayGone()
	os.Exit(0)
}

// trayGone убирает значок, иначе он висит в трее, пока по нему не проведут мышкой.
func (a *App) trayGone() {
	if t := theTray; t != nil && t.hwnd != 0 {
		d := trayData{hwnd: t.hwnd, id: 1}
		d.size = uint32(unsafe.Sizeof(d))
		pNotifyIcon.Call(2, uintptr(unsafe.Pointer(&d)))
	}
}
