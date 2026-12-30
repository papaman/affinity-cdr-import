package shell

import (
	"encoding/binary"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	iconWarning = 0xFFFF
	iconError   = 0xFFFE
	iconInfo    = 0xFFFD
	iconApp     = 1 // resource number in this exe

	idOK     = 1
	idCancel = 2
	idFirst  = 101 // the number of the first custom button
)

type dialog struct {
	Icon     int
	Head     string
	Text     string
	Buttons  []string // with \n: a command link with a second line
	CloseBtn string   // "" = OK
	Check    string
	Checked  bool
	Details  string
	Owner    uintptr
	Top      bool // stay above Affinity, which comes to the front while it starts
	Side     bool // with Top: at the right edge, to leave the middle to the windows of Affinity
}

var dialogTop = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(hwnd, msg, wp, lp, ref uintptr) uintptr {
		if msg == 0 { // TDN_CREATED
			x, y, flags := 0, 0, uintptr(0x13) // same size and place
			if ref != 0 {
				r, work := new(rect), workArea()
				user("GetWindowRect", hwnd, uintptr(unsafe.Pointer(r)))
				x, y, flags = max(int(work.l), int(work.r-(r.r-r.l))-16), int(r.t), 0x11
			}
			user("SetWindowPos", hwnd, ^uintptr(0), uintptr(x), uintptr(y), 0, 0, flags) // topmost
		}
		return 0
	})
})

// show returns the pressed button (idFirst+n, idOK, idCancel) and the state of the check box.
func (d dialog) show(t *Text) (button int, checked bool) {
	proc := comctl32.NewProc("TaskDialogIndirect")
	if proc.Find() != nil {
		return d.messageBox(), d.Checked
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	str := func(s string) uint64 {
		if s == "" {
			return 0
		}
		p := u16(s)
		pin.Pin(p)
		return uint64(uintptr(unsafe.Pointer(p)))
	}
	le := binary.LittleEndian

	flags := uint32(0x8) // allow Esc and the X
	btns := append([]string{}, d.Buttons...)
	links := false
	for _, b := range btns {
		links = links || strings.Contains(b, "\n")
	}
	if links {
		flags |= 0x10
	}
	if d.Checked {
		flags |= 0x100
	}
	if d.Details != "" {
		flags |= 0x40
	}
	common := uint32(0)
	if links {
		common = 0x20 // Close, in the language of Windows; it returns idCancel or 8
	} else if d.CloseBtn != "" {
		btns = append(btns, d.CloseBtn)
	} else {
		common = 1
	}
	list := make([]byte, 12*(len(btns)+1)) // TASKDIALOG_BUTTON, packed: int32, pointer
	for i, b := range btns {
		id := uint32(idFirst + i)
		if d.CloseBtn != "" && !links && i == len(btns)-1 {
			id = idCancel
		}
		le.PutUint32(list[12*i:], id)
		le.PutUint64(list[12*i+4:], str(b))
	}
	pin.Pin(&list[0])

	self, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	c := new([160]byte) // TASKDIALOGCONFIG for 64 bit, packed
	le.PutUint32(c[0:], 160)
	le.PutUint64(c[4:], uint64(d.Owner))
	if d.Icon == iconApp {
		le.PutUint64(c[12:], uint64(self))
	}
	le.PutUint32(c[20:], flags)
	le.PutUint32(c[24:], common)
	le.PutUint64(c[28:], str(AppName))
	le.PutUint64(c[36:], uint64(d.Icon))
	le.PutUint64(c[44:], str(d.Head))
	le.PutUint64(c[52:], str(d.Text))
	if len(btns) > 0 {
		le.PutUint32(c[60:], uint32(len(btns)))
		le.PutUint64(c[64:], uint64(uintptr(unsafe.Pointer(&list[0]))))
	}
	le.PutUint64(c[92:], str(d.Check))
	if d.Details != "" {
		le.PutUint64(c[100:], str(d.Details))
		le.PutUint64(c[108:], str(t.HideDetails))
		le.PutUint64(c[116:], str(t.Details))
	}
	if d.Top {
		le.PutUint64(c[140:], uint64(dialogTop()))
		if d.Side {
			c[148] = 1
		}
	}
	var pressed, check int32
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&pressed)), 0, uintptr(unsafe.Pointer(&check)))
	if int32(r) < 0 {
		return d.messageBox(), d.Checked
	}
	if pressed == 8 { // IDCLOSE
		pressed = idCancel
	}
	return int(pressed), check != 0
}

func (d dialog) messageBox() int {
	style := uintptr(0x10000) // set foreground
	switch d.Icon {
	case iconError:
		style |= 0x10
	case iconWarning:
		style |= 0x30
	default:
		style |= 0x40
	}
	text := d.Head + "\n\n" + d.Text
	if len(d.Buttons) > 0 { // OK stands for the first button
		style |= 1
		text += "\n\n[OK] " + strings.ReplaceAll(d.Buttons[0], "\n", " - ")
	}
	r, _, _ := user32.NewProc("MessageBoxW").Call(d.Owner, ptr(u16(text)), ptr(u16(AppName)), style)
	if len(d.Buttons) > 0 && r == idOK {
		return idFirst
	}
	return int(r)
}

// chooseFiles shows the normal Open window; more than one file can be chosen.
func chooseFiles(t *Text) []string {
	var filter []uint16
	for _, s := range []string{t.FilterCDR, "*.cdr", t.FilterAll, "*.*"} {
		u, _ := syscall.UTF16FromString(s)
		filter = append(filter, u...)
	}
	filter = append(filter, 0)
	buf := make([]uint16, 65536)
	type openFileName struct {
		size            uint32
		owner, instance uintptr
		filter          *uint16
		customFilter    *uint16
		maxCustFilter   uint32
		filterIndex     uint32
		file            *uint16
		maxFile         uint32
		fileTitle       *uint16
		maxFileTitle    uint32
		initialDir      *uint16
		title           *uint16
		flags           uint32
		fileOffset      uint16
		fileExtension   uint16
		defExt          *uint16
		custData, hook  uintptr
		templateName    *uint16
		pvReserved      uintptr
		dwReserved      uint32
		flagsEx         uint32
	}
	o := &openFileName{filter: &filter[0], filterIndex: 1, file: &buf[0], maxFile: uint32(len(buf)), title: u16(t.Choose)}
	o.size = uint32(unsafe.Sizeof(*o))
	o.flags = 0x80000 | 0x1000 | 0x800 | 0x200 | 0x4 | 0x8 // explorer, file+path must exist, multi-select, hide read-only, keep folder
	r, _, _ := comdlg32.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(o)))
	runtime.KeepAlive(filter)
	if r == 0 {
		return nil
	}
	// One file: its path. More: the folder, then the names, then an empty string.
	var parts []string
	for b := buf; b[0] != 0; {
		s := syscall.UTF16ToString(b)
		parts = append(parts, s)
		n := 0
		for b[n] != 0 {
			n++
		}
		b = b[n+1:]
	}
	if len(parts) < 2 {
		return parts
	}
	dir := strings.TrimSuffix(parts[0], `\`)
	for i, p := range parts[1:] {
		parts[i] = dir + `\` + p
	}
	return parts[:len(parts)-1]
}
