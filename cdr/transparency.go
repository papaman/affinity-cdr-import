// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"fmt"
	"math"

	"cdr2affinity/scene"
)

// What a transparency is set for, as in CorelDRAW's cdrTransparencyAppliedTo.
const (
	targetFill = iota
	targetOutline
	targetBoth
)

// transparency is the decoded loda argument 0x1f40.
type transparency struct {
	Opacity  float64     // uniform, 1 = opaque
	Blend    string      // PDF blend mode, "" = Normal
	Target   int         // targetFill, targetOutline or targetBoth
	Gradient *scene.Fill // fountain transparency: Stops[i].Opacity counts, the colours do not
	Note     string      // plain-language warning, "" = converted exactly
}

func (t transparency) none() bool { return t.Opacity == 1 && t.Blend == "" && t.Gradient == nil }

// Offsets in the body of argument 0x1f40, which follows the header u32 0x514, u32 length.
const (
	tpKind   = 0  // u8: 5 = transparency, 1..4 = lens
	tpType   = 37 // u32: 0 uniform, 1 linear, 2 radial, 3 conical, 4 square, 7.. patterns
	tpStart  = 61 // f64, percent, 0 = opaque
	tpEnd    = 69 // f64, percent
	tpMode   = 77 // u32: cdrMergeMode
	tpTarget = 81 // u32
	tpFill   = 109
	tpFill2  = 33 // u32: a fill id too, it seems
	tpSize   = 85 // bytes needed up to and including tpTarget
)

// mergeModes maps CorelDRAW's cdrMergeMode to PDF blend modes. Modes without an equal are named
// in mergeNames.
var mergeModes = map[uint32]string{
	0: "", 9: "Multiply", 11: "Lighten", 12: "Darken", 14: "Color", 15: "Hue", 16: "Saturation",
	17: "Luminosity", 24: "Difference", 28: "Screen", 29: "Overlay", 30: "SoftLight",
	31: "HardLight", 33: "ColorDodge", 34: "ColorBurn", 36: "Exclusion",
}

var mergeNames = map[uint32]string{
	1: "And", 2: "Or", 3: "Xor", 6: "Invert", 7: "Add", 8: "Subtract", 10: "Divide",
	13: "Texturize", 18: "Red", 19: "Green", 20: "Blue", 27: "Behind",
}

// jsonTransparency is the transparency in the style text of an object. A gradient transparency is a
// fill of greys there. The amount of a uniform one is only in argument 0x1f40.
type jsonTransparency struct {
	Mode   jstr     `json:"mode"`
	Target jstr     `json:"target"`
	Fill   jsonFill `json:"fill"`
}

func (j *jsonTransparency) set() bool {
	return j != nil && (j.Mode.num() != 0 || j.Fill.Type.num() != 0)
}

const (
	unreadTransparency = "The transparency of an object could not be read; it is drawn opaque."
	gradedTransparency = "An object has a gradient transparency; please check it."
	evenTransparency   = "A gradient or pattern transparency is converted to an even one; please check it."
)

// decodeTransparency decodes the transparency or lens of an object from its argument 0x1f40 and its
// style text; either may be nil. place puts a gradient on the object, in page space; without it a
// gradient becomes an even transparency.
func decodeTransparency(arg []byte, js *jsonTransparency, fills map[uint32]*fillStyle, place func(*fillStyle) *scene.Fill) transparency {
	t := transparency{Opacity: 1, Target: targetBoth}
	bad := transparency{Opacity: 1, Target: targetBoth, Note: unreadTransparency}
	if js == nil {
		js = &jsonTransparency{}
	}
	mode, target := uint32(js.Mode.num()), uint32(targetBoth)
	if js.Target != "" {
		target = uint32(js.Target.num())
	}
	var kind uint32
	var start, end float64
	ok1, ok2 := false, false
	var greys []*fillStyle
	if js.Fill.Type.num() == 2 {
		greys = append(greys, js.Fill.style())
	}
	if arg != nil {
		if len(arg) < 9 || le32(arg) != block1300 {
			return bad
		}
		b := arg[8:]
		if n := le32(arg[4:]); uint64(n) < uint64(len(b)) {
			b = b[:n]
		}
		if len(b) == 0 {
			return bad
		}
		if k := b[tpKind]; k != 5 {
			if k >= 1 && k <= 4 {
				bad.Note = "A lens effect is not converted; the object is drawn without it."
			}
			return bad
		}
		if len(b) < tpSize {
			return bad
		}
		kind, mode, target = le32(b[tpType:]), le32(b[tpMode:]), le32(b[tpTarget:])
		start, ok1 = percentAt(b, tpStart)
		end, ok2 = percentAt(b, tpEnd)
		for _, o := range []int{tpFill, tpFill2} {
			if len(b) >= o+4 {
				greys = append(greys, fills[le32(b[o:])])
			}
		}
	} else if js.Fill.Type.num() == 1 {
		return bad // the amount is missing
	}

	if blend, ok := mergeModes[mode]; ok {
		t.Blend = blend
	} else {
		name := mergeNames[mode]
		if name == "" {
			name = fmt.Sprintf("number %d", mode)
		}
		t.Note = fmt.Sprintf("The merge mode %s does not exist in PDF; Normal is used.", name)
	}
	if target <= targetBoth {
		t.Target = int(target)
	}
	if target != targetBoth {
		t.Note = joinNotes(t.Note, "A transparency is set for only the fill or only the outline; please check it.")
	}

	graded := kind >= 1 && kind <= 4 || js.Fill.Type.num() == 2
	if kind == 0 && !graded && js.Fill.Type.num() < 7 {
		if arg != nil && !ok1 {
			t.Note = joinNotes(t.Note, unreadTransparency)
		} else {
			t.Opacity = 1 - start
		}
		return t
	}
	if graded {
		for _, f := range greys {
			if !greyGradient(f) {
				continue
			}
			if place != nil {
				if g := opacityGradient(place(f)); g != nil {
					t.Gradient = g
					return t
				}
			}
			t.Opacity = meanOpacity(opacityGradient(&scene.Fill{Kind: scene.Linear, Stops: gradientStops(f.grad.stops)}))
			t.Note = joinNotes(t.Note, evenTransparency)
			return t
		}
	}
	if ok1 && ok2 && start+end > 0 && (graded || kind >= 7 && kind <= 11) {
		t.Opacity = 1 - (start+end)/2
		t.Note = joinNotes(t.Note, evenTransparency)
	} else {
		t.Note = joinNotes(t.Note, "A gradient or pattern transparency is not converted; the object is drawn opaque.")
	}
	return t
}

// percentAt reads a percentage as 0..1.
func percentAt(b []byte, o int) (float64, bool) {
	v := math.Float64frombits(binary.LittleEndian.Uint64(b[o:]))
	if v == 0 {
		return 0, true
	}
	if !(v >= 0.01 && v <= 100) {
		return 0, false // not a percentage: another kind of value sits here
	}
	return v / 100, true
}

// greyGradient tells whether a fill can be the mask of a gradient transparency.
func greyGradient(f *fillStyle) bool {
	if f == nil || f.typ != 2 || len(f.grad.stops) < 2 {
		return false
	}
	for _, s := range f.grad.stops {
		switch r, g, b := toRGB(s.c); s.c.Kind {
		case scene.Gray:
		case scene.CMYK, scene.RGB:
			if math.Abs(r-g) > 0.02 || math.Abs(g-b) > 0.02 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// opacityGradient turns the grey fill of a fountain transparency into opacities: white is opaque
// and black transparent, as in CorelDRAW's own transparency editor.
func opacityGradient(f *scene.Fill) *scene.Fill {
	if f == nil || f.Kind == scene.Solid || f.Kind == scene.Bitmap || len(f.Stops) < 2 {
		return nil
	}
	g := *f
	g.Stops = append([]scene.Stop(nil), f.Stops...)
	for i := range g.Stops {
		g.Stops[i].Opacity = clamp01(math.Round(lightness(g.Stops[i].Color)*1e6) / 1e6)
	}
	return &g
}

// meanOpacity gives the average along a gradient.
func meanOpacity(f *scene.Fill) float64 {
	if f == nil || len(f.Stops) == 0 {
		return 1
	}
	s := f.Stops
	last := s[len(s)-1]
	sum := s[0].Offset*s[0].Opacity + (1-last.Offset)*last.Opacity
	for i := 1; i < len(s); i++ {
		sum += (s[i].Offset - s[i-1].Offset) * (s[i].Opacity + s[i-1].Opacity) / 2
	}
	return clamp01(sum)
}

// opacityAt gives the opacity of a linear or radial gradient at a point.
func opacityAt(f *scene.Fill, p scene.Point) float64 {
	dx, dy := f.P1.X-f.P0.X, f.P1.Y-f.P0.Y
	x, y := p.X-f.P0.X, p.Y-f.P0.Y
	n := dx*dx + dy*dy
	v := 0.0
	if n > 0 {
		if v = (x*dx + y*dy) / n; f.Kind == scene.Radial {
			v = math.Sqrt((x*x + y*y) / n)
		}
	}
	s := f.Stops
	for i := range s {
		if v < s[i].Offset {
			if i == 0 {
				return s[0].Opacity
			}
			a, b := s[i-1], s[i]
			return a.Opacity + (b.Opacity-a.Opacity)*(v-a.Offset)/(b.Offset-a.Offset)
		}
	}
	return s[len(s)-1].Opacity
}

func lightness(c scene.Color) float64 {
	cmyk := func() float64 {
		return (1 - (0.299*c.V[0] + 0.587*c.V[1] + 0.114*c.V[2])) * (1 - c.V[3])
	}
	switch c.Kind {
	case scene.RGB:
		return 0.299*c.V[0] + 0.587*c.V[1] + 0.114*c.V[2]
	case scene.Gray:
		return c.V[0]
	case scene.Lab:
		return c.V[0] / 100
	case scene.Spot:
		return 1 - c.Tint*(1-cmyk())
	case scene.Registration:
		return 0
	}
	return cmyk()
}

// transparencyOf gives the transparency of an object. lb is its box before the transform m; an empty
// box makes gradients even.
func (b *builder) transparencyOf(o object, js *jsonTransparency, lb box, m scene.Matrix) transparency {
	arg := o.args[0x1f40]
	if arg == nil && !js.set() {
		return transparency{Opacity: 1, Target: targetBoth}
	}
	var place func(*fillStyle) *scene.Fill
	if !lb.empty() {
		place = func(f *fillStyle) *scene.Fill { return b.fill(f, lb, scene.Identity, m) }
	}
	t := decodeTransparency(arg, js, b.fills, place)
	b.note(t.Note)
	return t
}

// fadePath makes a gradient transparency part of the fill where possible, else an even one.
func (b *builder) fadePath(p *scene.Path, t *transparency) {
	g := t.Gradient
	if g == nil {
		return
	}
	t.Gradient = nil
	if t.Target != targetOutline && p.Fill != nil && p.Fill.Kind == scene.Solid {
		f := *g
		f.Color = p.Fill.Color
		f.Stops = append([]scene.Stop(nil), g.Stops...)
		for i := range f.Stops {
			f.Stops[i].Color = p.Fill.Color
		}
		p.Fill = &f
		switch {
		case p.Stroke == nil || t.Target == targetFill:
			b.note(gradedTransparency)
		case spotLine(p):
			b.note(keptOutline)
		default:
			b.note("A gradient transparency is used for the fill only, not for the outline.")
		}
		return
	}
	if p.Fill != nil && t.Target != targetOutline || p.Stroke != nil && t.Target != targetFill {
		t.Opacity = meanOpacity(g)
		b.note(evenTransparency)
	}
}

// fadeImage puts a gradient transparency into the mask of a picture.
func (b *builder) fadeImage(img *scene.Image, t *transparency) {
	g, d := t.Gradient, img.Data
	if g == nil {
		return
	}
	t.Gradient = nil
	const most = 64 << 20 // pixels
	if t.Target == targetOutline || g.Kind != scene.Linear && g.Kind != scene.Radial || d.Mask ||
		d.W <= 0 || d.H <= 0 || d.W > most/d.H || d.Alpha != nil && len(d.Alpha) < d.W*d.H {
		t.Opacity = meanOpacity(g)
		b.note(evenTransparency)
		return
	}
	c := *d // the picture may be used elsewhere too
	c.Alpha = make([]byte, d.W*d.H)
	for y := range d.H {
		for x := range d.W {
			i := y*d.W + x
			a := 255.0
			if d.Alpha != nil {
				a = float64(d.Alpha[i])
			}
			p := img.M.Apply(scene.Point{X: (float64(x) + .5) / float64(d.W), Y: 1 - (float64(y)+.5)/float64(d.H)})
			c.Alpha[i] = byte(a*opacityAt(g, p) + .5)
		}
	}
	img.Data = &c
	b.note(gradedTransparency)
}

func spotLine(p *scene.Path) bool {
	return p.Stroke != nil && p.Stroke.Color.Kind == scene.Spot
}

// hasSpotLine looks for outlines in a spot colour, such as cutting lines.
func hasSpotLine(ns []scene.Node) bool {
	for _, n := range ns {
		switch n := n.(type) {
		case *scene.Path:
			if spotLine(n) {
				return true
			}
		case *scene.Group:
			if hasSpotLine(n.Children) {
				return true
			}
		case holder:
			if n.line != nil && n.line.Color.Kind == scene.Spot || hasSpotLine(n.Children) {
				return true
			}
		case *scene.Text:
			if spotText(n) {
				return true
			}
		}
	}
	return false
}

func spotText(t *scene.Text) bool {
	for _, p := range t.Paras {
		for _, s := range p.Spans {
			if s.Stroke != nil && s.Stroke.Color.Kind == scene.Spot {
				return true
			}
		}
	}
	return false
}

const keptOutline = "An object is transparent, but its outline in a spot colour, such as a cutting line, is kept solid."

// blendNodes gives opacity and blend mode to one node, or to a group around several.
func (b *builder) blendNodes(name string, ns []scene.Node, t transparency) scene.Node {
	if t.Opacity < 1 && hasSpotLine(ns) {
		b.note("A transparent group or PowerClip contains an outline in a spot colour, such as a cutting line; please check it.")
	}
	if len(ns) == 1 {
		switch n := ns[0].(type) {
		case *scene.Path:
			n.Opacity, n.Blend = t.Opacity, t.Blend
			return n
		case *scene.Image:
			n.Opacity, n.Blend = t.Opacity, t.Blend
			return n
		case *scene.Text:
			n.Opacity, n.Blend = t.Opacity, t.Blend
			return n
		case *scene.Group:
			if n.Opacity == 1 && n.Blend == "" {
				n.Opacity, n.Blend = t.Opacity, t.Blend
				return n
			}
		}
	}
	return &scene.Group{Name: name, Opacity: t.Opacity, Blend: t.Blend, Children: ns}
}

// combine puts the inner part of an object and its outline together and makes transparent what the
// transparency is for. Either part may be missing. An outline in a spot colour never fades.
func (b *builder) combine(name string, art []scene.Node, line scene.Node, spot, behind bool, t transparency) []scene.Node {
	if line != nil && spot && t.Opacity < 1 && t.Target != targetFill {
		b.note(keptOutline)
		if t.Target == targetOutline {
			t.Opacity, t.Blend = 1, ""
		}
		t.Target = targetFill
	}
	join := func(art []scene.Node) []scene.Node {
		if line == nil {
			return art
		}
		if behind {
			return append([]scene.Node{line}, art...)
		}
		return append(art[:len(art):len(art)], line)
	}
	if !t.none() {
		if t.Target == targetBoth {
			if all := join(art); len(all) > 0 {
				return []scene.Node{b.blendNodes(name, all, t)}
			}
			return nil
		}
		if t.Target == targetFill && len(art) > 0 {
			art = []scene.Node{b.blendNodes(name, art, t)}
		}
		if t.Target == targetOutline && line != nil {
			line = b.blendNodes(name, []scene.Node{line}, t)
		}
	}
	all := join(art)
	if len(all) < 2 {
		return all
	}
	return []scene.Node{&scene.Group{Name: name, Opacity: 1, Children: all}}
}

// fadeText makes a text transparent. Only when fill and outline differ, or when a visible part of
// the outline is behind the fill, does it become two texts.
func (b *builder) fadeText(s *scene.Text, behind bool, t transparency) []scene.Node {
	noLine, noFill := func(r *scene.Span) { r.Stroke = nil }, func(r *scene.Span) { r.Fill = nil }
	if behind {
		wide := false
		for _, p := range s.Paras {
			for _, r := range p.Spans {
				wide = wide || r.Stroke != nil && r.Stroke.Width > thinLine
			}
		}
		if wide && t.none() {
			b.note("A text with its outline behind the letters is split into two texts: the outline and the letters.")
			return []scene.Node{&scene.Group{Name: s.Name, Opacity: 1,
				Children: []scene.Node{textPart(s, noFill), textPart(s, noLine)}}}
		}
		if wide {
			b.note("Some outlines of a text lie behind the letters in CorelDRAW; here they are in front.")
		}
	}
	if t.none() {
		return []scene.Node{s}
	}
	filled, lined := false, false
	for _, p := range s.Paras {
		for _, r := range p.Spans {
			filled, lined = filled || r.Fill != nil, lined || r.Stroke != nil
		}
	}
	spot := spotText(s)
	switch {
	case !lined:
		return b.combine(s.Name, []scene.Node{s}, nil, false, false, t)
	case !filled:
		return b.combine(s.Name, nil, s, spot, false, t)
	case t.Target == targetBoth && !(spot && t.Opacity < 1):
		return []scene.Node{b.blendNodes(s.Name, []scene.Node{s}, t)}
	}
	b.note("A transparent text with an outline is split into two texts: the letters and their outline.")
	return b.combine(s.Name, []scene.Node{textPart(s, noLine)},
		textPart(s, noFill), spot, false, t)
}

// thinLine: up to this width (points) an outline behind the fill is drawn in front, as for shapes
// (pdf.StrokeBehindMax).
const thinLine = 0.5

// textPart copies a text with changed spans.
func textPart(s *scene.Text, edit func(*scene.Span)) *scene.Text {
	c := *s
	c.Paras = append([]scene.Paragraph(nil), s.Paras...)
	for i := range c.Paras {
		c.Paras[i].Spans = append([]scene.Span(nil), c.Paras[i].Spans...)
		for j := range c.Paras[i].Spans {
			edit(&c.Paras[i].Spans[j])
		}
	}
	return &c
}
