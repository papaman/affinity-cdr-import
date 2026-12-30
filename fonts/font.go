// Package fonts finds installed TrueType and OpenType fonts and reads what a PDF writer needs
// from them: names, metrics, kerning, outlines and embeddable (subset) font programs.
package fonts

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf16"

	"cdr2affinity/scene"
)

// Source finds a font. exact is false when the family is not available and the result is a
// substitute. The font is nil only when there is no usable font at all.
type Source interface {
	Find(family string, bold, italic bool, weight int) (f *Font, exact bool)
}

// FallbackSource is implemented by sources that can find a font for a character that the wanted
// font does not have.
type FallbackSource interface {
	Fallback(r rune, bold, italic bool, weight int) *Font
}

// Info is the part of a font that the directory scanner reads (and caches).
type Info struct {
	Path     string
	Index    int      // number of the font in a .ttc collection
	Family   string   // Windows family (name 1), English
	Style    string   // name 2, English
	Full     string   // name 4, English
	PSName   string   // name 6
	Typo     string   `json:",omitempty"` // typographic family (name 16), English
	Families []string // all family names in all languages, folded
	Aliases  []string // full and PostScript names, folded
	Weight   int
	Width    int // 1..9, 5 = normal
	Italic   bool
	FSType   uint16
	Variable bool `json:",omitempty"`
	CFF      bool `json:",omitempty"`
}

// Font is one face. Everything beyond Info is read from the file at first use.
type Font struct {
	Info

	once    sync.Once
	loadErr error
	data    []byte
	tab     map[string][]byte

	UPM                          float64
	Ascent, Descent              float64 // em, descent is negative
	CapHeight                    float64
	UnderlinePos, UnderlineThick float64 // em, position is the centre of the line
	ItalicAngle                  float64
	BBox                         [4]float64 // em
	Fixed, Serif, Symbolic       bool
	NumGlyphs                    int

	nHM     int
	longLoc bool
	cmap    cmapTable
	mu      sync.Mutex
	gids    map[rune]uint16
	kerns   map[uint32]float64
	kernTab kerning
	cff     *cffFont
}

type reader []byte

func (b reader) u8(o int) int {
	if o < 0 || o >= len(b) {
		return 0
	}
	return int(b[o])
}
func (b reader) u16(o int) int {
	if o < 0 || o+2 > len(b) {
		return 0
	}
	return int(binary.BigEndian.Uint16(b[o:]))
}
func (b reader) i16(o int) int { return int(int16(b.u16(o))) }
func (b reader) u32(o int) int {
	if o < 0 || o+4 > len(b) {
		return 0
	}
	return int(binary.BigEndian.Uint32(b[o:]))
}
func (b reader) from(o int) reader {
	if o < 0 || o > len(b) {
		return nil
	}
	return b[o:]
}
func (b reader) sub(o, n int) reader {
	if o < 0 || n < 0 || o > len(b) || n > len(b)-o {
		return nil
	}
	return b[o : o+n]
}

func fold(s string) string {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@")
	return strings.NewReplacer(" ", "", "-", "", "_", "", "\u00a0", "").Replace(s)
}

type tableRef struct{ off, n int }

// readInfo reads the names and style of all fonts in a file without reading the outlines.
func readInfo(path string) ([]Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	at := func(off, n int) reader {
		if n <= 0 || n > 1<<24 {
			return nil
		}
		b := make([]byte, n)
		k, _ := f.ReadAt(b, int64(off))
		return b[:k]
	}
	hd := at(0, 4096)
	starts := []int{0}
	if string(hd.sub(0, 4)) == "ttcf" {
		n := hd.u32(8)
		if n > 256 {
			return nil, errors.New("bad collection")
		}
		starts = nil
		for i := 0; i < n; i++ {
			starts = append(starts, hd.u32(12+4*i))
		}
	}
	var out []Info
	for i, st := range starts {
		dir := hd.from(st)
		if len(dir) < 12+16*dir.u16(4) || len(dir) < 12 {
			dir = at(st, 12+16*64)
		}
		switch string(dir.sub(0, 4)) {
		case "\x00\x01\x00\x00", "OTTO", "true":
		default:
			continue
		}
		t := map[string]tableRef{}
		for k := 0; k < dir.u16(4); k++ {
			e := dir.sub(12+16*k, 16)
			if e == nil {
				break
			}
			t[string(e[:4])] = tableRef{e.u32(8), e.u32(12)}
		}
		get := func(tag string) reader { r := t[tag]; return at(r.off, r.n) }
		in := Info{Path: path, Index: i, Weight: 400, Width: 5}
		in.readNames(get("name"))
		if in.Family == "" {
			continue
		}
		mac := get("head").u16(44)
		in.Italic = mac&2 != 0
		if mac&1 != 0 {
			in.Weight = 700
		}
		if o := get("OS/2"); len(o) >= 64 {
			if w := o.u16(4); w > 0 && w < 10 {
				in.Weight = w * 100
			} else if w > 0 && w <= 1000 {
				in.Weight = w
			}
			if w := o.u16(6); w >= 1 && w <= 9 {
				in.Width = w
			}
			in.FSType = uint16(o.u16(8))
			sel := o.u16(62)
			in.Italic = in.Italic || sel&1 != 0 || sel&0x200 != 0
			// Some old bold fonts carry weight 400 in a family where the regular has it too.
			if sel&0x20 != 0 && in.Weight < 600 {
				in.Weight = 700
			}
		}
		_, in.Variable = t["fvar"]
		_, c1 := t["CFF "]
		_, c2 := t["CFF2"]
		_, gl := t["glyf"]
		in.CFF = c1 || c2
		if !in.CFF && !gl {
			continue // bitmap-only font
		}
		out = append(out, in)
	}
	return out, nil
}

func (in *Info) readNames(b reader) {
	n, base := b.u16(2), b.u16(4)
	rank := map[int]int{}
	seen, seenA := map[string]bool{}, map[string]bool{}
	for i := 0; i < n; i++ {
		e := b.sub(6+12*i, 12)
		if e == nil {
			break
		}
		plat, enc, lang, id := e.u16(0), e.u16(2), e.u16(4), e.u16(6)
		if id != 1 && id != 2 && id != 4 && id != 6 && id != 16 && id != 21 {
			continue
		}
		raw := b.sub(base+e.u16(10), e.u16(8))
		var s string
		r := 0 // how well this record suits as the English name
		switch plat {
		case 0, 3:
			if plat == 3 && enc > 1 && enc != 10 {
				continue
			}
			u := make([]uint16, len(raw)/2)
			for k := range u {
				u[k] = uint16(raw.u16(2 * k))
			}
			s = string(utf16.Decode(u))
			switch {
			case plat == 3 && lang == 0x409:
				r = 5
			case plat == 3 && lang&0xff == 9:
				r = 4
			case plat == 0:
				r = 2
			default:
				r = 1
			}
		case 1:
			if enc != 0 || lang != 0 {
				continue
			}
			ascii := true
			for _, c := range raw {
				ascii = ascii && c < 128
			}
			if !ascii {
				continue
			}
			s, r = string(raw), 3
		}
		s = strings.TrimSpace(strings.TrimRight(s, "\x00"))
		if s == "" {
			continue
		}
		if k := fold(s); id == 1 || id == 16 || id == 21 {
			if !seen[k] {
				seen[k] = true
				in.Families = append(in.Families, k)
			}
		} else if id == 4 || id == 6 {
			if !seenA[k] {
				seenA[k] = true
				in.Aliases = append(in.Aliases, k)
			}
		}
		if r > rank[id] {
			rank[id] = r
			switch id {
			case 1:
				in.Family = s
			case 2:
				in.Style = s
			case 4:
				in.Full = s
			case 6:
				in.PSName = s
			case 16:
				in.Typo = s
			}
		}
	}
	if in.Family == "" {
		in.Family = in.Typo
	}
	ps := strings.Map(func(r rune) rune {
		if r <= 32 || r > 126 || strings.ContainsRune("[](){}<>/%", r) {
			return -1
		}
		return r
	}, in.PSName)
	if ps == "" {
		ps = strings.Map(func(r rune) rune {
			if r > 126 || r <= 32 || strings.ContainsRune("[](){}<>/%", r) {
				return -1
			}
			return r
		}, in.Family)
	}
	if ps == "" {
		ps = "Font"
	}
	in.PSName = ps
}

// Open reads all faces of one font file.
func Open(path string) ([]*Font, error) {
	in, err := readInfo(path)
	if err != nil {
		return nil, err
	}
	var out []*Font
	for _, i := range in {
		out = append(out, &Font{Info: i})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no usable font", path)
	}
	return out, nil
}

// Load reads the font file; all other methods need it. It is cheap to call again.
func (f *Font) Load() error {
	f.once.Do(func() { f.loadErr = f.load() })
	return f.loadErr
}

func (f *Font) load() error {
	fh, err := os.Open(f.Path)
	if err != nil {
		return err
	}
	defer fh.Close()
	data, err := io.ReadAll(fh)
	if err != nil {
		return err
	}
	b := reader(data)
	st := 0
	if string(b.sub(0, 4)) == "ttcf" {
		st = b.u32(12 + 4*f.Index)
	}
	f.data = data
	f.tab = map[string][]byte{}
	for k, d := 0, b.from(st); k < d.u16(4); k++ {
		e := d.sub(12+16*k, 16)
		if e == nil {
			break
		}
		off, n := e.u32(8), e.u32(12)
		if off < len(b) && n > len(b)-off {
			n = len(b) - off
		}
		if t := b.sub(off, n); t != nil {
			f.tab[string(e[:4])] = t[:len(t):len(t)]
		}
	}
	head, hhea, os2, post := f.t("head"), f.t("hhea"), f.t("OS/2"), f.t("post")
	f.UPM = float64(head.u16(18))
	f.NumGlyphs = f.t("maxp").u16(4)
	if f.UPM == 0 || f.NumGlyphs == 0 {
		return fmt.Errorf("%s: damaged font", f.Path)
	}
	em := func(v int) float64 { return float64(v) / f.UPM }
	for i := range f.BBox {
		f.BBox[i] = em(head.i16(36 + 2*i))
	}
	f.longLoc = head.i16(50) != 0
	f.nHM = hhea.u16(34)
	f.Ascent, f.Descent = em(hhea.i16(4)), em(hhea.i16(6))
	if len(os2) >= 78 {
		if a, d := em(os2.u16(74)), em(os2.u16(76)); a > 0 {
			f.Ascent, f.Descent = a, -d // Windows programs use the win metrics
		}
		if len(os2) >= 90 {
			f.CapHeight = em(os2.i16(88))
		}
		cls := os2.u8(30)
		f.Serif = cls >= 1 && cls <= 5 || cls == 7 || os2.u8(32) == 2 && os2.u8(33) > 1 && os2.u8(33) < 11
	}
	if f.CapHeight == 0 {
		f.CapHeight = 0.7
	}
	f.ItalicAngle = float64(int32(post.u32(4))) / 65536
	f.UnderlinePos, f.UnderlineThick = em(post.i16(8)), em(post.i16(10))
	if f.UnderlineThick <= 0 || f.UnderlineThick > 0.3 {
		f.UnderlineThick = 0.05
	}
	if f.UnderlinePos >= 0 || f.UnderlinePos < -0.5 {
		f.UnderlinePos = -0.1
	}
	f.Fixed = post.u32(12) != 0
	f.cmap = pickCmap(f.t("cmap"))
	f.Symbolic = f.cmap.symbol
	f.gids = map[rune]uint16{}
	f.kerns = map[uint32]float64{}
	f.kernTab = readKerning(f.t("GPOS"), f.t("kern"))
	if c := f.t("CFF "); c != nil {
		f.cff, err = parseCFF(c, false)
	} else if c := f.t("CFF2"); c != nil {
		f.cff, err = parseCFF(c, true)
	} else if f.t("glyf") == nil || f.t("loca") == nil {
		err = fmt.Errorf("%s: no outlines", f.Path)
	}
	return err
}

func (f *Font) t(tag string) reader { return f.tab[tag] }

// GlyphID returns 0 when the font has no glyph for the character.
func (f *Font) GlyphID(r rune) uint16 {
	if f.Load() != nil {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if g, ok := f.gids[r]; ok {
		return g
	}
	g := f.cmap.lookup(r)
	if g == 0 && f.cmap.symbol {
		if r < 256 {
			g = f.cmap.lookup(0xF000 + r)
		} else if r >= 0xF000 && r < 0xF100 {
			g = f.cmap.lookup(r - 0xF000)
		}
	}
	if g == 0 {
		switch r { // characters that look the same
		case 0xA0, 0x2002, 0x2003, 0x2009, 0x202F:
			g = f.cmap.lookup(' ')
		case 0x2011, 0x2010, 0xAD:
			g = f.cmap.lookup('-')
		case 0x3BC:
			g = f.cmap.lookup(0xB5)
		case 0xB5:
			g = f.cmap.lookup(0x3BC)
		case 0x2126:
			g = f.cmap.lookup(0x3A9)
		case 0x2206:
			g = f.cmap.lookup(0x394)
		}
	}
	if g >= f.NumGlyphs {
		g = 0
	}
	f.gids[r] = uint16(g)
	return uint16(g)
}

// Advance is the width of a glyph in em.
func (f *Font) Advance(gid uint16) float64 {
	if f.Load() != nil || f.nHM == 0 {
		return 0
	}
	i := int(gid)
	if i >= f.nHM {
		i = f.nHM - 1
	}
	return float64(f.t("hmtx").u16(4*i)) / f.UPM
}

// Kern is the pair kerning in em (negative = closer).
func (f *Font) Kern(a, b uint16) float64 {
	if f.Load() != nil || a == 0 || b == 0 {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	k := uint32(a)<<16 | uint32(b)
	v, ok := f.kerns[k]
	if !ok {
		v = float64(f.kernTab.pair(int(a), int(b))) / f.UPM
		f.kerns[k] = v
	}
	return v
}

// CanEmbed reports whether the licence bits allow embedding of outlines, and of a subset.
func (f *Font) CanEmbed() (embed, subset bool) {
	return f.FSType&0xF != 2 && f.FSType&0x200 == 0, f.FSType&0x100 == 0
}

// Outline returns the glyph in em units, y up. Fill it with the nonzero rule.
func (f *Font) Outline(gid uint16) []scene.Seg {
	if f.Load() != nil {
		return nil
	}
	var p pen
	p.k = 1 / f.UPM
	if f.cff != nil {
		f.cff.outline(int(gid), &p)
	} else {
		f.glyf(int(gid), scene.Identity, &p, 0)
	}
	p.close()
	return p.segs
}

type pen struct {
	segs []scene.Seg
	open bool
	cur  scene.Point // font units
	k    float64
}

func (p *pen) pt(a scene.Point) scene.Point { return scene.Point{X: a.X * p.k, Y: a.Y * p.k} }
func (p *pen) move(a scene.Point) {
	p.close()
	p.segs = append(p.segs, scene.Seg{Kind: scene.MoveTo, P: [3]scene.Point{p.pt(a)}})
	p.open, p.cur = true, a
}
func (p *pen) line(a scene.Point) {
	p.segs = append(p.segs, scene.Seg{Kind: scene.LineTo, P: [3]scene.Point{p.pt(a)}})
	p.cur = a
}
func (p *pen) curve(a, b, c scene.Point) {
	p.segs = append(p.segs, scene.Seg{Kind: scene.CurveTo, P: [3]scene.Point{p.pt(a), p.pt(b), p.pt(c)}})
	p.cur = c
}
func (p *pen) quad(q, e scene.Point) {
	s := p.cur
	p.curve(scene.Point{X: s.X + 2*(q.X-s.X)/3, Y: s.Y + 2*(q.Y-s.Y)/3},
		scene.Point{X: e.X + 2*(q.X-e.X)/3, Y: e.Y + 2*(q.Y-e.Y)/3}, e)
}
func (p *pen) close() {
	if p.open {
		p.segs = append(p.segs, scene.Seg{Kind: scene.Close})
	}
	p.open = false
}
