// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"math"
	"strings"
	"testing"

	ct "cdr2affinity/internal/cdrtest"
	"cdr2affinity/scene"
)

func openParts(t *testing.T, fills, lines [][]byte, extra map[string][]byte, pages ...[]byte) *scene.Document {
	t.Helper()
	files := map[string][]byte{"content/root.dat": ct.Root(2510, append([][]byte{ct.Doc(8, 6, fills, lines)}, pages...)...)}
	for n, d := range extra {
		files[n] = d
	}
	d, err := Open(writeCDR(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func onePage(objs ...[]byte) []byte { return ct.Page(false, "", ct.Layer(0, "L", 0, objs...)) }

func strokeOf(t *testing.T, d *scene.Document, i int) scene.Stroke {
	t.Helper()
	l := d.Pages[0].Layers[0].Children
	if i >= len(l) {
		t.Fatalf("object %d of %d is missing", i, len(l))
	}
	s := l[len(l)-1-i].(*scene.Path).Stroke // in the order of the file
	if s == nil {
		t.Fatalf("object %d has no outline", i)
	}
	return *s
}

func noted(t *testing.T, d *scene.Document, text string) {
	t.Helper()
	if !strings.Contains(strings.Join(d.Warnings, "\n"), text) {
		t.Errorf("no note %q: %q", text, d.Warnings)
	}
}

var unitBox = ct.Rectangle(1, 1)

// Two objects with the same JSON text and different style names must not share a style.
func TestSameTextOtherStyle(t *testing.T) {
	sheet := `{"style":{"Print":{"outline":{"width":"0"}},"Cut":{"outline":{"width":"882","color":"SPOT,USER,1,100,0,~,CutContour,1,CMYK255,USER,0,255,0,0,100,0,~,0,CutContour"}}}}`
	js := ct.JSON(`{"fill":{"type":"0"}}`)
	d := openParts(t, nil, nil, map[string][]byte{"styles/document.cdss": []byte(sheet)}, onePage(
		ct.Obj(1, ct.At(0, 0), []ct.Arg{unitBox, ct.StyleName("Print"), js}),
		ct.Obj(1, ct.At(1, 0), []ct.Arg{unitBox, ct.StyleName("Cut"), js})))
	l := d.Pages[0].Layers[0].Children
	if len(l) != 2 || l[1].(*scene.Path).Stroke != nil {
		t.Fatalf("first object %+v", l)
	}
	if s := strokeOf(t, d, 1); s.Color.SpotName != "CutContour" {
		t.Errorf("cut line %+v", s)
	}
}

func TestInheritedGradient(t *testing.T) {
	a := &jsonStyle{}
	a.inherit(parseStyleSheet([]byte(`{"style":{"G":{"fill":{"type":"2","primaryColor":"RGB255,USER,255,0,0,100","secondaryColor":"RGB255,USER,0,0,0,100",
		"primaryAlpha":"51","xScale":"2","intermediateColors":[{"x":1}]}}}}`))["G"])
	f := a.Fill.style()
	if !f.bad || len(f.grad.stops) != 2 || !close2(f.grad.stops[0].alpha, .2) || !f.grad.hasM {
		t.Errorf("gradient %+v", f)
	}
}

func TestOutlineColours(t *testing.T) {
	noAlt := append(ct.TLV(1, ct.Put(uint16(modelSpot), uint16(0), 0, uint32(100<<16|9))), ct.TLV(0x0c, ct.Put(10, ct.Wide("CutContour")))...)
	noAlt = append(noAlt, ct.TLV(0, nil)...)
	unreadable := ct.TLV(0, nil)
	js := ct.JSON(`{"outline":{"width":"882","color":"SPOT,USER,1,100,0,~,CutContour2,1,CMYK255,USER,0,255,0,0,100,0,~,0,CutContour2"}}`)
	d := openParts(t, nil, [][]byte{ct.Outline(1, 2, 1, nil, noAlt), ct.Outline(2, 2, 1, nil, unreadable)}, nil, onePage(
		ct.Obj(1, ct.At(0, 0), []ct.Arg{unitBox, ct.OutlineID(1)}),
		ct.Obj(1, ct.At(0, 0), []ct.Arg{unitBox, ct.OutlineID(2), js}),
		ct.Obj(1, ct.At(0, 0), []ct.Arg{unitBox, ct.OutlineID(2)}),
		ct.Obj(1, ct.At(0, 0), []ct.Arg{unitBox, ct.OutlineID(3), ct.FillID(3)})))
	if c := strokeOf(t, d, 0).Color; c.Kind != scene.Spot || c.SpotName != "CutContour" {
		t.Errorf("a spot colour without alternate became %+v", c)
	}
	if c := strokeOf(t, d, 1).Color; c.SpotName != "CutContour2" {
		t.Errorf("the colour of the style text was not used: %+v", c)
	}
	if c := strokeOf(t, d, 2).Color; c != black {
		t.Errorf("unreadable colour %+v", c)
	}
	noted(t, d, "An outline could not be read exactly")
	noted(t, d, "The outline of an object is not in the file")
	noted(t, d, "The fill of an object is not in the file")
}

func TestLostThingsAreNoted(t *testing.T) {
	far := ct.At(40000, 0) // inches
	box := ct.Obj(1, ct.At(0, 0), []ct.Arg{unitBox})
	d := openParts(t, nil, nil, nil,
		ct.Page(true, "", ct.Layer(0, "master without a link", 0x10000, box)),
		ct.Page(false, "", ct.Layer(0, "L", 0,
			ct.Obj(4, ct.At(0, 0), nil), ct.Obj(1, far, []ct.Arg{unitBox}), ct.List("new ", box), box)))
	if n := len(d.Pages[0].Layers[0].Children); n != 1 {
		t.Errorf("%d objects", n)
	}
	noted(t, d, "A text could not be read")
	noted(t, d, "position or size of an object is impossible")
	noted(t, d, "a part of the file that this program does not know")
	noted(t, d, "master layer")
}

func TestPossible(t *testing.T) {
	at := func(v float64) []scene.Node {
		return []scene.Node{&scene.Path{Data: scene.PathData{Segs: []scene.Seg{{P: [3]scene.Point{{X: v}}}}}}}
	}
	if !possible(at(6e5)) || possible(at(3e6)) || possible(at(math.NaN())) || possible(at(math.Inf(-1))) {
		t.Error("wrong limit")
	}
}

// FuzzRoot looks for crashes that Open would hide.
func FuzzRoot(f *testing.F) {
	small := ct.Root(2510, ct.Doc(8, 6, [][]byte{ct.Fill(2510, 1, 2, ct.Gradient(2, ct.Color(5, 1), ct.Color(5, 2)), ct.GradientMatrix())},
		[][]byte{ct.Outline(1, 4, 1, []uint16{2, 1}, ct.Spot("CutContour", 100, 0x6400))}),
		onePage(ct.Obj(1, ct.At(0, 0), []ct.Arg{unitBox, ct.OutlineID(1), ct.FillID(1), ct.Transparency(20, 9)})))
	f.Add(small)
	f.Add(ct.Files(2510, false)["content/root.dat"])
	f.Add(ct.Nested(3))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<16 {
			return
		}
		bd := newBuilder(&container{root: b})
		if bd.run() == nil {
			for s := range bd.noteCount {
				if s == "An object is damaged and is missing." {
					t.Error("a crash was hidden")
				}
			}
		}
	})
}
