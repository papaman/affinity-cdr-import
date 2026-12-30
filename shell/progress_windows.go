package shell

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	showAfter = 900 * time.Millisecond

	wmDestroy = 0x0002
	wmClose   = 0x0010
	wmCommand = 0x0111
	wmTimer   = 0x0113
	wmDPI     = 0x02E0
	wmStatus  = 0x8001 // WM_APP+1: new status text
	wmDone    = 0x8002
)

type progress struct {
	hwnd, label, bar, button, font uintptr

	mu        sync.Mutex
	text      string
	cancelled bool
}

// current is the window of the running job. There is one job at a time, on the main thread.
var (
	current     *progress
	progressCls = sync.OnceValue(func() *uint16 { return registerClass("CDRtoAffinityProgress", progressProc) })
)

// The arguments must stay in place: Windows calls back into Go, which can move the stack.
//
//go:uintptrescapes
func user(name string, a ...uintptr) uintptr { r, _, _ := user32.NewProc(name).Call(a...); return r }

func registerClass(class string, proc func(hwnd, msg, wp, lp uintptr) uintptr) *uint16 {
	name := u16(class)
	self, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	type wndClassEx struct {
		size, style                        uint32
		proc                               uintptr
		clsExtra, wndExtra                 int32
		instance, icon, cursor, background uintptr
		menu, class                        *uint16
		iconSm                             uintptr
	}
	c := &wndClassEx{proc: syscall.NewCallback(proc), instance: self, class: name}
	c.size = uint32(unsafe.Sizeof(*c))
	c.icon = user("LoadIconW", self, iconApp)
	c.cursor = user("LoadCursorW", 0, 32512)
	c.background = 15 + 1 // COLOR_3DFACE
	user("RegisterClassExW", uintptr(unsafe.Pointer(c)))
	return name
}

func progressProc(hwnd, msg, wp, lp uintptr) uintptr {
	p := current
	if p == nil {
		return user("DefWindowProcW", hwnd, msg, wp, lp)
	}
	switch msg {
	case wmTimer:
		user("KillTimer", hwnd, wp)
		user("ShowWindow", hwnd, 5)
		user("SetForegroundWindow", hwnd)
		return 0
	case wmStatus:
		p.mu.Lock()
		s := p.text
		p.mu.Unlock()
		user("SetWindowTextW", p.label, ptr(u16(s)))
		return 0
	case wmDPI:
		p.layout(int(wp & 0xffff))
		return 0
	case wmCommand:
		if wp&0xffff != idCancel {
			break
		}
		fallthrough
	case wmClose:
		p.mu.Lock()
		p.cancelled = true
		p.mu.Unlock()
		user("DestroyWindow", hwnd)
		return 0
	case wmDone:
		user("DestroyWindow", hwnd)
		return 0
	case wmDestroy:
		user("PostQuitMessage", 0)
		return 0
	}
	return user("DefWindowProcW", hwnd, msg, wp, lp)
}

type rect struct{ l, t, r, b int32 }

func (p *progress) layout(dpi int) {
	if dpi < 96 {
		dpi = 96
	}
	px := func(v int) uintptr { return uintptr(v * dpi / 96) }
	old := p.font
	h := -9 * dpi / 72
	p.font, _, _ = gdi32.NewProc("CreateFontW").Call(uintptr(h), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, ptr(u16("Segoe UI")))
	for _, w := range []uintptr{p.label, p.button} {
		user("SendMessageW", w, 0x30, p.font, 1)
	}
	if old != 0 {
		gdi32.NewProc("DeleteObject").Call(old)
	}
	const style, ex = 0x00CA0000, 0x00010000 // caption + system menu, control parent
	r := &rect{0, 0, int32(px(400)), int32(px(120))}
	if f := user32.NewProc("AdjustWindowRectExForDpi"); f.Find() == nil {
		f.Call(uintptr(unsafe.Pointer(r)), style, 0, ex, uintptr(dpi))
	} else {
		user("AdjustWindowRectEx", uintptr(unsafe.Pointer(r)), style, 0, ex)
	}
	w, ht := int(r.r-r.l), int(r.b-r.t)
	work := new(rect) // the desktop without the task bar
	user("SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(work)), 0)
	x, y := (int(work.l+work.r)-w)/2, (int(work.t+work.b)-ht)/2
	user("SetWindowPos", p.hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), 0x14) // no z-order, no activate
	user("MoveWindow", p.label, px(16), px(16), px(368), px(18), 1)
	user("MoveWindow", p.bar, px(16), px(42), px(368), px(14), 1)
	user("MoveWindow", p.button, px(294), px(76), px(90), px(28), 1)
}

// runWithProgress does work in the background. If it takes longer than about a second, a small
// window with the status text and a Cancel button appears. It must run on the main thread.
// false = the user cancelled; work may then still be running and its result must not be used.
func runWithProgress(t *Text, work func(status func(string), stopped func() bool)) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	comctl32.NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&[2]uint32{8, 0x20}))) // progress bar
	cls := progressCls()
	self, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	p := &progress{}
	create := func(class *uint16, text string, style, ex, parent, id uintptr) uintptr {
		return user("CreateWindowExW", ex, ptr(class), ptr(u16(text)), style, 0, 0, 10, 10, parent, id, self, 0)
	}
	p.hwnd = create(cls, AppName, 0x00CA0000, 0x00010000, 0, 0)
	stopped := func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.cancelled }
	if p.hwnd == 0 { // no desktop: work without a window
		work(func(string) {}, stopped)
		return true
	}
	const child = 0x50000000
	p.label = create(u16("STATIC"), "", child|0x4000|0x80, 0, p.hwnd, 0) // end ellipsis, no & prefix
	p.bar = create(u16("msctls_progress32"), "", child|0x08, 0, p.hwnd, 0)
	p.button = create(u16("BUTTON"), t.Cancel, child|0x10000|0x1, 0, p.hwnd, idCancel)
	user("SendMessageW", p.bar, 0x40A, 1, 30) // marquee
	dpi := uintptr(96)
	if f := user32.NewProc("GetDpiForWindow"); f.Find() == nil {
		dpi, _, _ = f.Call(p.hwnd)
	}
	p.layout(int(dpi))
	current = p
	defer func() {
		current = nil
		gdi32.NewProc("DeleteObject").Call(p.font)
	}()
	user("SetTimer", p.hwnd, 1, uintptr(showAfter/time.Millisecond), 0)

	go func() {
		work(func(s string) {
			p.mu.Lock()
			p.text = s
			p.mu.Unlock()
			user("PostMessageW", p.hwnd, wmStatus, 0, 0)
		}, stopped)
		user("PostMessageW", p.hwnd, wmDone, 0, 0)
	}()

	type message struct {
		hwnd   uintptr
		msg    uint32
		wp, lp uintptr
		time   uint32
		x, y   int32
		extra  uint32
	}
	m := new(message)
	for int32(user("GetMessageW", uintptr(unsafe.Pointer(m)), 0, 0, 0)) > 0 {
		if user("IsDialogMessageW", p.hwnd, uintptr(unsafe.Pointer(m))) == 0 {
			user("TranslateMessage", uintptr(unsafe.Pointer(m)))
			user("DispatchMessageW", uintptr(unsafe.Pointer(m)))
		}
	}
	return !stopped()
}
