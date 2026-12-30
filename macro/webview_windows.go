package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// WebView2: страница меню внутри собственного окна, без рамки и панелей браузера.
// Сам движок уже стоит в Windows 11 и почти во всех Windows 10. Если его нет, меню откроется через Edge или Chrome, см. openPage.

var (
	ole32        = syscall.NewLazyDLL("ole32.dll")
	pCoInit      = ole32.NewProc("CoInitializeEx")
	pCoTaskFree  = ole32.NewProc("CoTaskMemFree")
	errNoWebView = errors.New("в Windows нет WebView2")
	// события, на которые мы отвечаем: движок сверяет их имена
	iidEnvDone    = syscall.GUID{Data1: 0x4e8a3389, Data2: 0xc9d8, Data3: 0x4bd2, Data4: [8]byte{0xb6, 0xb5, 0x12, 0x4f, 0xee, 0x6c, 0xc1, 0x4d}}
	iidCtrlDone   = syscall.GUID{Data1: 0x6c4819f3, Data2: 0xc9b7, Data3: 0x4260, Data4: [8]byte{0x81, 0x27, 0xc9, 0xf5, 0xbd, 0xe7, 0xf6, 0x8c}}
	iidMessage    = syscall.GUID{Data1: 0x57213f19, Data2: 0x00e6, Data3: 0x49fa, Data4: [8]byte{0x8e, 0x07, 0x89, 0x8e, 0xa0, 0x1e, 0xcb, 0xd2}}
	iidFailed     = syscall.GUID{Data1: 0x79e0aea4, Data2: 0x990b, Data3: 0x42d9, Data4: [8]byte{0xaa, 0x1d, 0x0f, 0xcc, 0x2e, 0x5b, 0xc7, 0xf1}}
	iidUnknown    = syscall.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidController = syscall.GUID{Data1: 0xc979903e, Data2: 0xd4ca, Data3: 0x4228, Data4: [8]byte{0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab}}
)

// ptr превращает число от Windows в указатель на чужую память.
func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// com вызывает метод COM-объекта по его номеру в таблице.
func com(obj uintptr, n int, args ...uintptr) uintptr {
	if obj == 0 {
		return 0x80004003 // E_POINTER
	}
	table := *(*uintptr)(ptr(obj))
	fn := *(*uintptr)(ptr(table + uintptr(n)*unsafe.Sizeof(table)))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func failed(hr uintptr) bool { return int32(hr) < 0 }

// comEvent — наш ответ на событие WebView2. Живёт до конца программы, поэтому ссылки не считает.
type comEvent struct {
	table *[4]uintptr
	iid   syscall.GUID
	f     func(a, b uintptr)
}

var (
	comEvents []*comEvent // чтобы сборщик мусора их не убрал
	comTable  = [4]uintptr{
		syscall.NewCallback(func(this, iid, out uintptr) uintptr {
			if id := *(*syscall.GUID)(ptr(iid)); id != iidUnknown && id != (*comEvent)(ptr(this)).iid {
				*(*uintptr)(ptr(out)) = 0
				return 0x80004002 // E_NOINTERFACE
			}
			*(*uintptr)(ptr(out)) = this
			return 0
		}),
		syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		syscall.NewCallback(func(this, a, b uintptr) uintptr {
			(*comEvent)(ptr(this)).f(a, b)
			return 0
		}),
	}
)

func onEvent(iid syscall.GUID, f func(a, b uintptr)) uintptr {
	e := &comEvent{&comTable, iid, f}
	comEvents = append(comEvents, e)
	return uintptr(unsafe.Pointer(e))
}

// webviewDLL находит установленный WebView2 так же, как это делает загрузчик Microsoft.
func webviewDLL() (string, bool) {
	const inside = `EBWebView\x64\EmbeddedBrowserWebView.dll`
	if dir := os.Getenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER"); dir != "" { // версия, лежащая в папке
		return filepath.Join(dir, inside), true
	}
	const key = `Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, at := range []struct {
		root syscall.Handle
		path string
	}{{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\` + key}, {syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\` + key}, {syscall.HKEY_CURRENT_USER, `SOFTWARE\` + key}} {
		dir := regText(at.root, at.path, "EBWebView")
		if dir == "" {
			continue
		}
		dll := filepath.Join(dir, inside)
		if _, err := os.Stat(dll); err == nil {
			return dll, false
		}
	}
	return "", false
}

func regText(root syscall.Handle, path, name string) string {
	p, _ := syscall.UTF16PtrFromString(path)
	n, _ := syscall.UTF16PtrFromString(name)
	var h syscall.Handle
	if syscall.RegOpenKeyEx(root, p, 0, syscall.KEY_READ, &h) != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)
	var buf [1024]uint16
	var kind uint32
	size := uint32(unsafe.Sizeof(buf)) - 2
	if syscall.RegQueryValueEx(h, n, nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &size) != nil || kind != syscall.REG_SZ {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

// webview — страница в окне. Все вызовы только из потока этого окна.
type webview struct {
	hwnd            uintptr
	env, ctrl, page uintptr
	said            func(string) // страница что-то сказала окну
	ready           func()
	broken          func(error) // движок не запустился или упал
}

// open запускает движок. Ответ придёт позже: ready или broken.
func (v *webview) open(profile, url string, back [3]byte) error {
	dll, own := webviewDLL()
	if dll == "" {
		return errNoWebView
	}
	create := syscall.NewLazyDLL(dll).NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := create.Find(); err != nil {
		return err
	}
	dir, err := syscall.UTF16PtrFromString(profile)
	if err != nil {
		return err
	}
	kind := uintptr(0)
	if own {
		kind = 1
	}
	hr, _, _ := create.Call(1, kind, uintptr(unsafe.Pointer(dir)), 0, onEvent(iidEnvDone, func(hr, env uintptr) {
		if failed(hr) || env == 0 {
			v.broken(syscall.Errno(hr))
			return
		}
		v.env = env
		com(env, 1)
		if hr := com(env, 3, v.hwnd, onEvent(iidCtrlDone, func(hr, ctrl uintptr) {
			if failed(hr) || ctrl == 0 {
				v.broken(syscall.Errno(hr))
				return
			}
			com(ctrl, 1)
			v.ctrl = ctrl
			v.setup(url, back)
		})); failed(hr) {
			v.broken(syscall.Errno(hr))
		}
	}))
	if failed(hr) {
		return syscall.Errno(hr)
	}
	return nil
}

func (v *webview) setup(url string, back [3]byte) {
	com(v.ctrl, 25, uintptr(unsafe.Pointer(&v.page))) // get_CoreWebView2
	if v.page == 0 {
		v.broken(errNoWebView)
		return
	}
	var second uintptr // пока страница грузится, окно тёмное, а не белое
	if !failed(com(v.ctrl, 0, uintptr(unsafe.Pointer(&iidController)), uintptr(unsafe.Pointer(&second)))) && second != 0 {
		com(second, 27, 255|uintptr(back[0])<<8|uintptr(back[1])<<16|uintptr(back[2])<<24)
		com(second, 2)
	}
	var set uintptr
	if com(v.page, 3, uintptr(unsafe.Pointer(&set))); set != 0 {
		for _, n := range []int{10, 12, 14, 18} { // строка состояния, инструменты разработчика, меню правой кнопки, масштаб
			com(set, n, 0)
		}
		com(set, 2)
	}
	var token int64
	com(v.page, 34, onEvent(iidMessage, func(_, args uintptr) {
		var s *uint16
		if failed(com(args, 5, uintptr(unsafe.Pointer(&s)))) || s == nil {
			return
		}
		said := syscall.UTF16ToString(unsafe.Slice(s, 64)[:wideLen(s, 64)])
		pCoTaskFree.Call(uintptr(unsafe.Pointer(s)))
		v.said(said)
	}), uintptr(unsafe.Pointer(&token)))
	com(v.page, 25, onEvent(iidFailed, func(_, args uintptr) { // процесс страницы упал
		var kind int32
		com(args, 3, uintptr(unsafe.Pointer(&kind)))
		switch kind {
		case 0:
			v.broken(errNoWebView)
		case 1:
			com(v.page, 31)
		}
	}), uintptr(unsafe.Pointer(&token)))
	v.fit()
	to, _ := syscall.UTF16PtrFromString(url)
	if hr := com(v.page, 5, uintptr(unsafe.Pointer(to))); failed(hr) {
		v.broken(syscall.Errno(hr))
		return
	}
	v.ready()
}

func wideLen(s *uint16, most int) int {
	for i := range most {
		if *(*uint16)(unsafe.Add(unsafe.Pointer(s), i*2)) == 0 {
			return i
		}
	}
	return most
}

// tell передаёт странице короткое слово.
func (v *webview) tell(s string) {
	if v.page != 0 {
		p, _ := syscall.UTF16PtrFromString(s)
		com(v.page, 33, uintptr(unsafe.Pointer(p)))
	}
}

func (v *webview) show(on bool) {
	if v.ctrl != 0 {
		n := uintptr(0)
		if on {
			n = 1
		}
		com(v.ctrl, 4, n)
	}
}

// wake заставляет движок заново проверить, что окно на экране, и нарисовать страницу.
func (v *webview) wake() {
	if v.ctrl == 0 {
		return
	}
	v.show(false)
	v.show(true)
	v.fit()
	v.moved()
}

func (v *webview) fit() {
	var r winRect
	if pGetClientRect.Call(v.hwnd, uintptr(unsafe.Pointer(&r))); v.ctrl != 0 && r.r > 0 && r.b > 0 {
		com(v.ctrl, 6, uintptr(unsafe.Pointer(&r)))
	}
}

func (v *webview) moved() {
	if v.ctrl != 0 {
		com(v.ctrl, 23)
	}
}

func (v *webview) focus() {
	if v.ctrl != 0 {
		com(v.ctrl, 12, 0)
	}
}

func (v *webview) close() {
	if v.ctrl != 0 {
		com(v.ctrl, 24)
		v.ctrl, v.page = 0, 0
	}
}
