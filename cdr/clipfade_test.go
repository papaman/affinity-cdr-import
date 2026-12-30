// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"cdr2affinity/scene"
)

// fadeTree is like treeOf, with the opacity of what is not opaque.
func fadeTree(ns []scene.Node) string {
	var out []string
	for _, n := range ns {
		s, o := "", 1.0
		switch x := n.(type) {
		case *scene.Group:
			o = x.Opacity
			c := *x
			c.Children = nil
			s = strings.TrimSuffix(treeOf([]scene.Node{&c}), ")") + fadeTree(x.Children) + ")"
		case *scene.Path:
			s, o = treeOf([]scene.Node{n}), x.Opacity
		case *scene.Image:
			s, o = treeOf([]scene.Node{n}), x.Opacity
		}
		if o != 1 {
			s += fmt.Sprintf("%g", o)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// Outline 1 is CutContour, 2 the same behind the fill, 3 is black. The frame is f, the contents in(a).
func TestPowerClipFades(t *testing.T) {
	half := func(target uint32) arg { return clearArg(transparencyArg(0, 0, target, 50, 0, 0)) }
	a := cRect("a", 0.5, 0, 1, 1, cFill(3))
	in := cGroup("in", 9, a)
	frame := func(more ...arg) []byte { return cRect("f", 0, 0, 1, 1, append(more, cHolds(9))...) }
	pic := func(more ...arg) []byte { return cPicture("f", 0, 0, append(more, cHolds(9))...) }
	lost := func(more ...arg) []byte { // its picture is not in the file
		g := arg{0x1e, put(0, 0, inch, inch, make([]byte, 32), 6, make([]byte, 20), 0)}
		return objRec(5, cAt(0, 0), append(more, g, cName("f"), cHolds(9))...)
	}
	const fadedCut = "contains an outline in a spot colour"
	for _, c := range []struct {
		name string
		objs [][]byte
		want string
		note string
	}{
		{"both", [][]byte{frame(cFill(1), cLine(3), half(2)), in}, "f(f:F [clip]in(a:F) f:S)0.5", ""},
		{"fill", [][]byte{frame(cFill(1), cLine(3), half(0)), in}, "f(f(f:F [clip]in(a:F))0.5 f:S)", ""},
		{"outline", [][]byte{frame(cFill(1), cLine(3), half(1)), in}, "f(f:F [clip]in(a:F) f:S0.5)", ""},
		{"no fill, no outline", [][]byte{frame(half(2)), in}, "[clip]f(a:F)0.5", ""},
		{"cut, both", [][]byte{frame(cFill(1), cLine(1), half(2)), in}, "f(f(f:F [clip]in(a:F))0.5 f:S)", keptOutline},
		{"cut, fill", [][]byte{frame(cFill(1), cLine(1), half(0)), in}, "f(f(f:F [clip]in(a:F))0.5 f:S)", ""},
		{"cut, outline", [][]byte{frame(cFill(1), cLine(1), half(1)), in}, "f(f:F [clip]in(a:F) f:S)", keptOutline},
		{"cut, no fill", [][]byte{frame(cLine(1), half(2)), in}, "f([clip]in(a:F)0.5 f:S)", keptOutline},
		{"cut behind", [][]byte{frame(cFill(1), cLine(2), half(2)), in}, "f(f:S f(f:F [clip]in(a:F))0.5)", keptOutline},
		{"picture", [][]byte{pic(half(2)), in}, "f(f:I [clip]in(a:F))0.5", ""},
		{"picture, both", [][]byte{pic(cLine(3), half(2)), in}, "f(f:I [clip]in(a:F) f:S)0.5", ""},
		{"picture, fill", [][]byte{pic(cLine(3), half(0)), in}, "f(f(f:I [clip]in(a:F))0.5 f:S)", ""},
		{"picture, outline", [][]byte{pic(cLine(3), half(1)), in}, "f(f:I [clip]in(a:F) f:S0.5)", ""},
		{"picture, cut", [][]byte{pic(cLine(1), half(2)), in}, "f(f(f:I [clip]in(a:F))0.5 f:S)", keptOutline},
		{"picture, cut, outline", [][]byte{pic(cLine(1), half(1)), in}, "f(f:I [clip]in(a:F) f:S)", keptOutline},
		{"picture, no contents", [][]byte{pic(cLine(1), half(2))}, "f(f:I0.5 f:S)", keptOutline},
		{"lost picture", [][]byte{lost(cLine(1)), in}, "f([clip]in(a:F) f:S)", ""},
		{"faded contents", [][]byte{frame(cFill(1), cLine(1)), cGroupArgs("in", 9, []arg{half(2)}, a)}, "f(f:F [clip]in(a:F)0.5 f:S)", ""},
		{"both faded", [][]byte{frame(half(2)), cGroupArgs("in", 9, []arg{half(2)}, a)}, "f([clip]f(a:F)0.5)0.5", ""},
		{"nested", [][]byte{frame(cLine(1), half(2)), cGroup("in", 9, cRect("g", 0.2, 0, 1, 1, cFill(1), cLine(3), half(2), cHolds(8))), cGroup("deep", 8, a)},
			"f([clip]in(g(g:F [clip]deep(a:F) g:S)0.5)0.5 f:S)", keptOutline},
		{"cut in contents", [][]byte{frame(half(2)), cGroup("in", 9, cRect("c", 0, 0, 1, 1, cLine(1)))}, "[clip]f(c:S)0.5", fadedCut},
		{"cut around a picture in contents", [][]byte{frame(half(2)), cGroup("in", 9, cPicture("p", 0, 0, cLine(1)))}, "[clip]f(p(p:I p:S))0.5", fadedCut},
		{"cut around a picture in a group", [][]byte{cGroupArgs("G", 0, []arg{half(2)}, cPicture("p", 0, 0, cLine(1)))}, "G(p(p:I p:S))0.5", fadedCut},
		{"cut around a picture frame in a group", [][]byte{cGroupArgs("G", 0, []arg{half(2)}, pic(cLine(1))), in}, "G(f(f:I [clip]in(a:F) f:S))0.5", fadedCut},
	} {
		// a black outline takes the place of a record that clipDoc does not have
		d, err := openBytes(t, clipDoc(list("misc", outlRec(3, 2, 25400, nil, plainColor(2, 0x64000000))), cPage(cLayer("L", c.objs...))))
		if err != nil {
			t.Fatal(err)
		}
		if got := fadeTree(d.Pages[0].Layers[0].Children); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		for _, n := range []string{keptOutline, fadedCut} {
			if has := slices.ContainsFunc(d.Warnings, func(w string) bool { return strings.Contains(w, n) }); has != (n == c.note) {
				t.Errorf("%s: notes %q", c.name, d.Warnings)
			}
		}
	}
}

// A gradient transparency of a picture frame becomes an even one for the picture and the contents.
func TestPictureFrameGradient(t *testing.T) {
	grad := clearArg(transparencyArg(1, 0, 2, 0, 0, 3))
	in := list("grp ", inline("spnd", 9), list("lgob", lodaRec(10)), square(0, 0, arg{0x14, put(1)}))
	d := openStyled(t, transparentRoot(bmpObject(0, 0, arg{0x0a, put(1)}, grad, cHolds(9)), in))
	if got := fadeTree(d.Pages[0].Layers[0].Children); got != "((:I [clip](:F))0.5 :S)" {
		t.Error(got)
	}
	if !slices.ContainsFunc(d.Warnings, func(w string) bool { return strings.Contains(w, "even one") }) {
		t.Errorf("notes %q", d.Warnings)
	}
}
