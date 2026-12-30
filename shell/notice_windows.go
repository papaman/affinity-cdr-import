package shell

import (
	"sync"
	"unsafe"
)

const noticeSeconds = 10

var noticeCls = sync.OnceValue(func() *uint16 {
	return registerClass("CDRtoAffinityNotice", noticeProc)
})

// workArea is the main screen without the task bar.
func workArea() *rect {
	r := new(rect)
	user("SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(r)), 0)
	return r
}

var noticeLeft int // seconds

func noticeProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmTimer:
		var p struct{ x, y int32 }
		r := new(rect)
		user("GetCursorPos", uintptr(unsafe.Pointer(&p)))
		user("GetWindowRect", hwnd, uintptr(unsafe.Pointer(r)))
		if p.x >= r.l && p.x < r.r && p.y >= r.t && p.y < r.b {
			return 0 // the user is reading
		}
		if noticeLeft--; noticeLeft > 0 {
			return 0
		}
		user("DestroyWindow", hwnd)
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		user("DestroyWindow", hwnd)
		return 0
	case 0x0021: // WM_MOUSEACTIVATE: a click does not take the keyboard from Affinity
		return 3
	case wmDestroy:
		user("PostQuitMessage", 0)
		return 0
	}
	return user("DefWindowProcW", hwnd, msg, wp, lp)
}

// showNotice shows a short text in the lower right corner. It never takes the keyboard, and it goes
// away by itself or with a click. It must run on the main thread.
func showNotice(head, text string) {
	const popup, ex = 0x80800000, 0x08000000 | 0x80 | 0x8 // border; no activate, not in the task bar, topmost
	cls := noticeCls()
	self, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	create := func(class *uint16, text string, style, ex, parent uintptr) uintptr {
		return user("CreateWindowExW", ex, ptr(class), ptr(u16(text)), style, 0, 0, 10, 10, parent, 0, self, 0)
	}
	hwnd := create(cls, AppName, popup, ex, 0)
	if hwnd == 0 {
		return
	}
	dpi := 96
	if f := user32.NewProc("GetDpiForWindow"); f.Find() == nil {
		if d, _, _ := f.Call(hwnd); d > 96 {
			dpi = int(d)
		}
	}
	px := func(v int) int { return v * dpi / 96 }
	dc := user("GetDC", hwnd)
	y := px(12)
	for _, p := range []struct {
		text   string
		size   int
		weight uintptr
	}{{AppName, 8, 400}, {head, 9, 700}, {text, 9, 400}} {
		font, _, _ := gdi32.NewProc("CreateFontW").Call(uintptr(-p.size*dpi/72), 0, 0, 0, p.weight, 0, 0, 0, 1, 0, 0, 5, 0, ptr(u16("Segoe UI")))
		defer gdi32.NewProc("DeleteObject").Call(font)
		old, _, _ := gdi32.NewProc("SelectObject").Call(dc, font)
		r := &rect{0, 0, int32(px(336)), 0}
		user("DrawTextW", dc, ptr(u16(p.text)), ^uintptr(0), uintptr(unsafe.Pointer(r)), 0x2C10) // measure, wrap, no & prefix
		gdi32.NewProc("SelectObject").Call(dc, old)
		w := create(u16("STATIC"), p.text, 0x50000000|0x2080, 0, hwnd)
		user("SendMessageW", w, 0x30, font, 0)
		user("MoveWindow", w, uintptr(px(12)), uintptr(y), uintptr(px(336)), uintptr(r.b), 0)
		y += int(r.b) + px(4)
	}
	user("ReleaseDC", hwnd, dc)
	w, h := px(360), y+px(10)

	// Notices of files that were opened one after the other stand above each other.
	work := workArea()
	bottom := int(work.b)
	for other := uintptr(0); ; {
		if other = user("FindWindowExW", 0, other, ptr(cls), 0); other == 0 {
			break
		}
		r := new(rect)
		if other != hwnd && user("IsWindowVisible", other) != 0 {
			user("GetWindowRect", other, uintptr(unsafe.Pointer(r)))
			bottom = min(bottom, int(r.t))
		}
	}
	if bottom-h-px(8) < int(work.t) {
		bottom = int(work.b)
	}
	user("SetWindowPos", hwnd, ^uintptr(0), uintptr(int(work.r)-w-px(12)), uintptr(bottom-h-px(8)), uintptr(w), uintptr(h), 0x50) // show, no activate
	noticeLeft = noticeSeconds
	user("SetTimer", hwnd, 1, 1000, 0)
	m := new([6]uint64) // MSG
	for int32(user("GetMessageW", uintptr(unsafe.Pointer(m)), 0, 0, 0)) > 0 {
		user("DispatchMessageW", uintptr(unsafe.Pointer(m)))
	}
}
