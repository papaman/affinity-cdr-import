package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"cdr2affinity/scene"
)

// The test program is also the second copy that a batch starts.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--batch-worker" {
		os.Exit(workerMain(odd, os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}

// odd is a converter that does what the name of the file says.
func odd(in string, w io.Writer) (*scene.Report, error) {
	io.WriteString(w, "%PDF half")
	switch name := filepath.Base(in); {
	case strings.Contains(name, "panic"):
		panic("bad file")
	case strings.Contains(name, "memory"):
		fmt.Fprintln(os.Stderr, "fatal error: runtime: out of memory")
		os.Exit(2)
	case strings.Contains(name, "crash"):
		os.Exit(2)
	case strings.Contains(name, "notcdr"):
		return nil, ErrNotCDR
	case strings.Contains(name, "full"):
		return nil, &os.PathError{Op: "write", Path: in, Err: syscall.ENOSPC}
	case strings.Contains(name, "slow"):
		time.Sleep(time.Minute)
	}
	return &scene.Report{SavedBy: "Σ", Spots: []scene.SpotUse{{Name: "CutContour", Length: 2.5}}, Notes: []string{"note"}}, nil
}

func batch(t *testing.T, conv fileConverter, in, out string) *BatchResult {
	t.Helper()
	files, err := findCDRs(context.Background(), in, out, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := runBatch(context.Background(), conv, &english, in, out, files, func(int, int, string) {}, func(BatchItem) {})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// tree lists all files below a folder.
func tree(dir string) (list []string) {
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			r, _ := filepath.Rel(dir, p)
			list = append(list, filepath.ToSlash(r))
		}
		return nil
	})
	return
}

func want(t *testing.T, got []string, list ...string) {
	t.Helper()
	if !reflect.DeepEqual(got, list) {
		t.Errorf("got  %q\nwant %q", got, list)
	}
}

func rels(list []batchFile) (out []string) {
	for _, f := range list {
		s := filepath.ToSlash(f.rel)
		if f.backup {
			s += " backup"
		}
		out = append(out, s)
	}
	return
}

func TestFindCDRs(t *testing.T) {
	d := t.TempDir()
	for _, p := range []string{"Σχέδιο.CDR", "a.cdr", "a.cdrx", "b.pdf", "Backup_of_a.cdr", "Backup_of_gone.cdr", "~c.cdr", "._a.cdr",
		"sub/β/x.Cdr", "sub/PDF for Affinity/no.cdr", "PDF for Affinity/no.cdr", ".git/no.cdr", "$RECYCLE.BIN/no.cdr", "mine/no.cdr"} {
		mk(t, d, filepath.FromSlash(p))
	}
	os.MkdirAll(filepath.Join(d, "folder.cdr"), 0o700)
	other := t.TempDir()
	mk(t, other, "linked.cdr")
	if os.Symlink(other, filepath.Join(d, "link")) == nil {
		os.Symlink(filepath.Join(other, "linked.cdr"), filepath.Join(d, "link.cdr"))
	}
	got, err := findCDRs(context.Background(), d, filepath.Join(d, "mine"), true)
	if err != nil {
		t.Fatal(err)
	}
	want(t, rels(got), "Backup_of_a.cdr backup", "Backup_of_gone.cdr", "a.cdr", "~c.cdr", "Σχέδιο.CDR", "sub/β/x.Cdr")
	got, _ = findCDRs(context.Background(), d, "", false)
	if len(got) != 5 {
		t.Error("without subfolders:", rels(got))
	}
	if _, err := findCDRs(context.Background(), filepath.Join(d, "none"), "", true); err == nil {
		t.Error("no error for a missing folder")
	}
}

func TestBatch(t *testing.T) {
	d := t.TempDir()
	long := strings.Repeat("μακρύ όνομα ", 6)
	deep := filepath.Join(long+"1", long+"2", long+"3", long+"4") // over 260 characters
	for _, p := range []string{"a.cdr", "a (2).cdr", "bad panic.cdr", "crash.cdr", "full.cdr", "memory.cdr", "notcdr.cdr", "ω/a.cdr", "Backup_of_a.cdr", filepath.Join(deep, "Σ.cdr")} {
		mk(t, d, p)
	}
	before := tree(d)
	out := filepath.Join(d, batchFolder)
	user := mk(t, out, "a.pdf") // older than the drawing, so not ours to replace
	old := time.Now().Add(-time.Hour)
	os.Chtimes(user, old, old)
	stale := mk(t, out, "~cdr123.tmp")
	os.Chtimes(stale, old.Add(-24*time.Hour), old.Add(-24*time.Hour))

	w := newWorker(odd)
	r := batch(t, w.convert, d, out)
	w.stop()
	made, done, backup, failed := r.count()
	if made != 4 || done != 0 || backup != 1 || failed != 5 || r.code() != 1 {
		t.Error(made, done, backup, failed)
	}
	pdfs := []string{"Check report.txt", "a (2).pdf", "a (3).pdf", "a.pdf", filepath.ToSlash(filepath.Join(deep, "Σ.pdf")), "ω/a.pdf"}
	want(t, tree(out), pdfs...)
	if b, _ := os.ReadFile(user); string(b) != "cdr" {
		t.Error("the user's PDF was written over")
	}
	for _, it := range r.Items {
		text := ""
		switch it.Name {
		case "crash.cdr":
			text = english.FileStopped
		case "memory.cdr":
			text = english.MemoryFull
		case "notcdr.cdr":
			text = english.NotCDR
		case "full.cdr":
			if runtime.GOOS != "windows" { // ENOSPC is not a code of Windows
				text = english.DiskFull
			}
		case "a.cdr":
			if it.Report == nil || it.Report.SavedBy != "Σ" || len(it.Report.Spots) != 1 || it.Report.Spots[0].Length != 2.5 {
				t.Error("report was lost", it.Report)
			}
		}
		if text != "" && plainError(&english, it.Err) != text {
			t.Errorf("%s: %v", it.Name, it.Err)
		}
	}
	if b, _ := os.ReadFile(r.Report); !strings.Contains(string(b), "Not converted: 5\r\n") || !strings.Contains(string(b), "crash.cdr") {
		t.Errorf("%s", b)
	}
	for _, f := range before {
		if b, _ := os.ReadFile(filepath.Join(d, f)); string(b) != "cdr" {
			t.Error("changed", f)
		}
	}

	// Again: everything good is done already. A drawing that changed gets a new PDF.
	later := time.Now().Add(time.Hour) // also a wrong clock
	os.Chtimes(filepath.Join(d, "ω", "a.cdr"), later, later)
	for i, n := range []int{1, 0} {
		r = batch(t, convertHere(fake), filepath.Join(d, "ω"), filepath.Join(out, "ω"))
		if made, _, _, _ := r.count(); made != n {
			t.Error("run", i, "made", made)
		}
	}
	want(t, tree(filepath.Join(out, "ω")), "Check report.txt", "a (2).pdf", "a.pdf")
	r = batch(t, convertHere(fake), d, out)
	if made, done, _, _ := r.count(); made != 5 || done != 4 { // only the five that failed
		t.Error("second run", made, done)
	}
}

func TestBatchCancel(t *testing.T) {
	d := t.TempDir()
	for _, p := range []string{"1.cdr", "2 slow.cdr", "3.cdr"} {
		mk(t, d, p)
	}
	out := filepath.Join(d, "out")
	files, _ := findCDRs(context.Background(), d, out, true)
	w := newWorker(odd)
	defer w.stop()
	for name, conv := range map[string]fileConverter{"worker": w.convert, "here": convertHere(odd)} {
		os.RemoveAll(out)
		ctx, cancel := context.WithCancel(context.Background())
		start := time.Now()
		r, err := runBatch(ctx, conv, &greek, d, out, files, func(i, n int, rel string) {
			if i == 2 {
				time.AfterFunc(200*time.Millisecond, cancel)
			}
		}, func(BatchItem) {})
		if err != nil || !r.Cancelled || r.code() != 3 || len(r.Items) != 1 || time.Since(start) > 20*time.Second {
			t.Error(name, r, err)
		}
		want(t, tree(out), "1.pdf", "Check report.txt")
	}
	r := batch(t, convertHere(fake), d, out) // go on
	if made, done, _, _ := r.count(); made != 2 || done != 1 {
		t.Error("go on", made, done)
	}
}

func TestBatchDiskFull(t *testing.T) {
	d := t.TempDir()
	mk(t, d, "1.cdr")
	defer func(v int64) { diskReserve = v }(diskReserve)
	diskReserve = 1 << 62
	r := batch(t, convertHere(fake), d, filepath.Join(d, "out"))
	if !r.DiskFull || r.code() != 1 || len(r.Items) != 0 {
		t.Errorf("%+v", r)
	}
}

// When the main program is gone, the second copy removes its unfinished file.
func TestWorkerAlone(t *testing.T) {
	d := t.TempDir()
	for _, name := range []string{"slow.cdr", "done.cdr"} { // stopped during and after the work
		in, tmp := mk(t, d, name), mk(t, d, "~cdr1.tmp")
		w := newWorker(odd)
		if err := w.start(); err != nil {
			t.Fatal(err)
		}
		w.enc.Encode(workerJob{in, tmp})
		time.Sleep(300 * time.Millisecond)
		w.in.Close()
		w.cmd.Wait()
		want(t, tree(d), name)
		os.Remove(in)
	}
}

func TestCmdBatch(t *testing.T) {
	d := t.TempDir()
	mk(t, d, "a.cdr")
	mk(t, d, "s", "b.cdr")
	run := func(a Args) (int, string) {
		var out, bad bytes.Buffer
		code := cmdBatch(odd, a, &english, &out, &bad)
		return code, out.String() + bad.String()
	}
	if code, s := run(Args{Files: []string{d}}); code != 0 || !strings.Contains(s, "Converted: 1\n") {
		t.Error(code, s)
	}
	mk(t, d, "s", "crash.cdr")
	if code, s := run(Args{Files: []string{d, filepath.Join(d, "o")}, Subfolders: true}); code != 1 || !strings.Contains(s, "Converted: 2\nNot converted: 1\n") {
		t.Error(code, s)
	}
	if code, _ := run(Args{Files: []string{filepath.Join(d, "none")}}); code != 1 {
		t.Error("missing folder", code)
	}
	if code, _ := run(Args{Files: []string{t.TempDir()}}); code != 0 {
		t.Error("empty folder", code)
	}
	files, folders := splitFolders([]string{filepath.Join(d, "a.cdr"), d, "none.cdr"})
	if len(files) != 2 || len(folders) != 1 {
		t.Error(files, folders)
	}
	if e := (workerReply{Err: "x", Errno: uintptr(syscall.EACCES)}).err(); !errors.Is(e, os.ErrPermission) {
		t.Error("the cause of the error was lost")
	}
}
