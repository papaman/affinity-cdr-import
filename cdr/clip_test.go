// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"

	"cdr2affinity/fonts"
	"cdr2affinity/pdf"
	"cdr2affinity/scene"
)

// These files are made up after public descriptions of the format. They prove what the reader does
// with such records, not that CorelDRAW writes them like this.

func cName(s string) arg   { return arg{0x3e8, append(wide(s), 0, 0)} }
func cFill(id int) arg     { return arg{0x14, put(id)} }
func cLine(id int) arg     { return arg{0x0a, put(id)} }
func cHolds(id uint32) arg { return arg{0x1f45, put(id)} }

func cAt(x, y float64) [6]float64 { return [6]float64{1, 0, x * inch, 0, 1, y * inch} }

func cSize(w, h float64) arg {
	return arg{0x1e, put(w*inch, h*inch, 1.0, 1.0, byte(0), make([]byte, 7), make([]byte, 96))}
}

func cRect(name string, x, y, w, h float64, more ...arg) []byte {
	return objRec(1, cAt(x, y), append([]arg{cSize(w, h), cName(name)}, more...)...)
}

func cEllipse(name string, x, y, w, h float64, more ...arg) []byte {
	g := arg{0x1e, put(int(w*inch), int(h*inch), 0, 0, 0)}
	return objRec(2, cAt(x, y), append([]arg{g, cName(name)}, more...)...)
}

// cCurve joins points; a part ends where the next one starts, and closed parts end with flag 8.
func cCurve(name string, closed bool, parts [][]scene.Point, more ...arg) []byte {
	var pts []int32
	var types []byte
	for _, p := range parts {
		for i, q := range p {
			t := byte(0x40)
			if i == 0 {
				t = 0
			}
			if closed && (i == 0 || i == len(p)-1) {
				t |= 8
			}
			pts = append(pts, int32(q.X*inch), int32(q.Y*inch))
			types = append(types, t)
		}
	}
	return objRec(3, cAt(0, 0), append([]arg{{0x1e, put(len(types), pts, types)}, cName(name)}, more...)...)
}

func cGroup(name string, spnd uint32, more ...[]byte) []byte {
	return cGroupArgs(name, spnd, nil, more...)
}

func cGroupArgs(name string, spnd uint32, args []arg, more ...[]byte) []byte {
	parts := [][]byte{list("lgob", lodaRec(0, append(args, cName(name))...))}
	if spnd != 0 {
		parts = append([][]byte{inline("spnd", spnd)}, parts...)
	}
	return list("grp ", append(parts, more...)...)
}

func cLayer(name string, more ...[]byte) []byte {
	return list("layr", append([][]byte{list("lgob", lodaRec(0, cName(name)))}, more...)...)
}

// withParts adds records to an object.
func withParts(obj []byte, more ...[]byte) []byte {
	return list("obj ", append([][]byte{obj[12:]}, more...)...)
}

func cPicture(name string, x, y float64, more ...arg) []byte {
	g := arg{0x1e, put(0, 0, inch, inch, make([]byte, 32), 5, make([]byte, 20), 0)}
	return objRec(5, cAt(x, y), append([]arg{g, cName(name)}, more...)...)
}

func cText(name string, x, y float64, more ...arg) []byte {
	tx := rec("txsm", buildTxsm(true, false, []txPara{{json: baseStyle, runs: []txRun{{text: "Hello"}}}}, nil))
	return withParts(objRec(4, cAt(x, y), append([]arg{cName(name)}, more...)...), tx)
}

// Fills: 1 magenta, 2 yellow, 3 cyan. Outlines: 1 CutContour of 0.1 inch, 2 the same behind the fill.
func clipDoc(pages ...[]byte) []byte {
	pix := make([]byte, 16*16)
	for i := range pix {
		pix[i] = byte(i)
	}
	pix = append(pix, pix...)
	bmp := put(5, make([]byte, 50), 1, 1, 8, 21, 1, 24, 24, 21*24, make([]byte, 32), pix[:21*24])
	doc := list("doc ", rec("mcfg", put(make([]byte, 12), 4*inch, 4*inch)),
		list("fnt ", fildRec(1, 1, plainColor(2, 0x00006400)), fildRec(2, 1, plainColor(2, 0x00640000)), fildRec(3, 1, plainColor(2, 0x00000064))),
		outlRec(1, 2, 25400, nil, spotList("CutContour", 100, 0x00006400)),
		outlRec(2, 2|0x10, 25400, nil, spotList("CutContour", 100, 0x00006400)),
		rec("bmp ", bmp))
	return root(2510, append([][]byte{doc}, pages...)...)
}

func cPage(layers ...[]byte) []byte { return list("page", list("gobj", layers...)) }

// treeOf writes the objects of a page as text: name(children), with [clip] before clipped groups,
// F for a fill and S for an outline.
func treeOf(ns []scene.Node) string {
	var out []string
	for _, n := range ns {
		s := ""
		switch x := n.(type) {
		case *scene.Group:
			if x.Clip != nil {
				s = "[clip]"
			}
			s += x.Name + "(" + treeOf(x.Children) + ")"
		case *scene.Path:
			s = x.Name + ":"
			if x.Fill != nil {
				s += "F"
			}
			if x.Stroke != nil {
				s += "S"
			}
		case *scene.Image:
			s = x.Name + ":I"
		case *scene.Text:
			s = x.Name + ":T"
		default:
			s = fmt.Sprintf("%T", n)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func layersOf(d *scene.Document) string {
	var out []string
	for _, p := range d.Pages {
		for _, l := range p.Layers {
			out = append(out, l.Name+"{"+treeOf(l.Children)+"}")
		}
	}
	return strings.Join(out, " ")
}

func TestPowerClips(t *testing.T) {
	art := func(name string) []byte { return cRect(name, 0.5, 0, 1, 1, cFill(3)) }
	frame := func(name string, id uint32, more ...arg) []byte {
		return cRect(name, 0, 0, 1, 1, append(more, cHolds(id))...)
	}
	in := func(id uint32, more ...[]byte) []byte { return cGroup("in", id, more...) }
	square := func(x, y, s float64) []scene.Point {
		return []scene.Point{{X: x, Y: y}, {X: x + s, Y: y}, {X: x + s, Y: y + s}, {X: x, Y: y + s}, {X: x, Y: y}}
	}
	one := func(more ...[]byte) []byte { return cPage(cLayer("L", more...)) }
	for _, c := range []struct {
		name  string
		pages [][]byte
		want  string
		notes []string
	}{
		{"fill, contents, outline", [][]byte{one(frame("f", 9, cFill(1), cLine(1)), in(9, art("a")))},
			"L{f(f:F [clip]in(a:F) f:S)}", []string{noteClip}},
		{"outline behind the fill", [][]byte{one(frame("f", 9, cFill(1), cLine(2)), in(9, art("a")))},
			"L{f(f:S f:F [clip]in(a:F))}", []string{noteClip}},
		{"contents stored before the frame", [][]byte{one(in(9, art("a")), cRect("x", 0, 0, 1, 1, cFill(1)), frame("f", 9))},
			"L{[clip]f(a:F) x:F}", []string{noteClip}},
		{"contents inside the frame's own list", [][]byte{one(withParts(frame("f", 9), in(9, art("a"))))},
			"L{[clip]f(a:F)}", []string{noteClip}},
		{"contents in another layer", [][]byte{cPage(cLayer("L", frame("f", 9)), cLayer("M", in(9, art("a")), cRect("x", 0, 0, 1, 1, cFill(1))))},
			"M{x:F} L{[clip]f(a:F)}", []string{noteClip}},
		{"contents on the desktop", [][]byte{cPage(cLayer("L", frame("f", 9)), list("layr", list("lgob", lodaRec(17)), in(9, art("a"))))},
			"L{[clip]f(a:F)}", []string{noteClip}},
		{"contents on another page", [][]byte{one(in(9, art("a"))), one(frame("f", 9))},
			"L{} L{[clip]f(a:F)}", []string{noteClip}},
		{"contents outside of all pages", [][]byte{list("misc", in(9, art("a"))), one(frame("f", 9))},
			"L{[clip]f(a:F)}", []string{noteClip}},
		{"one object as contents", [][]byte{one(frame("f", 9), withParts(art("a"), inline("spnd", 9)))},
			"L{[clip]f(a:F)}", []string{noteClip}},
		{"group before text with the same number", [][]byte{one(frame("f", 9), withParts(cText("t", 2, 0), inline("spnd", 9)), in(9, art("a")))},
			"L{t:T [clip]f(a:F)}", []string{noteClip}},
		{"empty frame", [][]byte{one(cRect("f", 0, 0, 1, 1, cFill(1), cHolds(0)))}, "L{f:F}", nil},
		{"contents missing", [][]byte{one(frame("f", 9, cFill(1)))}, "L{f:F}", []string{noteClipMissing}},
		{"contents empty", [][]byte{one(frame("f", 9, cFill(1)), in(9))}, "L{f:F}", nil},
		{"nested", [][]byte{one(frame("f", 9, cLine(1)), in(9, cRect("g", 0.2, 0, 1, 1, cLine(1), cHolds(8)), art("b")), in(8, art("a")))},
			"L{f([clip]in(b:F g([clip]in(a:F) g:S)) f:S)}", []string{noteClip}},
		{"nested, contents inside contents", [][]byte{one(frame("f", 9), in(9, cRect("g", 0.2, 0, 1, 1, cHolds(8)), in(8, art("a"))))},
			"L{[clip]f([clip]g(a:F))}", []string{noteClip}},
		{"frame in a group", [][]byte{one(cGroup("G", 0, frame("f", 9), in(9, art("a")), cRect("x", 0, 0, 1, 1, cFill(1))))},
			"L{G(x:F [clip]f(a:F))}", []string{noteClip}},
		{"ellipse", [][]byte{one(cEllipse("f", 0, 0, 1, 1, cFill(1), cHolds(9)), in(9, art("a")))},
			"L{f(f:F [clip]in(a:F))}", []string{noteClip}},
		{"several parts", [][]byte{one(cCurve("f", true, [][]scene.Point{square(0, 0, 1), square(0.25, 0.25, 0.5)}, cFill(1), cLine(1), cHolds(9)), in(9, art("a")))},
			"L{f(f:F [clip]in(a:F) f:S)}", []string{noteClip}},
		{"open curve", [][]byte{one(cCurve("f", false, [][]scene.Point{{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}}}, cLine(1), cHolds(9)), in(9, art("a")))},
			"L{f:S in(a:F)}", []string{noteClipLoose}},
		{"picture as frame", [][]byte{one(cPicture("f", 0, 0, cLine(1), cHolds(9)), in(9, art("a")))},
			"L{f(f:I [clip]in(a:F) f:S)}", []string{noteClip}},
		{"text as frame", [][]byte{one(cText("f", 0, 0, cHolds(9)), in(9, art("a")))},
			"L{f:T in(a:F)}", []string{noteClipLoose}},
		{"group as frame", [][]byte{one(cGroupArgs("G", 0, []arg{cHolds(9)}, cRect("x", 0, 0, 1, 1, cFill(1))), in(9, art("a")))},
			"L{G(x:F in(a:F))}", []string{noteClipLoose}},
		{"damaged frame", [][]byte{one(objRec(1, cAt(0, 0), arg{0x1e, []byte{1}}, cHolds(9)), in(9, art("a")))},
			"L{in(a:F)}", []string{damagedObject, noteClipLoose}},
		{"frame that is not drawn", [][]byte{one(objRec(10, cAt(0, 0), cHolds(9)), in(9, art("a")))},
			"L{in(a:F)}", []string{"An embedded (OLE) object is not converted.", noteClipLoose}},
		{"frame on a guides layer", [][]byte{cPage(cLayer("L", in(9, art("a"))), list("layr", list("lgob", lodaRec(12)), frame("f", 9)))},
			"L{in(a:F)}", []string{noteClipLoose}},
		{"picture, text and cutting line as contents", [][]byte{one(frame("f", 9), in(9, cPicture("p", 0.5, 0), cText("t", 0.5, 0), cRect("c", 0.5, 0, 1, 1, cLine(1))))},
			"L{[clip]f(c:S t:T p:I)}", []string{noteClip}},
		{"contents outside of the frame", [][]byte{one(frame("f", 9, cLine(1)), in(9, cPicture("p", 3, 3)))},
			"L{in(p:I) f:S}", []string{noteClipOutside}},
		{"two frames, one fits", [][]byte{one(frame("f", 9, cLine(1)), in(9, art("a")), cRect("g", 5, 5, 1, 1, cLine(1), cHolds(9)))},
			"L{g:S f([clip]in(a:F) f:S)}", []string{noteClip}},
		{"two frames, both fit", [][]byte{one(frame("f", 9, cLine(1)), in(9, art("a")), frame("g", 9, cLine(1)))},
			"L{g([clip]in(a:F) g:S) f:S}", []string{noteClip, noteClipShared}},
		{"two frames, none fits", [][]byte{one(cRect("f", 5, 5, 1, 1, cLine(1), cHolds(9)), in(9, art("a")), cRect("g", 7, 5, 1, 1, cLine(1), cHolds(9)))},
			"L{g:S in(a:F) f:S}", []string{noteClipOutside}},
		{"two groups with one number", [][]byte{one(frame("f", 9), in(9, art("a")), cGroup("other", 9, art("b")))},
			"L{other(b:F) [clip]f(a:F)}", []string{noteClip, noteClipTwice}},
		{"contents hold their own frame", [][]byte{one(in(9, frame("f", 9, cLine(1)), art("a")))},
			"L{in(a:F f:S)}", []string{noteClipLoop, noteClipLoose}},
		{"cycle of two", [][]byte{one(in(9, frame("f", 8, cLine(1)), art("a")), in(8, frame("g", 9, cLine(1)), art("b")))},
			"L{in(a:F f([clip]in(b:F g:S) f:S))}", []string{noteClip, noteClipLoop, noteClipLoose}},
		{"frame refers to itself", [][]byte{one(withParts(frame("f", 9, cFill(1)), inline("spnd", 9)))},
			"L{(f:F)}", []string{noteClipLoop, noteClipLoose}},
	} {
		d, err := openBytes(t, clipDoc(c.pages...))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := layersOf(d); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		var notes []string
		for _, w := range d.Warnings {
			notes = append(notes, strings.SplitN(w, " (", 2)[0])
		}
		var want []string
		for _, w := range c.notes {
			want = append(want, strings.SplitN(w, " (", 2)[0])
		}
		slices.Sort(notes)
		slices.Sort(want)
		if !slices.Equal(notes, want) {
			t.Errorf("%s: notes %q", c.name, d.Warnings)
		}
	}
}

func TestPowerClipDetails(t *testing.T) {
	d, err := openBytes(t, clipDoc(cPage(cLayer("L",
		cRect("f", 0, 0, 1, 1, cFill(1), cLine(1), cHolds(9)),
		cGroupArgs("in", 9, []arg{{0x1f40, transparencyArg(0, 9, 2, 0, 0, 0)}}, cRect("a", 0.5, 0, 1, 1, cFill(3)))))))
	if err != nil {
		t.Fatal(err)
	}
	g := d.Pages[0].Layers[0].Children[0].(*scene.Group)
	in, line := g.Children[1].(*scene.Group), g.Children[2].(*scene.Path)
	if in.Blend != "Multiply" {
		t.Error("the merge mode of the contents is lost")
	}
	if b := bounds(in.Clip.Segs); !close2(b.x0, 144) || !close2(b.x1, 216) || !close2(b.y0, 144) || !close2(b.y1, 216) {
		t.Errorf("clip %+v", b)
	}
	// contents are placed on the page like all other objects
	if b := bounds(in.Children[0].(*scene.Path).Data.Segs); !close2(b.x0, 180) || !close2(b.x1, 252) {
		t.Errorf("contents %+v", b)
	}
	if s := line.Stroke; s.Color.SpotName != "CutContour" || !close2(s.Width, 7.2) || g.Clip != nil {
		t.Errorf("cutting line %+v", s)
	}
}

// A frame on a master layer is drawn on every page, with its contents.
func TestPowerClipMaster(t *testing.T) {
	guid := arg{0x9c72, []byte("0123456789abcdef")}
	layer := func(more ...[]byte) []byte {
		return list("layr", append([][]byte{inline("flgs", flagMaster), list("lgob", lodaRec(0, cName("M"), guid))}, more...)...)
	}
	master := func(more ...[]byte) []byte {
		return list("page", inline("flgs", flagMaster), list("gobj", layer(more...)))
	}
	f := cRect("f", 0, 0, 1, 1, cHolds(9))
	in := cGroup("in", 9, cRect("a", 0.5, 0, 1, 1, cFill(3)))
	d, err := openBytes(t, clipDoc(master(f, in), cPage(layer()), cPage(layer())))
	if err != nil {
		t.Fatal(err)
	}
	if got := layersOf(d); got != "M{[clip]f(a:F)} M{[clip]f(a:F)}" {
		t.Error(got)
	}
	// nothing crops these: they stay visible on both pages
	d, err = openBytes(t, clipDoc(master(in), cPage(layer()), cPage(layer()), list("misc", f)))
	if err != nil {
		t.Fatal(err)
	}
	if got := layersOf(d); got != "M{in(a:F)} M{in(a:F)}" {
		t.Error(got)
	}
}

// clipSheet is a page with one PowerClip of each kind. CDR_CLIP_PDF names a PDF to look at.
func clipSheet() []byte {
	return clipDoc(cPage(cLayer("L",
		cRect("f1", -1.8, 0.8, 1, 1, cFill(1), cLine(1), cHolds(1)), cGroup("", 1, cEllipse("", -1.3, 0.8, 1, 1, cFill(3))),
		cEllipse("f2", -0.5, 0.8, 1, 1, cFill(2), cLine(1), cHolds(2)), cGroup("", 2, cPicture("", 0, 0.8)),
		cPicture("f3", 0.8, 0.8, cLine(1), cHolds(3)), cGroup("", 3, cRect("", 1.3, 1.3, 1, 1, cFill(1))),
		cCurve("f4", true, [][]scene.Point{
			{{X: -1.8, Y: -1}, {X: -0.6, Y: -1}, {X: -0.6, Y: 0.2}, {X: -1.8, Y: 0.2}, {X: -1.8, Y: -1}},
			{{X: -1.5, Y: -0.7}, {X: -0.9, Y: -0.7}, {X: -0.9, Y: -0.1}, {X: -1.5, Y: -0.1}, {X: -1.5, Y: -0.7}}},
			cFill(2), cLine(1), cHolds(4)), cGroup("", 4, cRect("", -1.2, -1.3, 1, 2, cFill(3))),
		cRect("f5", 0, -0.8, 1.5, 1.2, cFill(2), cLine(2), cHolds(5)), cGroup("", 5,
			cEllipse("f6", 0.5, -1, 1.5, 1, cFill(1), cLine(1), cHolds(6))), cGroup("", 6, cRect("", 0.9, -0.7, 1, 0.5, cFill(3))),
		cText("t", 0, -1.7, cHolds(7)), cGroup("", 7, cRect("", 0.2, -1.5, 0.5, 0.3, cFill(3))))))
}

func TestPowerClipPDF(t *testing.T) {
	d, err := openBytes(t, clipSheet())
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := pdf.Write(&b, d, fonts.System()); err != nil {
		t.Fatal(err)
	}
	if p := os.Getenv("CDR_CLIP_PDF"); p != "" {
		if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Damage may lose objects, but must not stop the reader or make it repeat contents without end.
func TestPowerClipDamaged(t *testing.T) {
	good := clipSheet()
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 5000; i++ {
		b := slices.Clone(good)
		for k := r.Intn(4); k >= 0; k-- {
			b[r.Intn(len(b))] = byte(r.Intn(10))
		}
		newBuilder(&container{root: b}).run()
	}
	// a long chain of frames in contents: all artwork stays, cropped or not
	var parts [][]byte
	const n = 300
	for i := 1; i <= n; i++ {
		parts = append(parts, cGroup("", uint32(i), cRect("a", 0, 0, 1, 1, cFill(1)), cRect("f", 0, 0, 1, 1, cHolds(uint32(i+1)))))
	}
	parts = append(parts, cRect("f", 0, 0, 1, 1, cHolds(1)))
	d, err := openBytes(t, clipDoc(cPage(cLayer("L", parts...))))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(layersOf(d), "a:F"); got != n {
		t.Errorf("%d of %d objects", got, n)
	}
}
