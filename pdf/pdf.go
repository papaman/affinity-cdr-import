// Package pdf writes a scene as a PDF file that Affinity Designer imports as editable objects.
package pdf

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"fmt"
	"io"
	"math"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"cdr2affinity/fonts"
	"cdr2affinity/scene"
)

type GradientStyle int

const (
	GradientPattern GradientStyle = iota // shading pattern as the fill colour of the path
	GradientClip                         // clip path plus "sh"
)

type RestrictedStyle int

const (
	RestrictedCurves      RestrictedStyle = iota // text in a font that must not be embedded becomes curves
	RestrictedNotEmbedded                        // live text that only names the font (needs the installed font)
)

type PathTextStyle int

const (
	PathTextGlyphs PathTextStyle = iota // live text, one letter at a time
	PathTextCurves                      // outlines
)

// Choices that depend on how Affinity imports them. Set them before calling Write.
var (
	Gradients       = GradientPattern
	RestrictedFonts = RestrictedCurves
	PathText        = PathTextGlyphs

	// HairlineWidth replaces stroke width 0. A PDF line of width 0 is "the thinnest line of the
	// device": Affinity shows it as no visible line. 0.25 pt is a real line that Affinity shows as
	// a round number and that RIPs with cut-line support take as a contour (they go by the spot name).
	HairlineWidth = 0.25

	// StrokeBehindMax: outlines behind the fill up to this width (points) are written as one
	// fill-and-stroke object, which paints the outline in front. Wider ones become a group of an
	// outline object and a fill object, because the look would change too much.
	StrokeBehindMax = 0.5

	// NibTransform draws calligraphic pens as a stroke under a non-uniform matrix (one object,
	// exact look). When false, they become round pens of the mean width.
	NibTransform = true

	// TileImages: bitmap fills with at most this many tiles are written as clipped images;
	// more tiles, or 0, give a PDF tiling pattern.
	TileImages = 300

	// ClipForm puts the content of a PowerClip in one Form directly inside its clipping path. When
	// false, the objects stand inside the clipping path one by one.
	ClipForm = true

	// UnitForm puts a transparent object with fill and outline in a Form that carries the
	// transparency. When false, it is one fill-and-stroke object with that opacity, and many
	// programs show the fill through the inner half of the outline.
	UnitForm = true

	Kerning    = true // pair kerning in live text
	SubsetTag  = true // "ABCDEF+" in front of the names of subset fonts
	Subset     = true // embed only the used glyphs
	ConicSteps = 90   // colour steps from start to end of a conical gradient
)

// Write writes the document. It adds notes to doc.Warnings, sets Report.Fonts and adds the outlines of
// text to the lengths in Report.Spots.
func Write(out io.Writer, doc *scene.Document, fs fonts.Source) error {
	// With gigabytes of pixels in memory, the default setting lets the garbage grow to the same size.
	defer debug.SetGCPercent(debug.SetGCPercent(25))
	w := &writer{out: bufio.NewWriterSize(out, 1<<20), doc: doc, fs: fs,
		interned: map[string]string{}, images: map[*scene.ImageData]string{}, spots: map[string]string{},
		fonts: map[*fonts.Font]*pdfFont{}, found: map[findKey]*foundFont{}, warned: map[string]bool{}}
	w.write()
	doc.Report.Fonts = w.fontUses()
	if w.err == nil {
		w.err = w.out.Flush()
	}
	return w.err
}

type writer struct {
	out      *bufio.Writer
	pos      int64
	off      []int64 // file offset of object i+1
	err      error
	doc      *scene.Document
	fs       fonts.Source
	extent   float64 // half size of the Form boxes
	names    int
	interned map[string]string // body -> "name ref"
	images   map[*scene.ImageData]string
	spots    map[string]string // spot name -> resource name
	fonts    map[*fonts.Font]*pdfFont
	fontList []*pdfFont
	found    map[findKey]*foundFont
	used     []*foundFont // fonts of visible text, in document order
	warned   map[string]bool
	zpool    []*zlib.Writer
}

func (w *writer) warn(format string, a ...any) {
	s := fmt.Sprintf(format, a...)
	if !w.warned[s] {
		w.warned[s] = true
		w.doc.Warnings = append(w.doc.Warnings, s)
	}
}

func (w *writer) Write(b []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := w.out.Write(b)
	w.pos += int64(n)
	w.err = err
	return n, err
}

func (w *writer) alloc() int { w.off = append(w.off, 0); return len(w.off) }

func (w *writer) begin(id int) {
	w.off[id-1] = w.pos
	fmt.Fprintf(w, "%d 0 obj\n", id)
}

func (w *writer) object(id int, body string) {
	w.begin(id)
	io.WriteString(w, body)
	io.WriteString(w, "\nendobj\n")
}

func (w *writer) stream(id int, dict string, data []byte) {
	w.begin(id)
	fmt.Fprintf(w, "<<%s/Length %d>>stream\n", dict, len(data))
	w.Write(data)
	io.WriteString(w, "\nendstream\nendobj\n")
}

func (w *writer) flateStream(id int, dict string, data []byte) {
	var b bytes.Buffer
	z := w.deflater(&b)
	z.Write(data)
	z.Close()
	w.zpool = append(w.zpool, z)
	w.stream(id, dict+"/Filter/FlateDecode", b.Bytes())
}

func (w *writer) deflater(b io.Writer) *zlib.Writer {
	if n := len(w.zpool); n > 0 {
		z := w.zpool[n-1]
		w.zpool = w.zpool[:n-1]
		z.Reset(b)
		return z
	}
	return zlib.NewWriter(b)
}

func ref(id int) string { return strconv.Itoa(id) + " 0 R" }

func (w *writer) name(prefix string) string {
	w.names++
	return prefix + strconv.Itoa(w.names)
}

// num writes a coordinate: at most three decimals, about 0.0004 mm.
func num(v float64) string { return dec(v, 3) }

func dec(v float64, p int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	s := strconv.FormatFloat(v, 'f', p, 64)
	if strings.IndexByte(s, '.') >= 0 {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	switch {
	case s == "-0" || s == "":
		return "0"
	case strings.HasPrefix(s, "0."):
		return s[1:]
	case strings.HasPrefix(s, "-0."):
		return "-" + s[2:]
	}
	return s
}

func nums(p int, v ...float64) string {
	var b strings.Builder
	for i, x := range v {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(dec(x, p))
	}
	return b.String()
}

func matrix(m scene.Matrix) string {
	return nums(7, m.A, m.B, m.C, m.D) + " " + nums(4, m.E, m.F)
}

// pdfName escapes a name; other than ASCII is written as the bytes of UTF-8.
func pdfName(s string) string {
	var b strings.Builder
	b.WriteByte('/')
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 32 || c >= 127 || strings.IndexByte("()<>[]{}/%#", c) >= 0 {
			fmt.Fprintf(&b, "#%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// textString is a PDF text string in UTF-16BE.
func textString(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteByte('>')
	return b.String()
}

func (w *writer) write() {
	w.extent = extent(w.doc)
	io.WriteString(w, "%PDF-1.7\n%\xE2\xE3\xCF\xD3\n")
	catalog, pages, info := w.alloc(), w.alloc(), w.alloc()
	var kids, ocgs, off, locked, noPrint, labels []string
	named := false
	for i, p := range w.doc.Pages {
		c := w.newContent()
		for _, l := range p.Layers {
			id := w.alloc()
			state := "ON"
			if l.NoPrint {
				state = "OFF"
				noPrint = append(noPrint, ref(id))
			}
			name := l.Name
			if name == "" {
				name = "Layer"
			}
			w.object(id, fmt.Sprintf("<</Type/OCG/Name%s/Usage<</Print<</PrintState/%s>>>>>>", textString(name), state))
			ocgs = append(ocgs, ref(id))
			if l.Hidden {
				off = append(off, ref(id))
			}
			if l.Locked {
				locked = append(locked, ref(id))
			}
			n := w.name("L")
			c.use("Properties", n, ref(id))
			c.op("/OC /" + n + " BDC")
			c.nodes(l.Children)
			c.gs(gsKey{})
			c.op("EMC")
		}
		body := w.alloc()
		w.stream(body, "/Filter/FlateDecode", c.finish())
		id := w.alloc()
		v := scene.Rect{X1: max(p.Width, 1), Y1: max(p.Height, 1)}
		if p.View != nil {
			v = *p.View
		}
		w.object(id, fmt.Sprintf("<</Type/Page/Parent %s/MediaBox[%s %s %s %s]/Contents %s/Resources%s>>",
			ref(pages), num(v.X0), num(v.Y0), num(v.X1), num(v.Y1), ref(body), c.resources()))
		kids = append(kids, ref(id))
		if p.Name != "" {
			named = true
			labels = append(labels, fmt.Sprintf("%d<</P%s>>", i, textString(p.Name)))
		} else {
			labels = append(labels, fmt.Sprintf("%d<</S/D/St %d>>", i, i+1))
		}
	}
	for _, f := range w.fontList {
		w.writeFont(f)
	}
	w.object(pages, fmt.Sprintf("<</Type/Pages/Kids[%s]/Count %d>>", strings.Join(kids, " "), len(kids)))
	cat := "<</Type/Catalog/Pages " + ref(pages)
	if named {
		cat += "/PageLabels<</Nums[" + strings.Join(labels, "") + "]>>"
	}
	if len(ocgs) > 0 {
		all := strings.Join(ocgs, " ")
		cat += "/OCProperties<</OCGs[" + all + "]/D<</Order[" + all + "]"
		if off != nil {
			cat += "/OFF[" + strings.Join(off, " ") + "]"
		}
		if locked != nil {
			cat += "/Locked[" + strings.Join(locked, " ") + "]"
		}
		if noPrint != nil {
			cat += "/AS[<</Event/Print/Category[/Print]/OCGs[" + strings.Join(noPrint, " ") + "]>>]"
		}
		cat += ">>>>"
	}
	w.object(catalog, cat+">>")
	w.object(info, "<</Title"+textString(w.doc.Title)+"/Producer(cdr2affinity)/Creator(CorelDRAW)>>")
	start := w.pos
	if start > 9999999999 && w.err == nil {
		w.err = fmt.Errorf("the PDF file is larger than 10 GB, which the format does not allow")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(w.off)+1)
	for _, o := range w.off {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	sum := md5.Sum([]byte(fmt.Sprint(w.doc.Title, start, w.off)))
	fmt.Fprintf(&b, "trailer<</Size %d/Root %s/Info %s/ID[<%X><%X>]>>\nstartxref\n%d\n%%%%EOF\n",
		len(w.off)+1, ref(catalog), ref(info), sum, sum, start)
	io.WriteString(w, b.String())
}

// intern writes an object once and returns its resource name.
func (c *content) intern(cat, prefix, body string) string {
	k := cat + body
	v, ok := c.w.interned[k]
	if !ok {
		id := c.w.alloc()
		c.w.object(id, body)
		v = c.w.name(prefix) + " " + ref(id)
		c.w.interned[k] = v
	}
	n, r, _ := strings.Cut(v, " ")
	c.use(cat, n, r)
	return n
}

// content is a content stream (page or Form) under construction, already compressed.
type content struct {
	w     *writer
	buf   bytes.Buffer
	z     *zlib.Writer
	res   map[string]map[string]string
	st    gstate
	stack []gstate
}

// gstate is what the stream has set so far; "" = not known, must be set before use.
type gstate struct {
	fill, stroke, width, cap, join, miter, dash string
	gs                                          gsKey
	font, tc, ts, tr                            string
}

type gsKey struct {
	opacity  float64 // transparency (1 - opacity), so that the zero value is the default state
	blend    string
	opF, opS bool
	smask    string // reference of a mask form
}

func (w *writer) newContent() *content {
	c := &content{w: w, res: map[string]map[string]string{}}
	c.z = w.deflater(&c.buf)
	return c
}

func (c *content) finish() []byte {
	c.z.Close()
	c.w.zpool = append(c.w.zpool, c.z)
	c.z = nil
	return c.buf.Bytes()
}

func (c *content) op(s string) { io.WriteString(c.z, s); c.z.Write([]byte{'\n'}) }

func (c *content) use(cat, name, ref string) {
	if c.res[cat] == nil {
		c.res[cat] = map[string]string{}
	}
	c.res[cat][name] = ref
}

func (c *content) resources() string {
	var b strings.Builder
	b.WriteString("<<")
	for _, k := range sorted(c.res) {
		b.WriteString("/" + k + "<<")
		for _, n := range sorted(c.res[k]) {
			b.WriteString("/" + n + " " + c.res[k][n])
		}
		b.WriteString(">>")
	}
	b.WriteString(">>")
	return b.String()
}

func sorted[V any](m map[string]V) []string {
	var l []string
	for k := range m {
		l = append(l, k)
	}
	sort.Strings(l)
	return l
}

func (c *content) push() { c.op("q"); c.stack = append(c.stack, c.st) }
func (c *content) pop() {
	c.op("Q")
	c.st = c.stack[len(c.stack)-1]
	c.stack = c.stack[:len(c.stack)-1]
}

func (c *content) set(cur *string, op string) {
	if op != "" && *cur != op {
		*cur = op
		c.op(op)
	}
}

func (c *content) gs(k gsKey) {
	if k == c.st.gs {
		return
	}
	c.st.gs = k
	bm, sm := k.blend, "/None"
	if bm == "" {
		bm = "Normal"
	}
	if k.smask != "" {
		sm = "<</S/Luminosity/G " + k.smask + ">>"
	}
	a := dec(1-k.opacity, 4)
	c.op("/" + c.intern("ExtGState", "G", fmt.Sprintf("<</Type/ExtGState/ca %s/CA %s/BM/%s/SMask%s/op %t/OP %t/OPM 1/AIS false>>",
		a, a, bm, sm, k.opF, k.opS)) + " gs")
}

func alpha(opacity float64, blend string) gsKey {
	if math.IsNaN(opacity) {
		opacity = 1
	}
	if blend == "Normal" || !blendModes[blend] {
		blend = ""
	}
	return gsKey{opacity: math.Round((1-min(max(opacity, 0), 1))*1e4) / 1e4, blend: blend}
}

var blendModes = map[string]bool{"Multiply": true, "Screen": true, "Overlay": true, "Darken": true,
	"Lighten": true, "ColorDodge": true, "ColorBurn": true, "HardLight": true, "SoftLight": true,
	"Difference": true, "Exclusion": true, "Hue": true, "Saturation": true, "Color": true, "Luminosity": true}

// everything is a box around all objects of the document.
func (w *writer) everything() scene.Rect {
	return scene.Rect{X0: -w.extent, Y0: -w.extent, X1: w.extent, Y1: w.extent}
}

// form writes a Form XObject. group is "" or the content of its Group dictionary.
func (w *writer) form(group string, b scene.Rect, draw func(*content)) (id int) {
	c := w.newContent()
	draw(c)
	data := c.finish()
	id = w.alloc()
	if group != "" {
		group = "/Group<<" + group + ">>"
	}
	w.stream(id, fmt.Sprintf("/Type/XObject/Subtype/Form/BBox[%s]%s/Resources%s/Filter/FlateDecode", nums(3, b.X0, b.Y0, b.X1, b.Y1), group, c.resources()), data)
	return id
}

// group paints a Form, which becomes a group in Affinity.
func (c *content) group(g gsKey, draw func(*content)) {
	attr := ""
	if g != (gsKey{}) {
		attr = "/S/Transparency"
	}
	id := c.w.form(attr, c.w.everything(), draw)
	n := "X" + strconv.Itoa(id)
	c.use("XObject", n, ref(id))
	c.gs(g)
	c.op("q /" + n + " Do Q")
}

func (c *content) nodes(l []scene.Node) {
	for _, n := range l {
		switch n := n.(type) {
		case *scene.Group:
			c.groupNode(n)
		case *scene.Path:
			c.path(n)
		case *scene.Text:
			c.text(n)
		case *scene.Image:
			c.image(n)
		}
	}
}

func (c *content) groupNode(g *scene.Group) {
	if len(g.Children) == 0 {
		return
	}
	k := alpha(g.Opacity, g.Blend)
	if g.Clip == nil {
		c.group(k, func(s *content) { s.nodes(g.Children) })
		return
	}
	if b := area(g.Clip); !(b.X1-b.X0 > 1e-3 && b.Y1-b.Y0 > 1e-3) {
		c.w.warn("The frame of a PowerClip is empty. What is inside cannot be seen and was left out.")
		return
	}
	inner, ok := g.Children[0].(*scene.Group)
	grouped := ok && len(g.Children) == 1 && inner.Clip == nil // is a Form already
	c.gs(gsKey{})
	c.push()
	c.clip(g.Clip)
	if k != (gsKey{}) || ClipForm && !grouped {
		c.group(k, func(s *content) { s.nodes(g.Children) })
	} else {
		c.nodes(g.Children)
	}
	c.pop()
}

// area returns the box around a path.
func area(d *scene.PathData) scene.Rect {
	return scene.Bounds([]scene.Node{&scene.Path{Data: *d, Fill: &scene.Fill{}}})
}

// extent returns the half size of a square around the origin that holds all objects.
func extent(doc *scene.Document) float64 {
	e := 30000.0
	pt := func(p scene.Point, pad float64) {
		if v := max(math.Abs(p.X), math.Abs(p.Y)) + pad; v > e && v < 1e8 {
			e = v
		}
	}
	data := func(d *scene.PathData, pad float64) {
		if d == nil {
			return
		}
		for _, s := range d.Segs {
			for _, p := range s.P {
				pt(p, pad)
			}
		}
	}
	var walk func([]scene.Node)
	walk = func(l []scene.Node) {
		for _, n := range l {
			switch n := n.(type) {
			case *scene.Group:
				data(n.Clip, 0)
				walk(n.Children)
			case *scene.Path:
				pad := 0.0
				if n.Stroke != nil {
					pad = n.Stroke.Width * max(n.Stroke.MiterLimit, 2)
					for i := range n.Stroke.Arrows {
						data(&n.Stroke.Arrows[i], 0)
					}
				}
				data(&n.Data, pad)
			case *scene.Image:
				for _, p := range []scene.Point{{}, {X: 1}, {Y: 1}, {X: 1, Y: 1}} {
					pt(n.M.Apply(p), 0)
				}
			case *scene.Text:
				r := n.W + n.H
				for _, p := range n.Paras {
					m := 0.0
					for _, s := range p.Spans {
						m = max(m, s.Size)
						r += float64(len(s.Text)) * s.Size * (1.5 + math.Abs(s.CharSpace))
					}
					r += m*max(p.LineHeight, 2) + p.SpaceBefore + p.SpaceAfter
				}
				o := n.M.Apply(scene.Point{})
				pt(o, r*max(math.Hypot(n.M.A, n.M.B), math.Hypot(n.M.C, n.M.D)))
				data(n.Path, r)
			}
		}
	}
	for _, p := range doc.Pages {
		pt(scene.Point{X: p.Width, Y: p.Height}, 0)
		for _, l := range p.Layers {
			walk(l.Children)
		}
	}
	return math.Ceil(e/1000+1) * 1000
}
