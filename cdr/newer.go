// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"cdr2affinity/scene"
)

// Files of CorelDRAW 2025 (2600) and 2026 (2700 and more) are read like those of 2024. No real
// file was available, so nothing is taken for granted here: added blocks are skipped, what is
// read is compared with the second copy of the same facts in the file (the style JSON and the
// box of each object), and everything unknown is put into one note.

const provenVersion = 2510 // CorelDRAW 2024: the newest layout proven with real files

func (b *builder) isNewer() bool { return b.version > provenVersion }

// isNewTag tells whether a number can be the version tag of a block added after CorelDRAW 2024.
func isNewTag(v uint32) bool { return v > provenVersion && v < 4000 && v%10 == 0 }

// newBlock gives the length with header of an added block at the start of b, 0 when there is none.
func newBlock(b []byte) int {
	if len(b) < 8 || !isNewTag(le32(b)) {
		return 0
	}
	n := le32(b[4:])
	if n == 0 || uint64(n) > uint64(len(b)-8) {
		return 0
	}
	return 8 + int(n)
}

// skipNew removes added blocks from the start of b.
func skipNew(b []byte) []byte {
	for n := newBlock(b); n > 0; n = newBlock(b) {
		b = b[n:]
	}
	return b
}

// skipNewEntries steps over added blocks in front of a transform. A transform that itself has a
// new tag is kept.
func skipNewEntries(b []byte) []byte {
	for n := newBlock(b); n > 0 && !(n >= 64 && b[8] == 8 && b[9] == 0); n = newBlock(b) {
		b = b[n:]
	}
	return b
}

// usable tells whether the result of json.Unmarshal can be used: a value of an unexpected kind is
// left out, the others are there.
func usable(err error) bool {
	var t *json.UnmarshalTypeError
	return err == nil || errors.As(err, &t)
}

// styleText gives the JSON of loda argument 0xc9, also when more data stands around it.
func styleText(a []byte) string {
	if n := le32(a[4:]); uint64(n) <= uint64(len(a)-8) && n > 0 && a[8] == '{' {
		return string(a[8 : 8+n])
	}
	if i := bytes.IndexByte(a, '{'); i >= 0 {
		var raw json.RawMessage
		if json.NewDecoder(bytes.NewReader(a[i:])).Decode(&raw) == nil {
			return string(raw)
		}
	}
	return ""
}

// pictureStart finds the header of the pixels in a bmp record without its id. It follows "RI" and
// 12 bytes, at 36 in all files seen.
func pictureStart(b []byte) int {
	const usual = 36
	header := func(o int) bool {
		if o+64 > len(b) {
			return false
		}
		h := b[o:]
		return le32(h) < 32 && le32(h[8:])-1 < 1<<20 && le32(h[12:])-1 < 1<<20 && le32(h[20:])-1 < 64
	}
	if !header(usual + riHeader) {
		for o := 0; o < min(len(b)-1, 1024); o++ {
			if b[o] == 'R' && b[o+1] == 'I' && header(o+riHeader) {
				return o + riHeader
			}
		}
	}
	return usual + riHeader
}

// longRedirect shortens a redirect that has more than the four known numbers.
func (c *container) longRedirect(k chunk) chunk {
	if n := len(k.body); n < 20 || n > 32 || n%4 != 0 {
		return k
	}
	s := chunk{id: k.id, body: k.body[:16]}
	si, off, n, ok := s.ref()
	if ok && n > 0 && si < len(c.streams) && c.streams[si] != nil && off+n <= int64(c.streams[si].f.UncompressedSize64) {
		return s
	}
	return k
}

// newer gathers what was not known in a file.
type newer struct {
	unknown  map[string]bool
	mismatch map[string]bool
}

func (w *newer) add(what string) {
	if w.unknown == nil {
		w.unknown = map[string]bool{}
	}
	w.unknown[what] = true
}

func (w *newer) differs(what string) {
	if w.mismatch == nil {
		w.mismatch = map[string]bool{}
	}
	w.mismatch[what] = true
}

func sortedKeys(m map[string]bool, most int) string {
	var s []string
	for k := range m {
		s = append(s, k)
	}
	sort.Strings(s)
	if len(s) > most {
		s = append(s[:most], fmt.Sprintf("%d more", len(s)-most))
	}
	return strings.Join(s, ", ")
}

// report gives one note for all of it, "" when everything was known.
func (w *newer) report() string {
	var out []string
	if len(w.unknown) > 0 {
		out = append(out, "The file has data of a newer CorelDRAW that this program does not know ("+sortedKeys(w.unknown, 12)+"); it was left out.")
	}
	if len(w.mismatch) > 0 {
		out = append(out, "Please check these with care, they may be wrong: "+sortedKeys(w.mismatch, 12)+".")
	}
	return strings.Join(out, " ")
}

var knownChunks = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Split("vrsn fver pref ptrt mcfg font stlt fild outl arrw bmp  bmpf doc  fnt  sytr page gobj layr grp  obj  lnkg lnkt "+
		"lgob loda trfl trfd ftil npps ppid ppdt flgs spid spnd bbox obbx usdn txsm txtj ttil guid olel ole2 filt otlt arrl filc bmpt styd", " ") {
		if s != "" {
			m[(s + "   ")[:4]] = true
		}
	}
	return m
}()

// scan looks for records that CorelDRAW 2024 does not have. Only those near objects matter; the
// others hold settings.
func (w *newer) scan(root []chunk) {
	var walk func(cs []chunk, inPage bool, depth int)
	walk = func(cs []chunk, inPage bool, depth int) {
		if depth > maxDepth {
			return
		}
		for _, k := range cs {
			if inPage && !knownChunks[k.id] {
				w.add(fmt.Sprintf("record %q", k.id))
			}
			if k.list && k.id != "stlt" {
				walk(k.children(), inPage || k.id == "page", depth+1)
			}
		}
	}
	walk(root, false, 0)
}

// chained tells whether whole blocks fill all of b.
func chained(b []byte) bool {
	some := len(b) > 0
	for len(b) >= 8 {
		n := uint64(le32(b[4:]))
		if n > uint64(len(b)-8) {
			return false
		}
		b = b[8+n:]
	}
	return some && len(b) == 0
}

// record prepares a document record: added blocks in front of its id are removed, others noted.
func (w *newer) record(id string, d []byte) []byte {
	known := map[uint32]bool{}
	what := ""
	switch id {
	case "fild":
		what, known = "fill", map[uint32]bool{0x960: true, block1300: true, block1600: true, block1700: true}
	case "outl":
		what, known = "outline", map[uint32]bool{1: true, 2: true, 3: true, 0x0b: true}
	case "mcfg":
		if newBlock(d) > 0 {
			// a page setup that only has a new tag itself is kept
			if s := skipNew(d); len(s) >= 20 {
				w.add(tagName("page setup", le32(d)))
				return s
			}
		}
		return d
	default:
		return d
	}
	note := func(tag uint32, _ []byte) bool {
		if !known[tag] {
			w.add(tagName(what, tag))
		}
		return true
	}
	// An id can look like a tag. The blocks behind it tell which one it is.
	if s := skipNew(d); len(s) >= 4 && len(s) < len(d) && !chained(d[4:]) && chained(s[4:]) {
		note(le32(d), nil)
		d = s
	}
	if len(d) < 4 {
		return d
	}
	blocks(d[4:], func(tag uint32, x []byte) bool {
		if id == "fild" && tag == block1300 && len(x) > 2 {
			blocks(x[2:], func(tag uint32, y []byte) bool {
				if tag == block1300 && newBlock(y) > 0 {
					note(le32(y), nil)
				}
				return note(tag, nil)
			})
		}
		if id == "outl" && newBlock(x) > 0 {
			note(le32(x), nil)
		}
		return note(tag, nil)
	})
	return d
}

func tagName(what string, tag uint32) string { return fmt.Sprintf("%s 0x%x", what, tag) }

// loda reads an object record and removes added blocks from its arguments.
func (w *newer) loda(d []byte) (object, bool) {
	if len(d) >= 4 && le32(d) != uint32(len(d)) {
		if s := skipNew(d); len(s) < len(d) {
			w.add(tagName("object", le32(d)))
			d = s
		}
	}
	o, ok := parseLoda(d)
	if !ok {
		return o, false
	}
	for id, a := range o.args {
		if !quietArgs[id] && id != 0x1f45 && id != 0x4ace && id != 0x32c8 && id != 0x32c9 && id != 0x4aba {
			w.add(fmt.Sprintf("setting 0x%04x", id))
			delete(o.args, id)
			continue
		}
		if newBlock(a) == 0 || id == 0x1e && fits(o.kind, a) {
			continue
		}
		w.add(tagName(fmt.Sprintf("setting 0x%04x with", id), le32(a)))
		o.args[id] = skipNew(a)
	}
	if a := o.args[0x1f40]; len(a) > 8 && le32(a) == block1300 && a[8] == 5 && le32(a[4:]) != 0x75 {
		w.add("transparency of another length")
	}
	if a := o.args[0x1e]; o.kind == 3 && !fits(3, a) {
		w.add("curve of another length")
	}
	return o, true
}

// fits tells whether geometry has just the length its own numbers ask for. Its first numbers are
// then no version tag.
func fits(kind uint32, a []byte) bool {
	switch kind {
	case 2:
		return len(a) == 20
	case 3, 0x14:
		return uint64(len(a)) == 4+9*uint64(le32(a))
	case 5:
		return len(a) >= 80 && uint64(len(a)) == 80+9*uint64(le32(a[72:]))
	}
	return false
}

// spline removes added blocks in front of the points of a spline.
func (w *newer) spline(d []byte) []byte {
	if len(d) >= 6 && len(d) == 6+12*int(binary.LittleEndian.Uint16(d)) || newBlock(d) == 0 {
		return d
	}
	w.add(tagName("spline", le32(d)))
	return skipNew(d)
}

// oddFill tells whether a fill record differs from the layout of CorelDRAW 2024 or has values that
// make no sense.
func oddFill(d []byte, f *fillStyle) (odd bool) {
	if f.bad || len(d) < 4 {
		return true
	}
	odd = true
	blocks(d[4:], func(tag uint32, x []byte) bool {
		if tag != block1300 {
			return true
		}
		switch {
		case f.typ == 0:
			odd = len(x) != 2
		case !chained(x[2:]):
		case f.typ == 1:
			blocks(x[2:], func(tag uint32, y []byte) bool {
				odd = tag != block1300 && odd || tag == block1300 && oddColor(readColorList(newRd(skipNew(y)), 0))
				return tag != block1300
			})
		case f.typ == 2:
			odd = f.grad.kind < 1 || f.grad.kind > 4
		default:
			odd = false
		}
		return false
	})
	return odd
}

// oddLine is the same for an outline record.
func oddLine(d []byte, l *lineStyle) bool {
	if l.bad || len(d) < 4 {
		return true
	}
	size, color := false, false
	blocks(d[4:], func(tag uint32, x []byte) bool {
		switch x := skipNew(x); tag {
		case 1:
			size = len(x) == 130
		case 2:
			color = !oddColor(readColorList(newRd(x), 0))
		}
		return true
	})
	return !size || !color || l.typ&7 == 0 || l.typ > 0x3f || l.cap > 2 || l.join > 2 || l.width < 0 || l.stretch < 0
}

func oddColor(l colorList) bool {
	if l.name != "" {
		return false
	}
	if l.has && (l.model == 1 || l.model == 2) { // percent
		for v := l.value; v != 0; v >>= 8 {
			if v&0xff > 100 {
				return true
			}
		}
	}
	return !l.has
}

// compare checks fill and outline against the JSON of the object, which tells the same in names
// and not in places. They agree on every object of the 2024 samples. A record that is read like one
// of 2024 is kept when they differ, for the JSON knows no dashes, arrows and patterns; there is
// only a note. The JSON is used when the record is odd, and when it alone knows the name of a spot
// colour: a cut line must not be lost. A spot colour that was read is never given up for a plain one.
func (w *newer) compare(s *style, js *jsonStyle) {
	if s.fill != nil && !s.fill.bad && js.ownFill {
		f := js.Fill.style()
		if f != nil && !f.bad && (f.typ != s.fill.typ || f.typ != 0 && (js.ownFillColor || s.fill.odd) && !sameColor(f.c1, s.fill.c1) &&
			!(f.typ == 2 && sameColor(f.c1, s.fill.c2))) { // either end of a gradient can be the first
			switch {
			case s.fill.odd:
				if !losesSpot(s.fill.c1, f.c1) {
					s.fill = f
				}
			case f.typ == 1 && s.fill.typ == 1 && namesSpot(f.c1, s.fill.c1):
				s.fill = f
			}
			w.differs("fills")
		}
	}
	if s.line != nil && !s.line.bad && js.ownLine {
		l := js.Outline.style()
		if l == nil || l.bad {
			return
		}
		have := s.line
		odd := have.odd || have.visible() && have.width == 0 && l.width > 0
		same := l.visible() == have.visible() || !odd && l.width == 0 && have.width == 0
		if same && l.visible() {
			// the width may really differ a little
			same = (!js.ownLineColor && !odd || sameColor(l.color, have.color)) && have.width < 10*l.width && l.width < 10*have.width
		}
		if same {
			return
		}
		switch {
		case odd:
			if !losesSpot(have.color, l.color) {
				s.line = l
			}
		case l.visible() && have.visible() && js.ownLineColor && namesSpot(l.color, have.color):
			c := *have // only the colour: dashes and arrows are not in the JSON
			c.color = l.color
			s.line = &c
		}
		w.differs("outlines")
	}
}

// namesSpot tells whether only the JSON knows the name of a spot colour.
func namesSpot(js, have scene.Color) bool {
	n, made := strings.CutPrefix(have.SpotName, "Spot ") // see colorList.color
	made = made && n != "" && strings.Trim(n, "-0123456789") == ""
	return js.Kind == scene.Spot && js.SpotName != "" && (made || have.Kind != scene.Spot && have.Kind != scene.Registration)
}

func losesSpot(have, other scene.Color) bool {
	return have.Kind == scene.Spot && have.SpotName != "" && other.Kind != scene.Spot
}

func sameColor(a, b scene.Color) bool {
	if a.Kind != b.Kind || a.SpotName != b.SpotName || math.Abs(a.Tint-b.Tint) > 0.02 {
		return false
	}
	if a.Kind == scene.Spot {
		return true // the look on screen does not matter
	}
	if a.Kind == scene.Lab {
		return true // written in two ways
	}
	for i := range a.V {
		if math.Abs(a.V[i]-b.V[i]) > 0.02 {
			return false
		}
	}
	return true
}

// checkBox compares a shape with the box that CorelDRAW stored for it.
func (b *builder) checkBox(parts []chunk, page []scene.Seg) {
	k, ok := find(parts, "obbx")
	if !ok {
		return
	}
	d, err := b.c.data(k)
	if err != nil || len(d) < 16 {
		return
	}
	want, r := emptyBox(), newRd(d)
	for i := 0; i < 2; i++ {
		want.add(b.page.Apply(scene.Point{X: float64(r.i32()) * unit, Y: float64(r.i32()) * unit}))
	}
	if want.x0 == want.x1 && want.y0 == want.y1 {
		return // not calculated
	}
	have := bounds(page)
	if math.Abs(have.x0-want.x0)+math.Abs(have.y0-want.y0)+math.Abs(have.x1-want.x1)+math.Abs(have.y1-want.y1) > max(1, (want.x1-want.x0+want.y1-want.y0)/200) {
		b.newer.differs("shapes")
	}
}

// ---- text

// readText decodes a text record.
func (b *builder) readText(d []byte) (*textBody, error) {
	if !b.isNewer() {
		return parseText(d)
	}
	w := &b.newer
	if n := newBlock(d); n > 0 {
		w.add(tagName("text", le32(d)))
		d = skipNew(d)
	}
	t, err := parseText(d)
	if err == nil && textFits(d, t) {
		return t, nil
	}
	if v := le32(d[min(20, len(d)):]); v > 14 && v < 100 { // 13 in 2022/2023, 14 in 2024
		w.add(fmt.Sprintf("text version %d", v))
	}
	if t2 := searchText(d); t2 != nil {
		w.differs("texts")
		return t2, nil
	}
	if err == nil {
		w.differs("texts")
	}
	return t, err
}

// textFits tells whether a text was read from the right places: it has letters or is really
// empty, and its styles were found.
func textFits(d []byte, t *textBody) bool {
	r := &textReader{b: d}
	artistic := r.u32() != 0
	r.take(37)
	for i, n := 0, r.count(64); i < n && !r.bad; i++ {
		r.take(52)
		if r.u32() == 1 {
			r.take(48)
		} else {
			kind := r.u32()
			r.u32()
			if kind == 1 {
				return true // two layouts are possible; parseText has chosen
			}
		}
		if !artistic {
			r.take(16)
			r.take(r.count(1))
		}
	}
	n := r.count(18)
	for i := 0; i < n && !r.bad; i++ {
		r.take(5 + b2i(artistic))
		if _, chars := readParts(r, 0); chars == nil {
			return false
		}
		if t.OnPath {
			r.take(24 * r.lastCount)
		}
	}
	return !r.bad && !bytes.Contains(d[r.p:], []byte(`{"`))
}

// searchText reads a text whose fixed parts have grown. It looks for the pieces that prove
// themselves: a length with JSON of that length, and a letter table whose sizes agree.
func searchText(d []byte) *textBody {
	const far = 8192
	for _, gap := range []int{0, 256} {
		for p := 0; p+18 <= min(len(d), far); p++ {
			n := le32(d[p:])
			if n == 0 || n > 1<<16 || gap == 0 && jsonAt(d, p+9) == 0 && jsonAt(d, p+10) == 0 {
				continue
			}
			if gap > 0 && nextJSON(d, p+4, gap) < 0 {
				continue
			}
			r := &textReader{b: d, p: p + 4}
			t := &textBody{}
			for i := uint32(0); i < n && !r.bad; i++ {
				para, chars := readParts(r, 256)
				if chars == nil {
					r.bad = true
					break
				}
				// put the known pieces together again and read them as usual
				q := &textReader{b: append(append(make([]byte, 5), para...), chars...)}
				if t.readPara(q, false); q.bad {
					r.bad = true
				}
			}
			if !r.bad && !bytes.Contains(d[r.p:], []byte(`{"`)) {
				return t
			}
		}
	}
	return nil
}

// jsonAt gives the length of the JSON whose length stands at p, 0 when there is none.
func jsonAt(d []byte, p int) int {
	if p < 0 || p+6 > len(d) || d[p+4] != '{' {
		return 0
	}
	n := le32(d[p:])
	if n < 2 || uint64(n) > uint64(len(d)-p-4) {
		return 0
	}
	if s := bytes.TrimRight(d[p+4:p+4+int(n)], "\x00"); s[len(s)-1] != '}' || !json.Valid(s) {
		return 0
	}
	return int(n)
}

// nextJSON finds the length of a JSON at p or up to gap bytes after it, -1 when there is none.
func nextJSON(d []byte, p, gap int) int {
	for o := p; o <= p+gap && o+6 <= len(d); o++ {
		if jsonAt(d, o) > 0 {
			return o
		}
	}
	return -1
}

// letters gives the size of the letter table at p, 0 when there is none: count, 8 bytes for each
// letter, size of the text, text (1 or 2 bytes for each letter), 1 byte.
func letters(d []byte, p, styles int) (size, count int) {
	if p+9 > len(d) {
		return 0, 0
	}
	n := uint64(le32(d[p:]))
	if n*9+9 > uint64(len(d)-p) {
		return 0, 0
	}
	need := n
	for i := 0; i < int(n); i++ {
		c := le32(d[p+4+8*i:])
		if c&0xfffe != 0 || int(c>>16&0xfffe)/2 >= max(styles, 1) {
			return 0, 0
		}
		need += uint64(c & 1)
	}
	o := p + 4 + 8*int(n)
	if uint64(le32(d[o:])) != need || uint64(len(d)-o) < 5+need {
		return 0, 0
	}
	return o - p + 5 + int(need), int(n)
}

// readParts reads one paragraph from its style on: the style with the runs, and the letter table.
// Up to gap unknown bytes may stand in front of each piece. chars is nil when something is not in
// its place.
func readParts(r *textReader, gap int) (para, chars []byte) {
	p := nextJSON(r.b, r.p, gap+gap/8)
	if r.bad || p < 0 {
		return nil, nil
	}
	end := p + 4 + jsonAt(r.b, p)
	para = append(para, r.b[p:end]...)
	for o := end; o <= end+gap && o+4 <= len(r.b); o++ {
		runs, more := readRuns(r.b, o, gap)
		if more < 0 {
			continue
		}
		n := int(le32(r.b[o:]))
		last := more + gap
		if j := nextJSON(r.b, more, gap); j >= 0 {
			last = min(last, j)
		}
		found := func(q, size, count int) ([]byte, []byte) {
			r.p, r.lastCount = q+size, count
			return append(para, runs...), r.b[q : q+size]
		}
		for q := more; q <= last; q++ {
			if size, count := letters(r.b, q, n); count > 0 {
				return found(q, size, count)
			}
		}
		if size, _ := letters(r.b, more, n); size > 0 { // an empty paragraph
			return found(more, size, 0)
		}
	}
	return nil, nil
}

// readRuns reads the runs at o. It gives their bytes without the unknown ones and the place behind
// them, -1 when they are damaged.
func readRuns(d []byte, o, gap int) ([]byte, int) {
	r := &textReader{b: d, p: o}
	n := r.count(6)
	if r.bad || n == 0 {
		return nil, -1
	}
	out := bytes.Clone(d[o:r.p])
	for i := 0; i < n; i++ {
		s := r.p
		r.u16()
		f1, f2 := r.u16(), r.u16()
		if f2&4 != 0 {
			r.take(2 * r.count(2))
		}
		if r.bad {
			return nil, -1
		}
		out = append(out, d[s:r.p]...)
		if f1 != 0 || f2&4 != 0 {
			p := r.p
			if le32(d[p:]) != 0 || gap > 0 {
				if p = nextJSON(d, p, gap); p < 0 {
					return nil, -1
				}
			}
			r.p = p
			k := r.count(1)
			r.take(k)
			if r.bad {
				return nil, -1
			}
			out = append(out, d[p:r.p]...)
		}
	}
	return out, r.p
}
