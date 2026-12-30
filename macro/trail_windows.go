package main

import (
	"image"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Прозрачное окно с линией маршрута. Лежит над игрой, но под островом и окошками. Клики проходят сквозь него,
// а в снимки макроса оно не попадает: иначе макрос принял бы собственную линию за что-то на земле.
type trailWindow struct {
	s    *island
	hwnd uintptr
	can  atomic.Bool // игра впереди, и человек не выключил линию
	some atomic.Bool // есть что показывать
	seen bool
	n    int

	frames, spent atomic.Int64 // сколько кадров нарисовано и сколько на них ушло, нс
}

var trailBare bool // для проверок: показывать, даже если окно попадёт в снимки

const (
	trailLeast = 11.5 // мс: чаще рисовать незачем, на мониторах до 85 Гц это каждый кадр, на быстрых каждый второй
	trailShare = 6.0  // во сколько раз отдых длиннее работы
)

var pDwmFlush = dwmapi.NewProc("DwmFlush")

func openTrail(s *island) *trailWindow {
	w := &trailWindow{s: s}
	name, _ := syscall.UTF16PtrFromString("TabbyMacroTrail")
	text, _ := syscall.UTF16PtrFromString("Маршрут")
	c := wndClass{proc: syscall.NewCallback(trailProc), name: name}
	c.size = uint32(unsafe.Sizeof(c))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	const ex = 0x00080000 | 0x00000008 | 0x08000000 | 0x00000080 | 0x00000020 // как у острова, но прозрачное для мыши
	w.hwnd, _, _ = pCreateWindow.Call(ex, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if w.hwnd == 0 {
		return w
	}
	if ok, _, _ := pAffinity.Call(w.hwnd, 0x11); ok == 0 && !trailBare { // старая Windows не умеет прятать окно от снимков
		pDestroy.Call(w.hwnd)
		w.hwnd = 0
		s.a.e.note("Линию маршрута эта Windows показать не может: нужна Windows 10 версии 2004 или новее")
		return w
	}
	go w.draw()
	return w
}

func trailProc(h, m, a, l uintptr) uintptr {
	if m == 0x0084 { // WM_NCHITTEST: мышь здесь ничего не находит
		return ^uintptr(0)
	}
	v, _, _ := pDefProc.Call(h, m, a, l)
	return v
}

// tick вызывает остров: показать, спрятать, держать под собой.
func (w *trailWindow) tick(visible bool) {
	if w.hwnd == 0 {
		return
	}
	w.can.Store(visible)
	show := visible && w.some.Load()
	if w.n++; show && (!w.seen || w.n%60 == 0) {
		pSetWindowPos.Call(w.hwnd, w.s.hwnd, 0, 0, 0, 0, 0x0001|0x0002|0x0010)
	}
	if show != w.seen {
		w.seen = show
		how := uintptr(0)
		if show {
			how = 4
		}
		pShowWindow.Call(w.hwnd, how)
	}
}

// draw рисует линию в стороне, чтобы остров и сам макрос её не ждали. Новый кадр начинается сразу после того, как Windows
// показала прошлый: тогда линия едет вместе с игрой, а не рывками. На слабом компьютере рисует через кадр или реже.
func (w *trailWindow) draw() {
	runtime.LockOSThread()
	thread, _, _ := pCurrentThread.Call()
	pPriority.Call(thread, 1) // работы тут доля миллисекунды, но опаздывать ей нельзя: опоздала, и линия дёрнулась
	var c trailCanvas
	var b sheet
	defer b.drop()
	began, last := time.Now(), time.Now()
	cost := 0.0 // сколько уходит на кадр, мс
	idle := func(d time.Duration) {
		w.some.Store(false)
		time.Sleep(d)
	}
	for {
		if !w.can.Load() {
			idle(100 * time.Millisecond)
			continue
		}
		o, size, ok := w.s.g.client()
		if !ok || size.X < 400 || size.Y < 300 {
			idle(200 * time.Millisecond)
			continue
		}
		if !b.fit(size) {
			idle(time.Second)
			continue
		}
		least := time.Duration(max(trailLeast, trailShare*cost) * float64(time.Millisecond))
		for nextFrame(); time.Since(last) < least; nextFrame() {
		}
		last = time.Now()
		c.use(b.px, size, w.s.fit.fromScreen(image.Rectangle{Max: size}).Max, true)
		pFlush.Call()
		box := c.paint(w.s.a.e.trail.view(w.s.a.e.g.Now()), last.Sub(began).Seconds())
		if box.Empty() {
			idle(30 * time.Millisecond)
			continue
		}
		b.push(w.hwnd, box, o)
		w.some.Store(true)
		cost += (time.Since(last).Seconds()*1000 - cost) * .05
		w.frames.Add(1)
		w.spent.Add(int64(time.Since(last)))
	}
}

// nextFrame ждёт, пока Windows покажет очередной кадр.
func nextFrame() {
	t0 := time.Now()
	bad := pDwmFlush.Find() != nil
	if !bad {
		r, _, _ := pDwmFlush.Call()
		bad = r != 0
	}
	if bad || time.Since(t0) < 500*time.Microsecond { // ждать нечего: тогда просто по часам
		time.Sleep(3 * time.Millisecond)
	}
}

// sheet — память Windows под картинку, одна на все кадры. Линия рисуется прямо в ней.
type sheet struct {
	dc, bmp, old uintptr
	px           []byte
	size         image.Point
	box          image.Rectangle // какой кусок сейчас показан
	loose        int             // сколько кадров подряд он намного больше, чем нужно
}

func (b *sheet) drop() {
	if b.dc != 0 {
		pSelect.Call(b.dc, b.old)
		pDeleteObj.Call(b.bmp)
		pDeleteDC.Call(b.dc)
	}
	*b = sheet{}
}

func (b *sheet) fit(size image.Point) bool {
	if b.size == size {
		return true
	}
	b.drop()
	screen, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, screen)
	b.dc, _, _ = pCreateDC.Call(screen)
	if b.dc == 0 {
		return false
	}
	if b.bmp, b.px = newDIB(b.dc, size.X, size.Y); b.bmp == 0 {
		pDeleteDC.Call(b.dc)
		*b = sheet{}
		return false
	}
	b.old, _, _ = pSelect.Call(b.dc, b.bmp)
	b.size = size
	return true
}

// frame — какой кусок показать, чтобы в него попало всё нужное. Окно с линией не меняет размер на каждом кадре:
// от этого Windows каждый раз заводила бы новую память, а линия мигала.
func (b *sheet) frame(need image.Rectangle) image.Rectangle {
	const step = 96
	snug := image.Rect(need.Min.X/step*step, need.Min.Y/step*step, (need.Max.X+step-1)/step*step, (need.Max.Y+step-1)/step*step).Intersect(image.Rectangle{Max: b.size})
	area := func(r image.Rectangle) int { return r.Dx() * r.Dy() }
	if b.loose++; area(b.box) < 2*area(snug) {
		b.loose = 0
	}
	if !need.In(b.box) {
		b.box, b.loose = b.box.Union(snug), 0
		if area(b.box) > 3*area(snug) {
			b.box = snug
		}
	} else if b.loose > 60 {
		b.box, b.loose = snug, 0
	}
	return b.box
}

// push отдаёт Windows только занятый линией кусок: чем он меньше, тем легче компьютеру.
func (b *sheet) push(hwnd uintptr, need image.Rectangle, o point) {
	box := b.frame(need)
	at, size := point{o.x + int32(box.Min.X), o.y + int32(box.Min.Y)}, point{int32(box.Dx()), int32(box.Dy())}
	src := point{int32(box.Min.X), int32(box.Min.Y)}
	blend := [4]byte{0, 0, 255, 1}
	pUpdateLayered.Call(hwnd, 0, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&size)), b.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
}
