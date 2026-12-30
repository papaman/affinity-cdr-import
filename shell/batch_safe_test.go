package shell

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"cdr2affinity/scene"
)

// state gives the content, time and rights of all files below a folder.
func state(dir string) map[string]string {
	m := map[string]string{}
	for _, f := range tree(dir) {
		p := filepath.Join(dir, filepath.FromSlash(f))
		st, err := os.Lstat(p)
		if err != nil {
			continue
		}
		b, _ := os.ReadFile(p)
		link, _ := os.Readlink(p)
		m[f] = fmt.Sprintf("%q %v %v %q", b, st.ModTime().UnixNano(), st.Mode(), link)
	}
	return m
}

func sameFiles(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	now := state(dir)
	for f, s := range before {
		if now[f] != s {
			t.Errorf("%s was changed:\n%s\n%s", f, s, now[f])
		}
	}
	for f := range now {
		if strings.HasPrefix(filepath.Base(f), tempPrefix) && before[f] == "" {
			t.Error("left behind:", f)
		}
	}
}

func TestBatchKeepsFiles(t *testing.T) {
	for _, where := range []string{"PDF for Affinity", ".", "..", "sub", "new/deeper"} {
		t.Run(where, func(t *testing.T) {
			top := t.TempDir()
			d := filepath.Join(top, "in")
			out := filepath.Join(d, filepath.FromSlash(where))
			long := strings.Repeat("n", 247)
			for _, p := range []string{"a.cdr", "a (2).cdr", "b.cdr", "Check report.cdr", "sub/a.cdr", "ro.cdr", long + "1.cdr", long + "2.cdr"} {
				mk(t, d, filepath.FromSlash(p))
			}
			if runtime.GOOS != "windows" {
				for _, p := range []string{"a.CDR", "A.cdr", "Sub/a.cdr", "sub./a.cdr", "sub /a.cdr", "dots...cdr", "end .cdr"} {
					mk(t, d, p)
				}
			}
			os.Chmod(filepath.Join(d, "ro.cdr"), 0o400)
			old := time.Now().Add(-48 * time.Hour)
			for _, p := range []string{"a.pdf", "ro.pdf", "sub/a.pdf", "Check report.txt", "Check report (2).txt", "~cdr mine.tmp", "~cdr12a.tmp", long + "1.pdf", long[:240] + " (2).pdf"} {
				f := mk(t, out, filepath.FromSlash(p))
				os.Chtimes(f, old, old)
				if p == "ro.pdf" {
					os.Chmod(f, 0o400)
				}
			}
			os.MkdirAll(filepath.Join(out, "b.pdf"), 0o700)
			os.Symlink(filepath.Join(d, "a.cdr"), filepath.Join(out, "a (3).pdf"))          // to a drawing
			os.Symlink(filepath.Join(top, "nowhere"), filepath.Join(out, "a (4).pdf"))      // to nothing
			os.Link(filepath.Join(d, "ro.cdr"), filepath.Join(out, "Check report (3).txt")) // the same file twice

			before := state(top)
			r := batch(t, convertHere(fake), d, out)
			sameFiles(t, top, before)
			seen := map[string]bool{}
			for _, it := range r.Items {
				b, _ := os.ReadFile(it.PDF)
				if it.Err != nil || seen[it.PDF] || !it.Skipped && string(b) != "%PDF "+filepath.Join(d, it.Rel) {
					t.Errorf("%s: %q %v %s", it.Rel, it.PDF, it.Err, b)
				}
				seen[it.PDF] = true
			}
			before = state(top)
			batch(t, convertHere(fake), d, out)
			sameFiles(t, top, before)
			if _, err := os.Stat(filepath.Join(top, "nowhere")); err == nil {
				t.Error("wrote through a link")
			}
		})
	}
}

func TestBatchTwoRuns(t *testing.T) {
	d := t.TempDir()
	for i := range 40 {
		mk(t, d, fmt.Sprintf("%d.cdr", i))
	}
	before := state(d)
	files, _ := findCDRs(context.Background(), d, d, true)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := runBatch(context.Background(), convertHere(fake), &english, d, d, files, func(int, int, string) {}, func(BatchItem) {})
			if err != nil {
				t.Error(err)
				return
			}
			for _, it := range r.Items {
				if b, _ := os.ReadFile(it.PDF); it.Err != nil || string(b) != "%PDF "+filepath.Join(d, it.Rel) {
					t.Errorf("%s: %q %v %q", it.Rel, it.PDF, it.Err, b)
				}
			}
		}()
	}
	wg.Wait()
	sameFiles(t, d, before)
}

// A drawing that is saved or deleted during its conversion.
func TestBatchChangedDuringRun(t *testing.T) {
	d := t.TempDir()
	in, gone := mk(t, d, "a.cdr"), mk(t, d, "b.cdr")
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(in, old, old)
	n := 0
	conv := func(f string, w io.Writer) (*scene.Report, error) {
		if n++; f == gone {
			os.Remove(gone)
		} else if n == 1 {
			os.WriteFile(in, []byte("saved"), 0o600)
		}
		return fake(f, w)
	}
	batch(t, convertHere(conv), d, d)
	before := state(d)
	r := batch(t, convertHere(conv), d, d)
	if made, _, _, _ := r.count(); made != 1 {
		t.Error("the saved drawing was not converted again")
	}
	sameFiles(t, d, before)
	if b, _ := os.ReadFile(in); string(b) != "saved" {
		t.Errorf("%q", b)
	}
}

// Another program saves under the chosen name while the finished file cannot be moved yet.
func TestPlaceKeepsForeignFile(t *testing.T) {
	d := t.TempDir()
	pdf, tmp := filepath.Join(d, "a.pdf"), filepath.Join(d, "~cdr1.tmp")
	done := make(chan bool)
	go func() {
		defer close(done)
		for range 5000 {
			if _, err := os.Stat(pdf); err == nil {
				os.WriteFile(pdf, []byte("user"), 0o600)
				os.WriteFile(tmp+"2", []byte("ours"), 0o600)
				os.Rename(tmp+"2", tmp) // now it can be moved
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	names := &batchNames{map[string]bool{}, nil}
	got, err := names.place(tmp, pdf)
	<-done
	if b, _ := os.ReadFile(pdf); string(b) != "user" {
		t.Errorf("the file of another program is gone: %q", b)
	}
	if b, _ := os.ReadFile(got); err != nil || string(b) != "ours" {
		t.Errorf("%q %v %q", got, err, b)
	}
}
