package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// Сырой ввод мыши: Windows рассказывает про каждое её движение. Свои движения макрос помечает, остальные сделал человек.
// Смотрит только, пока впереди игра и зажата правая кнопка: тогда мышь поворачивает камеру.

const ownMark = 0x7ABB1 // пометка на всём, что двигает и нажимает сам макрос

type hand struct {
	mu           sync.Mutex
	s            swing
	mine         bool // правую кнопку держит макрос
	lastX, lastY int
	placed       bool
}

type rawDevice struct {
	page, usage uint16
	flags       uint32
	hwnd        uintptr
}

type rawMouse struct {
	kind, size uint32
	device, w  uintptr
	flags, _   uint16
	button     uint16
	data       uint16
	raw        uint32
	x, y       int32
	extra      uint32
}

var (
	pRegisterRaw = user32.NewProc("RegisterRawInputDevices")
	pGetRaw      = user32.NewProc("GetRawInputData")
	theHand      hand
	handGame     *winGame
	handOnce     sync.Once
)

func (g *winGame) watchHand() {
	handOnce.Do(func() {
		handGame = g
		go func() {
			runtime.LockOSThread()
			name, _ := syscall.UTF16PtrFromString("TabbyMacroHand")
			c := wndClass{proc: syscall.NewCallback(handProc), name: name}
			c.size = uint32(unsafe.Sizeof(c))
			pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
			h, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0) // окно только для сообщений
			if h == 0 {
				return
			}
			d := rawDevice{1, 2, 0x100, h} // мышь, даже когда впереди другое окно
			if ok, _, _ := pRegisterRaw.Call(uintptr(unsafe.Pointer(&d)), 1, unsafe.Sizeof(d)); ok == 0 {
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
	})
}

func handProc(h, msg, w, l uintptr) uintptr {
	if msg == 0x00FF { // WM_INPUT
		var r rawMouse
		size := uint32(unsafe.Sizeof(r))
		if n, _, _ := pGetRaw.Call(l, 0x10000003, uintptr(unsafe.Pointer(&r)), uintptr(unsafe.Pointer(&size)), 24); int32(n) > 0 && r.kind == 0 {
			theHand.take(&r, handGame.Focused)
		}
	}
	v, _, _ := pDefProc.Call(h, msg, w, l)
	return v
}

func (h *hand) take(r *rawMouse, ahead func() bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	const down, up = 0x0004, 0x0008          // правая кнопка
	if r.extra == ownMark || r.device == 0 { // без устройства приходит то, что послала программа
		h.mine = (h.mine || r.button&down != 0) && r.button&up == 0
		return
	}
	dx, dy := int(r.x), int(r.y)
	if r.flags&1 != 0 { // планшет или удалённый экран: не сдвиг, а место от 0 до 65535
		at := func(v int32, metric uintptr) int {
			side, _, _ := pMetrics.Call(metric)
			return int(v) * int(side) / 65536
		}
		x, y := at(r.x, 0), at(r.y, 1)
		if dx, dy = x-h.lastX, y-h.lastY; !h.placed {
			dx, dy = 0, 0
		}
		h.lastX, h.lastY, h.placed = x, y, true
	}
	if r.button&down != 0 {
		h.s.held = ahead()
	}
	if h.s.held || h.mine {
		h.s.dx, h.s.dy = h.s.dx+dx, h.s.dy+dy
	}
	if r.button&up != 0 {
		h.s.held = false
	}
}

// Swung отдаёт, на сколько человек повёл мышь с прошлого вопроса.
func (g *winGame) Swung() swing {
	theHand.mu.Lock()
	defer theHand.mu.Unlock()
	s := theHand.s
	theHand.s.dx, theHand.s.dy = 0, 0
	return s
}
