package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"maps"
	"math"
	"math/rand"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	. "cdr2affinity/internal/cdrtest"
	"cdr2affinity/scene"
)

// survive converts a damaged file. It must end soon, without a crash and without much memory, and
// a PDF that it writes must be a whole one.
func survive(t testing.TB, cdr []byte) (*PDF, *scene.Report, error) {
	t.Helper()
	const limit, most = 5 * time.Second, 1 << 30
	type result struct {
		pdf *PDF
		rep *scene.Report
		err error
	}
	done := make(chan result, 1)
	start := time.Now()
	go func() {
		var r result
		defer func() {
			if p := recover(); p != nil {
				r.err = fmt.Errorf("panic: %v", p)
			}
			done <- r
		}()
		var b []byte
		if b, r.rep, r.err = convertBytes(t, cdr); r.err == nil {
			if r.pdf, r.err = ReadPDF(b); r.err != nil {
				r.err = fmt.Errorf("panic: bad PDF: %w", r.err)
			}
		}
	}()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	peak := uint64(0)
	for {
		select {
		case r := <-done:
			if r.err != nil && (strings.HasPrefix(r.err.Error(), "panic") || strings.Contains(r.err.Error(), "runtime error")) {
				t.Error(r.err)
			}
			if d := time.Since(start); d > limit {
				t.Error("took", d)
			}
			if peak > most {
				t.Errorf("used %d MB", peak>>20)
			}
			return r.pdf, r.rep, r.err
		case <-tick.C:
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if peak = max(peak, m.HeapInuse); peak > 6<<30 {
				t.Fatalf("used %d MB", peak>>20)
			}
			if time.Since(start) > 6*limit {
				t.Fatal("does not end")
			}
		}
	}
}

var damageWords = regexp.MustCompile("damaged|missing|could not be read|not in the file|has no ")

// told requires an error or a note about the damage.
func told(t testing.TB, rep *scene.Report, err error) {
	t.Helper()
	if err == nil && !damageWords.MatchString(strings.Join(rep.Notes, "\n")) {
		t.Errorf("the damage was not mentioned: %q", rep.Notes)
	}
}

func with(files map[string][]byte, name string, data []byte) map[string][]byte {
	m := maps.Clone(files)
	if data == nil {
		delete(m, name)
	} else {
		m[name] = data
	}
	return m
}

func TestCutOff(t *testing.T) {
	b := Drawing(2510, true)
	for i := 0; i < len(b); i += 1 + len(b)/60 {
		if _, _, err := survive(t, b[:i]); err == nil {
			t.Errorf("%d of %d bytes were converted without an error", i, len(b))
		}
	}
	// whole ZIP packages with shortened files in them
	files := Files(2510, true)
	for name, d := range files {
		if !strings.HasPrefix(name, "content/") || strings.HasSuffix(name, "List.dat") {
			continue
		}
		for i := range 12 {
			_, rep, err := survive(t, Zip(with(files, name, d[:len(d)*i/12])))
			if i < 11 && !strings.Contains(name, "master") {
				t.Run(fmt.Sprint(name, i), func(t *testing.T) { told(t, rep, err) })
			}
		}
	}
}

func TestMissingFiles(t *testing.T) {
	files := Files(2510, true)
	for name := range files {
		t.Run(name, func(t *testing.T) {
			p, rep, err := survive(t, Zip(with(files, name, nil)))
			if strings.HasPrefix(name, "content/") && !strings.Contains(name, "master") {
				told(t, rep, err)
			}
			if strings.HasPrefix(name, "color/") && err == nil && p.Pages[0].Strokes["CutContour"] != Strokes[0]["CutContour"] {
				t.Error("cut lines were lost")
			}
		})
	}
	t.Run("only the page stream", func(t *testing.T) { // the cut line of page 2 must be there still
		p, _, err := survive(t, Zip(with(files, "content/data/page1.dat", nil)))
		if err != nil || p.Pages[1].Strokes["CutContour"] != 2 {
			t.Error("page 2 was lost too:", err)
		}
	})
	t.Run("picture", func(t *testing.T) { // a cut line on a picture stays without the picture
		p, _, err := survive(t, Zip(with(files, "content/data/Bitmaps.dat", nil)))
		if err != nil || p.Pages[0].Strokes["CutContour"] != Strokes[0]["CutContour"] {
			t.Error("the cut line around the picture was lost:", err)
		}
	})
}

// zipOf packs files in the given order; names may come twice.
func zipOf(pairs ...any) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(pairs); i += 2 {
		w, err := z.Create(pairs[i].(string))
		if err != nil {
			panic(err)
		}
		switch d := pairs[i+1].(type) {
		case []byte:
			w.Write(d)
		case int64:
			io.CopyN(w, zeros{}, d)
		}
	}
	z.Close()
	return b.Bytes()
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestSameNames(t *testing.T) {
	files := Files(2510, true)
	var twice []any
	for name, d := range files {
		twice = append(twice, name, d, name, []byte("something else"), strings.ToUpper(name), []byte("more"))
	}
	p, _, err := survive(t, zipOf(twice...))
	if err != nil || p.Pages[0].Strokes["CutContour"] != Strokes[0]["CutContour"] {
		t.Error("the first of two files with one name must be used:", err)
	}
	// layers and objects of the same name stay apart
	cut := Obj(1, At(0, 0), []Arg{Rectangle(1, 1), Name("x"), cutArg})
	root := Root(2510, Doc(8, 6, nil, nil), Page(false, "P", Layer(0, "x", 0, cut, cut), Layer(0, "x", 0, cut)), Page(false, "P", Layer(0, "x", 0, cut)))
	p, _, err = survive(t, Zip(map[string][]byte{"content/root.dat": root}))
	if err != nil || len(p.Pages) != 2 || len(p.Pages[0].Layers) != 2 || p.Pages[0].Strokes["CutContour"] != 3 {
		t.Error("things with the same name were mixed up:", p, err)
	}
}

var cutArg = JSON(`{"outline":{"width":"882","color":"SPOT,USER,1,100,0,~,CutContour,1,CMYK255,USER,0,255,0,0,100,0,~,0,CutContour"}}`)

func pageOf(objs ...[]byte) []byte {
	return Zip(map[string][]byte{"content/root.dat": Root(2510, Doc(8, 6, nil, nil), Page(false, "", Layer(0, "L", 0, objs...)))})
}

func TestNesting(t *testing.T) {
	for _, n := range []int{50, 150, 3000, 100000} {
		p, rep, err := survive(t, Zip(map[string][]byte{"content/root.dat": Nested(n)}))
		if err != nil {
			t.Error(n, err)
		} else if n <= 150 && p.Pages[0].Strokes["CutContour"] != 1 {
			t.Error(n, "groups: the cut line is lost")
		} else if n > 1000 && len(rep.Notes) == 0 {
			t.Error(n, "groups: no note")
		}
	}
}

// PowerClips that hold each other, or many frames that share their contents.
func TestClipCycles(t *testing.T) {
	frame := func(id int) []byte { return Obj(1, At(0, 0), []Arg{Rectangle(1, 1), cutArg, ClipContent(id)}) }
	content := func(id int, objs ...[]byte) []byte {
		return Group(nil, append([][]byte{SpreadID(id)}, objs...)...)
	}
	survive(t, pageOf(frame(1), content(1, frame(1))))
	survive(t, pageOf(frame(1), content(1, frame(2)), content(2, frame(1))))
	var chain [][]byte
	for i := range 40 { // 2^40 objects when every frame gets its own copy
		chain = append(chain, content(i, frame(i+1), frame(i+1)))
	}
	survive(t, pageOf(append(chain, frame(0))...))
}

func TestOddValues(t *testing.T) {
	odd := []float64{0, math.Copysign(0, -1), math.NaN(), math.Inf(1), math.Inf(-1), 1e300, -1e300, 1e-300, 1e12, 5e8}
	r := rand.New(rand.NewSource(3))
	pick := func() float64 { return odd[r.Intn(len(odd))] }
	good := Obj(1, At(0, 0), []Arg{Rectangle(1, 1), cutArg})
	for range 300 {
		m := At(0, 0)
		for k := r.Intn(4); k > 0; k-- {
			m[r.Intn(6)] = pick()
		}
		geo := NewArg(0x1e, Put(pick(), pick(), pick(), pick(), byte(r.Intn(2)), make([]byte, 7),
			pick(), make([]byte, 16), pick(), make([]byte, 16), pick(), make([]byte, 16), pick(), make([]byte, 16)))
		if r.Intn(3) == 0 {
			geo = Rectangle(1, 1)
		}
		tr := Transparency(pick(), 0)
		g := Fill(2510, 1, 2, Gradient(byte(r.Intn(6)), Color(5, 1), Color(5, 2)),
			Block(Block1700, Put(pick(), pick(), pick(), pick(), pick(), pick(), pick(), pick(), make([]byte, 26))))
		root := Root(2510, Doc(8, 6, [][]byte{g}, nil), Page(false, "", Layer(0, "L", 0,
			Obj(1, m, []Arg{geo, FillID(1), cutArg, tr}), good)))
		p, _, err := survive(t, Zip(map[string][]byte{"content/root.dat": root}))
		if err != nil {
			t.Fatal(err)
		}
		pg := p.Pages[0]
		if pg.Strokes["CutContour"] < 1 {
			t.Fatal("the good object was lost")
		}
		// one bad object must not make the page so big that the others can not be seen
		if w := pg.Box[2] - pg.Box[0]; !(w < 1e8) || len(pg.Content) > 20000 {
			t.Fatalf("page %v wide, matrix %v", w, m)
		}
	}
	// page sizes
	for _, s := range [][2]float64{{0, 0}, {-3, 4}, {1e-9, 1}, {8000, 8000}} {
		survive(t, Zip(map[string][]byte{"content/root.dat": Root(2510, Doc(s[0], s[1], nil, nil), Page(false, "", Layer(0, "L", 0, good)))}))
	}
}

// Every length and count in the files is replaced by wrong values.
func TestWrongNumbers(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	values := []uint32{0, 1, 0x7f, 0xff, 0xffff, 0x10000, 1 << 24, 0x7fffffff, 0x80000000, 0xffffffff}
	for _, streams := range []bool{false, true} {
		files := Files(2510, streams)
		names := []string{"content/root.dat"}
		if streams {
			names = append(names, "content/data/data1.dat", "content/data/page1.dat", "content/data/Bitmaps.dat")
		}
		for _, n := range names {
			for range 80 {
				d := bytes.Clone(files[n])
				for k := r.Intn(3); k >= 0; k-- {
					binary.LittleEndian.PutUint32(d[r.Intn(len(d)-4):], values[r.Intn(len(values))])
				}
				survive(t, Zip(with(files, n, d)))
			}
		}
	}
}

// A changed byte that the checksum of the ZIP file finds must be told: the drawing may be wrong.
func TestChecksum(t *testing.T) {
	files := Files(2510, true)
	for _, n := range []string{"content/root.dat", "content/data/page1.dat", "content/data/data1.dat"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, d := range files {
			w, _ := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
			w.Write(d)
		}
		z.Close()
		c := b.Bytes()
		c[bytes.Index(c, files[n])+len(files[n])-1] ^= 0x40
		_, rep, err := survive(t, c)
		t.Run(n, func(t *testing.T) { told(t, rep, err) })
	}
}

func TestZipBombs(t *testing.T) {
	if testing.Short() {
		t.Skip("takes some seconds")
	}
	files := Files(2510, true)
	bomb := func(name string, head []byte, size int64) []byte {
		pairs := []any{}
		for n, d := range files {
			if n != name {
				pairs = append(pairs, n, d)
			}
		}
		pairs = append(pairs, name, size)
		if head != nil {
			pairs[len(pairs)-1] = append(bytes.Clone(head), make([]byte, size)...)
		}
		return zipOf(pairs...)
	}
	t.Run("root", func(t *testing.T) {
		_, rep, err := survive(t, bomb("content/root.dat", nil, 3<<30))
		told(t, rep, err)
	})
	t.Run("records", func(t *testing.T) { // 20 million empty records
		_, rep, err := survive(t, bomb("content/root.dat", append(Put("RIFF", 160_000_000, "CDRS"), bytes.Repeat([]byte("abcd\x00\x00\x00\x00"), 20_000_000)...), 1))
		told(t, rep, err)
	})
	t.Run("page", func(t *testing.T) {
		_, rep, err := survive(t, bomb("content/data/page1.dat", nil, 2<<30))
		told(t, rep, err)
	})
	t.Run("pictures", func(t *testing.T) {
		_, rep, err := survive(t, bomb("content/data/Bitmaps.dat", nil, 3<<30))
		told(t, rep, err)
	})
	t.Run("styles", func(t *testing.T) { survive(t, bomb("styles/document.cdss", nil, 1<<30)) })
	t.Run("list", func(t *testing.T) { survive(t, bomb("content/dataFileList.dat", nil, 1<<30)) })
	t.Run("palette", func(t *testing.T) { survive(t, bomb("color/docPalette.xml", nil, 1<<30)) })
}

// Many records that all point to the same data would become much more than the file holds.
func TestSharedData(t *testing.T) {
	const points = 100_000
	nodes := make([]Node, points)
	for i := range nodes {
		nodes[i] = NewNode(float64(i%7)/7, float64(i%5)/5, 0x40)
	}
	nodes[0].Type = 0
	loda := Loda(3, Curve(nodes...), cutArg)[8:]
	ref := List("obj ", List("lgob", Ref("loda", 0, 0, len(loda))))
	var objs [][]byte
	for range 3000 {
		objs = append(objs, ref)
	}
	_, rep, err := survive(t, Zip(map[string][]byte{
		"content/root.dat":         Root(2510, Doc(8, 6, nil, nil), Page(false, "", Layer(0, "L", 0, objs...))),
		"content/dataFileList.dat": []byte("page1.dat\n"), "content/data/page1.dat": loda}))
	if err == nil && len(rep.Notes) == 0 {
		t.Error("no note")
	}
}

func TestLongTexts(t *testing.T) {
	head := Put(1, make([]byte, 37), 1, 7, make([]byte, 60), 1, make([]byte, 6))
	for _, n := range []int{1 << 20, 30_000_000} { // empty runs of 6 bytes each
		txsm := Put(head, 2, "{}", n, make([]byte, 6*n), 0, 0, byte(0), 0)
		survive(t, pageOf(Obj(4, At(0, 0), []Arg{cutArg}, Rec("txsm", txsm))))
	}
}

func TestPolygonCounts(t *testing.T) {
	nodes := make([]Node, 60_000)
	for i := range nodes {
		nodes[i] = NewNode(float64(i%7)/7, 1, 0x40)
	}
	nodes[0].Type = 0
	repeat := NewArg(0x2af8, Put(5000, 1, 1, 0, 1.0, 1.0, 0, 0))
	_, rep, err := survive(t, pageOf(Obj(0x14, At(0, 0), []Arg{Curve(nodes...), repeat, cutArg})))
	if err == nil && len(rep.Notes) == 0 {
		t.Error("no note")
	}
}
