package shell

import (
	"context"
	"encoding/gob"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"cdr2affinity/scene"
)

// A folder is converted by a second copy of the program, one file after another. Running out of
// memory cannot be caught in Go: this way it costs one drawing and not the whole run, and Cancel
// can stop at any moment.

var (
	errMemory  = errors.New("not enough memory for this drawing")
	errStopped = errors.New("the file could not be understood (the program stopped)")
)

type workerJob struct{ In, Tmp string }

type workerReply struct {
	Report scene.Report
	Err    string // "" = good
	Detail string
	Errno  uintptr // of the system, to recognise a full disk and the like
	NotCDR bool
}

// remoteError is an error of the worker with its cause.
type remoteError struct {
	msg   string
	cause error
}

func (e *remoteError) Error() string { return e.msg }
func (e *remoteError) Unwrap() error { return e.cause }

func (r workerReply) err() error {
	if r.Err == "" {
		return nil
	}
	err := &remoteError{msg: r.Err}
	if r.NotCDR {
		err.cause = ErrNotCDR
	} else if r.Errno != 0 {
		err.cause = syscall.Errno(r.Errno)
	}
	if r.Detail != "" {
		return &DetailError{err, r.Detail}
	}
	return err
}

// workerMain takes jobs from in until it closes. When that happens during a job, the main program
// is gone, and the file that it did not take goes too.
func workerMain(conv Converter, in io.Reader, out io.Writer) int {
	signal.Ignore(os.Interrupt) // Ctrl+C is for the main program
	var mu sync.Mutex
	var open *os.File
	var tmp string // of the last job; the main program has renamed it when it was good
	jobs := make(chan workerJob)
	go func() {
		dec := gob.NewDecoder(in)
		for {
			var j workerJob
			if dec.Decode(&j) != nil {
				mu.Lock()
				if open != nil {
					open.Close()
				}
				// Windows keeps the file until a write that is under way has ended.
				for i := 0; i < 100 && tmp != ""; i++ {
					if err := os.Remove(tmp); err == nil || errors.Is(err, os.ErrNotExist) {
						break
					}
					time.Sleep(50 * time.Millisecond)
				}
				os.Exit(0)
			}
			jobs <- j
		}
	}()
	enc := gob.NewEncoder(out)
	for j := range jobs {
		var r workerReply
		var rep *scene.Report
		f, err := os.OpenFile(j.Tmp, os.O_WRONLY|os.O_TRUNC, 0)
		if err == nil {
			mu.Lock()
			open, tmp = f, j.Tmp
			mu.Unlock()
			rep, err = safeConvert(conv, j.In, f)
			mu.Lock()
			open = nil
			mu.Unlock()
			if e := f.Close(); err == nil {
				err = e
			}
		}
		if err != nil {
			r.Err = err.Error()
			r.NotCDR = errors.Is(err, ErrNotCDR)
			var no syscall.Errno
			if errors.As(err, &no) {
				r.Errno = uintptr(no)
			}
			var d *DetailError
			if errors.As(err, &d) {
				r.Detail = d.Detail
			}
		} else if rep != nil {
			r.Report = *rep
		}
		if enc.Encode(r) != nil {
			return 1
		}
		if st, err := os.Stat(j.In); err == nil && st.Size() > 50<<20 {
			debug.FreeOSMemory()
		}
	}
	return 0
}

// worker is the main program's side.
type worker struct {
	conv    Converter // used when no second copy can be started
	args    []string
	cmd     *exec.Cmd
	in      io.WriteCloser
	enc     *gob.Encoder
	dec     *gob.Decoder
	errText *head
}

func newWorker(conv Converter) *worker { return &worker{conv: conv, args: []string{"--batch-worker"}} }

func (w *worker) start() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.Command(exe, w.args...)
	w.errText = &head{}
	c.Stderr = w.errText
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	w.cmd, w.in, w.enc, w.dec = c, in, gob.NewEncoder(in), gob.NewDecoder(out)
	return nil
}

// stop ends the second copy and waits until it is gone, so that its file can be deleted.
func (w *worker) stop() {
	if w.cmd != nil {
		w.cmd.Process.Kill()
		w.in.Close()
		w.cmd.Wait()
		w.cmd = nil
	}
}

func (w *worker) convert(ctx context.Context, in, tmp string) (*scene.Report, error) {
	if w.cmd == nil {
		if err := w.start(); err != nil {
			return convertHere(w.conv)(ctx, in, tmp)
		}
	}
	var r workerReply
	done := make(chan error, 1)
	go func() {
		err := w.enc.Encode(workerJob{in, tmp})
		if err == nil {
			err = w.dec.Decode(&r)
		}
		done <- err
	}()
	select {
	case <-ctx.Done():
		w.stop()
		<-done
		return nil, ctx.Err()
	case err := <-done:
		if err == nil {
			return &r.Report, r.err()
		}
	}
	w.stop() // it crashed; the next file gets a new one
	text := w.errText.String()
	if strings.Contains(text, "out of memory") || strings.Contains(text, "cannot allocate memory") || strings.Contains(text, "VirtualAlloc") {
		return nil, &DetailError{errMemory, text}
	}
	return nil, &DetailError{errStopped, text}
}

// convertHere converts in this process. After a cancel the work may go on for a while, but it can
// no longer write.
func convertHere(conv Converter) fileConverter {
	return func(ctx context.Context, in, tmp string) (*scene.Report, error) {
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			return nil, err
		}
		type answer struct {
			rep *scene.Report
			err error
		}
		done := make(chan answer, 1)
		go func() {
			rep, err := safeConvert(conv, in, f)
			done <- answer{rep, err}
		}()
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case a := <-done:
			if err := f.Close(); a.err == nil {
				a.err = err
			}
			return a.rep, a.err
		}
	}
}

// head keeps the first part of what is written to it.
type head struct{ strings.Builder }

func (h *head) Write(b []byte) (int, error) {
	if n := 4000 - h.Len(); n > 0 {
		h.Builder.Write(b[:min(n, len(b))])
	}
	return len(b), nil
}
