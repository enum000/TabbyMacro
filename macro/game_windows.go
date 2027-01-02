package main

import (
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")

	pEnumWindows    = user32.NewProc("EnumWindows")
	pIsVisible      = user32.NewProc("IsWindowVisible")
	pIsWindow       = user32.NewProc("IsWindow")
	pIsIconic       = user32.NewProc("IsIconic")
	pShowWindow     = user32.NewProc("ShowWindow")
	pGetText        = user32.NewProc("GetWindowTextW")
	pGetClass       = user32.NewProc("GetClassNameW")
	pGetClientRect  = user32.NewProc("GetClientRect")
	pClientToScreen = user32.NewProc("ClientToScreen")
	pGetForeground  = user32.NewProc("GetForegroundWindow")
	pSetForeground  = user32.NewProc("SetForegroundWindow")
	pSendInput      = user32.NewProc("SendInput")
	pAsyncKey       = user32.NewProc("GetAsyncKeyState")
	pSetCursorPos   = user32.NewProc("SetCursorPos")
	pGetDC          = user32.NewProc("GetDC")
	pReleaseDC      = user32.NewProc("ReleaseDC")
	pMessageBox     = user32.NewProc("MessageBoxW")
	pDpiContext     = user32.NewProc("SetProcessDpiAwarenessContext")
	pCreateDC       = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIB      = gdi32.NewProc("CreateDIBSection")
	pSelect         = gdi32.NewProc("SelectObject")
	pBitBlt         = gdi32.NewProc("BitBlt")
	pStretchBlt     = gdi32.NewProc("StretchBlt")
	pStretchMode    = gdi32.NewProc("SetStretchBltMode")
	pFlush          = gdi32.NewProc("GdiFlush")
	pDeleteObj      = gdi32.NewProc("DeleteObject")
	pDeleteDC       = gdi32.NewProc("DeleteDC")
	pBeep           = kernel32.NewProc("Beep")
	pTimeBegin      = winmm.NewProc("timeBeginPeriod")
)

type point struct{ x, y int32 }
type winRect struct{ l, t, r, b int32 }

// winGame — настоящая игра: окно Roblox на этом компьютере.
type winGame struct {
	shots, dots atomic.Int64 // сколько снято снимков и точек, чтобы видеть нагрузку
	mu          sync.Mutex
	hwnd        uintptr
	next        time.Time
	boards      []*board      // свободная память для снимков
	late        time.Duration // на сколько Windows опаздывает будить
}

func newGame() Game {
	if pDpiContext.Find() == nil {
		pDpiContext.Call(^uintptr(3)) // размеры в настоящих точках экрана на любом мониторе
	}
	pTimeBegin.Call(1)
	g := &winGame{}
	g.watchHand()
	return g
}

func winText(p *syscall.LazyProc, h uintptr) string {
	buf := make([]uint16, 256)
	p.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

// Сначала везде проверяется класс окна, а заголовок потом: заголовок своего же окна отдаёт его поток,
// и если он в это время сам ждёт поиска игры, программа замирает.
func isRoblox(h uintptr) bool {
	c := winText(pGetClass, h) // обычная версия и версия из Microsoft Store
	if c != "WINDOWSCLIENT" && c != "ApplicationFrameWindow" {
		return false
	}
	return winText(pGetText, h) == "Roblox" || c == "WINDOWSCLIENT" && fromPlayer(h)
}

var (
	enumMu    sync.Mutex
	enumFound uintptr
	enumCB    = syscall.NewCallback(func(h, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(h); v != 0 && isRoblox(h) {
			enumFound = h
			return 0
		}
		return 1
	})
)

func (g *winGame) find() uintptr {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hwnd != 0 {
		if ok, _, _ := pIsWindow.Call(g.hwnd); ok != 0 {
			return g.hwnd
		}
		g.hwnd = 0
	}
	if time.Now().Before(g.next) {
		return 0
	}
	g.next = time.Now().Add(400 * time.Millisecond)
	enumMu.Lock()
	enumFound = 0
	pEnumWindows.Call(enumCB, 0)
	g.hwnd = enumFound
	enumMu.Unlock()
	return g.hwnd
}

func (g *winGame) client() (o point, size image.Point, ok bool) {
	h := g.find()
	if h == 0 {
		return
	}
	var r winRect
	if v, _, _ := pGetClientRect.Call(h, uintptr(unsafe.Pointer(&r))); v == 0 {
		return
	}
	pClientToScreen.Call(h, uintptr(unsafe.Pointer(&o)))
	return o, image.Pt(int(r.r), int(r.b)), true
}

func (g *winGame) Window() (image.Point, bool) {
	_, s, ok := g.client()
	return s, ok
}

// Zoom — масштаб экрана, на котором стоит игра, в процентах.
func (g *winGame) Zoom() int {
	if h := g.find(); h != 0 {
		return int(dpiOf(h)*100 + .5)
	}
	return 0
}

func (g *winGame) Focused() bool {
	h := g.find()
	f, _, _ := pGetForeground.Call()
	return h != 0 && f == h
}

func (g *winGame) Focus() bool {
	h := g.find()
	if h == 0 {
		return false
	}
	if m, _, _ := pIsIconic.Call(h); m != 0 {
		pShowWindow.Call(h, 9)
	}
	if !g.Focused() {
		// Windows отдаёт передний план только тому, кто последним получил нажатие
		sendKey(0x38, false, true)
		pSetForeground.Call(h)
		sendKey(0x38, false, false)
		time.Sleep(150 * time.Millisecond)
	}
	return g.Focused()
}

// newDIB — картинка в памяти Windows, 4 байта на точку: синий, зелёный, красный, прозрачность.
func newDIB(dc uintptr, w, h int) (uintptr, []byte) {
	info := struct {
		size          uint32
		w, h          int32
		planes, bits  uint16
		compression   uint32
		image         uint32
		xppm, yppm    int32
		used, central uint32
		colors        [4]byte
	}{size: 40, w: int32(w), h: -int32(h), planes: 1, bits: 32}
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIB.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return 0, nil
	}
	return bmp, unsafe.Slice((*byte)(bits), w*h*4)
}

// board — память для снимков одного размера. Макрос смотрит на игру много раз в секунду, и заводить её каждый раз дорого.
type board struct {
	dc, bmp, old uintptr
	src          []byte
	size         image.Point
}

func newBoard(screen uintptr, size image.Point) (*board, error) {
	b := &board{size: size}
	if b.dc, _, _ = pCreateDC.Call(screen); b.dc == 0 {
		return nil, errors.New("нет доступа к экрану")
	}
	if b.bmp, b.src = newDIB(b.dc, size.X, size.Y); b.bmp == 0 {
		pDeleteDC.Call(b.dc)
		return nil, errors.New("не хватило памяти на снимок экрана")
	}
	b.old, _, _ = pSelect.Call(b.dc, b.bmp)
	return b, nil
}

func (b *board) drop() {
	pSelect.Call(b.dc, b.old)
	pDeleteObj.Call(b.bmp)
	pDeleteDC.Call(b.dc)
}

func (g *winGame) Capture(r image.Rectangle) (*image.RGBA, error) {
	o, size, ok := g.client()
	if !ok || r.Empty() {
		return nil, errors.New("окно Roblox не найдено")
	}
	runtime.LockOSThread() // Windows ждёт, что начнёт и закончит один и тот же поток
	defer runtime.UnlockOSThread()
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("нет доступа к экрану")
	}
	defer pReleaseDC.Call(0, screen)

	b := g.borrow(r.Size())
	if b == nil {
		var err error
		if b, err = newBoard(screen, boardSize(r.Size(), size)); err != nil {
			return nil, err
		}
	}
	v, _, _ := pBitBlt.Call(b.dc, 0, 0, uintptr(r.Dx()), uintptr(r.Dy()), screen, uintptr(int(o.x)+r.Min.X), uintptr(int(o.y)+r.Min.Y), 0x00CC0020)
	if v == 0 {
		b.drop()
		return nil, errors.New("Windows не дал снять экран")
	}
	g.shots.Add(1)
	g.dots.Add(int64(r.Dx() * r.Dy()))
	pFlush.Call()
	img := image.NewRGBA(r)
	from, to := unsafe.Slice((*uint32)(unsafe.Pointer(&b.src[0])), len(b.src)/4), unsafe.Slice((*uint32)(unsafe.Pointer(&img.Pix[0])), len(img.Pix)/4)
	for y := range r.Dy() {
		swapRow(to[y*r.Dx():], from[y*b.size.X:][:r.Dx()])
	}
	g.giveBack(b)
	return img, nil
}

// boardSize — сколько памяти завести под снимок размера r, чтобы она подошла и следующим, немного другим.
func boardSize(r, window image.Point) image.Point {
	if r.Y >= 300 {
		return image.Pt(max(r.X, window.X), max(r.Y, window.Y))
	}
	return image.Pt((r.X+255)/256*256, (r.Y+63)/64*64)
}

// borrow берёт самую маленькую свободную память, куда поместится снимок. Огромную под маленький не берёт: пригодится большому.
func (g *winGame) borrow(size image.Point) *board {
	g.mu.Lock()
	defer g.mu.Unlock()
	best := -1
	for i, b := range g.boards {
		if b.size.X >= size.X && b.size.Y >= size.Y && (size.Y >= 300 || b.size.Y < 600) && (best < 0 || len(b.src) < len(g.boards[best].src)) {
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	b := g.boards[best]
	g.boards = slices.Delete(g.boards, best, best+1)
	return b
}

func (g *winGame) giveBack(b *board) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.boards = append(g.boards, b); len(g.boards) > 6 { // давно не нужную отпускает
		g.boards[0].drop()
		g.boards = slices.Delete(g.boards, 0, 1)
	}
}

// Номера клавиш на самой клавиатуре: от раскладки (русская или английская) они не зависят.
var scans = map[Key]uint16{
	KeyW: 0x11, KeyA: 0x1E, KeyS: 0x1F, KeyD: 0x20, KeySpace: 0x39, KeyE: 0x12, KeyShift: 0x2A,
	KeyLeft: 0x33, KeyRight: 0x34, KeyR: 0x13, KeyEsc: 0x01, KeyEnter: 0x1C,
	"1": 0x02, "2": 0x03, "3": 0x04, "4": 0x05, "5": 0x06, "6": 0x07, "7": 0x08, "8": 0x09, "9": 0x0A, "0": 0x0B,
}

var vks = map[Key]uintptr{
	KeyW: 'W', KeyA: 'A', KeyS: 'S', KeyD: 'D', KeySpace: 0x20, KeyE: 'E', KeyShift: 0xA0,
	KeyLeft: 0xBC, KeyRight: 0xBE, KeyF1: 0x70, KeyF2: 0x71, KeyF3: 0x72, KeyF4: 0x73,
	KeyTurnL: 0x25, KeyTurnR: 0x27, MouseL: 0x01, MouseR: 0x02,
}

// input повторяет строение INPUT из Windows (64 бита, 40 байт).
type input struct {
	kind  uint32
	_     uint32
	union [32]byte
}

type keybdInput struct {
	vk, scan    uint16
	flags, time uint32
	extra       uintptr
}

type mouseInput struct {
	dx, dy            int32
	data, flags, time uint32
	extra             uintptr
}

func sendKey(scan uint16, ext, down bool) {
	in := input{kind: 1}
	k := (*keybdInput)(unsafe.Pointer(&in.union))
	k.scan, k.flags = scan, 0x0008
	if ext {
		k.flags |= 0x0001
	}
	if !down {
		k.flags |= 0x0002
	}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendMouse(dx, dy int, data int32, flags uint32) {
	in := input{}
	m := (*mouseInput)(unsafe.Pointer(&in.union))
	m.dx, m.dy, m.data, m.flags, m.extra = int32(dx), int32(dy), uint32(data), flags, ownMark
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func (g *winGame) Send(k Key, down bool) {
	switch k {
	case MouseL, MouseR:
		f := uint32(0x0002)
		if k == MouseR {
			f = 0x0008
		}
		if !down {
			f *= 2
		}
		sendMouse(0, 0, 0, f)
	default:
		if sc, ok := scans[k]; ok {
			sendKey(sc, false, down)
		}
	}
}

func (g *winGame) Pressed(k Key) bool {
	v, _, _ := pAsyncKey.Call(vks[k])
	return v&0x8000 != 0
}

// Tapped замечает и короткое нажатие, которое началось и кончилось между двумя взглядами: Windows помнит его до следующего вопроса.
func (g *winGame) Tapped(k Key) bool {
	v, _, _ := pAsyncKey.Call(vks[k])
	return v&0x8001 != 0
}

func (g *winGame) Wheel(n int)          { sendMouse(0, 0, int32(n)*120, 0x0800) }
func (g *winGame) MoveMouse(dx, dy int) { sendMouse(dx, dy, 0, 0x0001) }

func (g *winGame) CenterMouse() {
	if _, s, ok := g.client(); ok {
		g.Point(s.Div(2))
	}
}

func (g *winGame) Point(p image.Point) {
	if o, _, ok := g.client(); ok {
		pSetCursorPos.Call(uintptr(int(o.x)+p.X), uintptr(int(o.y)+p.Y))
		time.Sleep(30 * time.Millisecond)
		sendMouse(1, 0, 0, 0x0001) // Roblox замечает мышь только по движению
		sendMouse(-1, 0, 0, 0x0001)
	}
}

func (g *winGame) Beep(ok bool) {
	go func() {
		if ok {
			pBeep.Call(880, 130)
			pBeep.Call(1318, 180)
		} else {
			pBeep.Call(440, 250)
			pBeep.Call(330, 350)
		}
	}()
}

func (g *winGame) Now() time.Time { return time.Now() }

// Sleep: обычный сон Windows кончается чуть позже, поэтому конец ждём вручную. Это занимает процессор,
// так что вручную ждём ровно столько, на сколько Windows опаздывала в последнее время.
func (g *winGame) Sleep(d time.Duration) {
	t0 := time.Now()
	end := t0.Add(d)
	g.mu.Lock()
	late := g.late
	g.mu.Unlock()
	if nap := d - late - 100*time.Microsecond; nap >= time.Millisecond {
		time.Sleep(nap)
		over := time.Since(t0) - nap
		g.mu.Lock()
		g.late = min(2*time.Millisecond, max(over, late-late/16))
		g.mu.Unlock()
	} else if d >= time.Millisecond {
		time.Sleep(d)
		return
	}
	for time.Now().Before(end) {
		runtime.Gosched()
	}
}

// Doze — сон там, где лишняя миллисекунда не важна: процессор в это время свободен.
func (g *winGame) Doze(d time.Duration) { time.Sleep(d) }

func fail(msg string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(tr(msg))
	pMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}

func openFolder(path string) { exec.Command("explorer.exe", path).Start() }

var (
	windowMu    sync.Mutex
	windowFound uintptr
	windowCB    = syscall.NewCallback(func(h, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(h); v != 0 && strings.HasPrefix(winText(pGetClass, h), "Chrome_WidgetWin") &&
			strings.HasPrefix(winText(pGetText, h), title) {
			windowFound = h
			return 0
		}
		return 1
	})
)

// raiseBrowser выводит вперёд меню, открытое в браузере.
func raiseBrowser() bool {
	windowMu.Lock()
	defer windowMu.Unlock()
	windowFound = 0
	pEnumWindows.Call(windowCB, 0)
	if windowFound == 0 {
		return false
	}
	if m, _, _ := pIsIconic.Call(windowFound); m != 0 {
		pShowWindow.Call(windowFound, 9)
	}
	sendKey(0x38, false, true)
	pSetForeground.Call(windowFound)
	sendKey(0x38, false, false)
	return true
}

// openPage открывает меню отдельным окном через Edge или другой браузер на Chromium: запасной путь, см. menu_windows.go.
func openPage(url string) error {
	profile := os.TempDir()
	if c, err := os.UserCacheDir(); err == nil {
		profile = c
	}
	profile = filepath.Join(profile, "FlozMacro")
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		base := os.Getenv(v)
		if base == "" {
			continue
		}
		for _, rel := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`,
			`Yandex\YandexBrowser\Application\browser.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`} {
			exe := filepath.Join(base, rel)
			if _, err := os.Stat(exe); err != nil {
				continue
			}
			if exec.Command(exe, "--app="+url, "--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check",
				"--disable-features=CalculateNativeWinOcclusion", "--window-size=980,720").Start() == nil {
				return nil
			}
		}
	}
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
}

// Thumb снимает окно игры сразу уменьшенным до width точек в ширину: лишние точки Windows просто пропускает.
func (g *winGame) Thumb(width int) (*image.RGBA, error) {
	o, size, ok := g.client()
	if !ok || size.X < 1 || size.Y < 1 {
		return nil, errors.New("окно Roblox не найдено")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("нет доступа к экрану")
	}
	defer pReleaseDC.Call(0, screen)
	width = min(width, size.X)
	b, err := newBoard(screen, image.Pt(width, max(1, size.Y*width/size.X)))
	if err != nil {
		return nil, err
	}
	defer b.drop()
	const skip = 3 // COLORONCOLOR
	pStretchMode.Call(b.dc, skip)
	if v, _, _ := pStretchBlt.Call(b.dc, 0, 0, uintptr(b.size.X), uintptr(b.size.Y), screen, uintptr(int(o.x)), uintptr(int(o.y)), uintptr(size.X), uintptr(size.Y), 0x00CC0020); v == 0 {
		return nil, errors.New("Windows не дал снять экран")
	}
	g.shots.Add(1)
	g.dots.Add(int64(b.size.X * b.size.Y))
	pFlush.Call()
	img := image.NewRGBA(image.Rectangle{Max: b.size})
	from, to := unsafe.Slice((*uint32)(unsafe.Pointer(&b.src[0])), len(b.src)/4), unsafe.Slice((*uint32)(unsafe.Pointer(&img.Pix[0])), len(img.Pix)/4)
	for y := range b.size.Y {
		swapRow(to[y*b.size.X:], from[y*b.size.X:][:b.size.X])
	}
	return img, nil
}

// Relaunch закрывает окно Roblox и открывает игру по ссылке. Связь уже потеряна, терять в этом окне нечего.
func (g *winGame) Relaunch(link string) error {
	if h := g.find(); h != 0 {
		pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if ok, _, _ := pIsWindow.Call(h); ok == 0 {
				break
			}
		}
	}
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", link).Start()
}
