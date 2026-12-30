// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

const (
	minVersion = 1600 // CorelDRAW X6: first files with content/root.dat
	newVersion = 2400 // CorelDRAW 2022/2023: oldest layout that was tested to be the same
	maxVersion = 2799 // newest version this program was written for
	// Streams above this size, and all pictures, are read piece by piece instead of being kept in memory.
	// That is slow when the records are not read in the order of the stream.
	bigStream = 2 << 30
	maxStream = 1 << 40
)

// stream is one file of content/data/.
type stream struct {
	name   string
	f      *zip.File
	ra     io.ReaderAt // of the whole container, for entries without compression
	ranged bool
	mem    []byte
	loaded bool
	err    error
	// sequential reader for ranged access
	rc  io.ReadCloser
	pos int64
}

func (s *stream) size() int64 {
	if s.loaded {
		return int64(len(s.mem))
	}
	return int64(s.f.UncompressedSize64)
}

// inflate reads a whole zip entry. What could be read before an error is returned with it.
func inflate(f *zip.File) ([]byte, error) {
	if f.UncompressedSize64 > maxStream {
		return nil, fmt.Errorf("%s has an impossible size", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var b bytes.Buffer
	// the size in the header may be wrong in a damaged file: trust it only as far as the
	// compressed data allows
	b.Grow(int(min(f.UncompressedSize64, f.CompressedSize64*1032+64)) + bytes.MinRead)
	_, err = io.Copy(&b, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	return b.Bytes(), err
}

func (s *stream) read(off, n int64) ([]byte, error) {
	if off < 0 || n < 0 || off+n > int64(s.f.UncompressedSize64) {
		return nil, fmt.Errorf("%s: record outside of the stream", s.name)
	}
	if !s.ranged {
		if !s.loaded {
			s.mem, s.err = inflate(s.f)
			s.loaded = true
		}
		if off+n > int64(len(s.mem)) {
			return nil, fmt.Errorf("%s: %w", s.name, errOr(s.err, io.ErrUnexpectedEOF))
		}
		return s.mem[off : off+n : off+n], nil
	}
	if s.f.Method == zip.Store && s.ra != nil {
		if base, err := s.f.DataOffset(); err == nil {
			b, err := io.ReadAll(io.NewSectionReader(s.ra, base+off, n))
			if err == nil && int64(len(b)) < n {
				err = io.ErrUnexpectedEOF
			}
			return b, err
		}
	}
	if s.rc == nil || off < s.pos {
		s.close()
		rc, err := s.f.Open()
		if err != nil {
			return nil, err
		}
		s.rc, s.pos = rc, 0
	}
	if off > s.pos {
		k, err := io.CopyN(io.Discard, s.rc, off-s.pos)
		s.pos += k
		if err != nil {
			s.close()
			return nil, fmt.Errorf("%s: %w", s.name, err)
		}
	}
	var b bytes.Buffer
	b.Grow(int(min(n, 64<<20)))
	k, err := io.CopyN(&b, s.rc, n)
	s.pos += k
	if err != nil {
		s.close()
		return nil, fmt.Errorf("%s: %w", s.name, err)
	}
	return b.Bytes(), nil
}

func (s *stream) close() {
	if s.rc != nil {
		s.rc.Close()
		s.rc = nil
	}
	s.pos = 0
}

func errOr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// container is an opened .cdr file.
type container struct {
	file    *os.File
	files   map[string]*zip.File // by lower-case name
	streams []*stream
	root    []byte
	rootErr error
	newer   bool  // saved by CorelDRAW 2025 or later
	size    int64 // of root.dat and all streams
	served  int64 // bytes given out so far
	pages   int64
}

func (c *container) close() {
	for _, s := range c.streams {
		if s != nil {
			s.close()
		}
	}
	c.file.Close()
}

var errNotCDR = errors.New("this is not a CorelDRAW file, or it is damaged")

func openContainer(path string) (*container, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	c, err := readContainer(file)
	if err != nil {
		file.Close()
		return nil, err
	}
	return c, nil
}

func readContainer(file *os.File) (*container, error) {
	st, err := file.Stat()
	if err != nil {
		return nil, err
	}
	head := make([]byte, 12)
	if _, err := file.ReadAt(head, 0); err != nil && err != io.EOF {
		return nil, err
	}
	if string(head[:4]) == "RIFF" || string(head[:2]) == "WL" {
		return nil, errOld("CorelDRAW X3 or older")
	}
	zr, err := zip.NewReader(file, st.Size())
	if err != nil {
		if string(head[:2]) == "PK" {
			return nil, fmt.Errorf("the file is cut off or damaged (%w)", err)
		}
		return nil, errNotCDR
	}
	c := &container{file: file, files: map[string]*zip.File{}}
	for _, f := range zr.File {
		n := strings.ToLower(strings.ReplaceAll(f.Name, "\\", "/"))
		if _, dup := c.files[n]; !dup {
			c.files[n] = f
		}
	}
	rf := c.files["content/root.dat"]
	if rf == nil {
		if c.files["content/riffdata.cdr"] != nil {
			return nil, errOld("CorelDRAW X4 or X5")
		}
		return nil, errNotCDR
	}
	if isBomb(rf.UncompressedSize64, rf.CompressedSize64, 64<<20) {
		return nil, errBomb
	}
	c.root, c.rootErr = inflate(rf)
	if len(c.root) < 12 {
		return nil, fmt.Errorf("the drawing in this file cannot be read (%w)", errOr(c.rootErr, io.ErrUnexpectedEOF))
	}
	if string(c.root[:4]) != "RIFF" {
		return nil, errors.New("the drawing in this file cannot be read (it may be protected with a password)")
	}
	list := c.optional("content/dataFileList.dat")
	unpacked, packed := rf.UncompressedSize64, rf.CompressedSize64
	for _, line := range strings.Split(string(list), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		s := &stream{name: line, f: c.files["content/data/"+strings.ToLower(line)], ra: file}
		if s.f == nil {
			s = nil // keep the numbering
		} else {
			unpacked += min(s.f.UncompressedSize64, maxStream)
			packed += min(s.f.CompressedSize64, maxStream)
			s.ranged = s.f.UncompressedSize64 > bigStream || strings.Contains(strings.ToLower(line), "bitmap")
		}
		c.streams = append(c.streams, s)
	}
	if isBomb(unpacked, packed, 768<<20) {
		return nil, errBomb
	}
	c.size = int64(min(unpacked, maxStream))
	return c, nil
}

func errOld(what string) error {
	return fmt.Errorf("this file was saved by %s; open it in CorelDRAW and save it as version 2024 first", what)
}

// optional reads a small extra file, nil when it is missing.
func (c *container) optional(name string) []byte {
	f := c.files[strings.ToLower(name)]
	if f == nil || f.UncompressedSize64 > 64<<20 {
		return nil
	}
	b, err := inflate(f)
	if err != nil {
		return nil
	}
	return b
}

// chunk is one record of the RIFF tree.
type chunk struct {
	id   string // type of the record, or of the list
	list bool
	body []byte
}

// children splits the body of a list. It never fails: a damaged tail ends the list.
func (c chunk) children() []chunk { return splitChunks(c.body) }

func splitChunks(b []byte) []chunk {
	var out []chunk
	for o := 0; o+8 <= len(b); {
		if b[o] == 0 {
			o++
			continue
		}
		id := string(b[o : o+4])
		n := int64(le32(b[o+4:]))
		o += 8
		if n > int64(len(b)-o) {
			n = int64(len(b) - o)
		}
		body := b[o : o+int(n)]
		o += int(n)
		if id == "RIFF" || id == "LIST" {
			if len(body) < 4 {
				continue
			}
			out = append(out, chunk{string(body[:4]), true, body[4:]})
		} else {
			out = append(out, chunk{id, false, body})
		}
	}
	return out
}

func find(cs []chunk, id string) (chunk, bool) {
	for _, c := range cs {
		if c.id == id {
			return c, true
		}
	}
	return chunk{}, false
}

// ref tells where the data of a record is. ok is false when the data is in the record itself.
func (c chunk) ref() (stream int, off, n int64, ok bool) {
	if len(c.body) != 16 {
		return 0, 0, 0, false
	}
	s := int32(le32(c.body))
	if s < 0 {
		return -1, 0, 0, false
	}
	return int(s), int64(le32(c.body[8:])), int64(le32(c.body[4:])), true
}

// data gives the contents of a record, following the redirect to its stream.
func (c *container) data(k chunk) ([]byte, error) {
	if c.newer && len(k.body) != 16 {
		k = c.longRedirect(k)
	}
	if len(k.body) != 16 {
		return k.body, c.serve(int64(len(k.body)))
	}
	si, off, n, ok := k.ref()
	if !ok {
		l := min(int(le32(k.body[4:])&0xffff), 8)
		return k.body[8 : 8+l], nil
	}
	return c.read(si, off, n)
}

// sortByPosition orders records so that their streams are read once from start to end.
func sortByPosition(ks []chunk) {
	sort.SliceStable(ks, func(i, j int) bool {
		si, oi, _, _ := ks[i].ref()
		sj, oj, _, _ := ks[j].ref()
		if si != sj {
			return si < sj
		}
		return oi < oj
	})
}
