package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Окошко «Что видит макрос». Живёт рядом с островом в том же потоке, а смотрит на игру отдельно,
// чтобы остров не ждал. В снимки макроса оно не попадает.
type eyesWindow struct {
	s    *island
	hwnd uintptr
	open bool
	fx   float64 // где середина и верх, в долях окна игры
	fy   float64

	mu    sync.Mutex
	view  eyesView
	fresh bool
	watch bool // окошко сейчас видно, есть для чего смотреть

	last  eyesView
	x, y  int
	w, h  int
	seen  bool
	over  bool // мышь над крестиком
	drag  bool
	press bool
	from  point
	at    image.Point
	n     int
	mode  string
}

var theEyes *eyesWindow

type eyesPlace struct {
	Open bool    `json:"open"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

func (w *eyesWindow) path() string { return filepath.Join(w.s.a.e.store.dir, "окошко.json") }

func openEyes(s *island) *eyesWindow {
	w := &eyesWindow{s: s, open: true, fx: 1, fy: .13}
	p := eyesPlace{true, w.fx, w.fy}
	if b, err := os.ReadFile(w.path()); err == nil && json.Unmarshal(b, &p) == nil {
		w.open, w.fx, w.fy = p.Open, clamp(p.X, 0, 1), clamp(p.Y, 0, 1)
	}
	theEyes = w
	name, _ := syscall.UTF16PtrFromString("TabbyMacroEyes")
	text, _ := syscall.UTF16PtrFromString("Что видит макрос")
	arrow, _, _ := pLoadCursor.Call(0, 32512)
	c := wndClass{proc: syscall.NewCallback(eyesProc), cursor: arrow, name: name}
	c.size = uint32(unsafe.Sizeof(c))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	const ex = 0x00080000 | 0x00000008 | 0x08000000 | 0x00000080 // как у острова
	w.hwnd, _, _ = pCreateWindow.Call(ex, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if w.hwnd == 0 {
		w.open = false
		return w
	}
	pAffinity.Call(w.hwnd, 0x11)
	go w.stare()
	return w
}

const eyesRest = 200 * time.Millisecond

// stare смотрит на игру до пяти раз в секунду, пока окошко видно. На слабом компьютере реже.
func (w *eyesWindow) stare() {
	e := w.s.a.e
	y := eyes{g: e.g, store: e.store, album: album{}, recent: e.wideNow}
	rest := eyesRest
	for ; ; time.Sleep(rest) {
		w.mu.Lock()
		on := w.watch
		w.mu.Unlock()
		if !on {
			continue
		}
		y.tokens = nil
		if e.Config().Tokens {
			y.tokens = theTokens.fresh
		}
		cfg, t0 := e.Config(), time.Now()
		y.ranks = cfg.tokenRanks()
		v, err := y.look(e.State(), cfg.Hive, 2*int(eyesW-2*eyesPad), image.Pt(2*thumbW, 2*thumbH))
		rest = max(eyesRest, 8*time.Since(t0))
		if e.State().Mode == "idle" { // макрос стоит: смотреть часто незачем
			rest = max(rest, 600*time.Millisecond)
		}
		if err != nil {
			v = eyesView{note: err.Error()}
		}
		w.mu.Lock()
		w.view, w.fresh = v, true
		w.mu.Unlock()
	}
}

func eyesProc(h, m, a, l uintptr) uintptr {
	w := theEyes
	switch m {
	case 0x0021: // клик не забирает окно у игры
		return 3
	case 0x0201, 0x0203:
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&w.from)))
		w.press, w.drag, w.at = true, false, image.Pt(w.x, w.y)
		pSetCapture.Call(h)
		return 0
	case 0x0200:
		if a&1 != 0 && w.press {
			var c point
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&c)))
			dx, dy := int(c.x-w.from.x), int(c.y-w.from.y)
			if w.drag = w.drag || abs(dx)+abs(dy) > 4; w.drag {
				w.dropAt(w.at.X+dx, w.at.Y+dy)
			}
		}
		return 0
	case 0x0202:
		moved, press := w.drag, w.press
		w.drag, w.press = false, false
		pReleaseCapture.Call()
		if moved {
			w.save()
		} else if press && w.onClose() {
			w.toggle()
		}
		return 0
	case 0x0215:
		if l != h {
			w.drag, w.press = false, false
		}
		return 0
	}
	v, _, _ := pDefProc.Call(h, m, a, l)
	return v
}

func (w *eyesWindow) save() {
	if b, err := json.Marshal(eyesPlace{w.open, w.fx, w.fy}); err == nil {
		os.WriteFile(w.path(), b, 0o644)
	}
}

func (w *eyesWindow) toggle() {
	if w.hwnd == 0 {
		return
	}
	w.open = !w.open
	w.save()
}

func (w *eyesWindow) onClose() bool {
	if !w.seen || w.s.p == nil {
		return false
	}
	k := w.s.p.scale
	return eyesClose().has(float64(int(w.s.cursor.x)-w.x)/k-shadow, float64(int(w.s.cursor.y)-w.y)/k-shadow)
}

// release: пока макрос держит левую кнопку, обычный клик до окошка не доходит.
func (w *eyesWindow) release(up bool) {
	if up && !w.press && w.onClose() {
		w.toggle()
	}
}

func (w *eyesWindow) dropAt(x, y int) {
	o, size, ok := w.s.frame()
	if !ok {
		return
	}
	w.fx = clamp((float64(x-int(o.x))+float64(w.w)/2)/float64(size.X), 0, 1)
	w.fy = clamp(float64(y-int(o.y))/float64(size.Y), 0, 1)
	w.place()
	w.move()
}

func (w *eyesWindow) place() {
	o, size, ok := w.s.frame()
	if !ok {
		return
	}
	sh := int(shadow * w.s.p.scale)
	in := image.Rect(-sh, w.s.top()-sh, size.X+sh, size.Y+sh)
	x := max(in.Min.X, min(int(w.fx*float64(size.X))-w.w/2, in.Max.X-w.w))
	y := max(in.Min.Y, min(int(w.fy*float64(size.Y)), in.Max.Y-w.h))
	at := image.Rect(x, y, x+w.w, y+w.h)
	k := w.s.p.scale
	top := image.Pt(w.s.x-int(o.x)+sh, w.s.y-int(o.y)+sh)
	isle := image.Rectangle{Min: top, Max: top.Add(image.Pt(int(w.s.w*k), int(w.s.h*k)))}
	if at.Inset(sh).Overlaps(isle) { // под островом окошко не видно и не нажать
		if up := isle.Min.Y - int(8*k) - w.h + sh; isle.Max.Y+w.h > in.Max.Y && up >= in.Min.Y {
			y = up
		} else {
			y = min(isle.Max.Y+int(8*k)-sh, in.Max.Y-w.h)
		}
		at = image.Rect(x, y, x+w.w, y+w.h)
	}
	if w.mode != "idle" {
		at = dodge(at, in, w.s.clicks())
	}
	w.x, w.y = int(o.x)+at.Min.X, int(o.y)+at.Min.Y
}

func (w *eyesWindow) move() {
	pSetWindowPos.Call(w.hwnd, 0, uintptr(w.x), uintptr(w.y), 0, 0, 0x0001|0x0004|0x0010)
}

// tick вызывает остров; can — игра открыта и остров виден.
func (w *eyesWindow) tick(can bool) {
	w.n++
	can = can && w.open
	w.mu.Lock()
	w.watch = can
	fresh := w.fresh
	if fresh {
		w.last, w.fresh = w.view, false
	}
	w.mu.Unlock()
	if !can {
		if w.seen {
			pShowWindow.Call(w.hwnd, 0)
			w.seen, w.last = false, eyesView{}
		}
		return
	}
	w.mode = w.s.a.e.State().Mode
	if w.last.shot == nil && w.last.note == "" { // первого взгляда ещё не было
		return
	}
	over := w.onClose()
	x, y := w.x, w.y
	if fresh || over != w.over || !w.seen {
		w.over = over
		img := w.s.p.paintEyes(w.last, over)
		w.w, w.h = img.Rect.Dx(), img.Rect.Dy()
		w.place()
		layered(w.hwnd, img, w.x, w.y)
	} else if w.place(); x != w.x || y != w.y {
		w.move()
	}
	if !w.seen {
		pShowWindow.Call(w.hwnd, 4)
		w.seen = true
	}
	if w.n%60 == 0 {
		pSetWindowPos.Call(w.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x0001|0x0002|0x0010)
	}
}
