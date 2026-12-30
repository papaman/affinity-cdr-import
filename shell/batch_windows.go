package shell

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func freeSpace(dir string) (int64, bool) {
	var free uint64 // for this user
	r, _, _ := kernel32.NewProc("GetDiskFreeSpaceExW").Call(ptr(u16(dir)), uintptr(unsafe.Pointer(&free)), 0, 0)
	return int64(min(free, 1<<62)), r != 0
}

func hiddenEntry(e fs.DirEntry) bool {
	st, err := e.Info()
	if err != nil {
		return false
	}
	d, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
}

// plainError explains an error in the language of the user.
func plainError(t *Text, err error) string {
	switch {
	case errors.Is(err, errMemory):
		return t.MemoryFull
	case errors.Is(err, errStopped):
		return t.FileStopped
	}
	return fileError(t, err)
}

var (
	clsidFileOpenDialog = syscall.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = syscall.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
)

// chooseFolder shows the normal window of Windows for choosing a folder; "" = cancelled.
func chooseFolder(t *Text) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, _, _ := ole32.NewProc("CoInitializeEx").Call(0, 2) // apartment threaded
	if int32(r) >= 0 {
		defer ole32.NewProc("CoUninitialize").Call()
	}
	var dlg, item *comObject
	r, _, _ = ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, 1, uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if err := hresult("FileOpenDialog", r); err != nil {
		fail(t, t.WrongInputFolder, err, false)
		return ""
	}
	defer dlg.call(comRelease)
	const show, setOptions, getOptions, setTitle, getResult, getDisplayName = 3, 9, 10, 17, 20, 5
	opt := new(uint32)
	dlg.call(getOptions, uintptr(unsafe.Pointer(opt)))
	dlg.call(setOptions, uintptr(*opt|0x20|0x40|0x800)) // pick folders, in the file system, must exist
	title := u16(t.ChooseFolder)
	dlg.call(setTitle, ptr(title))
	if int32(dlg.call(show, 0)) < 0 || int32(dlg.call(getResult, uintptr(unsafe.Pointer(&item)))) < 0 {
		return ""
	}
	defer item.call(comRelease)
	var name *uint16
	if int32(item.call(getDisplayName, 0x80058000, uintptr(unsafe.Pointer(&name)))) < 0 || name == nil { // SIGDN_FILESYSPATH
		return ""
	}
	defer ole32.NewProc("CoTaskMemFree").Call(ptr(name))
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(name), 2*n)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(name, n))
}

// openAll opens files in Affinity and converts folders. It gives the worst exit code.
func openAll(conv Converter, t *Text, list []string, quiet bool) int {
	files, folders := splitFolders(list)
	code := 0
	if len(files) > 0 {
		code = openFiles(conv, t, files, quiet)
	}
	for _, d := range folders {
		code = max(code, batchWindow(conv, t, d, quiet))
	}
	return code
}

// progressJob runs work in the progress window and returns when it has really ended.
func progressJob(t *Text, work func(ctx context.Context, status func(string))) {
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	runWithProgress(t, func(status func(string), stopped func() bool) {
		defer close(ended)
		go func() {
			for ctx.Err() == nil {
				if stopped() {
					cancel()
				}
				time.Sleep(50 * time.Millisecond)
			}
		}()
		work(ctx, status)
	})
	<-ended
	cancel()
}

// batchWindow converts a folder with windows. -1 = nothing was done, go back to the main window.
func batchWindow(conv Converter, t *Text, in string, quiet bool) int {
	in, err := filepath.Abs(in)
	if err != nil {
		return fail(t, t.WrongInputFolder, err, quiet)
	}
	out := filepath.Join(in, batchFolder)
	var files []batchFile
	progressJob(t, func(ctx context.Context, status func(string)) {
		status(t.FolderLooking)
		files, err = findCDRs(ctx, in, out, true)
	})
	if errors.Is(err, context.Canceled) {
		return -1
	} else if err != nil {
		return fail(t, t.WrongInputFolder, err, quiet)
	}
	var here []batchFile
	top, below := 0, 0
	for _, f := range files {
		switch {
		case f.err != nil:
		case !f.inSub():
			here = append(here, f)
			if !f.backup {
				top++
			}
		case !f.backup:
			below++
		}
	}
	if top+below == 0 {
		if !quiet {
			dialog{Icon: iconInfo, Head: t.FolderNone, Text: fmt.Sprintf(t.FolderNoneText, in)}.show(t)
		}
		return -1
	}
	switch {
	case quiet:
		files = here
	case below == 0: // files may still hold subfolders that could not be read
	default:
		d := dialog{Icon: iconInfo, Head: t.SubHead, Text: fmt.Sprintf(t.SubText, top, below), Buttons: []string{t.BtnSubYes}, CloseBtn: t.Cancel}
		if top > 0 {
			d.Buttons = append(d.Buttons, t.BtnSubNo)
		}
		switch b, _ := d.show(t); b {
		case idFirst:
		case idFirst + 1:
			files = here
		default:
			return -1
		}
	}

	awake := kernel32.NewProc("SetThreadExecutionState")
	awake.Call(0x80000001) // a long run must not be cut off by sleep
	var res *BatchResult
	progressJob(t, func(ctx context.Context, status func(string)) {
		w := newWorker(conv)
		defer w.stop()
		res, err = runBatch(ctx, w.convert, t, in, out, files, func(i, n int, rel string) {
			status(fmt.Sprintf(t.ConvertingN, i, n, filepath.Base(rel)))
		}, func(BatchItem) {})
	})
	awake.Call(0x80000000) // not while the result is on the screen
	if err != nil {
		return fail(t, t.WrongInputFolder, err, quiet)
	}
	if !quiet {
		showBatch(t, res)
	}
	return res.code()
}

func showBatch(t *Text, res *BatchResult) {
	var bad []string
	for _, it := range res.Items {
		if it.Err != nil {
			bad = append(bad, it.Rel+": "+plainError(t, it.Err))
		}
	}
	d := dialog{Icon: iconInfo, Head: t.BatchDone, Text: res.summary(t), Buttons: []string{t.BtnOpenFolder}, CloseBtn: t.Close}
	if len(bad) > 0 {
		d.Icon, d.Head = iconWarning, t.BatchSome
		d.Text += "\n\n" + bullets(t, bad, 5)
		if len(bad) > 5 {
			d.Details = clip(strings.Join(bad, "\n"), 3000)
		}
	}
	if res.Cancelled || res.DiskFull {
		d.Icon, d.Head = iconWarning, t.BatchStopped
	}
	if res.Report != "" {
		d.Text += "\n\n" + t.BatchCheck
		d.Buttons = append(d.Buttons, t.BtnOpenReport)
	}
	for {
		var err error
		switch b, _ := d.show(t); b {
		case idFirst:
			err = shellExecute(res.Out, "")
		case idFirst + 1:
			if err = shellExecute(res.Report, ""); err == nil {
				continue // the folder may be wanted too
			}
		}
		if err != nil {
			fail(t, t.ErrorHead, err, false)
		}
		return
	}
}
