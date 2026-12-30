// Package shell is everything around the conversion: the command line, windows and messages,
// where the PDF goes, opening it in Affinity, and the registration with Windows.
// The files without _windows in their name have no Windows calls and are tested on any system.
package shell

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"cdr2affinity/scene"
)

const (
	AppName    = "CDR to Affinity"
	ExeName    = AppName + ".exe"
	AppVersion = "1.1.0"
)

// Converter reads the CDR file and writes a PDF. The report is never nil when err is nil.
type Converter func(in string, out io.Writer) (*scene.Report, error)

// ErrNotCDR is returned by a Converter for a file of another kind; the user sees it translated.
var ErrNotCDR = errors.New("this is not a CDR file")

// DetailError adds technical text that is shown only when the user asks for it.
type DetailError struct {
	Err    error
	Detail string
}

func (e *DetailError) Error() string { return e.Err.Error() }
func (e *DetailError) Unwrap() error { return e.Err }

// safeConvert turns a crash on a damaged file into an ordinary error.
func safeConvert(conv Converter, in string, out io.Writer) (rep *scene.Report, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &DetailError{fmt.Errorf("the file could not be understood (internal error: %v)", r), string(debug.Stack())}
		}
	}()
	return conv(in, out)
}

// ConvertTo converts in to exactly out. It writes a temporary file first, so a failed conversion
// leaves an existing PDF as it was, and it refuses to write over the CDR file.
func ConvertTo(conv Converter, in, out string) (*scene.Report, error) {
	if strings.EqualFold(filepath.Ext(out), ".cdr") {
		return nil, fmt.Errorf("the output must be a PDF file, not %s", filepath.Base(out))
	}
	if a, err := os.Stat(in); err != nil {
		return nil, err
	} else if b, err := os.Stat(out); err == nil && os.SameFile(a, b) {
		return nil, fmt.Errorf("the output is the same file as the input")
	}
	tmp, rep, err := convertTemp(conv, in, filepath.Dir(out))
	if err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, out); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return rep, nil
}

const tempPrefix, tempSuffix = "~cdr", ".tmp"

func convertTemp(conv Converter, in, dir string) (tmp string, rep *scene.Report, err error) {
	if st, err := os.Stat(in); err != nil {
		return "", nil, err
	} else if st.IsDir() {
		return "", nil, fmt.Errorf("%s is a folder, not a CDR file", filepath.Base(in))
	}
	f, err := os.CreateTemp(dir, tempPrefix+"*"+tempSuffix)
	if err != nil {
		return "", nil, err
	}
	rep, err = safeConvert(conv, in, f)
	if err == nil {
		var st os.FileInfo
		if st, err = f.Stat(); err == nil && st.Size() == 0 {
			err = fmt.Errorf("the conversion gave an empty file")
		}
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return "", nil, err
	}
	return f.Name(), rep, nil
}

// uniq removes repeated and empty lines and keeps the order.
func uniq(in []string) (out []string) {
	seen := map[string]bool{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// cmdConvert is "--convert in out" on every system.
func cmdConvert(conv Converter, t *Text, a Args, stderr io.Writer) int {
	rep, err := ConvertTo(conv, a.Files[0], a.Files[1])
	if err != nil {
		fmt.Fprintln(stderr, "error:", noteIn(t, err.Error()))
		if d, ok := err.(*DetailError); ok {
			fmt.Fprintln(stderr, d.Detail)
		}
		return 1
	}
	if !a.Quiet {
		fmt.Fprintln(stderr, fullReport(t, fileReport{Report: rep}))
	}
	return 0
}
