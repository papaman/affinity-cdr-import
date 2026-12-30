package shell

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	hkcu = syscall.HKEY_CURRENT_USER
	hklm = syscall.HKEY_LOCAL_MACHINE

	valInstalled  = "InstalledExe" // full path; present = installed
	valCreated    = "CreatedKeys"  // shared keys that did not exist before installing
	valHideReport = "HideReport"   // version 1.0 had HideNotes, for notes only
	valKeepPage   = "KeepPage"
)

func openKey(root syscall.Handle, path string) (h syscall.Handle, err error) {
	err = syscall.RegOpenKeyEx(root, u16(path), 0, syscall.KEY_READ, &h)
	return
}

func keyExists(path string) bool {
	h, err := openKey(hkcu, path)
	if err == nil {
		syscall.RegCloseKey(h)
	}
	return err == nil
}

func readValue(root syscall.Handle, path, name string) (data []byte, typ uint32, err error) {
	h, err := openKey(root, path)
	if err != nil {
		return nil, 0, err
	}
	defer syscall.RegCloseKey(h)
	var n uint32
	if err = syscall.RegQueryValueEx(h, u16(name), nil, &typ, nil, &n); err != nil || n == 0 {
		return nil, typ, err
	}
	data = make([]byte, n)
	err = syscall.RegQueryValueEx(h, u16(name), nil, &typ, &data[0], &n)
	return data[:min(int(n), len(data))], typ, err
}

func readString(root syscall.Handle, path, name string) (string, bool) {
	b, typ, err := readValue(root, path, name)
	if err != nil || typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return "", false
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return syscall.UTF16ToString(u), true
}

func subKeys(root syscall.Handle, path string) (out []string) {
	h, err := openKey(root, path)
	if err != nil {
		return nil
	}
	defer syscall.RegCloseKey(h)
	for i := uint32(0); ; i++ {
		var buf [256]uint16
		n := uint32(len(buf))
		if syscall.RegEnumKeyEx(h, i, &buf[0], &n, nil, nil, nil, nil) != nil {
			return out
		}
		out = append(out, syscall.UTF16ToString(buf[:n]))
	}
}

func regErr(r uintptr, what string) error {
	if r == 0 {
		return nil
	}
	return fmt.Errorf("registry, %s: %w", what, syscall.Errno(r))
}

func setRaw(path, name string, typ uint32, data []byte) error {
	var h syscall.Handle
	r, _, _ := advapi32.NewProc("RegCreateKeyExW").Call(uintptr(hkcu), ptr(u16(path)), 0, 0, 0, syscall.KEY_WRITE, 0, uintptr(unsafe.Pointer(&h)), 0)
	if r != 0 {
		return regErr(r, path)
	}
	defer syscall.RegCloseKey(h)
	var p uintptr
	if len(data) > 0 {
		p = uintptr(unsafe.Pointer(&data[0]))
	}
	r, _, _ = advapi32.NewProc("RegSetValueExW").Call(uintptr(h), ptr(u16(name)), 0, uintptr(typ), p, uintptr(len(data)))
	return regErr(r, path)
}

func setString(path, name, s string) error {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return err
	}
	return setRaw(path, name, syscall.REG_SZ, unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), 2*len(u)))
}

func deleteValue(path, name string) error {
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(hkcu, u16(path), 0, syscall.KEY_SET_VALUE, &h); err != nil {
		if err == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
		return err
	}
	defer syscall.RegCloseKey(h)
	r, _, _ := advapi32.NewProc("RegDeleteValueW").Call(uintptr(h), ptr(u16(name)))
	if r == uintptr(syscall.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	return regErr(r, path)
}

// deleteTree deletes one of ownKeys with everything in it, and nothing else.
func deleteTree(path string) error {
	if !inOwnKey(path) {
		return errors.New("not a key of this program: " + path)
	}
	r, _, _ := advapi32.NewProc("RegDeleteTreeW").Call(uintptr(hkcu), ptr(u16(path)))
	if r == uintptr(syscall.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	return regErr(r, path)
}

// deleteEmpty deletes a shared key that this program had created, if nobody uses it now.
func deleteEmpty(path string) {
	h, err := openKey(hkcu, path)
	if err != nil {
		return
	}
	var subs, vals uint32
	err = syscall.RegQueryInfoKey(h, nil, nil, nil, &subs, nil, nil, &vals, nil, nil, nil, nil)
	syscall.RegCloseKey(h)
	if err == nil && subs == 0 && vals == 0 {
		advapi32.NewProc("RegDeleteKeyW").Call(uintptr(hkcu), ptr(u16(path)))
	}
}

func notifyAssociations() {
	shell32.NewProc("SHChangeNotify").Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED
}

type regState int

const (
	notInstalled regState = iota
	installedOK
	installedBroken // the program file or a registry value is missing or points elsewhere
)

func checkInstall(t *Text) regState {
	exe, err := installedExe()
	if err != nil {
		return notInstalled
	}
	if _, ok := readString(hkcu, regApp, valInstalled); !ok {
		return notInstalled
	}
	if _, err := os.Stat(exe); err != nil {
		return installedBroken
	}
	for _, v := range registration(exe, t) {
		if v.None {
			if _, _, err := readValue(hkcu, v.Key, v.Name); err != nil {
				return installedBroken
			}
			continue
		}
		s, ok := readString(hkcu, v.Key, v.Name)
		// A sentence in another display language is not damage.
		if !ok || strings.Contains(v.Data, exe) && !strings.EqualFold(s, v.Data) {
			return installedBroken
		}
	}
	return installedOK
}

// install copies the running program to its own folder and registers that copy.
func install(t *Text) error {
	exe, err := installedExe()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := copyProgram(self, exe); err != nil {
		return err
	}
	list := registration(exe, t)
	created := []string{}
	if s, ok := readString(hkcu, regApp, valCreated); ok && s != "" {
		created = strings.Split(s, "|")
	}
	for _, v := range list {
		for _, k := range parentKeys(v.Key) {
			if !inOwnKey(k) && len(k) > len(`Software`) && !keyExists(k) {
				created = append(created, k)
			}
		}
	}
	// Written first, so that a half-finished install can still be repaired or removed.
	if err := setString(regApp, valCreated, strings.Join(uniq(created), "|")); err != nil {
		return err
	}
	if err := setString(regApp, valInstalled, exe); err != nil {
		return err
	}
	for _, v := range list {
		if v.None {
			err = setRaw(v.Key, v.Name, 0, nil)
		} else {
			err = setString(v.Key, v.Name, v.Data)
		}
		if err != nil {
			return err
		}
	}
	notifyAssociations()
	return nil
}

func uninstall() error {
	var errs []error
	created := ""
	if s, ok := readString(hkcu, regApp, valCreated); ok {
		created = s
	}
	exe, err := installedExe()
	if err != nil {
		return err
	}
	for _, v := range registration(exe, &english) {
		if !inOwnKey(v.Key) {
			errs = append(errs, deleteValue(v.Key, v.Name))
		}
	}
	for _, k := range ownKeys {
		errs = append(errs, deleteTree(k))
	}
	if created != "" {
		keys := strings.Split(created, "|")
		for i := len(keys) - 1; i >= 0; i-- { // deepest first
			deleteEmpty(keys[i])
		}
	}
	notifyAssociations()
	if s, err := outputStore(); err == nil {
		errs = append(errs, s.Clean(true, time.Now()))
	}
	if d, err := os.UserCacheDir(); err == nil { // the font list of package fonts
		d = filepath.Join(d, "cdr2affinity")
		os.Remove(filepath.Join(d, "fonts-1.json"))
		os.Remove(d) // only when empty
	}
	errs = append(errs, removeProgram(exe))
	return errors.Join(errs...)
}

func sameFile(a, b string) bool {
	x, e1 := os.Stat(a)
	y, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(x, y)
}

func copyProgram(from, to string) error {
	if sameFile(from, to) {
		return nil
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(to); err == nil && bytes.Equal(old, b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	tmp := to + ".new"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, bytes.NewReader(b))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		if err = os.Rename(tmp, to); err != nil && moveToTemp(to) == nil { // running: move it away first
			err = os.Rename(tmp, to)
		}
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// moveToTemp moves a program that is running, and so cannot be deleted, to the Temp folder.
func moveToTemp(path string) error {
	return os.Rename(path, filepath.Join(os.TempDir(), fmt.Sprintf("%s old %d.exe", AppName, time.Now().UnixNano())))
}

func removeProgram(exe string) error {
	os.Remove(exe + ".new")
	if err := os.Remove(exe); err != nil && !os.IsNotExist(err) {
		if err := moveToTemp(exe); err != nil {
			return err
		}
	}
	os.Remove(filepath.Dir(exe)) // only when empty
	return nil
}

func flag(name string) bool {
	b, _, err := readValue(hkcu, regApp, name)
	return err == nil && len(b) > 0 && b[0] != 0
}

func setFlag(name string, on bool) {
	if on == flag(name) {
		return
	}
	if on {
		_ = setRaw(regApp, name, syscall.REG_DWORD, []byte{1, 0, 0, 0})
		return
	}
	_ = deleteValue(regApp, name)
	deleteEmpty(regApp)
}

func hideReport() bool        { return flag(valHideReport) }
func setHideReport(hide bool) { setFlag(valHideReport, hide) }

// KeepPage tells whether the user wants CorelDRAW's page size even when artwork lies outside it.
func KeepPage() bool        { return flag(valKeepPage) }
func setKeepPage(keep bool) { setFlag(valKeepPage, keep) }

// isDefault asks Windows which program opens .cdr on double-click.
func isDefault() bool {
	var buf [260]uint16
	n := uint32(len(buf))
	r, _, _ := shlwapi.NewProc("AssocQueryStringW").Call(0, 20, ptr(u16(extension)), 0, ptr(&buf[0]), uintptr(unsafe.Pointer(&n))) // ASSOCSTR_PROGID
	return r == 0 && strings.EqualFold(syscall.UTF16ToString(buf[:]), progID)
}

// openDefaultSettings opens Default Apps. Windows 11 (since April 2023) goes straight to the page
// of this program; older versions ignore the part after "?" and open the general page.
func openDefaultSettings() error {
	return shellExecute("ms-settings:defaultapps?registeredAppUser="+strings.ReplaceAll(AppName, " ", "%20"), "")
}
