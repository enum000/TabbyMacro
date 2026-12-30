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

// Окно «Токены». Открывается монеткой на острове, размер меняется кнопками и за уголок.
type tokensWindow struct {
	s     *island
	hwnd  uintptr
	place tviewPlace

	mu    sync.Mutex
	view  tokenView
	fresh bool
	watch bool    // окошко сейчас видно
	want  float64 // ширина окошка
	scale float64 // и во сколько раз экран крупнее обычного

	last   tokenView
	x, y   int
	w, h   int
	seen   bool
	over   string
	press  string // за что взялись: кнопка, grip или само окно
	drag   bool
	from   point
	at     image.Point
	wide   float64
	n      int
	mode   string
	glassy bool // клики проходят насквозь, в игру
	bare   bool // старая Windows: окошки макроса попадают в снимки
}

type tviewPlace struct {
	Open bool    `json:"open"`
	X    float64 `json:"x"` // середина и верх, в долях окна игры
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
}

var (
	theTokensWindow *tokensWindow
	pSetWindowLong  = user32.NewProc("SetWindowLongPtrW")
)

const tviewStyle = 0x00080000 | 0x00000008 | 0x08000000 | 0x00000080 // как у острова

func (w *tokensWindow) path() string {
	return filepath.Join(w.s.a.e.store.dir, "окошко токенов.json")
}

func openTokensWindow(s *island) *tokensWindow {
	w := &tokensWindow{s: s, place: tviewPlace{Open: true, X: .2, Y: .55, W: 420}}
	if b, err := os.ReadFile(w.path()); err == nil {
		json.Unmarshal(b, &w.place)
	}
	p := &w.place
	p.X, p.Y, p.W = clamp(p.X, 0, 1), clamp(p.Y, 0, 1), clamp(p.W, tviewMin, tviewMax)
	theTokensWindow = w
	name, _ := syscall.UTF16PtrFromString("TabbyMacroTokens")
	text, _ := syscall.UTF16PtrFromString("Токены")
	arrow, _, _ := pLoadCursor.Call(0, 32512)
	c := wndClass{proc: syscall.NewCallback(tokensProc), cursor: arrow, name: name}
	c.size = uint32(unsafe.Sizeof(c))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	w.hwnd, _, _ = pCreateWindow.Call(tviewStyle, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if w.hwnd == 0 {
		w.place.Open = false
		return w
	}
	hidden, _, _ := pAffinity.Call(w.hwnd, 0x11)
	w.bare = hidden == 0
	go w.stare()
	return w
}

// stare готовит картинку. Во время работы макроса берёт его взгляды, а когда он стоит, смотрит сам: часто, только пока видит токены.
func (w *tokensWindow) stare() {
	e := w.s.a.e
	var shown, drawn time.Time
	var shot time.Duration
	said := ""
	for ; ; time.Sleep(12 * time.Millisecond) {
		w.mu.Lock()
		on, want, scale := w.watch, w.want, w.scale
		w.mu.Unlock()
		theTokens.keep(on)
		if !on || want == 0 {
			time.Sleep(100 * time.Millisecond)
			shown, said = time.Time{}, ""
			continue
		}
		cfg := e.Config()
		v := tokenView{level: func(k int) int { return cfg.tokenLevel(tokenKinds[k].ID) }, ranks: cfg.tokenRanks()}
		img, list, made := theTokens.peek()
		if old := time.Since(made); e.State().Mode == "run" {
			if old > tokenStale { // в дороге и у улья токенов нет, и искать их незачем
				v.note = "Ищу токены только на поле"
			}
		} else if img == nil || old > tviewRest(list, shot, theTokens.spent()) {
			size, ok := e.g.Window()
			t0 := time.Now()
			if !ok || size.X < 400 || size.Y < 300 {
				v.note = "игра не открыта"
			} else if img, err := e.g.Capture(image.Rectangle{Max: size}); err != nil {
				v.note = err.Error()
			} else {
				shot = time.Since(t0)
				if _, err := theTokens.find(snap{img: img, eye: lens{size, camPitch}}); err != nil {
					v.note = err.Error()
				}
			}
			img, list, made = theTokens.peek()
		}
		if v.note == "" {
			if made.Equal(shown) || img == nil || time.Since(drawn) < tviewOften {
				continue
			}
			shown, drawn = made, time.Now()
			v.size, v.list, v.part = img.Rect.Size(), list, theTokens.looked()
			v.shot = shrink(img, img.Rect, tviewShot(v.size, want, scale))
		}
		if v.note != "" {
			if v.note == said {
				continue
			}
			shown = time.Time{}
		}
		said = v.note
		w.mu.Lock()
		w.view, w.fresh = v, true
		w.mu.Unlock()
	}
}

func tokensProc(h, m, a, l uintptr) uintptr {
	w := theTokensWindow
	switch m {
	case 0x0021: // клик не забирает окно у игры
		return 3
	case 0x0020:
		id := 32512
		switch w.hit() {
		case "grip":
			id = 32642
		case "less", "more", "close":
			id = 32649
		}
		c, _, _ := pLoadCursor.Call(0, uintptr(id))
		pSetCursor.Call(c)
		return 1
	case 0x0201, 0x0203:
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&w.s.cursor)))
		if w.press = w.hit(); w.press == "" {
			w.press = "move"
		}
		w.from, w.drag, w.at, w.wide = w.s.cursor, false, image.Pt(w.x, w.y), w.place.W
		pSetCapture.Call(h)
		return 0
	case 0x0200:
		if a&1 != 0 && w.press != "" {
			var c point
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&c)))
			dx, dy := int(c.x-w.from.x), int(c.y-w.from.y)
			if w.drag = w.drag || abs(dx)+abs(dy) > 4; w.drag && w.press == "grip" {
				w.resize(w.wide+float64(dx)/w.s.p.scale, w.at)
			} else if w.drag && w.press == "move" {
				w.dropAt(w.at.X+dx, w.at.Y+dy)
			}
		}
		return 0
	case 0x0202:
		id, moved := w.press, w.drag
		w.press, w.drag = "", false
		pReleaseCapture.Call()
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&w.s.cursor)))
		if moved {
			w.save()
		} else if id == w.hit() {
			w.act(id)
		}
		return 0
	case 0x0215:
		if l != h {
			w.press, w.drag = "", false
		}
		return 0
	}
	v, _, _ := pDefProc.Call(h, m, a, l)
	return v
}

func (w *tokensWindow) act(id string) {
	at := image.Pt(w.x, w.y)
	switch id {
	case "close":
		w.toggle()
	case "less":
		w.resize(w.place.W-tviewStep, at)
		w.save()
	case "more":
		w.resize(w.place.W+tviewStep, at)
		w.save()
	}
}

func (w *tokensWindow) save() {
	if b, err := json.Marshal(w.place); err == nil {
		os.WriteFile(w.path(), b, 0o644)
	}
}

func (w *tokensWindow) toggle() {
	if w.hwnd == 0 {
		return
	}
	w.place.Open = !w.place.Open
	w.save()
}

func (w *tokensWindow) hit() string {
	if !w.seen || w.s.p == nil {
		return ""
	}
	k := w.s.p.scale
	return tviewHit(float64(w.w)/k-2*shadow, float64(w.h)/k-2*shadow, float64(int(w.s.cursor.x)-w.x)/k-shadow, float64(int(w.s.cursor.y)-w.y)/k-shadow)
}

// release: пока макрос держит левую кнопку, обычный клик до окошка не доходит.
func (w *tokensWindow) release(up bool) {
	if up && w.press == "" {
		w.act(w.hit())
	}
}

// resize меняет ширину, а левый верхний угол оставляет на месте.
func (w *tokensWindow) resize(to float64, corner image.Point) {
	_, size, ok := w.s.frame()
	if !ok {
		return
	}
	w.place.W = clamp(to, tviewMin, max(tviewMin, min(tviewMax, float64(size.X)/w.s.p.scale*.8)))
	w.draw()
	w.dropAt(corner.X, corner.Y)
}

func (w *tokensWindow) dropAt(x, y int) {
	o, size, ok := w.s.frame()
	if !ok {
		return
	}
	w.place.X = clamp((float64(x-int(o.x))+float64(w.w)/2)/float64(size.X), 0, 1)
	w.place.Y = clamp(float64(y-int(o.y))/float64(size.Y), 0, 1)
	w.stand()
	w.move()
}

func (w *tokensWindow) stand() {
	o, size, ok := w.s.frame()
	if !ok {
		return
	}
	sh := int(shadow * w.s.p.scale)
	in := image.Rect(-sh, w.s.top()-sh, size.X+sh, size.Y+sh)
	x := max(in.Min.X, min(int(w.place.X*float64(size.X))-w.w/2, in.Max.X-w.w))
	y := max(in.Min.Y, min(int(w.place.Y*float64(size.Y)), in.Max.Y-w.h))
	at := image.Rect(x, y, x+w.w, y+w.h)
	glassy := false
	if w.mode != "idle" {
		at = dodge(at, in, w.s.clicks())
		for _, p := range w.s.clicks() { // большому окошку не увернуться: пусть клики макроса проходят сквозь него
			glassy = glassy || p.In(at.Inset(-8))
		}
	}
	if glassy != w.glassy {
		w.glassy = glassy
		style := uintptr(tviewStyle)
		if glassy {
			style |= 0x20
		}
		pSetWindowLong.Call(w.hwnd, ^uintptr(19), style)
	}
	w.x, w.y = int(o.x)+at.Min.X, int(o.y)+at.Min.Y
}

func (w *tokensWindow) move() {
	pSetWindowPos.Call(w.hwnd, 0, uintptr(w.x), uintptr(w.y), 0, 0, 0x0001|0x0004|0x0010)
}

func (w *tokensWindow) draw() {
	img := w.s.p.paintTokens(w.last, w.place.W, w.over)
	w.w, w.h = img.Rect.Dx(), img.Rect.Dy()
	w.stand()
	layered(w.hwnd, img, w.x, w.y)
	w.mu.Lock()
	w.want, w.scale = w.place.W, w.s.p.scale
	w.mu.Unlock()
}

// own — окошки макроса в точках игры.
func (w *tokensWindow) own() []image.Rectangle {
	o, _, ok := w.s.frame()
	if !ok {
		return nil
	}
	var list []image.Rectangle
	add := func(seen bool, x, y, wide, high int) {
		if seen {
			list = append(list, w.s.fit.fromScreen(image.Rect(x, y, x+wide, y+high).Sub(image.Pt(int(o.x), int(o.y)))))
		}
	}
	k := w.s.p.scale
	add(w.seen, w.x, w.y, w.w, w.h)
	add(w.s.eyes.seen, w.s.eyes.x, w.s.eyes.y, w.s.eyes.w, w.s.eyes.h)
	add(w.s.seen, w.s.x, w.s.y, int((w.s.w+2*shadow)*k), int((w.s.h+2*shadow)*k))
	return list
}

// tick вызывает остров; can — игра открыта и остров виден.
func (w *tokensWindow) tick(can bool) {
	if w.hwnd == 0 || w.s.p == nil {
		return
	}
	if w.n++; w.bare && w.n%10 == 0 {
		own := w.own()
		go theTokens.hide(own) // глаза могут быть заняты взглядом, остров ждать не должен
	}
	can = can && w.place.Open
	w.mu.Lock()
	w.watch = can
	if w.want == 0 {
		w.want, w.scale = w.place.W, w.s.p.scale
	}
	fresh := w.fresh
	if fresh {
		w.last, w.fresh = w.view, false
	}
	w.mu.Unlock()
	if !can {
		if w.seen {
			pShowWindow.Call(w.hwnd, 0)
			w.seen, w.last = false, tokenView{}
		}
		return
	}
	w.mode = w.s.a.e.State().Mode
	if w.last.shot == nil && w.last.note == "" { // первого взгляда ещё не было
		return
	}
	over := w.hit()
	x, y := w.x, w.y
	if fresh || over != w.over || !w.seen {
		w.over = over
		w.draw()
	} else if w.stand(); x != w.x || y != w.y {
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
