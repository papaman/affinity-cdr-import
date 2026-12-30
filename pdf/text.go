package pdf

import (
	"fmt"
	"math"
	"strings"

	"cdr2affinity/fonts"
	"cdr2affinity/scene"
)

// glyph is one character of the text. Lengths are in text space points.
type glyph struct {
	f     *fonts.Font
	gid   uint16
	r     rune
	span  *scene.Span
	adv   float64 // width of the glyph itself
	space float64 // character spacing, belongs to the glyph
	extra float64 // word spacing, justification, tab
	kern  float64 // kerning with the next glyph on the line
	brk   bool    // forced line break
}

func (g *glyph) total() float64 { return g.adv + g.space + g.extra + g.kern }

type line struct {
	g      []glyph
	x, y   float64
	width  float64 // without trailing spaces
	indent float64
	avail  float64
	last   bool // last line of the paragraph
	height float64
	ascent float64
	align  scene.Align
}

const tabWidth = 36

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == 0x3000 || r >= 0x2000 && r <= 0x200A }

func isCJK(r rune) bool {
	return r >= 0x2E80 && r <= 0xD7FF || r >= 0xF900 && r <= 0xFAFF || r >= 0xFF00 && r <= 0xFF60 || r >= 0x20000 && r < 0x40000
}

func (w *writer) glyphs(p *scene.Paragraph) []glyph {
	var out []glyph
	for i := range p.Spans {
		s := &p.Spans[i]
		f := w.find(s)
		w.use(s)
		if f == nil {
			continue
		}
		sp := f.Advance(f.GlyphID(' '))
		if sp == 0 {
			sp = .25
		}
		for _, r := range s.Text {
			g := glyph{f: f, r: r, span: s}
			switch r {
			case '\n', '\v', '\r', 0x2028, 0x2029:
				g.brk = true
				out = append(out, g)
				continue
			case 0xAD, 0x200B, 0x200C, 0x200D, 0xFEFF:
				continue
			}
			look := r
			if r == '\t' {
				look = ' '
			}
			if r < 32 && r != '\t' {
				continue
			}
			g.gid = f.GlyphID(look)
			if g.gid == 0 {
				if fb, ok := w.fs.(fonts.FallbackSource); ok {
					if h := fb.Fallback(look, s.Bold, s.Italic, s.Weight); h != nil && h.Load() == nil && h.GlyphID(look) != 0 {
						g.f, g.gid = h, h.GlyphID(look)
						w.warn("The font %q does not have the character %q. It was taken from %q.", f.Full, r, h.Full)
					}
				}
				if g.gid == 0 {
					w.warn("No installed font has the character %q (U+%04X).", r, r)
				}
			}
			g.adv = g.f.Advance(g.gid) * s.Size
			g.space = s.CharSpace * sp * s.Size
			if (r == ' ' || r == 0xA0) && s.WordSpace > 0 {
				g.extra = (s.WordSpace - 1) * sp * s.Size
			}
			out = append(out, g)
		}
	}
	if Kerning {
		for i := 0; i+1 < len(out); i++ {
			a, b := &out[i], &out[i+1]
			if a.f == b.f && a.span.Size == b.span.Size && !a.brk && !b.brk {
				a.kern = a.f.Kern(a.gid, b.gid) * a.span.Size
			}
		}
	}
	return out
}

// tabs sets the width of tabulators for a line that starts at x.
func tabs(l []glyph, x float64) {
	for i := range l {
		if l[i].r == '\t' {
			next := (math.Floor(x/tabWidth+1e-6) + 1) * tabWidth
			l[i].extra = next - x - l[i].adv - l[i].space
		}
		x += l[i].total()
	}
}

func width(l []glyph) float64 {
	n := len(l)
	for n > 0 && (isSpace(l[n-1].r) || l[n-1].brk) {
		n--
	}
	w := 0.0
	for i := 0; i < n; i++ {
		w += l[i].total()
	}
	if n > 0 {
		w -= l[n-1].space + l[n-1].kern
	}
	return w
}

// breaks splits a paragraph into lines of at most the given widths; limit 0 = no wrapping.
func breaks(g []glyph, first, limit float64) []line {
	var out []line
	start, at := 0, 0.0
	avail := first
	good := -1 // start of the next line at the last break opportunity
	flush := func(end int) {
		out = append(out, line{g: g[start:end:end], avail: avail})
		start, at, good, avail = end, 0, -1, limit
	}
	for i := 0; i < len(g); i++ {
		c := &g[i]
		if c.brk {
			flush(i + 1)
			continue
		}
		if c.r == '\t' {
			c.extra = (math.Floor(at/tabWidth+1e-6)+1)*tabWidth - at - c.adv - c.space
		}
		if limit > 0 && at+c.adv > avail+1e-6 && !isSpace(c.r) && i > start {
			end := good
			if end <= start {
				end = i // a word that is wider than the line
			}
			flush(end)
			i = end - 1
			continue
		}
		at += c.total()
		if isSpace(c.r) || c.r == '-' || c.r == 0x2010 || c.r == 0x2013 || c.r == 0x2014 || isCJK(c.r) ||
			i+1 < len(g) && isCJK(g[i+1].r) {
			good = i + 1
		}
	}
	if start < len(g) || len(out) == 0 || g[len(g)-1].brk {
		flush(len(g))
	}
	out[len(out)-1].last = true
	return out
}

func (w *writer) layout(t *scene.Text) []line {
	frame := t.W > 0
	var out []line
	y := 0.0
	hidden := false
	begun := false
	for pi := range t.Paras {
		p := &t.Paras[pi]
		g := w.glyphs(p)
		lim, first := 0.0, 0.0
		if frame {
			lim = max(t.W-p.LeftIndent-p.RightIndent, 1)
			first = max(lim-p.FirstIndent, 1)
		}
		lines := []line{{last: true}}
		if len(g) > 0 {
			lines = breaks(g, first, lim)
		}
		lh := p.LineHeight
		if lh <= 0 {
			lh = 1.2
		}
		size, asc := 12.0, .9
		if len(p.Spans) > 0 {
			size = p.Spans[0].Size
			if f := w.find(&p.Spans[0]); f != nil {
				asc = f.Ascent
			}
		}
		for i := range lines {
			l := &lines[i]
			big, a := 0.0, 0.0
			for _, c := range l.g {
				if c.span.Size > big {
					big = c.span.Size
				}
				a = max(a, c.f.Ascent*c.span.Size)
			}
			if big == 0 {
				big, a = size, asc*size
			}
			l.height, l.ascent = big*lh, a
			if i == 0 && begun {
				y -= p.SpaceBefore
			}
			switch {
			case !begun && frame:
				y -= l.ascent
			case begun:
				y -= l.height
			}
			begun = true
			l.y = y
			l.indent = p.LeftIndent
			if i == 0 {
				l.indent += p.FirstIndent
			}
			if !frame {
				l.indent = 0
				tabs(l.g, 0)
			}
			l.width = width(l.g)
			al := p.Align
			l.align = al
			if al == scene.Justify && !l.last || al == scene.ForceJustify {
				if frame && !(len(l.g) > 0 && l.g[len(l.g)-1].brk && al == scene.Justify) {
					justify(l)
				}
			}
			switch {
			case frame && al == scene.Center:
				l.x = l.indent + (l.avail-l.width)/2
			case frame && al == scene.Right:
				l.x = l.indent + l.avail - l.width
			case frame:
				l.x = l.indent
			case al == scene.Center:
				l.x = -l.width / 2
			case al == scene.Right:
				l.x = -l.width
			}
			// CorelDRAW hides the lines that do not fit in the frame; one line of tolerance,
			// because the line positions here are not exactly the same.
			if frame && t.H > 0 && -y > t.H+l.height*.5 {
				hidden = hidden || len(l.g) > 0
				continue
			}
			out = append(out, *l)
		}
		y -= p.SpaceAfter
	}
	if hidden {
		w.warn("A paragraph text does not fit in its frame. The lines that CorelDRAW hides were left out.")
	}
	return out
}

func justify(l *line) {
	n := len(l.g)
	for n > 0 && (isSpace(l.g[n-1].r) || l.g[n-1].brk) {
		n--
	}
	gap := l.avail - l.width
	if gap <= 0 {
		return
	}
	spaces, from := 0, 0
	for i := 0; i < n; i++ {
		if l.g[i].r == '\t' {
			spaces, from = 0, i+1
		} else if isSpace(l.g[i].r) {
			spaces++
		}
	}
	switch {
	case spaces > 0:
		for i := from; i < n; i++ {
			if isSpace(l.g[i].r) {
				l.g[i].extra += gap / float64(spaces)
			}
		}
	case n > 1:
		for i := 0; i < n-1; i++ {
			l.g[i].extra += gap / float64(n-1)
		}
	default:
		return
	}
	l.width = l.avail
}

// live reports whether the span can be real text in the PDF.
func (c *content) live(g *glyph) bool {
	s := g.span
	if c.w.font(g.f).curves {
		return false
	}
	f := simplify(s.Fill)
	if f == nil || f.Kind == scene.Solid {
		return true
	}
	o, varies := opacities(f)
	return f.Kind <= scene.Radial && !varies && o == 1
}

func rotation(deg float64) scene.Matrix {
	s, c := math.Sincos(deg * math.Pi / 180)
	return scene.Matrix{A: c, B: s, C: -s, D: c}
}

func (c *content) text(t *scene.Text) {
	det := t.M.A*t.M.D - t.M.B*t.M.C
	if !(math.Abs(det) > 1e-12) || math.IsInf(det, 0) {
		return
	}
	key := alpha(t.Opacity, t.Blend)
	if key != (gsKey{}) && overlaps(t) {
		u := *t
		u.Opacity, u.Blend = 1, ""
		c.group(key, func(g *content) { g.text(&u) })
		return
	}
	lines := c.w.layout(t)
	c.w.measure(lines, t.M)
	scale := math.Sqrt(math.Abs(det))
	// The scale goes into the font size, so that Affinity shows the real size.
	unit := scene.Matrix{A: 1 / scale, D: 1 / scale}.Then(t.M)
	e := &textRun{c: c, scale: scale, unit: unit, key: key}
	if t.Path != nil {
		if tr := newTrack(t.Path); tr.length > 0 {
			e.onPath(t, lines, tr)
			e.end()
			return
		}
	}
	for i := range lines {
		e.line(&lines[i])
	}
	e.end()
	for i := range lines {
		c.decorate(&lines[i], t.M, key)
	}
}

// overlaps reports whether parts of the text lie on each other: outline on fill, bar on letters.
func overlaps(t *scene.Text) bool {
	for _, p := range t.Paras {
		for i := range p.Spans {
			s := &p.Spans[i]
			if s.Fill != nil && s.Stroke != nil && UnitForm || s.Underline || s.Strike {
				return true
			}
		}
	}
	return false
}

// textRun writes glyphs into one BT ... ET.
type textRun struct {
	c     *content
	scale float64
	unit  scene.Matrix // text space times 1/scale -> page
	key   gsKey
	open  bool
	hex   strings.Builder
	tj    []string // finished parts of the TJ array
}

func (e *textRun) begin() {
	if !e.open {
		e.c.gs(e.key)
		e.c.op("BT")
		e.open = true
	}
}

func (e *textRun) end() {
	e.show()
	if e.open {
		e.c.op("ET")
		e.open = false
	}
}

func (e *textRun) show() {
	if e.hex.Len() == 0 && len(e.tj) == 0 {
		return
	}
	s := ""
	if e.hex.Len() > 0 {
		s = "<" + e.hex.String() + ">"
	}
	if len(e.tj) == 0 {
		e.c.op(s + " Tj")
	} else {
		e.c.op("[" + strings.Join(e.tj, "") + s + "] TJ")
	}
	e.hex.Reset()
	e.tj = nil
}

// shift moves the pen by v (text space points) inside the TJ array.
func (e *textRun) shift(v, size float64) {
	n := dec(-v/size*1000, 1)
	if n == "0" {
		return
	}
	if e.hex.Len() > 0 {
		e.tj = append(e.tj, "<"+e.hex.String()+">")
		e.hex.Reset()
	}
	e.tj = append(e.tj, n)
}

func (e *textRun) place(m scene.Matrix) {
	e.show()
	e.c.op(matrix(m) + " Tm")
}

// style sets font, colours and modes for a glyph.
func (e *textRun) style(g *glyph, rise float64) {
	c, s := e.c, g.span
	set := func(cur *string, op string) {
		if *cur != op {
			e.show()
			c.set(cur, op)
		}
	}
	p := c.w.font(g.f)
	c.use("Font", p.name, ref(p.id))
	set(&c.st.font, "/"+p.name+" "+num(s.Size*e.scale)+" Tf")
	set(&c.st.tc, dec(g.space*e.scale, 4)+" Tc")
	set(&c.st.ts, dec(rise*e.scale, 4)+" Ts")
	mode := 3
	fill := simplify(s.Fill)
	if fill != nil {
		mode = 0
		set(&c.st.fill, c.paint(fill))
	}
	if s.Stroke != nil {
		mode = 1
		if fill != nil {
			mode = 2
		}
		if c.strokeState(s.Stroke) != c.st {
			e.show()
			c.stroke(s.Stroke)
		}
	}
	set(&c.st.tr, fmt.Sprint(mode, " Tr"))
}

func (e *textRun) glyph(g *glyph) {
	r := g.r
	if r == '\t' {
		r = ' '
	}
	fmt.Fprintf(&e.hex, "%04X", e.c.w.font(g.f).code(g.gid, r))
}

func (e *textRun) line(l *line) {
	x := l.x
	n := len(l.g)
	for n > 0 && (l.g[n-1].brk || isSpace(l.g[n-1].r)) {
		n--
	}
	placed := false // the text matrix is right for the current x
	dx := 0.0
	for i := 0; i < n; i++ {
		g := &l.g[i]
		s := g.span
		if s.Size <= 0 {
			continue
		}
		if !e.c.live(g) {
			// Everything of the same look up to here becomes one curve object.
			e.end()
			j, w := i, 0.0
			var out []scene.Seg
			for ; j < n && l.g[j].span == s && l.g[j].f == g.f; j++ {
				h := &l.g[j]
				out = append(out, curves(h, glyphMatrix(h, x+w, l.y).Then(e.matrix()))...)
				w += h.total()
			}
			e.outlines(s, out)
			x += w
			i = j - 1
			placed = false
			continue
		}
		e.begin()
		d := s.DX * s.Size
		if s.Rotate != 0 {
			e.style(g, 0)
			m := rotation(s.Rotate).Then(scene.Matrix{A: 1, D: 1, E: (x + d) * e.scale, F: (l.y + s.DY*s.Size) * e.scale}).Then(e.unit)
			e.place(m)
			e.glyph(g)
			e.show()
			placed = false
			x += g.total()
			continue
		}
		if !placed {
			e.show()
			e.style(g, s.DY*s.Size)
			e.place(scene.Matrix{A: 1, D: 1, E: (x + d) * e.scale, F: l.y * e.scale}.Then(e.unit))
			placed = true
		} else {
			e.style(g, s.DY*s.Size)
			e.shift(d-dx, s.Size)
		}
		dx = d
		e.glyph(g)
		if i < n-1 {
			e.shift(g.extra+g.kern, s.Size)
		}
		x += g.total()
	}
	e.show()
}

func (e *textRun) matrix() scene.Matrix { return scene.Matrix{A: e.scale, D: e.scale}.Then(e.unit) }

func glyphMatrix(g *glyph, x, y float64) scene.Matrix {
	s := g.span
	return rotation(s.Rotate).Then(scene.Matrix{A: 1, D: 1, E: x + s.DX*s.Size, F: y + s.DY*s.Size})
}

func curves(g *glyph, m scene.Matrix) []scene.Seg {
	if isSpace(g.r) {
		return nil
	}
	m = scene.Matrix{A: g.span.Size, D: g.span.Size}.Then(m)
	segs := g.f.Outline(g.gid)
	for i := range segs {
		for k := range segs[i].P {
			segs[i].P[k] = m.Apply(segs[i].P[k])
		}
	}
	return segs
}

func (e *textRun) outlines(s *scene.Span, segs []scene.Seg) {
	if len(segs) == 0 || s.Fill == nil && s.Stroke == nil {
		return
	}
	e.c.path(&scene.Path{Data: scene.PathData{Segs: segs, NonZero: true}, Fill: s.Fill, Stroke: s.Stroke,
		Opacity: 1 - e.key.opacity, Blend: e.key.blend})
}

func (c *content) decorate(l *line, m scene.Matrix, key gsKey) {
	x := l.x
	n := len(l.g)
	for n > 0 && (l.g[n-1].brk || isSpace(l.g[n-1].r)) {
		n--
	}
	for i := 0; i < n; {
		s, f, x0 := l.g[i].span, l.g[i].f, x
		for ; i < n && l.g[i].span == s; i++ {
			x += l.g[i].total()
		}
		end := x
		if i == n {
			end -= l.g[n-1].space + l.g[n-1].kern + l.g[n-1].extra
		}
		if !s.Underline && !s.Strike || s.Fill == nil && s.Stroke == nil {
			continue
		}
		bar := func(pos float64) {
			h := f.UnderlineThick * s.Size
			y := l.y + (pos+s.DY)*s.Size - h/2
			d := box(x0+s.DX*s.Size, y, end+s.DX*s.Size, y+h)
			for k := range d.Segs {
				d.Segs[k].P[0] = m.Apply(d.Segs[k].P[0])
			}
			if s.Stroke != nil {
				c.w.doc.Report.AddLength(s.Stroke.Color, d.Length())
			}
			c.path(&scene.Path{Data: *d, Fill: s.Fill, Stroke: s.Stroke, Opacity: 1 - key.opacity, Blend: key.blend})
		}
		if s.Underline {
			bar(f.UnderlinePos)
		}
		if s.Strike {
			bar(f.CapHeight * .4)
		}
	}
}

// track is a flattened path for text on a path.
type track struct {
	p      []scene.Point
	at     []float64
	length float64
	closed bool
}

func newTrack(d *scene.PathData) *track {
	t := &track{}
	add := func(p scene.Point) {
		if n := len(t.p); n > 0 {
			s := math.Hypot(p.X-t.p[n-1].X, p.Y-t.p[n-1].Y)
			if s < 1e-9 {
				return
			}
			t.length += s
		}
		t.p, t.at = append(t.p, p), append(t.at, t.length)
	}
loop:
	for i, s := range d.Segs {
		switch s.Kind {
		case scene.MoveTo:
			if i > 0 && t.length > 0 {
				break loop // the text follows the first subpath
			}
			t.p, t.at = nil, nil
			add(s.P[0])
		case scene.LineTo:
			add(s.P[0])
		case scene.CurveTo:
			if len(t.p) == 0 {
				continue
			}
			a := t.p[len(t.p)-1]
			for k := 1; k <= 48; k++ {
				u := float64(k) / 48
				v := 1 - u
				b0, b1, b2, b3 := v*v*v, 3*v*v*u, 3*v*u*u, u*u*u
				add(scene.Point{X: b0*a.X + b1*s.P[0].X + b2*s.P[1].X + b3*s.P[2].X, Y: b0*a.Y + b1*s.P[0].Y + b2*s.P[1].Y + b3*s.P[2].Y})
			}
		case scene.Close:
			if len(t.p) > 0 {
				add(t.p[0])
			}
		}
	}
	if n := len(t.p); n > 2 {
		t.closed = math.Hypot(t.p[0].X-t.p[n-1].X, t.p[0].Y-t.p[n-1].Y) < 1e-3
	}
	return t
}

// pos returns the point at a distance along the path; past the ends it goes on straight.
func (t *track) pos(s float64) scene.Point {
	if t.closed {
		s = math.Mod(s, t.length)
		if s < 0 {
			s += t.length
		}
	}
	lo, hi := 1, len(t.p)-1
	for lo < hi {
		m := (lo + hi) / 2
		if t.at[m] < s {
			lo = m + 1
		} else {
			hi = m
		}
	}
	a, b := t.p[lo-1], t.p[lo]
	k := (s - t.at[lo-1]) / (t.at[lo] - t.at[lo-1])
	return scene.Point{X: a.X + k*(b.X-a.X), Y: a.Y + k*(b.Y-a.Y)}
}

func (e *textRun) onPath(t *scene.Text, lines []line, tr *track) {
	c := e.c
	type piece struct {
		s    *scene.Span
		segs []scene.Seg
	}
	var out []piece
	for i := range lines {
		l := &lines[i]
		at := 0.0
		w := l.width * e.scale
		switch l.align {
		case scene.Center:
			at = (tr.length - w) / 2
		case scene.Right:
			at = tr.length - w
		case scene.Justify, scene.ForceJustify:
			if n := len(l.g); n > 1 && tr.length > w {
				for k := 0; k < n-1; k++ {
					l.g[k].extra += (tr.length - w) / e.scale / float64(n-1)
				}
			}
		}
		for k := range l.g {
			g := &l.g[k]
			s := g.span
			if g.brk || s.Size <= 0 {
				continue
			}
			adv := g.adv * e.scale
			// The direction is the chord under the glyph, which is smooth on polylines and corners.
			h := max(adv/2, .05)
			mid := at + adv/2 + s.DX*s.Size*e.scale
			a, b, p := tr.pos(mid-h), tr.pos(mid+h), tr.pos(mid)
			ux, uy, r := dir(a, b)
			at += g.total() * e.scale
			if !(r > 0) {
				continue
			}
			up := (l.y + s.DY*s.Size) * e.scale
			m := scene.Matrix{A: 1, D: 1, E: -adv / 2}.Then(rotation(s.Rotate)).
				Then(scene.Matrix{A: ux, B: uy, C: -uy, D: ux, E: p.X - uy*up, F: p.Y + ux*up})
			if PathText == PathTextCurves || !c.live(g) {
				segs := curves(g, scene.Matrix{A: e.scale, D: e.scale}.Then(m))
				if n := len(out); n > 0 && out[n-1].s == s {
					out[n-1].segs = append(out[n-1].segs, segs...)
				} else {
					out = append(out, piece{s, segs})
				}
				continue
			}
			e.begin()
			e.style(g, 0)
			e.place(m)
			e.glyph(g)
			e.show()
		}
		if len(l.g) > 0 && (l.g[0].span.Underline || l.g[0].span.Strike) {
			c.w.warn("Underlines of text on a path were left out.")
		}
	}
	e.end()
	for _, p := range out {
		e.outlines(p.s, p.segs)
	}
}
