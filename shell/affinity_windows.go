package shell

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

type opened int

const (
	openedAffinity opened = iota
	openedViewer          // the default PDF program
	openedFolder          // only shown in Explorer
)

// openPDF tries each way of opening the file, best first. The error is not nil only when nothing
// worked.
//
// Starting Affinity.exe with the file comes first: a running Affinity takes the file over and keeps
// its open documents. Activating the package (ActivateForFile, which Explorer and the default PDF
// program use too) makes a running Affinity 3.3.3 crash, and unsaved work with it. So that way, and
// the default program, are used only when Affinity is not running.
func openPDF(pdf string) (opened, error) {
	var errs []error
	for _, exe := range affinityExes() {
		err := startProgram(exe, pdf)
		if err == nil {
			return openedAffinity, nil
		}
		errs = append(errs, err)
	}
	if !affinityRunning() {
		for _, id := range affinityAUMIDs() {
			err := activateForFile(id, pdf)
			if err == nil {
				return openedAffinity, nil
			}
			errs = append(errs, err)
		}
		err := shellExecute(pdf, "")
		if err == nil {
			return openedViewer, nil
		}
		errs = append(errs, err)
	}
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"))
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + pdf + `"`}
	err := c.Start()
	if err == nil {
		return openedFolder, nil
	}
	return openedFolder, errors.Join(append(errs, err)...)
}

// affinityRunning looks for a running Affinity program. When Windows does not say, it answers yes.
func affinityRunning() bool {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return true
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if exeRank(syscall.UTF16ToString(e.ExeFile[:])) >= 0 {
			return true
		}
	}
	return false
}

func startProgram(exe, file string) error {
	c := exec.Command(exe, file)
	c.Dir = filepath.Dir(file)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// affinityAUMIDs finds the installed Affinity packages of this user, best first.
func affinityAUMIDs() (ids []string) {
	const repo = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	full := subKeys(hkcu, repo)
	families := append([]string{}, knownFamilies...)
	if dirs, err := os.ReadDir(filepath.Join(os.Getenv("LOCALAPPDATA"), "Packages")); err == nil {
		for _, d := range dirs {
			if familyRank(d.Name()) >= 0 {
				families = append(families, d.Name())
			}
		}
	}
	for _, f := range families {
		full = append(full, packagesOfFamily(f)...)
	}
	for _, p := range rankPackages(full) {
		list := packageAUMIDs(p)
		if len(list) == 0 { // the registry keeps one subkey for each program in the package
			for _, k := range subKeys(hkcu, repo+`\`+p) {
				list = append(list, familyOf(p)+"!"+k)
			}
		}
		ids = append(ids, list...)
	}
	return uniq(ids)
}

func packagesOfFamily(family string) (out []string) {
	proc := kernel32.NewProc("GetPackagesByPackageFamily")
	if proc.Find() != nil {
		return nil
	}
	name := u16(family)
	var count, size uint32
	r, _, _ := proc.Call(ptr(name), uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&size)), 0)
	if r != uintptr(syscall.ERROR_INSUFFICIENT_BUFFER) || count == 0 || size == 0 {
		return nil
	}
	names, buf := make([]*uint16, count), make([]uint16, size)
	r, _, _ = proc.Call(ptr(name), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&names[0])), uintptr(unsafe.Pointer(&size)), ptr(&buf[0]))
	if r != 0 {
		return nil
	}
	return splitNul(buf)
}

// packageAUMIDs asks Windows for the programs in an installed package.
func packageAUMIDs(full string) []string {
	open := kernel32.NewProc("OpenPackageInfoByFullName")
	ids := kernel32.NewProc("GetPackageApplicationIds")
	if open.Find() != nil || ids.Find() != nil {
		return nil
	}
	var ref uintptr
	if r, _, _ := open.Call(ptr(u16(full)), 0, uintptr(unsafe.Pointer(&ref))); r != 0 {
		return nil
	}
	defer kernel32.NewProc("ClosePackageInfo").Call(ref)
	var size, count uint32
	ids.Call(ref, uintptr(unsafe.Pointer(&size)), 0, uintptr(unsafe.Pointer(&count)))
	if size < 8 {
		return nil
	}
	// The buffer holds count string pointers and then the strings (size in bytes).
	buf := make([]uint64, (size+7)/8)
	if r, _, _ := ids.Call(ref, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&count))); r != 0 || int(count) > len(buf) {
		return nil
	}
	chars := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[0])), len(buf)*4)
	base := uintptr(unsafe.Pointer(&buf[0]))
	var out []string
	for i := 0; i < int(count); i++ {
		if off := (uintptr(buf[i]) - base) / 2; off < uintptr(len(chars)) {
			if s := syscall.UTF16ToString(chars[off:]); strings.Contains(s, "!") {
				out = append(out, s)
			}
		}
	}
	runtime.KeepAlive(buf)
	return out
}

func splitNul(b []uint16) (out []string) {
	for len(b) > 0 {
		s := syscall.UTF16ToString(b)
		if s != "" {
			out = append(out, s)
		}
		n := 0
		for n < len(b) && b[n] != 0 {
			n++
		}
		if n >= len(b) {
			break
		}
		b = b[n+1:]
	}
	return out
}

// affinityExes finds app execution aliases and normally installed programs.
func affinityExes() (out []string) {
	add := func(pattern string) {
		found, _ := filepath.Glob(pattern) // Glob uses Lstat, which works for aliases
		var ok []string
		for _, f := range found {
			if exeRank(filepath.Base(f)) >= 0 {
				ok = append(ok, f)
			}
		}
		sort.SliceStable(ok, func(i, j int) bool { return exeRank(filepath.Base(ok[i])) < exeRank(filepath.Base(ok[j])) })
		out = append(out, ok...)
	}
	local := os.Getenv("LOCALAPPDATA")
	if local != "" {
		add(filepath.Join(local, "Microsoft", "WindowsApps", "*.exe"))
		add(filepath.Join(local, "Microsoft", "WindowsApps", "*Affinity*", "*.exe"))
	}
	for _, root := range []syscall.Handle{hkcu, hklm} {
		for _, n := range []string{"Affinity.exe", "Designer.exe"} {
			s, _ := readString(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+n, "")
			s = strings.Trim(s, `"`)
			if strings.Contains(strings.ToLower(s), "affinity") {
				if _, err := os.Stat(s); err == nil {
					out = append(out, s)
				}
			}
		}
	}
	for _, d := range []string{os.Getenv("ProgramW6432"), os.Getenv("ProgramFiles"), filepath.Join(local, "Programs")} {
		if d != "" {
			add(filepath.Join(d, "Affinity", "*.exe"))
			add(filepath.Join(d, "Affinity", "*", "*.exe"))
			add(filepath.Join(d, "Affinity *", "*.exe"))
		}
	}
	return uniq(out)
}

// ---- COM ----

type comObject struct{ vtbl *[32]uintptr }

// call is like syscall.SyscallN: what the arguments point to must not move during the call.
//
//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}

func hresult(what string, r uintptr) error {
	if int32(r) >= 0 {
		return nil
	}
	return fmt.Errorf("%s: %#x %v", what, uint32(r), syscall.Errno(uint32(r)))
}

var (
	clsidActivationManager = syscall.GUID{Data1: 0x45BA127D, Data2: 0x10A8, Data3: 0x46EA, Data4: [8]byte{0x8A, 0xB7, 0x56, 0xEA, 0x90, 0x78, 0x94, 0x3C}}
	iidActivationManager   = syscall.GUID{Data1: 0x2E941141, Data2: 0x7F97, Data3: 0x4756, Data4: [8]byte{0xBA, 0x1D, 0x9D, 0xEC, 0xDE, 0x89, 0x4A, 0x3D}}
	iidShellItem           = syscall.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
	iidShellItemArray      = syscall.GUID{Data1: 0xB63EA76D, Data2: 0x1F85, Data3: 0x456F, Data4: [8]byte{0xA1, 0x9C, 0x48, 0x15, 0x9E, 0xFA, 0x85, 0x8B}}
)

const (
	comRelease         = 2
	comActivateForFile = 4 // IUnknown 0-2, ActivateApplication 3, ActivateForFile 4, ActivateForProtocol 5
)

func activateForFile(aumid, file string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, _, _ := ole32.NewProc("CoInitializeEx").Call(0, 2) // apartment threaded
	if int32(r) >= 0 {
		defer ole32.NewProc("CoUninitialize").Call()
	}
	var item, array, mgr *comObject
	r, _, _ = shell32.NewProc("SHCreateItemFromParsingName").Call(ptr(u16(file)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
	if err := hresult("SHCreateItemFromParsingName", r); err != nil {
		return err
	}
	defer item.call(comRelease)
	r, _, _ = shell32.NewProc("SHCreateShellItemArrayFromShellItem").Call(uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(&iidShellItemArray)), uintptr(unsafe.Pointer(&array)))
	if err := hresult("SHCreateShellItemArrayFromShellItem", r); err != nil {
		return err
	}
	defer array.call(comRelease)
	const inprocOrLocal = 1 | 4
	r, _, _ = ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsidActivationManager)), 0, inprocOrLocal, uintptr(unsafe.Pointer(&iidActivationManager)), uintptr(unsafe.Pointer(&mgr)))
	if err := hresult("ApplicationActivationManager", r); err != nil {
		return err
	}
	defer mgr.call(comRelease)
	ole32.NewProc("CoAllowSetForegroundWindow").Call(uintptr(unsafe.Pointer(mgr)), 0) // let Affinity come to the front

	id := u16(aumid)
	pid := new(uint32)
	var first error
	for _, verb := range []*uint16{u16("open"), nil} {
		r = mgr.call(comActivateForFile, ptr(id), uintptr(unsafe.Pointer(array)), ptr(verb), uintptr(unsafe.Pointer(pid)))
		err := hresult("ActivateForFile "+aumid, r)
		if err == nil {
			runtime.KeepAlive(id)
			return nil
		}
		if first == nil {
			first = err
		}
	}
	return first
}
