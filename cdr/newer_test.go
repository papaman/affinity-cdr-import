// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	ct "cdr2affinity/internal/cdrtest"
	"cdr2affinity/scene"
)

// All files here are made up. They follow the layout of CorelDRAW 2024 with blocks added that a
// newer version could have; they are not copies of real files of 2025 or 2026.

const versionNote = "have not been tested with real drawings yet"

func openVersion(t *testing.T, rootDat []byte, notes ...string) *scene.Document {
	t.Helper()
	d, err := openBytes(t, rootDat)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(d.Warnings, "\n")
	if len(d.Warnings) == 0 || !strings.Contains(d.Warnings[0], versionNote) {
		t.Errorf("no note about the version: %q", all)
	}
	for _, n := range notes {
		if !strings.Contains(all, n) {
			t.Errorf("no note with %q in %q", n, all)
		}
	}
	if len(notes) == 0 && len(d.Warnings) > 1 {
		t.Errorf("needless notes %q", d.Warnings[1:])
	}
	return d
}

func TestSavedBy(t *testing.T) {
	for v, want := range map[uint32]string{
		1700: "CorelDRAW X7", 2430: "CorelDRAW 2023", 2500: "CorelDRAW 2024", 2510: "CorelDRAW 2024",
		2600: "CorelDRAW 2025", 2700: "CorelDRAW 2026", 2720: "CorelDRAW 2026", 2800: "CorelDRAW version 28",
	} {
		d, err := openBytes(t, sampleRoot(v))
		if err != nil {
			t.Fatal(err)
		}
		if d.Report.SavedBy != want {
			t.Errorf("%d: saved by %q, want %q", v, d.Report.SavedBy, want)
		}
		all := strings.Join(d.Warnings, "\n")
		if (v >= 2400 && v <= 2510) != (all == "") ||
			(v >= 2600 && v < 2800) != strings.Contains(all, versionNote) ||
			(v >= 2800) != strings.Contains(all, "newer CorelDRAW than this program knows") {
			t.Errorf("%d: notes %q", v, all)
		}
	}
}

func TestNewerPlain(t *testing.T) {
	want, err := openBytes(t, sampleRoot(2510))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []uint32{2600, 2700} {
		if d := openVersion(t, sampleRoot(v)); !reflect.DeepEqual(d.Pages, want.Pages) {
			t.Errorf("version %d gives another drawing", v)
		}
	}
}

func styleArg(js string) arg { return arg{0xc9, append(put(1, len(js)), js...)} }

func oneObject(version uint32, doc []byte, obj ...[]byte) []byte {
	layer := list("layr", append([][]byte{list("lgob", lodaRec(0))}, obj...)...)
	return root(version, list("doc ", rec("mcfg", put(make([]byte, 12), 4*inch, 2*inch)), doc), list("page", list("gobj", layer)))
}

var (
	unitAt   = [6]float64{1, 0, 0, 0, 1, 0}
	rectArg  = arg{0x1e, put(float64(inch), float64(inch/2), 1.0, 1.0, byte(0), make([]byte, 7), make([]byte, 96))}
	junk     = bytes.Repeat([]byte{0x5a, 1, 0}, 7)
	magenta  = plainColor(2, 0x00006400)
	cutColor = spotList("CutContour", 100, 0x00006400)
)

func firstPath(t *testing.T, d *scene.Document) *scene.Path {
	t.Helper()
	for _, n := range d.Pages[0].Layers[0].Children {
		if p, ok := n.(*scene.Path); ok {
			return p
		}
	}
	t.Fatal("no object")
	return nil
}

func checkCut(t *testing.T, p *scene.Path) {
	t.Helper()
	if p.Fill == nil || p.Fill.Color != cmyk(0, 1, 0, 0) {
		t.Errorf("fill %+v", p.Fill)
	}
	if p.Stroke == nil || p.Stroke.Color.SpotName != "CutContour" || !close2(p.Stroke.Width, .72) {
		t.Errorf("outline %+v", p.Stroke)
	}
	if b := bounds(p.Data.Segs); !close2(b.x0, 144) || !close2(b.y0, 72) || !close2(b.x1, 216) || !close2(b.y1, 108) {
		t.Errorf("box %+v", b)
	}
}

// Added blocks in front of, between and inside the known ones must not move anything.
func TestNewerBlocks(t *testing.T) {
	for v, tag := range map[uint32]uint32{2600: 0xa28, 2700: 0xa8c} {
		add := block(tag, junk)
		line := outlRec(2, 2, 2540, nil, cutColor)[8:]
		line1 := func(front, in []byte) []byte {
			d := put(uint16(2), uint16(1), uint16(2), 2540, uint16(100), 0, make([]byte, 100))
			return bytes.Join([][]byte{front, put(2), in, block(0x0b, make([]byte, 16)), in,
				block(1, append(bytes.Clone(in), d...)), in, block(2, append(bytes.Clone(in), cutColor...)), in}, nil)
		}
		for name, c := range map[string][2][]byte{
			"fill blocks": {bytes.Join([][]byte{put(1), block(0x960, make([]byte, 16)), add,
				block(block1300, bytes.Join([][]byte{put(uint16(1)), add, block(block1300, append(bytes.Clone(add), magenta...)), add}, nil)), add}, nil), line},
			"fill, block before the id": {bytes.Join([][]byte{add, fildRec(1, 1, magenta)[8:]}, nil), line},
			"outline blocks":            {fildRec(1, 1, magenta)[8:], line1(nil, add)},
			"outline, before the id":    {fildRec(1, 1, magenta)[8:], line1(add, nil)},
		} {
			t.Run(name, func(t *testing.T) {
				doc := append(rec("fild", c[0]), rec("outl", c[1])...)
				d := openVersion(t, oneObject(v, doc, objRec(1, unitAt, rectArg, arg{0x14, put(1)}, arg{0x0a, put(2)})), "0xa")
				checkCut(t, firstPath(t, d))
			})
		}
		t.Run("object blocks", func(t *testing.T) {
			front := func(b []byte) []byte { return append(bytes.Clone(add), b...) }
			js := `{"fill":{"type":"1","primaryColor":"CMYK,USER,0,100,0,0","new":{"a":["1"]}},"outline":{"width":"2540","newer":"1"},"other":[1,2]}`
			lo := lodaRec(1, arg{0x9ca0, junk}, arg{0x1e, front(rectArg.d)}, arg{0x14, front(put(1))}, arg{0x0a, front(put(2))},
				arg{0x3e8, append(wide("name"), 0, 0)}, arg{0xc9, front(styleArg(js).d)})[8:]
			tr := put(0, 1, 12, 16, add, 1740, 56, uint16(8), make([]byte, 6), unitAt)
			obj := list("obj ", rec("newc", junk), list("lgob", rec("loda", append(bytes.Clone(lo), add...)), list("trfl", rec("trfd", tr))))
			doc := append(fildRec(1, 1, magenta), rec("outl", line)...)
			d := openVersion(t, oneObject(v, doc, obj), "0x9ca0", `"newc"`)
			p := firstPath(t, d)
			checkCut(t, p)
			if p.Name != "name" {
				t.Errorf("name %q", p.Name)
			}
		})
	}
}

// When a record itself has moved, the style JSON of the object is used.
func TestNewerJSONWins(t *testing.T) {
	js := `{"fill":{"type":"1","primaryColor":"CMYK,USER,0,100,0,0"},"outline":{"width":"2540","color":"SPOT,USER,1,100,0,~,CutContour : 0 100 0 0,1,CMYK,USER,0,100,0,0,100,0,~,0,CutContour"}}`
	for name, doc := range map[string][]byte{
		"other values": append(fildRec(1, 1, plainColor(2, 0xff000000)), outlRec(2, 0x41, 9, nil, magenta)...),
		"longer outline": append(fildRec(1, 1, magenta), rec("outl", bytes.Join([][]byte{put(2), block(2, cutColor),
			block(1, append(put(uint16(1)), outlRec(2, 2, 2540, nil, cutColor)[32:162]...))}, nil))...),
		"only new tags": append(rec("fild", append(put(1), block(0xa28, put(uint16(1), junk))...)),
			rec("outl", append(put(2), block(0xa28, junk)...))...),
		"moved by 4 bytes": append(rec("fild", append(put(1, 7), fildRec(1, 1, magenta)[12:]...)),
			rec("outl", append(put(2, 7), outlRec(2, 2, 2540, nil, cutColor)[12:]...))...),
	} {
		t.Run(name, func(t *testing.T) {
			obj := objRec(1, unitAt, rectArg, arg{0x14, put(1)}, arg{0x0a, put(2)}, styleArg(js))
			d, err := openBytes(t, oneObject(2600, doc, obj))
			if err != nil {
				t.Fatal(err)
			}
			checkCut(t, firstPath(t, d))
			if name == "other values" && !strings.Contains(strings.Join(d.Warnings, ""), "fills, outlines") {
				t.Errorf("notes %q", d.Warnings)
			}
		})
	}
	// version 2024 keeps believing the record
	d, err := openBytes(t, oneObject(2510, fildRec(1, 1, plainColor(2, 0x64000000)), objRec(1, unitAt, rectArg, arg{0x14, put(1)}, styleArg(js))))
	if err != nil || firstPath(t, d).Fill.Color != black {
		t.Errorf("2024: %v", err)
	}
}

// A record that is read well is kept, whatever the style JSON tells. want is a part of the note,
// "" when there must be none.
func TestNewerRecordWins(t *testing.T) {
	const cutText = `"SPOT,USER,1,100,0,~,CutContour : 0 100 0 0,1,CMYK,USER,0,100,0,0,100,0,~,0,CutContour"`
	cyan := plainColor(2, 100)
	grad := bytes.Join([][]byte{put(byte(1), make([]byte, 17), int16(0), 0, 0, 0, uint16(256), 0, byte(50), byte(0), uint16(2)),
		cyan, put(uint16(0)), magenta, put(uint16(100))}, nil)
	pat := put(77, 25400, 25400, 0, uint16(0), byte(0), byte(0))
	line := func(typ uint16, width int, color []byte) []byte { return outlRec(2, typ, width, nil, color) }
	magentaFill := `{"fill":{"type":"1","primaryColor":"CMYK,USER,0,100,0,0"}}`
	turned := [6]float64{.6, -.8, inch, .8, .6, 0}
	for name, c := range map[string]struct {
		fill, line []byte
		js, want   string
	}{
		"same":                 {fildRec(1, 1, magenta), line(2, 2540, cutColor), `{"fill":{"type":"1","primaryColor":"CMYK,USER,0,100,0,0"},"outline":{"width":"2540","color":` + cutText + `}}`, ""},
		"no JSON":              {fildRec(1, 1, magenta), line(2, 2540, cutColor), ``, ""},
		"damaged JSON":         {fildRec(1, 1, magenta), line(2, 2540, cutColor), `{"fill":{"type":"1"`, ""},
		"JSON without colours": {fildRec(1, 1, magenta), line(2, 2540, cutColor), `{"fill":{"type":"1"},"outline":{"width":"2540"}}`, ""},
		"only a colour":        {fildRec(1, 1, magenta), line(2, 2540, cutColor), `{"fill":{"primaryColor":"CMYK,USER,0,0,0,100"},"outline":{"color":"CMYK,USER,0,0,0,100"}}`, ""},
		"scaled outline":       {fildRec(1, 1, magenta), line(0x22, 2540, cutColor), `{"outline":{"width":"2700","scaleWithObject":"1","color":` + cutText + `}}`, ""},
		"width 0":              {fildRec(1, 1, magenta), line(2, 0, cutColor), `{"outline":{"width":"0","color":` + cutText + `}}`, ""},
		"no outline":           {fildRec(1, 1, magenta), line(1, 2540, cutColor), `{"outline":{"width":"0","color":` + cutText + `}}`, ""},
		"gradient":             {fildRec(1, 2, grad), nil, `{"fill":{"type":"2","primaryColor":"CMYK,USER,100,0,0,0","secondaryColor":"CMYK,USER,0,100,0,0"}}`, ""},
		"gradient, other end":  {fildRec(1, 2, grad), nil, `{"fill":{"type":"2","primaryColor":"CMYK,USER,0,100,0,0","secondaryColor":"CMYK,USER,100,0,0,0"}}`, ""},
		"pattern":              {fildRec(1, 7, append(bytes.Clone(pat), append(append(bytes.Clone(cyan), 0, 0, 0, 0, 0), magenta...)...)), nil, `{"fill":{"type":"7"}}`, ""},
		"Lab":                  {fildRec(1, 1, plainColor(0x0c, 0x00f00a80)), nil, `{"fill":{"type":"1","primaryColor":"LAB,USER,128,10,240"}}`, ""},

		"other fill":             {fildRec(1, 1, cyan), nil, magentaFill, "fills"},
		"no fill":                {rec("fild", put(1, block(block1300, put(uint16(0))))), nil, magentaFill, "fills"},
		"gradient, now plain":    {fildRec(1, 2, grad), nil, magentaFill, "fills"},
		"other tint":             {fildRec(1, 1, spotList("White", 50, 100)), nil, `{"fill":{"type":"1","primaryColor":"SPOT,USER,1,100,0,~,White,1,CMYK,USER,100,0,0,0,100,0,~,0,White"}}`, "fills"},
		"spot, now plain":        {fildRec(1, 1, spotList("White", 50, 100)), nil, magentaFill, "fills"},
		"cut line, other name":   {nil, line(2, 2540, cutColor), `{"outline":{"width":"2540","color":"SPOT,USER,1,100,0,~,Long name,1,CMYK,USER,0,100,0,0,100,0"}}`, "outlines"},
		"cut line, now off":      {nil, line(2, 2540, cutColor), `{"outline":{"width":"0"}}`, "outlines"},
		"dashes, other colour":   {nil, outlRec(2, 4, 2540, []uint16{3, 2}, cyan), `{"outline":{"width":"2540","color":"CMYK,USER,0,100,0,0"}}`, "outlines"},
		"dashes, 20 times wider": {nil, outlRec(2, 4, 50800, []uint16{3, 2}, cyan), `{"outline":{"width":"2540","color":"CMYK,USER,100,0,0,0"}}`, "outlines"},
	} {
		t.Run(name, func(t *testing.T) {
			args := []arg{rectArg, {0x14, put(1)}, {0x0a, put(2)}}
			if c.js != "" {
				args = append(args, styleArg(c.js))
			}
			doc := append(bytes.Clone(c.fill), c.line...)
			want, err := openBytes(t, oneObject(2510, doc, objRec(1, turned, args...)))
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range []uint32{2600, 2700} {
				d, err := openBytes(t, oneObject(v, doc, objRec(1, turned, args...)))
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(d.Pages, want.Pages) {
					t.Errorf("%d: another drawing", v)
				}
				notes := strings.Join(d.Warnings[1:], " ")
				if checks := strings.Contains(notes, "may be wrong"); checks != (c.want != "") || !strings.Contains(notes, c.want) || strings.Contains(notes, "does not know") {
					t.Errorf("%d: notes %q", v, notes)
				}
			}
		})
	}
}

// When only the JSON names the cut colour, the line gets it and keeps its dashes.
func TestNewerCutName(t *testing.T) {
	js := `{"outline":{"width":"2540","color":"SPOT,USER,1,100,0,~,CutContour,1,CMYK,USER,0,100,0,0,100,0,~,0,CutContour"}}`
	d := openVersion(t, oneObject(2600, outlRec(2, 4, 2540, []uint16{3, 2}, magenta), objRec(1, unitAt, rectArg, arg{0x0a, put(2)}, styleArg(js))), "outlines")
	if s := firstPath(t, d).Stroke; s == nil || s.Color.SpotName != "CutContour" || len(s.Dash) != 2 {
		t.Errorf("outline %+v", s)
	}
}

// The drawing of the other tests, with streams and without, is the same in all versions.
func TestNewerDrawing(t *testing.T) {
	read := func(v uint32, streams bool) *scene.Document {
		d, err := Open(writeCDR(t, ct.Files(v, streams)))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, streams := range []bool{false, true} {
		want := read(2510, streams)
		for _, v := range []uint32{2600, 2700} {
			d := read(v, streams)
			if !reflect.DeepEqual(d.Pages, want.Pages) {
				t.Errorf("%d, streams %v: another drawing", v, streams)
			}
			if s := strings.Join(d.Warnings, " "); strings.Contains(s, "may be wrong") {
				t.Errorf("%d, streams %v: notes %q", v, streams, s)
			}
		}
	}
}

func TestNewerEmptyText(t *testing.T) {
	for _, artistic := range []bool{true, false} {
		for name, paras := range map[string][]txPara{"no paragraph": nil, "no letters": {{json: baseStyle, runs: []txRun{{}}}}} {
			w := newBuilder(&container{})
			w.version = 2600
			b := buildTxsm(artistic, false, paras, nil)
			got, err := w.readText(b)
			if want, err2 := parseText(b); err != nil || err2 != nil || !reflect.DeepEqual(got, want) || w.newer.report() != "" {
				t.Errorf("%v %s: %v %v %q", artistic, name, err, err2, w.newer.report())
			}
		}
	}
}

func TestNewerShapeBox(t *testing.T) {
	obj := func(w int) []byte {
		return list("obj ", rec("obbx", put(0, 0, w, inch/2, 0, 0, 0, 0)), list("lgob", lodaRec(1, rectArg), list("trfl", trfdRec(unitAt))))
	}
	openVersion(t, oneObject(2600, nil, obj(inch)))
	openVersion(t, oneObject(2600, nil, obj(3*inch)), "shapes")
	openVersion(t, oneObject(2600, nil, list("obj ", rec("obbx", make([]byte, 16)), list("lgob", lodaRec(1, rectArg)))))
}

func TestNewerPageSize(t *testing.T) {
	size := put(2100, 16, 0, 4*inch, 2*inch, 0)
	d := openVersion(t, root(2700, list("doc ", rec("mcfg", append(block(0xa8c, junk), size...))),
		list("page", list("gobj", list("layr", list("lgob", lodaRec(0)))))), "page setup 0xa8c")
	if !close2(d.Pages[0].Width, 288) || !close2(d.Pages[0].Height, 144) {
		t.Errorf("page %v x %v", d.Pages[0].Width, d.Pages[0].Height)
	}
}

// A page setup that only has the new version in front is the usual one.
func TestNewerPageTag(t *testing.T) {
	d := openVersion(t, root(2600, list("doc ", rec("mcfg", put(2600, 7936, 0, 4*inch, 2*inch, make([]byte, 7924)))),
		list("page", list("gobj", list("layr", list("lgob", lodaRec(0)))))))
	if !close2(d.Pages[0].Width, 288) || !close2(d.Pages[0].Height, 144) {
		t.Errorf("page %v x %v", d.Pages[0].Width, d.Pages[0].Height)
	}
}

func TestNewerStyleSheet(t *testing.T) {
	sheet := parseStyleSheet([]byte(`{"version":27,"extra":[1],"style":{"odd":"text","Cut":{"new":{"x":[{}]},"fill":{"type":"1","primaryColor":"CMYK,USER,0,100,0,0"},"outline":"none"}}}`))
	if s := sheet["Cut"]; s == nil || s.Fill.Type != "1" {
		t.Errorf("style sheet %+v", sheet)
	}
}

func textOf(t *textBody) (s []string) {
	for _, p := range t.Paras {
		line := ""
		for _, r := range p.Runs {
			line += r.Text
		}
		s = append(s, line)
	}
	return s
}

func TestNewerText(t *testing.T) {
	run := `{"character":{"latin":{"size":"127000"}}}`
	paras := []txPara{{json: baseStyle, runs: []txRun{{text: "Δοκιμή ab"}, {json: run, text: "Σ1"}}}, {json: baseStyle, runs: []txRun{{text: "two"}}}}
	insert := func(b []byte, at int, x []byte) []byte {
		return bytes.Join([][]byte{b[:at], x, b[at:]}, nil)
	}
	for _, artistic := range []bool{true, false} {
		good := buildTxsm(artistic, false, paras, nil)
		style := bytes.Index(good, []byte(`{"character"`))
		runs := style + len(baseStyle)
		table := bytes.Index(good, []byte(run)) + len(run)
		tail := len(good) - 4
		for name, at := range map[string]int{"none": 0, "header": 30, "before the frames": 41, "frame": 60, "after the frames": style - 14 + b2i(!artistic),
			"paragraph": style - 5, "before the runs": runs, "before a run style": table - len(run) - 4, "before the letters": table, "end": tail} {
			for _, x := range [][]byte{block(0xa28, junk), make([]byte, 12), {1, 0, 0, 0}} {
				b := good
				if name != "none" {
					b = insert(good, at, x)
				}
				w := newBuilder(&container{})
				w.version = 2600
				got, err := w.readText(b)
				if err != nil {
					t.Errorf("%v %s %x: %v", artistic, name, x[:4], err)
					continue
				}
				if g := strings.Join(textOf(got), "|"); g != "Δοκιμή abΣ1|two" || got.Paras[0].Runs[1].Style.Latin.Size != 36 {
					t.Errorf("%v %s %x: %q", artistic, name, x[:4], g)
				}
				if name == "none" && w.newer.report() != "" {
					t.Errorf("needless note %q", w.newer.report())
				}
				if name == "before the letters" && w.newer.report() == "" {
					t.Errorf("no note")
				}
			}
		}
	}
	// a block in front of everything, in a whole file
	obj := list("obj ", list("lgob", lodaRec(4), list("trfl", trfdRec(unitAt))), rec("txsm", append(block(0xa28, junk), buildTxsm(true, false, paras, nil)...)))
	d := openVersion(t, oneObject(2700, nil, obj), "text 0xa28")
	if n := len(d.Pages[0].Layers[0].Children); n != 1 {
		t.Errorf("%d objects", n)
	}
}

func TestNewerPicture(t *testing.T) {
	pix := []byte{1, 2, 3, 0}
	b := append(append(make([]byte, 36), "RI"...), put(make([]byte, 12), 1, 1, 1, 1, 1, 24, 4, 4, make([]byte, 32), pix)...)
	for _, x := range [][]byte{b, append(block(0xa28, junk), b...)} {
		img := &scene.ImageData{}
		if _, _, err := decodeBitmap(x, img); err != nil || !bytes.Equal(img.Pix, []byte{3, 2, 1}) {
			t.Errorf("picture %v %v", img.Pix, err)
		}
	}
}

func TestNewerRedirect(t *testing.T) {
	p := writeCDR(t, map[string][]byte{"content/root.dat": sampleRoot(2600), "content/dataFileList.dat": []byte("d.dat\n"), "content/data/d.dat": []byte("0123456789")})
	c, err := openContainer(p)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	long := chunk{body: put(0, 3, 2, 0, 0, 0)}
	if b, _ := c.data(long); len(b) != 24 {
		t.Error("2024: a record of 24 bytes is no redirect")
	}
	c.newer = true
	if b, err := c.data(long); err != nil || string(b) != "234" {
		t.Errorf("long redirect: %q %v", b, err)
	}
}

func TestNewerDamaged(t *testing.T) {
	good := sampleRoot(2600)
	r := rand.New(rand.NewSource(3))
	try := func(b []byte) { newBuilder(&container{root: b}).run() }
	for i := 0; i < len(good); i += 3 {
		try(good[:i])
	}
	for i := 0; i < 5000; i++ {
		b := bytes.Clone(good)
		p := 20 + r.Intn(len(b)-28)
		if i%2 == 0 {
			binary.LittleEndian.PutUint32(b[p:], 0xa28)
			b[p+4], b[p+5], b[p+6], b[p+7] = byte(r.Intn(40)), 0, 0, 0
		} else {
			b[p] = byte(r.Intn(256))
		}
		try(b)
	}
	text := buildTxsm(true, false, []txPara{{json: baseStyle, runs: []txRun{{text: "ab\rΔ"}, {json: baseStyle, text: "c"}}}}, nil)
	w := newBuilder(&container{})
	w.version = 2600
	for i := range text {
		w.readText(text[:i])
	}
	for i := 0; i < 2000; i++ {
		b := bytes.Clone(text)
		b[r.Intn(len(b))] = byte(r.Intn(256))
		w.readText(b)
	}
}

// TestSamplesAsNewer reads the private drawings of 2024 as if they were of 2025. The stricter
// checks for newer files must not find anything, and the drawing must be the same.
func TestSamplesAsNewer(t *testing.T) {
	dir := os.Getenv("CDR_SAMPLES")
	if dir == "" {
		t.Skip("CDR_SAMPLES is not set")
	}
	for _, f := range []string{"a.cdr", "b.cdr"} {
		read := func(version uint16) *scene.Document {
			c, err := openContainer(filepath.Join(dir, f))
			if err != nil {
				t.Skip("sample files are missing")
			}
			defer c.close()
			i := bytes.Index(c.root, []byte("vrsn"))
			binary.LittleEndian.PutUint16(c.root[i+16:], version)
			b := newBuilder(c)
			if err := b.run(); err != nil {
				t.Fatal(err)
			}
			return b.doc
		}
		a := read(2510)
		for _, v := range []uint16{2600, 2700} {
			b := read(v)
			if len(b.Warnings) != 1 || !strings.Contains(b.Warnings[0], versionNote) {
				t.Errorf("%s: %d notes", f, len(b.Warnings))
				for _, w := range b.Warnings {
					if strings.Contains(w, "newer CorelDRAW") {
						t.Log(w)
					}
				}
			}
			if !reflect.DeepEqual(a.Pages, b.Pages) {
				t.Errorf("%s: the drawing is not the same", f)
			}
		}
	}
}
