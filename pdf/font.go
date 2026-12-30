package pdf

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf16"

	"cdr2affinity/fonts"
	"cdr2affinity/scene"
)

type findKey struct {
	family       string
	bold, italic bool
	weight       int
}

type foundFont struct{ f *fonts.Font }

// pdfFont collects the glyphs of one embedded font; it is written at the end of the file.
type pdfFont struct {
	f      *fonts.Font
	id     int
	name   string
	curves bool // cannot be live text
	embed  bool
	subset bool
	codes  map[codeKey]uint16
	text   map[uint16]rune   // code -> character
	gids   map[uint16]uint16 // code -> glyph
	next   int               // next code for a glyph that stands for a second character
}

type codeKey struct {
	gid uint16
	r   rune
}

func (w *writer) find(s *scene.Span) *fonts.Font {
	k := findKey{s.Font, s.Bold, s.Italic, s.Weight}
	if r, ok := w.found[k]; ok {
		return r.f
	}
	var f *fonts.Font
	exact := false
	if w.fs != nil {
		f, exact = w.fs.Find(s.Font, s.Bold, s.Italic, s.Weight)
	}
	if f != nil && f.Load() != nil {
		w.warn("The font %q is damaged and could not be read.", s.Font)
		f, exact = nil, true
		if g, _ := w.fs.Find("Arial", s.Bold, s.Italic, s.Weight); g != nil && g.Load() == nil {
			f = g
		}
	}
	want := s.Weight
	if want == 0 {
		want = 400
		if s.Bold {
			want = 700
		}
	}
	switch {
	case f == nil && exact:
	case f == nil:
		w.warn("The font %q is not installed and there is no other font to use: its text is missing.", s.Font)
	case !exact:
		w.warn("The font %q is not installed on this computer. The text was set in %q; letter shapes and widths can differ.", s.Font, f.Full)
	case f.Italic != s.Italic && s.Italic || math.Abs(float64(f.Weight-want)) > 250 && (s.Bold || s.Weight != 0):
		w.warn("The font %q has no style like the one in the drawing (weight %d, italic %t). %q was used.", s.Font, want, s.Italic, f.Full)
	}
	w.found[k] = &foundFont{f}
	return f
}

func (w *writer) font(f *fonts.Font) *pdfFont {
	p, ok := w.fonts[f]
	if ok {
		return p
	}
	p = &pdfFont{f: f, codes: map[codeKey]uint16{}, text: map[uint16]rune{}, gids: map[uint16]uint16{}, next: f.NumGlyphs}
	w.fonts[f] = p
	p.embed, p.subset = f.CanEmbed()
	p.subset = p.subset && Subset
	switch {
	case f.Kind() == fonts.NoProgram:
		p.curves = true
		w.warn("The font %q has a format that a PDF file cannot hold. Its text was converted to curves.", f.Full)
	case !p.embed && RestrictedFonts == RestrictedCurves:
		p.curves = true
		w.warn("The licence of the font %q does not allow embedding. Its text was converted to curves.", f.Full)
	}
	if !p.curves {
		p.id = w.alloc()
		p.name = w.name("F")
		w.fontList = append(w.fontList, p)
	}
	return p
}

// code returns the character code of a glyph. The code is the glyph number, except when one
// glyph stands for several characters (Latin A and Greek Alpha in some fonts): then the second
// character gets a code of its own, so that the text keeps its meaning.
func (p *pdfFont) code(gid uint16, r rune) uint16 {
	k := codeKey{gid, r}
	if c, ok := p.codes[k]; ok {
		return c
	}
	c := p.f.CID(gid)
	if _, taken := p.text[c]; taken && p.f.Kind() == fonts.TrueType && gid != 0 && p.next < 0xFFFF {
		c = uint16(p.next)
		p.next++
	}
	p.codes[k] = c
	if _, taken := p.text[c]; !taken {
		p.text[c] = r
	}
	p.gids[c] = gid
	return c
}

func (w *writer) writeFont(p *pdfFont) {
	f := p.f
	var codes []int
	used := map[uint16]bool{}
	for c, g := range p.gids {
		codes = append(codes, int(c))
		used[g] = true
	}
	sort.Ints(codes)
	base := f.PSName
	if p.embed && p.subset && SubsetTag {
		h := uint32(2166136261)
		for _, c := range codes {
			h = (h ^ uint32(p.gids[uint16(c)])) * 16777619
		}
		tag := make([]byte, 6)
		for i := range tag {
			tag[i] = 'A' + byte(h%26)
			h /= 26
		}
		base = string(tag) + "+" + base
	}
	name := pdfName(base)

	var widths strings.Builder
	for i := 0; i < len(codes); {
		j := i
		fmt.Fprintf(&widths, " %d[", codes[i])
		for ; j < len(codes) && codes[j]-codes[i] == j-i; j++ {
			if j > i {
				widths.WriteByte(' ')
			}
			widths.WriteString(dec(1000*f.Advance(p.gids[uint16(codes[j])]), 2))
		}
		widths.WriteByte(']')
		i = j
	}

	var cm strings.Builder
	cm.WriteString("/CIDInit/ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo<</Registry(Adobe)/Ordering(UCS)/Supplement 0>>def\n" +
		"/CMapName/Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000><FFFF>\nendcodespacerange\n")
	for i := 0; i < len(codes); i += 100 {
		part := codes[i:min(i+100, len(codes))]
		fmt.Fprintf(&cm, "%d beginbfchar\n", len(part))
		for _, c := range part {
			fmt.Fprintf(&cm, "<%04X><", c)
			for _, u := range utf16.Encode([]rune{p.text[uint16(c)]}) {
				fmt.Fprintf(&cm, "%04X", u)
			}
			cm.WriteString(">\n")
		}
		cm.WriteString("endbfchar\n")
	}
	cm.WriteString("endcmap\nCMapName currentdict/CMap defineresource pop\nend\nend\n")
	uni := w.alloc()
	w.flateStream(uni, "", []byte(cm.String()))

	file := ""
	sub, mapping := "/CIDFontType2", ""
	if f.Kind() == fonts.TrueType {
		mapping = "/CIDToGIDMap/Identity"
		if p.next > f.NumGlyphs {
			m := make([]byte, 2*p.next)
			for _, c := range codes {
				g := p.gids[uint16(c)]
				m[2*c], m[2*c+1] = byte(g>>8), byte(g)
			}
			id := w.alloc()
			w.flateStream(id, "", m)
			mapping = "/CIDToGIDMap " + ref(id)
		}
	} else {
		sub = "/CIDFontType0"
	}
	if p.embed {
		if !p.subset {
			used = nil
		}
		prog := f.Program(used)
		id := w.alloc()
		if f.Kind() == fonts.TrueType {
			w.flateStream(id, fmt.Sprintf("/Length1 %d", len(prog)), prog)
			file = "/FontFile2 " + ref(id)
		} else {
			w.flateStream(id, "/Subtype/CIDFontType0C", prog)
			file = "/FontFile3 " + ref(id)
		}
	}
	flags := 32
	if f.Symbolic {
		flags = 4
	}
	for i, on := range []bool{f.Fixed, f.Serif, false, false, false, false, f.Italic} {
		if on {
			flags |= 1 << i
		}
	}
	family := f.Family
	if f.Typo != "" {
		family = f.Typo
	}
	stretch := []string{"UltraCondensed", "ExtraCondensed", "Condensed", "SemiCondensed", "Normal", "SemiExpanded", "Expanded", "ExtraExpanded", "UltraExpanded"}[min(max(f.Width, 1), 9)-1]
	desc := w.alloc()
	w.object(desc, fmt.Sprintf("<</Type/FontDescriptor/FontName%s/FontFamily%s/FontStretch/%s/FontWeight %d/Flags %d/FontBBox[%s]/ItalicAngle %s/Ascent %s/Descent %s/CapHeight %s/StemV %d%s>>",
		name, textString(family), stretch, min(max((f.Weight+50)/100*100, 100), 900), flags,
		nums(0, 1000*f.BBox[0], 1000*f.BBox[1], 1000*f.BBox[2], 1000*f.BBox[3]),
		dec(f.ItalicAngle, 2), dec(1000*f.Ascent, 0), dec(1000*f.Descent, 0), dec(1000*f.CapHeight, 0), 50+f.Weight*f.Weight/4000, file))
	cid := w.alloc()
	w.object(cid, fmt.Sprintf("<</Type/Font/Subtype%s/BaseFont%s/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/FontDescriptor %s/DW 1000/W[%s]%s>>",
		sub, name, ref(desc), strings.TrimSpace(widths.String()), mapping))
	w.object(p.id, fmt.Sprintf("<</Type/Font/Subtype/Type0/BaseFont%s/Encoding/Identity-H/DescendantFonts[%s]/ToUnicode %s>>", name, ref(cid), ref(uni)))
}
