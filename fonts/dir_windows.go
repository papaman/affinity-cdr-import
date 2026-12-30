package fonts

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

func systemFonts() (dirs, files []string) {
	win := os.Getenv("SystemRoot")
	if win == "" {
		win = `C:\Windows`
	}
	base := filepath.Join(win, "Fonts")
	dirs = []string{base}
	if l := os.Getenv("LOCALAPPDATA"); l != "" {
		dirs = append(dirs, filepath.Join(l, `Microsoft\Windows\Fonts`))
	}
	// Fonts that were installed as a shortcut stay in their own folder: only the registry knows them.
	for _, root := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
		for _, v := range registryStrings(root, `Software\Microsoft\Windows NT\CurrentVersion\Fonts`) {
			if !filepath.IsAbs(v) {
				v = filepath.Join(base, v)
			}
			files = append(files, v)
		}
	}
	return dirs, files
}

var regEnumValue = syscall.NewLazyDLL("advapi32.dll").NewProc("RegEnumValueW")

func registryStrings(root syscall.Handle, path string) (out []string) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil || regEnumValue.Find() != nil {
		return nil
	}
	var k syscall.Handle
	if syscall.RegOpenKeyEx(root, p, 0, syscall.KEY_READ, &k) != nil {
		return nil
	}
	defer syscall.RegCloseKey(k)
	for i := uint32(0); i < 100000; i++ {
		var name [1024]uint16
		var data [2048]uint16
		nl, dl, typ := uint32(len(name)), uint32(len(data)*2), uint32(0)
		r, _, _ := regEnumValue.Call(uintptr(k), uintptr(i), uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&nl)),
			0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&dl)))
		if syscall.Errno(r) == syscall.ERROR_MORE_DATA {
			continue
		}
		if r != 0 {
			break
		}
		if s := syscall.UTF16ToString(data[:]); s != "" && (typ == syscall.REG_SZ || typ == syscall.REG_EXPAND_SZ) {
			out = append(out, s)
		}
	}
	return out
}
