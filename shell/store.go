package shell

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cdr2affinity/scene"
)

// Store is the program's own folder for converted PDFs. The index remembers which files the
// program wrote. A file that is not in the index, or was changed since, belongs to the user:
// it is never written over and never deleted.
type Store struct {
	Dir  string
	Lock func(func() error) error // guards the index between processes; nil = no guard
}

const (
	indexName = "index.json"
	keepFor   = 30 * 24 * time.Hour
	maxName   = 120 // characters of the CDR name kept in the PDF name
)

type indexEntry struct {
	PDF    string // file name in Dir
	Source string // full path of the CDR
	Size   int64
	MTime  int64 // of the PDF, ns
	Made   int64 // s
}

func (s *Store) locked(f func() error) error {
	if s.Lock == nil {
		return f()
	}
	return s.Lock(f)
}

func (s *Store) load() (list []indexEntry) {
	b, err := os.ReadFile(filepath.Join(s.Dir, indexName))
	if err != nil || json.Unmarshal(b, &list) != nil {
		return nil // files that are no longer known are simply left alone
	}
	ok := list[:0]
	for _, e := range list { // the index may only name files directly in Dir
		if e.PDF != "" && filepath.Base(e.PDF) == e.PDF && strings.EqualFold(filepath.Ext(e.PDF), ".pdf") {
			ok = append(ok, e)
		}
	}
	return ok
}

func (s *Store) save(list []indexEntry) error {
	b, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.Dir, tempPrefix+"index"+tempSuffix)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.Dir, indexName))
}

// ours tells whether the PDF is still exactly what the program wrote.
func (s *Store) ours(e indexEntry) bool {
	st, err := os.Lstat(filepath.Join(s.Dir, e.PDF))
	return err == nil && st.Mode().IsRegular() && st.Size() == e.Size && st.ModTime().UnixNano() == e.MTime
}

func pdfBase(in string) string {
	name := filepath.Base(in)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if r := []rune(name); len(r) > maxName {
		name = string(r[:maxName])
	}
	if name = strings.TrimRight(name, " ."); name == "" {
		name = "Drawing"
	}
	return name
}

// Convert converts in into the folder and returns the full path of the PDF.
func (s *Store) Convert(conv Converter, in string) (pdf string, rep *scene.Report, err error) {
	if in, err = filepath.Abs(in); err != nil {
		return "", nil, err
	}
	if err = os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", nil, err
	}
	tmp, rep, err := convertTemp(conv, in, s.Dir)
	if err != nil {
		return "", nil, err
	}
	err = s.locked(func() error {
		list := s.load()
		for n := 1; n < 1000; n++ {
			name := pdfBase(in)
			if n > 1 {
				name += fmt.Sprintf(" (%d)", n)
			}
			name += ".pdf"
			full := filepath.Join(s.Dir, name)
			at := -1
			for i, e := range list {
				if strings.EqualFold(e.PDF, name) {
					at = i
				}
			}
			if _, err := os.Lstat(full); err == nil {
				// Replace only our own unchanged PDF of the same drawing.
				if at < 0 || !strings.EqualFold(list[at].Source, in) || !s.ours(list[at]) {
					continue
				}
			}
			if err := os.Rename(tmp, full); err != nil {
				if _, e := os.Lstat(full); e == nil {
					continue // open in another program: take the next name
				}
				return err
			}
			pdf = full
			st, err := os.Stat(full)
			if err != nil {
				return err
			}
			e := indexEntry{name, in, st.Size(), st.ModTime().UnixNano(), time.Now().Unix()}
			if at >= 0 {
				list[at] = e
			} else {
				list = append(list, e)
			}
			// The PDF is there and usable even if the index cannot be written.
			_ = s.save(list)
			return nil
		}
		return fmt.Errorf("no free name for the PDF in %s", s.Dir)
	})
	if err != nil {
		os.Remove(tmp)
		return "", nil, err
	}
	return pdf, rep, nil
}

// Clean deletes the program's own PDFs that are older than 30 days, or all of them.
func (s *Store) Clean(all bool, now time.Time) error {
	if _, err := os.Stat(s.Dir); err != nil {
		return nil
	}
	return s.locked(func() error {
		list := s.load()
		kept := []indexEntry{}
		for _, e := range list {
			if !all && now.Sub(time.Unix(e.Made, 0)) < keepFor {
				kept = append(kept, e)
				continue
			}
			if !s.ours(e) { // gone, or changed by the user: forget it, leave it
				continue
			}
			if os.Remove(filepath.Join(s.Dir, e.PDF)) != nil {
				kept = append(kept, e) // in use, try again another day
			}
		}
		tmps, _ := os.ReadDir(s.Dir) // left behind by a cancelled conversion
		for _, d := range tmps {
			if strings.HasPrefix(d.Name(), tempPrefix) && strings.HasSuffix(d.Name(), tempSuffix) && d.Type().IsRegular() {
				if st, err := d.Info(); err == nil && (all || now.Sub(st.ModTime()) > 24*time.Hour) {
					os.Remove(filepath.Join(s.Dir, d.Name()))
				}
			}
		}
		if all && len(kept) == 0 {
			os.Remove(filepath.Join(s.Dir, indexName))
			os.Remove(s.Dir) // works only when nothing of the user is in it
			return nil
		}
		if len(kept) != len(list) {
			return s.save(kept)
		}
		return nil
	})
}
