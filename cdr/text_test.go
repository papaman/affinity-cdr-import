// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"math"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf16"

	"cdr2affinity/scene"
)

type txRun struct {
	json string // "" = no style of its own
	text string // "\x01" in front forces UTF-16
}

type txPara struct {
	json string
	runs []txRun
	raw  []byte // 1-byte characters of run 0 instead of runs[].text
}

func txLE32(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }
func txLE16(b []byte, v uint16) []byte { return binary.LittleEndian.AppendUint16(b, v) }

func buildTxsm(artistic, path bool, paras []txPara, places [][3]int32) []byte {
	var b []byte
	if artistic {
		b = txLE32(b, 1)
	} else {
		b = txLE32(b, 0)
	}
	b = append(b, make([]byte, 37)...)
	b = txLE32(b, 1) // frames
	b = txLE32(b, 7)
	for _, v := range []float64{1, 0, 1000, 0, 1, 2000} {
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
	}
	if path {
		b = append(txLE32(b, 1), make([]byte, 48)...)
	} else {
		b = append(b, make([]byte, 12)...)
	}
	if !artistic {
		js := `{"frame":{"columns":"63500,0"}}`
		b = append(txLE32(append(b, make([]byte, 16)...), uint32(len(js))), js...)
	}
	b = txLE32(b, uint32(len(paras)))
	for _, p := range paras {
		b = append(b, 1, 0, 0, 0, 0)
		if artistic {
			b = append(b, 0)
		}
		b = append(txLE32(b, uint32(len(p.json))), p.json...)
		b = txLE32(b, uint32(len(p.runs)))
		for _, r := range p.runs {
			b = txLE16(b, 1)
			if r.json == "" {
				b = txLE16(txLE16(b, 0), 0)
				continue
			}
			b = txLE32(txLE16(txLE16(b, 0x3fff), 4), 3)
			b = append(b, 'E', 0, 'N', 0, 'U', 0)
			b = append(txLE32(b, uint32(len(r.json))), r.json...)
		}
		var desc, data []byte
		n := uint32(0)
		for i, r := range p.runs {
			if i == 0 && p.raw != nil {
				for _, c := range p.raw {
					desc = txLE32(txLE32(desc, 0), 0)
					data = append(data, c)
					n++
				}
				continue
			}
			for _, u := range utf16.Encode([]rune(r.text)) {
				d := uint32(2*i) << 16
				if u >= 0x80 {
					d |= 1
					data = txLE16(data, u)
				} else {
					data = append(data, byte(u))
				}
				desc = txLE32(txLE32(desc, d), 0)
				n++
			}
		}
		b = append(txLE32(b, n), desc...)
		b = append(txLE32(b, uint32(len(data))), data...)
		b = append(b, 0)
		for _, pl := range places {
			for _, v := range pl {
				b = txLE32(b, uint32(v))
			}
			b = append(b, make([]byte, 12)...)
		}
	}
	return txLE32(b, 0)
}

const baseStyle = `{"character":{"latin":{"charset":"161","font":"Arial","size":"254000","weight":"64"},
"fill":{"type":"1","primaryColor":"CMYK,USER,0,0,0,100,100,00000000-0000-0000-0000-000000000000"},
"outline":{"width":"0"}},"paragraph":{"interLineSpacing":"1000000","beforeParaSpacing":"1000000"}}`

func mustText(t *testing.T, b []byte) *textBody {
	t.Helper()
	x, err := parseText(b)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestTextRuns(t *testing.T) {
	b := buildTxsm(true, false, []txPara{{json: baseStyle, runs: []txRun{
		{text: "Δοκιμή ab"},
		{json: `{"character":{"latin":{"charset":"0","weight":"8192","size":"127000","underline":"1","strikeout":"3"},
"h_shift":"50","v_shift":"-25","angle":"30000000","outline":{"type":"0","width":"3528"}}}`, text: "Σ1"},
	}}}, nil)
	x := mustText(t, b)
	if x.Frames[0].ID != 7 || x.Frames[0].M[5] != 2000 {
		t.Errorf("frame %+v", x.Frames[0])
	}
	m := scene.Matrix{A: 1, D: 1, E: 5, F: 6}
	s := x.toScene(false, 9, 9, m)
	if s.M != m || s.W != 0 || s.Opacity != 1 || len(s.Paras) != 1 || len(s.Paras[0].Spans) != 2 {
		t.Fatalf("scene %+v", s)
	}
	p := s.Paras[0]
	if !near(p.LineHeight, 1.2) || p.Align != scene.Left || p.SpaceBefore != 0 {
		t.Errorf("paragraph %+v", p)
	}
	a, c := p.Spans[0], p.Spans[1]
	if a.Text != "Δοκιμή ab" || a.Font != "Arial" || !near(a.Size, 72) || a.Bold || a.Weight != 400 || a.Stroke != nil || a.WordSpace != 1 {
		t.Errorf("run 1: %+v", a)
	}
	if a.Fill == nil || a.Fill.Color.V[3] != 1 {
		t.Errorf("fill: %+v", a.Fill)
	}
	if c.Text != "Σ1" || !near(c.Size, 36) || !c.Bold || !c.Italic || c.Weight != 700 || !c.Underline || !c.Strike ||
		c.DX != .5 || c.DY != -.25 || c.Rotate != 30 {
		t.Errorf("run 2: %+v", c)
	}
	if c.Stroke == nil || math.Abs(c.Stroke.Width-1) > .001 {
		t.Errorf("stroke: %+v", c.Stroke)
	}
}

func TestTextLinesAndSpacing(t *testing.T) {
	st := strings.Replace(baseStyle, `"beforeParaSpacing":"1000000"`,
		`"beforeParaSpacing":"1500000","justify":"2","interCharSpacing":"200000","interWordSpacing":"1200000","firstLineIndent":"508000","restOfLinesIndent":"254000"`, 1)
	b := buildTxsm(false, false, []txPara{
		{json: st, runs: []txRun{{text: "one\rtwo\x0bthree\tx"}}},
		{json: st, runs: []txRun{{text: "\rfour\r"}}},
	}, nil)
	x := mustText(t, b)
	s := x.toScene(true, 100, -50, scene.Identity)
	var got []string
	for _, p := range s.Paras {
		got = append(got, p.Spans[0].Text)
	}
	if g := strings.Join(got, "|"); g != "one|two|three    x|four|" {
		t.Fatalf("lines %q", g)
	}
	p := s.Paras
	if s.W != 100 || s.H != 50 || p[0].Align != scene.Center || p[0].SpaceBefore != 0 ||
		!near(p[1].SpaceBefore, .5*1.2*72) || p[2].SpaceBefore != 0 {
		t.Errorf("spacing %+v", p)
	}
	if p[0].LeftIndent != 72 || p[0].FirstIndent != 72 || p[0].Spans[0].CharSpace != .2 || p[0].Spans[0].WordSpace != 1.2 {
		t.Errorf("indents %+v", p[0])
	}
	if p[4].Spans[0].Size != 72 {
		t.Error("an empty line lost its height")
	}
	if len(x.Notes) != 1 {
		t.Errorf("notes %q", x.Notes)
	}
}

func TestTextCodePages(t *testing.T) {
	for cs, want := range map[string]string{"161": "Αά", "0": "ÁÜ", "204": "БЬ", "238": "ÁÜ", "2": "\uf0c1\uf0dc"} {
		st := strings.Replace(baseStyle, `"161"`, `"`+cs+`"`, 1)
		x := mustText(t, buildTxsm(true, false, []txPara{{json: st, runs: []txRun{{}}, raw: []byte{0xc1, 0xdc}}}, nil))
		if got := x.Paras[0].Runs[0].Text; got != want {
			t.Errorf("charset %s: %q, want %q", cs, got, want)
		}
	}
	for cs, p := range codePages {
		if len(p) != 128 {
			t.Errorf("code page %d has %d characters", cs, len(p))
		}
	}
}

func TestTextCaseAndScript(t *testing.T) {
	js := func(k, v string) string { return `{"character":{"latin":{"` + k + `":"` + v + `"}}}` }
	x := mustText(t, buildTxsm(true, false, []txPara{{json: baseStyle, runs: []txRun{
		{json: js("effect", "2"), text: "aβ"}, {json: js("effect", "1"), text: "Ab"},
		{json: js("script", "1"), text: "2"}, {json: js("script", "2"), text: "3"},
	}}}, nil))
	sp := x.toScene(false, 0, 0, scene.Identity).Paras[0].Spans
	if len(sp) != 5 || sp[0].Text != "AΒ" || sp[1].Text != "A" || sp[2].Text != "B" || sp[2].Size != 54 ||
		sp[3].Size != 36 || sp[3].DY >= 0 || sp[4].DY <= 0 {
		t.Errorf("spans %+v", sp)
	}
}

func TestTextOnPath(t *testing.T) {
	b := buildTxsm(true, true, []txPara{{json: baseStyle, runs: []txRun{{text: "ab"}}}},
		[][3]int32{{100, 200, 45000000}, {-50, 0, -10000000}})
	x := mustText(t, b)
	sp := x.toScene(false, 0, 0, scene.Identity).Paras[0].Spans
	if !x.OnPath || len(sp) != 2 || sp[0].DX != 1 || sp[0].DY != 2 || sp[0].Rotate != 45 || sp[1].DX != -.5 || sp[1].Rotate != -10 {
		t.Errorf("path %+v", sp)
	}
}

// TestTextDamaged feeds cut, altered and random records; only panics and hangs count.
func TestTextDamaged(t *testing.T) {
	good := [][]byte{
		buildTxsm(true, false, []txPara{{json: baseStyle, runs: []txRun{{text: "ab\rΔ"}, {json: baseStyle, text: "c"}}}}, nil),
		buildTxsm(false, true, []txPara{{json: baseStyle, runs: []txRun{{text: "ab"}}}}, [][3]int32{{1, 2, 3}, {4, 5, 6}}),
	}
	try := func(b []byte) {
		if x, err := parseText(b); err == nil {
			x.toScene(true, 1, 1, scene.Identity)
		}
	}
	rnd := rand.New(rand.NewSource(1))
	for _, g := range good {
		for n := range g {
			try(g[:n])
		}
		for range 20000 {
			b := append([]byte(nil), g...)
			for range 1 + rnd.Intn(4) {
				b[rnd.Intn(len(b))] = byte(rnd.Intn(256))
			}
			try(b)
		}
	}
	for range 5000 {
		b := make([]byte, rnd.Intn(400))
		rnd.Read(b)
		try(b)
	}
	try(nil)
	(*textBody)(nil).toScene(true, 1, 1, scene.Identity)
}
