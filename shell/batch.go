package shell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"cdr2affinity/scene"
)

const (
	batchFolder = "PDF for Affinity" // default output, inside the chosen folder
	reportFile  = "Check report.txt"
	backupOf    = "backup_of_" // CorelDRAW keeps the previous version of a drawing under this name
)

// diskReserve is the free space below which a batch stops.
var diskReserve int64 = 100 << 20

// BatchItem is what happened to one file of a folder. Without Err and Skipped it was converted now.
type BatchItem struct {
	Name    string        // file name of the CDR
	Rel     string        // its path from the chosen folder
	PDF     string        // full path of the PDF, "" = none
	Report  *scene.Report // only for a file that was converted now
	Err     error         // also for a subfolder that could not be read
	Skipped bool          // nothing to do: PDF is up to date, or Backup
	Backup  bool          // CorelDRAW's backup copy of a drawing in the same folder
}

// BatchResult is a finished or stopped run. Items holds the files that were reached.
type BatchResult struct {
	Out       string
	Items     []BatchItem
	Total     int
	Cancelled bool
	DiskFull  bool   // stopped because the disk is full
	Report    string // full path of the check report, "" = none
}

// batchReport makes the text of the check report below the counts.
var batchReport = reportOfBatch

func (r *BatchResult) count() (made, done, backup, failed int) {
	for _, it := range r.Items {
		switch {
		case it.Err != nil:
			failed++
		case it.Backup:
			backup++
		case it.Skipped:
			done++
		default:
			made++
		}
	}
	return
}

// summary gives the counts, one on each line.
func (r *BatchResult) summary(t *Text) string {
	made, done, backup, failed := r.count()
	s := fmt.Sprintf(t.SumMade, made)
	add := func(format string, n int) {
		if n > 0 {
			s += "\n" + fmt.Sprintf(format, n)
		}
	}
	add(t.SumDone, done)
	add(t.SumBackup, backup)
	add(t.SumFailed, failed)
	add(t.SumLeft, r.Total-len(r.Items))
	if r.DiskFull {
		s += "\n" + t.DiskFull
	}
	return s
}

func (r *BatchResult) code() int {
	if _, _, _, failed := r.count(); r.Cancelled {
		return 3
	} else if failed > 0 || r.DiskFull {
		return 1
	}
	return 0
}

// batchFile is a file to convert, or a folder that could not be read.
type batchFile struct {
	rel    string
	backup bool
	err    error
}

func (f batchFile) inSub() bool { return filepath.Dir(f.rel) != "." }

// findCDRs lists the drawings in a folder. It does not follow links, and leaves out hidden and
// system folders, the output folder, and every folder with the name of the default output folder.
func findCDRs(ctx context.Context, in, out string, subs bool) (list []batchFile, err error) {
	outInfo, _ := os.Stat(out)
	var walk func(rel string) error
	walk = func(rel string) error {
		entries, err := os.ReadDir(filepath.Join(in, rel))
		if err != nil {
			return err
		}
		names := map[string]bool{}
		for _, e := range entries {
			names[strings.ToLower(e.Name())] = true
		}
		var dirs []string
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := e.Name()
			r := filepath.Join(rel, name)
			low := strings.ToLower(name)
			if e.IsDir() {
				if subs && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "$") && !strings.EqualFold(name, batchFolder) &&
					!hiddenEntry(e) && !isLink(filepath.Join(in, r), e) && !sameInfo(outInfo, filepath.Join(in, r)) {
					dirs = append(dirs, r)
				}
				continue
			}
			// "._name" files are extra data that a Mac leaves on shared disks
			if filepath.Ext(low) != ".cdr" || strings.HasPrefix(name, "._") || e.Type()&^fs.ModeIrregular != 0 || isLink(filepath.Join(in, r), e) {
				continue
			}
			original, isBackup := strings.CutPrefix(low, backupOf)
			list = append(list, batchFile{rel: r, backup: isBackup && names[original]})
		}
		for _, d := range dirs {
			if err := walk(d); ctx.Err() != nil {
				return ctx.Err()
			} else if err != nil {
				list = append(list, batchFile{rel: d, err: err})
			}
		}
		return nil
	}
	return list, walk("")
}

// isLink also finds the junctions of Windows. Files that are only in the cloud are no links.
func isLink(path string, e fs.DirEntry) bool {
	if e.Type()&fs.ModeSymlink != 0 {
		return true
	}
	if e.Type()&fs.ModeIrregular == 0 {
		return false
	}
	_, err := os.Readlink(path)
	return err == nil
}

func sameInfo(a os.FileInfo, path string) bool {
	b, err := os.Stat(path)
	return a != nil && err == nil && os.SameFile(a, b)
}

// fileConverter converts in to the existing empty file tmp. When ctx ends it returns at once and
// does not use tmp any more.
type fileConverter func(ctx context.Context, in, tmp string) (*scene.Report, error)

// batchNames chooses the names of the PDFs, so that no file of an earlier time is written over.
type batchNames struct {
	used  map[string]bool // names of this run
	first map[string]bool // first choices of all drawings, not to be taken by "name (2)" of another
}

func nameKey(path string) string { return strings.ToLower(path) }

func pdfPath(out, rel string) string {
	return filepath.Join(out, strings.TrimSuffix(rel, filepath.Ext(rel))+".pdf")
}

// each calls f with path, "path (2)", ... until it returns true.
func (n *batchNames) each(path string, f func(string) bool) bool {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for i := 1; i < 1000; i++ {
		p := path
		if i > 1 {
			dir, name := filepath.Split(stem)
			for r := []rune(name); len(utf16.Encode(r)) > 240; name = string(r) { // room for the number
				r = r[:len(r)-1]
			}
			p = dir + name + fmt.Sprintf(" (%d)", i) + ext
		}
		if n.used[nameKey(p)] || i > 1 && n.first[nameKey(p)] {
			continue
		}
		if f(p) {
			return true
		}
	}
	return false
}

// upToDate finds a PDF that is not older than the drawing.
func (n *batchNames) upToDate(path string, cdr time.Time) (pdf string) {
	n.each(path, func(p string) bool {
		st, err := os.Lstat(p)
		if err != nil {
			return true // free: this drawing has no PDF yet
		}
		if st.Mode().IsRegular() && st.Size() > 0 && !st.ModTime().Before(cdr) {
			pdf = p
			n.used[nameKey(p)] = true
			return true
		}
		return false
	})
	return pdf
}

// place gives the finished file tmp its name, or the next free one.
func (n *batchNames) place(tmp, path string) (pdf string, err error) {
	ok := n.each(path, func(p string) bool {
		// Making the file first is the only way to be sure that nobody else did.
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
		if errors.Is(e, fs.ErrExist) {
			return false
		}
		if err = e; err != nil {
			return true
		}
		f.Close()
		// Another program may save under this name while we wait.
		foreign := func() bool {
			st, e := os.Lstat(p)
			return e == nil && (st.Size() > 0 || !st.Mode().IsRegular())
		}
		for i := 0; i < 10; i++ { // a virus scanner may hold a new file for a moment
			if foreign() {
				return false
			}
			if err = os.Rename(tmp, p); err == nil {
				pdf = p
				n.used[nameKey(p)] = true
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !foreign() {
			os.Remove(p)
		}
		return true
	})
	if !ok {
		err = fmt.Errorf("no free name for %s", filepath.Base(path))
	}
	return pdf, err
}

// runBatch converts the files one after another: one drawing can need 7 GB of memory.
// It never changes a CDR file. It fails only when the output folder cannot be made.
func runBatch(ctx context.Context, conv fileConverter, t *Text, in, out string, files []batchFile, status func(i, n int, rel string), result func(BatchItem)) (*BatchResult, error) {
	res := &BatchResult{Out: out, Total: len(files)}
	if err := os.MkdirAll(out, 0o777); err != nil {
		return nil, err
	}
	names := &batchNames{map[string]bool{}, map[string]bool{}}
	for _, f := range files {
		if !f.backup && f.err == nil {
			names.first[nameKey(pdfPath(out, f.rel))] = true
		}
	}
	cleaned := map[string]bool{}
	for i, f := range files {
		if ctx.Err() != nil {
			break
		}
		it := BatchItem{Name: filepath.Base(f.rel), Rel: f.rel, Err: f.err, Backup: f.backup, Skipped: f.backup}
		if !f.backup && f.err == nil {
			if free, ok := freeSpace(out); ok && free < diskReserve {
				res.DiskFull = true
				break
			}
			status(i+1, len(files), f.rel)
			dir := filepath.Dir(pdfPath(out, f.rel))
			if !cleaned[dir] {
				cleaned[dir] = true
				removeOldTemps(dir)
			}
			it.PDF, it.Report, it.Skipped, it.Err = convertBatchFile(ctx, conv, names, filepath.Join(in, f.rel), pdfPath(out, f.rel))
			if it.Err != nil && ctx.Err() != nil {
				break // cancelled inside this file
			}
		}
		res.Items = append(res.Items, it)
		result(it)
	}
	res.Cancelled = ctx.Err() != nil && len(res.Items) < res.Total
	if made, _, _, failed := res.count(); made+failed > 0 || res.DiskFull {
		// Without a report the PDFs are still good.
		res.Report, _ = writeReport(t, res)
	}
	return res, nil
}

func convertBatchFile(ctx context.Context, conv fileConverter, names *batchNames, in, want string) (pdf string, rep *scene.Report, done bool, err error) {
	before, err := os.Stat(in)
	if err != nil {
		return "", nil, false, err
	}
	if pdf = names.upToDate(want, before.ModTime()); pdf != "" {
		return pdf, nil, true, nil
	}
	if err = os.MkdirAll(filepath.Dir(want), 0o777); err != nil {
		return "", nil, false, err
	}
	f, err := os.CreateTemp(filepath.Dir(want), tempPrefix+"*"+tempSuffix)
	if err != nil {
		return "", nil, false, err
	}
	tmp := f.Name()
	f.Close()
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	if rep, err = conv(ctx, in, tmp); err != nil {
		return "", nil, false, err
	}
	st, err := os.Stat(tmp)
	if err != nil {
		return "", nil, false, err
	}
	if st.Size() == 0 {
		return "", nil, false, errors.New("the conversion gave an empty file")
	}
	// The next run compares the times. Keep that right when the drawing was saved during the
	// conversion, or has a time in the future.
	if after, e := os.Stat(in); e != nil || !after.ModTime().Equal(before.ModTime()) || before.ModTime().After(st.ModTime()) {
		os.Chtimes(tmp, before.ModTime(), before.ModTime())
	}
	if pdf, err = names.place(tmp, want); err != nil {
		return "", nil, false, err
	}
	return pdf, rep, false, nil
}

// removeOldTemps removes what a run left behind when the computer was switched off.
func removeOldTemps(dir string) {
	list, _ := os.ReadDir(dir)
	for _, d := range list {
		if n := d.Name(); isTempName(n) && d.Type().IsRegular() {
			if st, err := d.Info(); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
				os.Remove(filepath.Join(dir, n))
			}
		}
	}
}

// isTempName knows the names that os.CreateTemp makes: "~cdr", digits, ".tmp". Others are not ours.
func isTempName(n string) bool {
	n, a := strings.CutPrefix(n, tempPrefix)
	n, b := strings.CutSuffix(n, tempSuffix)
	return a && b && n != "" && strings.Trim(n, "0123456789") == ""
}

func writeReport(t *Text, res *BatchResult) (string, error) {
	text := AppName + " " + AppVersion + ", " + time.Now().Format("2006-01-02 15:04") + "\n" + res.summary(t) + "\n\n" + batchReport(t, res.Items)
	text = "\ufeff" + strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n") // for old Notepads
	f, err := os.CreateTemp(res.Out, tempPrefix+"*"+tempSuffix)
	if err != nil {
		return "", err
	}
	_, err = io.WriteString(f, text)
	if e := f.Close(); err == nil {
		err = e
	}
	var path string
	if err == nil {
		names := &batchNames{map[string]bool{}, nil}
		path, err = names.place(f.Name(), filepath.Join(res.Out, reportFile))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return path, err
}

// cmdBatch is "--batch folder [output]" on every system: 0 all good, 1 some failed, 3 cancelled.
func cmdBatch(conv Converter, a Args, t *Text, stdout, stderr io.Writer) int {
	bad := func(err error) int {
		fmt.Fprintln(stderr, "error:", noteIn(t, err.Error()))
		return 1
	}
	if filepath.Separator == '\\' { // "D:\Old\" arrives as D:\Old"
		for i, f := range a.Files {
			a.Files[i] = strings.TrimSuffix(f, `"`)
		}
	}
	in, err := filepath.Abs(a.Files[0])
	if err != nil {
		return bad(err)
	}
	out := filepath.Join(in, batchFolder)
	if len(a.Files) > 1 {
		if out, err = filepath.Abs(a.Files[1]); err != nil {
			return bad(err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	files, err := findCDRs(ctx, in, out, a.Subfolders)
	if ctx.Err() != nil {
		return 3
	} else if err != nil {
		return bad(err)
	}
	if len(files) == 0 {
		if !a.Quiet {
			fmt.Fprintln(stdout, t.FolderNone)
		}
		return 0
	}
	w := newWorker(conv)
	defer w.stop()
	status := func(i, n int, rel string) {
		if !a.Quiet {
			fmt.Fprintf(stdout, "%d/%d %s\n", i, n, rel)
		}
	}
	res, err := runBatch(ctx, w.convert, t, in, out, files, status, func(it BatchItem) {
		if it.Err != nil {
			fmt.Fprintf(stderr, "error: %s: %s\n", it.Rel, noteIn(t, it.Err.Error()))
		}
	})
	if err != nil {
		return bad(err)
	}
	if !a.Quiet {
		fmt.Fprintln(stdout, res.summary(t))
		if res.Report != "" {
			fmt.Fprintln(stdout, res.Report)
		}
	}
	return res.code()
}

// splitFolders separates the folders in a list of dropped files.
func splitFolders(list []string) (files, folders []string) {
	for _, f := range list {
		if st, err := os.Stat(f); err == nil && st.IsDir() {
			folders = append(folders, f)
		} else {
			files = append(files, f)
		}
	}
	return
}
