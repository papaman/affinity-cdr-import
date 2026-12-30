package shell

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	shlwapi  = syscall.NewLazyDLL("shlwapi.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
)

// The program may be started from the Downloads folder: never load a DLL from beside it.
func safeDLLs() {
	if p := kernel32.NewProc("SetDefaultDllDirectories"); p.Find() == nil {
		p.Call(0x800) // LOAD_LIBRARY_SEARCH_SYSTEM32
	}
}

// u16 gives a NUL-terminated string; a NUL inside is cut off there.
func u16(s string) *uint16 {
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func ptr(p *uint16) uintptr { return uintptr(unsafe.Pointer(p)) }

func windowsBuild() uint32 {
	var v struct {
		size, major, minor, build, platform uint32
		csd                                 [128]uint16
	}
	v.size = uint32(unsafe.Sizeof(v))
	ntdll.NewProc("RtlGetVersion").Call(uintptr(unsafe.Pointer(&v)))
	return v.build
}

func isWindows11() bool { return windowsBuild() >= 22000 }

func uiLanguage() uint16 {
	r, _, _ := kernel32.NewProc("GetUserDefaultUILanguage").Call()
	return uint16(r)
}

// attachConsole makes stdout and stderr work when a GUI program is started from a console.
// Output that is already redirected to a file or pipe is kept.
func attachConsole() {
	valid := func(f *os.File) bool {
		t, err := syscall.GetFileType(syscall.Handle(f.Fd()))
		return err == nil && t != 0
	}
	okOut, okErr := valid(os.Stdout), valid(os.Stderr)
	if okOut && okErr {
		return
	}
	kernel32.NewProc("AttachConsole").Call(uintptr(^uint32(0))) // ATTACH_PARENT_PROCESS
	con, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		return
	}
	if !okOut {
		os.Stdout = con
	}
	if !okErr {
		os.Stderr = con
	}
}

// withMutex runs f while no other copy of the program is in it.
func withMutex(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, ptr(u16(`Local\`+progID+`.index`)))
	if h == 0 {
		return err
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	r, _ := syscall.WaitForSingleObject(syscall.Handle(h), 30000)
	if r != 0 && r != 0x80 { // WAIT_ABANDONED also gives ownership
		return errors.New("another copy of the program is busy")
	}
	defer kernel32.NewProc("ReleaseMutex").Call(h)
	return f()
}

// The PDFs are not in AppData on purpose. Windows gives a packaged (Store) program such as
// Affinity a private copy of what it writes in AppData: a document saved beside the PDF would be
// invisible in Explorer and lost with the program, and an old private copy could hide a new PDF.
func outputStore() (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Store{Dir: filepath.Join(home, AppName), Lock: withMutex}, nil
}

func installedExe() (string, error) {
	d := os.Getenv("LOCALAPPDATA")
	if d == "" {
		return "", errors.New("LOCALAPPDATA is not set")
	}
	return filepath.Join(d, "Programs", AppName, ExeName), nil
}

func shellExecute(file, params string) error {
	var p *uint16
	if params != "" {
		p = u16(params)
	}
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(0, ptr(u16("open")), ptr(u16(file)), ptr(p), 0, 1)
	if r <= 32 {
		return fmt.Errorf("Windows could not open %s (code %d)", file, r)
	}
	return nil
}

func fileError(t *Text, err error) string {
	switch {
	case errors.Is(err, ErrNotCDR):
		return t.NotCDR
	case errors.Is(err, os.ErrNotExist):
		return t.NotFound
	case errors.Is(err, os.ErrPermission), errors.Is(err, syscall.Errno(32)): // sharing violation
		return t.NoAccess
	case errors.Is(err, syscall.Errno(112)), errors.Is(err, syscall.Errno(39)):
		return t.DiskFull
	}
	return noteIn(t, err.Error())
}
