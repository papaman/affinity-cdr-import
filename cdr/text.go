// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"cdr2affinity/scene"
)

// textBody is the decoded "txsm" record of one text object: paragraphs of runs.
type textBody struct {
	Frames []textFrame
	Paras  []textPara
	OnPath bool     // fitted to a path: every character carries its own shift and rotation
	Notes  []string // plain-language remarks on what is not converted exactly
	runs   int
}

type textFrame struct {
	ID uint32     // equals the value of the object's "spnd" chunk
	M  [6]float64 // same six doubles as the object's trfd: v0 v1 x0 v3 v4 y0
}

type textPara struct {
	Style paraStyle
	Runs  []textRun // text without line breaks
	Soft  bool      // follows a line break inside the paragraph: no paragraph spacing
}

type textRun struct {
	Text  string
	Style charStyle
}

type charStyle struct {
	Latin, RTL, FarEast fontStyle
	Fill                *scene.Fill
	Stroke              *scene.Stroke
	Line                textLine
	DX, DY              float64 // em
	Rotate              float64 // degrees
}

// textLine is what scene.Stroke does not hold.
type textLine struct {
	Given  bool // the text itself says whether it has an outline
	Behind bool // behind the fill
	Scale  bool // the width grows with the text
}

type fontStyle struct {
	Font              string
	Charset           int
	Size              float64 // points
	Weight            int     // 100..900
	Italic            bool
	Underline, Strike bool
	Script            int // 0 normal, 1 subscript, 2 superscript
	Case              int // 0 normal, 1 small caps, 2 all caps
}

type paraStyle struct {
	Align                    scene.Align
	Line, Before, After      float64 // 1 = 100 %
	LineMethod               int     // cdrLineSpacingType: 0 % of character height, 1 points, 2 % of point size
	CharSpace                float64 // fraction of a space
	WordSpace                float64 // 1 = normal
	First, Rest, Left, Right float64 // points from the frame's edges
}

const (
	textUnit    = 72.0 / 254000 // file units to points
	percentUnit = 1e6           // 100 % in the style JSON
	normalLead  = 1.2           // CorelDRAW 100 % line spacing in font sizes
	smallCaps   = 0.75
	scriptSize  = 0.5
	maxRuns     = 1 << 18 // in one text; more is damage
	maxChars    = 1 << 20 // in one paragraph
)

var errText = errors.New("cdr: damaged text record")

// textReader reads little-endian values; after an overrun every read returns zero and bad is set.
type textReader struct {
	b         []byte
	p         int
	bad       bool
	lastCount int // letters of the last paragraph, see readParts
}

func (r *textReader) left() int { return len(r.b) - r.p }

func (r *textReader) take(n int) []byte {
	if r.bad || n < 0 || n > r.left() {
		r.bad = true
		return nil
	}
	s := r.b[r.p : r.p+n : r.p+n]
	r.p += n
	return s
}

func (r *textReader) u16() int {
	if s := r.take(2); s != nil {
		return int(binary.LittleEndian.Uint16(s))
	}
	return 0
}

func (r *textReader) u32() uint32 {
	if s := r.take(4); s != nil {
		return binary.LittleEndian.Uint32(s)
	}
	return 0
}

// count reads a number of items that take at least size bytes each.
func (r *textReader) count(size int) int {
	n := r.u32()
	if uint64(n)*uint64(size) > uint64(max(r.left(), 0)) {
		r.bad = true
		return 0
	}
	return int(n)
}

// parseText decodes the text record of CorelDRAW X7 and later (UTF-8 JSON styles).
func parseText(txsm []byte) (*textBody, error) {
	t, err := parseTextFrames(txsm, true)
	if err != nil {
		// The 52 extra bytes of some frames are known from one description only.
		if t2, err2 := parseTextFrames(txsm, false); err2 == nil {
			return t2, nil
		}
	}
	return t, err
}

func parseTextFrames(txsm []byte, extra bool) (*textBody, error) {
	r := &textReader{b: txsm}
	t := &textBody{}
	artistic := r.u32() != 0
	r.take(37)
	for i, n := 0, r.count(64); i < n && !r.bad; i++ {
		f := textFrame{ID: r.u32()}
		for k := range f.M {
			if s := r.take(8); s != nil {
				f.M[k] = math.Float64frombits(binary.LittleEndian.Uint64(s))
			}
		}
		if r.u32() == 1 {
			t.OnPath = true
			r.take(48)
		} else {
			kind := r.u32()
			r.u32()
			if kind == 1 && extra {
				r.take(52)
			}
		}
		if !artistic {
			r.take(16)
			t.frameNotes(parseStyle(r.take(r.count(1))))
		}
		t.Frames = append(t.Frames, f)
	}
	if len(t.Frames) > 1 {
		t.note("Text that flows through several frames is placed in the first frame.")
	}
	for i, n := 0, r.count(18); i < n && !r.bad; i++ {
		t.readPara(r, artistic)
	}
	if r.bad {
		return nil, errText
	}
	return t, nil
}

func (t *textBody) note(s string) {
	for _, n := range t.Notes {
		if n == s {
			return
		}
	}
	t.Notes = append(t.Notes, s)
}

func (t *textBody) readPara(r *textReader, artistic bool) {
	r.take(5) // style number and a flag
	if artistic {
		r.take(1)
	}
	base := parseStyle(r.take(r.count(1)))
	if len(base) == 0 && !r.bad {
		t.note("The style of a text could not be read; Arial 12 pt is used.")
	}
	t.frameNotes(base)
	ps := t.paraStyle(base)

	styles := []charStyle{}
	runs := r.count(6)
	if t.runs += runs; t.runs > maxRuns {
		r.bad = true
		return
	}
	for i, n := 0, runs; i < n && !r.bad; i++ {
		r.u16() // number of characters (one more in the last run)
		f1, f2 := r.u16(), r.u16()
		if f2&4 != 0 {
			r.take(2 * r.count(2)) // language, e.g. ENU
		}
		s := base
		if f1 != 0 || f2&4 != 0 {
			s = base.merge(parseStyle(r.take(r.count(1))))
		}
		styles = append(styles, t.charStyle(s))
	}
	if len(styles) == 0 {
		styles = append(styles, t.charStyle(base))
	}

	n := r.count(8)
	if n > maxChars {
		r.bad = true
		return
	}
	desc := r.take(8 * n)
	data := r.take(r.count(1))
	r.take(1)
	if r.bad {
		return
	}
	chars, pos := make([]textChar, 0, n), 0
	for i := 0; i < n && pos < len(data); i++ {
		d := binary.LittleEndian.Uint32(desc[8*i:])
		c := textChar{style: int(d>>16) / 2}
		if c.style >= len(styles) {
			c.style = int(d>>16&0xfe) / 2
		}
		if c.style >= len(styles) {
			c.style = 0
		}
		if d&1 != 0 && pos+1 < len(data) {
			c.unit, c.wide = binary.LittleEndian.Uint16(data[pos:]), true
			pos += 2
		} else {
			c.unit = uint16(data[pos])
			pos++
		}
		chars = append(chars, c)
	}
	if t.OnPath {
		if r.left() >= 24*n {
			for i := range n {
				b := r.take(24)
				if i >= len(chars) {
					continue
				}
				v := func(o int) float64 { return float64(int32(binary.LittleEndian.Uint32(b[o:]))) }
				chars[i].dx, chars[i].dy, chars[i].rot, chars[i].placed = v(0)/100, v(4)/100, v(8)/1e6, true
			}
			ps.Align = scene.Left // the places start at the text's own origin
			t.note("Text on a path: each letter keeps its place, but the text no longer follows the path when edited.")
		} else {
			t.note("Text on a path is shown on a straight line.")
		}
	}
	t.addLines(ps, styles, chars)
}

type textChar struct {
	unit        uint16
	wide        bool // UTF-16 unit, else a byte in the font's code page
	style       int
	dx, dy, rot float64
	placed      bool
}

// addLines splits the characters at line breaks and gathers them into runs.
func (t *textBody) addLines(ps paraStyle, styles []charStyle, chars []textChar) {
	// A line break at the start only separates the paragraph from the one before.
	if len(chars) > 0 && chars[0].unit == '\r' {
		chars = chars[1:]
	}
	cur := textPara{Style: ps}
	endStyle := styles[0]
	flush := func(soft bool) {
		if len(cur.Runs) == 0 {
			cur.Runs = []textRun{{Style: endStyle}} // an empty line keeps its height
		}
		t.Paras = append(t.Paras, cur)
		cur = textPara{Style: ps, Soft: soft}
	}
	last, key := -1, -1
	for i := 0; i < len(chars); i++ {
		c := chars[i]
		st := styles[c.style]
		endStyle = st
		if c.unit == '\n' && i > 0 && chars[i-1].unit == '\r' {
			continue
		}
		if c.unit == '\r' || c.unit == '\n' || c.unit == 0x0b || c.wide && (c.unit == 0x2028 || c.unit == 0x2029) {
			flush(c.unit == 0x0b || c.unit == 0x2028)
			key = -1
			continue
		}
		var s string
		switch {
		case c.wide:
			u := rune(c.unit)
			if utf16.IsSurrogate(u) {
				u = unicode.ReplacementChar
				if i+1 < len(chars) && chars[i+1].wide {
					if v := utf16.DecodeRune(rune(c.unit), rune(chars[i+1].unit)); v != unicode.ReplacementChar {
						u = v
						i++
					}
				}
			}
			s = string(u)
		default:
			s = string(decodeByte(byte(c.unit), st.Latin.Charset))
		}
		switch {
		case s == "\t":
			s = "    "
			t.note("Tabs in a text are replaced by spaces.")
		case s == "\u00ad" || s < " ":
			continue // soft hyphens and control codes are not drawn
		}
		if c.placed {
			st.DX += c.dx
			st.DY += c.dy
			st.Rotate += c.rot
			key = -1 // a run of its own
		}
		if script := scriptOf(s); script != last && !unicode.IsSpace([]rune(s)[0]) {
			last, key = script, -1
		}
		if last == 1 {
			st.Latin = st.RTL.orElse(st.Latin)
		} else if last == 2 {
			st.Latin = st.FarEast.orElse(st.Latin)
		}
		if key != c.style || len(cur.Runs) == 0 {
			cur.Runs = append(cur.Runs, textRun{Style: st})
			key = c.style
			if c.placed {
				key = -1
			}
		}
		cur.Runs[len(cur.Runs)-1].Text += s
	}
	flush(false)
}

func (f fontStyle) orElse(g fontStyle) fontStyle {
	if f.Font == "" || f.Size <= 0 {
		return g
	}
	return f
}

// scriptOf tells which of the three fonts of a style draws a character: 0 Latin (also Greek and
// Cyrillic), 1 right-to-left, 2 East Asian.
func scriptOf(s string) int {
	for _, r := range s {
		switch {
		case r >= 0x590 && r < 0x900, r >= 0xfb1d && r < 0xfe00, r >= 0xfe70 && r < 0xff00:
			return 1
		case r >= 0x1100 && r < 0x1200, r >= 0x2e80 && r < 0xa4d0, r >= 0xac00 && r < 0xd7b0,
			r >= 0xf900 && r < 0xfb00, r >= 0xff00 && r < 0xfff0, r >= 0x20000 && r < 0x40000:
			return 2
		}
		break
	}
	return 0
}

// codePages holds the characters 0x80..0xff of the Windows code pages by charset number.
var codePages = map[int][]rune{
	0:   []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ\u00a0¡¢£¤¥¦§¨©ª«¬\u00ad®¯°±²³´µ¶·¸¹º»¼½¾¿ÀÁÂÃÄÅÆÇÈÉÊËÌÍÎÏÐÑÒÓÔÕÖ×ØÙÚÛÜÝÞßàáâãäåæçèéêëìíîïðñòóôõö÷øùúûüýþÿ"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         // windows-1252
	238: []rune("€\u0081‚\u0083„…†‡\u0088‰Š‹ŚŤŽŹ\u0090‘’“”•–—\u0098™š›śťžź\u00a0ˇ˘Ł¤Ą¦§¨©Ş«¬\u00ad®Ż°±˛ł´µ¶·¸ąş»Ľ˝ľżŔÁÂĂÄĹĆÇČÉĘËĚÍÎĎĐŃŇÓÔŐÖ×ŘŮÚŰÜÝŢßŕáâăäĺćçčéęëěíîďđńňóôőö÷řůúűüýţ˙"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         // windows-1250
	204: []rune("ЂЃ‚ѓ„…†‡€‰Љ‹ЊЌЋЏђ‘’“”•–—\u0098™љ›њќћџ\u00a0ЎўЈ¤Ґ¦§Ё©Є«¬\u00ad®Ї°±Ііґµ¶·ё№є»јЅѕїАБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯабвгдежзийклмнопрстуфхцчшщъыьэюя"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             // windows-1251
	161: []rune("€\u0081‚ƒ„…†‡\u0088‰\u008a‹\u008c\u008d\u008e\u008f\u0090‘’“”•–—\u0098™\u009a›\u009c\u009d\u009e\u009f\u00a0΅Ά£¤¥¦§¨©�«¬\u00ad®―°±²³΄µ¶·ΈΉΊ»Ό½ΎΏΐΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡ�ΣΤΥΦΧΨΩΪΫάέήίΰαβγδεζηθικλμνξοπρςστυφχψωϊϋόύώ�"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            // windows-1253
	162: []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008d\u008e\u008f\u0090‘’“”•–—˜™š›œ\u009d\u009eŸ\u00a0¡¢£¤¥¦§¨©ª«¬\u00ad®¯°±²³´µ¶·¸¹º»¼½¾¿ÀÁÂÃÄÅÆÇÈÉÊËÌÍÎÏĞÑÒÓÔÕÖ×ØÙÚÛÜİŞßàáâãäåæçèéêëìíîïğñòóôõö÷øùúûüışÿ"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               // windows-1254
	177: []rune("€\u0081‚ƒ„…†‡ˆ‰\u008a‹\u008c\u008d\u008e\u008f\u0090‘’“”•–—˜™\u009a›\u009c\u009d\u009e\u009f\u00a0¡¢£₪¥¦§¨©×«¬\u00ad®¯°±²³´µ¶·¸¹÷»¼½¾¿\u05b0\u05b1\u05b2\u05b3\u05b4\u05b5\u05b6\u05b7\u05b8\u05b9�\u05bb\u05bc\u05bd\u05be\u05bf\u05c0\u05c1\u05c2\u05c3\u05f0\u05f1\u05f2\u05f3\u05f4�������\u05d0\u05d1\u05d2\u05d3\u05d4\u05d5\u05d6\u05d7\u05d8\u05d9\u05da\u05db\u05dc\u05dd\u05de\u05df\u05e0\u05e1\u05e2\u05e3\u05e4\u05e5\u05e6\u05e7\u05e8\u05e9\u05ea��\u200e\u200f�"),                                                                                                                                                                                                                             // windows-1255
	178: []rune("€\u067e‚ƒ„…†‡ˆ‰\u0679‹Œ\u0686\u0698\u0688\u06af‘’“”•–—\u06a9™\u0691›œ\u200c\u200d\u06ba\u00a0\u060c¢£¤¥¦§¨©\u06be«¬\u00ad®¯°±²³´µ¶·¸¹\u061b»¼½¾\u061f\u06c1\u0621\u0622\u0623\u0624\u0625\u0626\u0627\u0628\u0629\u062a\u062b\u062c\u062d\u062e\u062f\u0630\u0631\u0632\u0633\u0634\u0635\u0636×\u0637\u0638\u0639\u063a\u0640\u0641\u0642\u0643à\u0644â\u0645\u0646\u0647\u0648çèéêë\u0649\u064aîï\u064b\u064c\u064d\u064eô\u064f\u0650÷\u0651ù\u0652ûü\u200e\u200f\u06d2"),                                                                                                                                                                                                                                  // windows-1256
	186: []rune("€\u0081‚\u0083„…†‡\u0088‰\u008a‹\u008c¨ˇ¸\u0090‘’“”•–—\u0098™\u009a›\u009c¯˛\u009f\u00a0�¢£¤�¦§Ø©Ŗ«¬\u00ad®Æ°±²³´µ¶·ø¹ŗ»¼½¾æĄĮĀĆÄÅĘĒČÉŹĖĢĶĪĻŠŃŅÓŌÕÖ×ŲŁŚŪÜŻŽßąįāćäåęēčéźėģķīļšńņóōõö÷ųłśūüżž˙"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                // windows-1257
	163: []rune("€\u0081‚ƒ„…†‡ˆ‰\u008a‹Œ\u008d\u008e\u008f\u0090‘’“”•–—˜™\u009a›œ\u009d\u009eŸ\u00a0¡¢£¤¥¦§¨©ª«¬\u00ad®¯°±²³´µ¶·¸¹º»¼½¾¿ÀÁÂĂÄÅÆÇÈÉÊË\u0300ÍÎÏĐÑ\u0309ÓÔƠÖ×ØÙÚÛÜƯ\u0303ßàáâăäåæçèéêë\u0301íîïđñ\u0323óôơö÷øùúûüư₫ÿ"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            // windows-1258
	222: []rune("€\u0081\u0082\u0083\u0084…\u0086\u0087\u0088\u0089\u008a\u008b\u008c\u008d\u008e\u008f\u0090‘’“”•–—\u0098\u0099\u009a\u009b\u009c\u009d\u009e\u009f\u00a0\u0e01\u0e02\u0e03\u0e04\u0e05\u0e06\u0e07\u0e08\u0e09\u0e0a\u0e0b\u0e0c\u0e0d\u0e0e\u0e0f\u0e10\u0e11\u0e12\u0e13\u0e14\u0e15\u0e16\u0e17\u0e18\u0e19\u0e1a\u0e1b\u0e1c\u0e1d\u0e1e\u0e1f\u0e20\u0e21\u0e22\u0e23\u0e24\u0e25\u0e26\u0e27\u0e28\u0e29\u0e2a\u0e2b\u0e2c\u0e2d\u0e2e\u0e2f\u0e30\u0e31\u0e32\u0e33\u0e34\u0e35\u0e36\u0e37\u0e38\u0e39\u0e3a����\u0e3f\u0e40\u0e41\u0e42\u0e43\u0e44\u0e45\u0e46\u0e47\u0e48\u0e49\u0e4a\u0e4b\u0e4c\u0e4d\u0e4e\u0e4f\u0e50\u0e51\u0e52\u0e53\u0e54\u0e55\u0e56\u0e57\u0e58\u0e59\u0e5a\u0e5b����"), // windows-874
}

func decodeByte(b byte, charset int) rune {
	if charset == 2 { // symbol fonts keep their glyphs in the private use area
		if b >= 0x20 {
			return 0xf000 + rune(b)
		}
		return rune(b)
	}
	if b < 0x80 {
		return rune(b)
	}
	page := codePages[charset]
	if page == nil {
		page = codePages[0]
	}
	return page[b-0x80]
}

// styleMap is one level of the style JSON. All values are strings in the file.
type styleMap map[string]any

func parseStyle(b []byte) styleMap {
	b = []byte(strings.TrimRight(string(b), "\x00"))
	m := styleMap{}
	if len(b) == 0 || json.Unmarshal(b, &m) != nil || m == nil {
		return styleMap{}
	}
	return m
}

// merge returns m with the values of over laid on top.
func (m styleMap) merge(over styleMap) styleMap {
	out := make(styleMap, len(m)+len(over))
	for k, v := range m {
		out[k] = v
	}
	for k, v := range over {
		if ov, ok := v.(map[string]any); ok {
			if bv, ok := out[k].(map[string]any); ok {
				v = map[string]any(styleMap(bv).merge(ov))
			}
		}
		if k == "charset" {
			if s, _ := v.(string); s == "0" { // 0 does not say anything about the bytes
				if _, has := out[k]; has {
					continue
				}
			}
		}
		out[k] = v
	}
	return out
}

func (m styleMap) sub(key string) styleMap {
	v, _ := m[key].(map[string]any)
	return v
}

func (m styleMap) str(key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	return ""
}

func (m styleMap) num(key string, def float64) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(m.str(key)), 64)
	if err != nil || math.IsNaN(v) || math.Abs(v) > 1e12 {
		return def
	}
	return v
}

func (m styleMap) int(key string) int { return int(m.num(key, 0)) }

func (t *textBody) frameNotes(m styleMap) {
	f := m.sub("frame")
	if c := strings.Split(f.str("columns"), ","); len(c) > 2 {
		t.note("Text in columns is converted to one column.")
	}
	if f.num("v_justify", 0) != 0 {
		t.note("The vertical alignment of a text frame is not kept.")
	}
}

func (t *textBody) paraStyle(m styleMap) paraStyle {
	p := m.sub("paragraph")
	s := paraStyle{
		LineMethod: p.int("spacingMethod"),
		Line:       p.num("interLineSpacing", percentUnit) / percentUnit,
		CharSpace:  p.num("interCharSpacing", 0) / percentUnit,
		WordSpace:  p.num("interWordSpacing", percentUnit) / percentUnit,
		First:      p.num("firstLineIndent", 0) * textUnit,
		Rest:       p.num("restOfLinesIndent", 0) * textUnit,
		Left:       p.num("leftMargin", 0) * textUnit,
		Right:      p.num("rightMargin", 0) * textUnit,
	}
	s.Before = p.num("beforeParaSpacing", s.Line*percentUnit) / percentUnit
	s.After = p.num("afterParaSpacing", 0) / percentUnit
	switch p.int("justify") {
	case 2:
		s.Align = scene.Center
	case 3:
		s.Align = scene.Right
	case 4:
		s.Align = scene.Justify
	case 5:
		s.Align = scene.ForceJustify
	}
	if p.int("bulletOn") != 0 {
		t.note("Bullets or numbers in front of paragraphs are not converted.")
	}
	if p.int("dropCapOn") != 0 {
		t.note("Drop caps are converted as normal text.")
	}
	return s
}

func readFont(m styleMap) fontStyle {
	f := fontStyle{
		Font:      m.str("font"),
		Charset:   m.int("charset"),
		Size:      m.num("size", 0) * textUnit,
		Weight:    400,
		Italic:    m.int("italic") != 0,
		Underline: m.int("underline") != 0,
		Strike:    m.int("strikeout") != 0,
		Script:    m.int("script"),
		Case:      m.int("effect"),
	}
	// cdrFontStyle: two bits for each weight, upright and italic.
	if w := m.int("weight"); w > 0 {
		weights := [...]int{100, 200, 300, 400, 500, 600, 700, 800, 900}
		for i := len(weights) - 1; i >= 0; i-- {
			if w>>(2*i)&3 != 0 {
				f.Weight = weights[i]
				f.Italic = f.Italic || w>>(2*i)&3 == 2
				break
			}
		}
	}
	return f
}

func (t *textBody) charStyle(m styleMap) charStyle {
	c := m.sub("character")
	s := charStyle{
		Latin:   readFont(c.sub("latin")),
		RTL:     readFont(c.sub("RTL")),
		FarEast: readFont(c.sub("farEast")),
		DX:      c.num("h_shift", 0) / 100,
		DY:      c.num("v_shift", 0) / 100,
		Rotate:  c.num("angle", 0) / 1e6,
	}
	if s.Latin.Font == "" {
		s.Latin.Font = "Arial"
	}
	if s.Latin.Size <= 0 {
		s.Latin.Size = 12
	}
	black := scene.Color{Kind: scene.CMYK, V: [4]float64{0, 0, 0, 1}}
	fill := c.sub("fill")
	if ft := fill.num("type", 1); ft != 0 {
		col, ok := parseColorString(fill.str("primaryColor"))
		if !ok {
			col = black
			if ft == 1 && len(fill) > 0 {
				t.note("The fill colour of a text could not be read; black is used.")
			}
		}
		s.Fill = &scene.Fill{Kind: scene.Solid, Color: col}
		if ft != 1 {
			t.note("A gradient or pattern fill of a text is converted to a plain colour.")
		}
	}
	s.Stroke, s.Line = t.outline(c, black)
	return s
}

// outline reads the outline of letters. Only the width tells whether there is one, as for shapes:
// "type" is "0" or missing in visible and in invisible outlines alike.
func (t *textBody) outline(c styleMap, black scene.Color) (*scene.Stroke, textLine) {
	o := c.sub("outline")
	_, given := o["width"]
	l := textLine{Given: given, Behind: o.int("behindFill") == 1, Scale: o.int("scaleWithObject") == 1}
	width := o.num("width", -1)
	if c["outline"] != nil && o == nil || given && width < 0 {
		t.note("The outline of a text could not be read and may be missing.")
	}
	if width <= 0 {
		return nil, l
	}
	col, ok := parseColorString(o.str("color"))
	if !ok {
		col = black
		t.note("The outline colour of a text could not be read; black is used.")
	}
	if o.num("type", 0) != 0 {
		t.note("A text has an outline of an unknown kind; please check it.")
	}
	if o.num("dashDotSpec", 0) != 0 || strings.Contains(o.str("dashDotSpec"), ",") {
		t.note("A dashed outline of a text is drawn as a solid line.")
	}
	if a := o.num("aspect", 100); a > 0 && a != 100 {
		t.note("The outline of a text has a slanted pen in CorelDRAW; here its width is even.")
	}
	if o.num("justification", 0) != 0 {
		t.note("The outline of a text lies inside or outside the letters in CorelDRAW; here it is centred.")
	}
	if o.int("overprint") == 1 {
		t.note("The outline of a text does not overprint here.")
	}
	s := &scene.Stroke{Width: width * textUnit, Color: col, NibScale: 1, MiterLimit: 10}
	if v := o.int("endCaps"); v == 1 || v == 2 {
		s.Cap = v
	}
	if v := o.int("joinType"); v == 1 || v == 2 {
		s.Join = v
	}
	if a := o.num("miterLimit", 0); a > 0 && a < 180 { // degrees
		s.MiterLimit = 1 / math.Sin(a*math.Pi/360)
	}
	return s, l
}

// objectLine brings the outlines in line with the text object: line is its own outline record,
// nil = none. It reports whether the outlines belong behind the letters.
func (t *textBody) objectLine(line *scene.Stroke, lineBehind bool, scale float64) bool {
	has, front, behind := false, false, false
	for i := range t.Paras {
		for j := range t.Paras[i].Runs {
			s := &t.Paras[i].Runs[j].Style
			if !s.Line.Given && s.Stroke == nil && line != nil {
				s.Stroke, s.Line = line, textLine{Behind: lineBehind}
			}
			if s.Stroke == nil {
				continue
			}
			if s.Line.Scale {
				k := *s.Stroke
				k.Width *= scale
				s.Stroke = &k
			}
			has = true
			if s.Line.Behind && s.Fill != nil {
				behind = true
			} else {
				front = true
			}
		}
	}
	if line != nil && !has {
		t.note("A text object has an outline, but its letters have none; please check it.")
	}
	if behind && front {
		t.note("Some outlines of a text lie behind the letters in CorelDRAW; here they are in front.")
	}
	return behind && !front
}

// toScene builds the scene object. Text that is not paragraph text gets no frame size.
// scene.Paragraph.FirstIndent is relative to LeftIndent.
func (t *textBody) toScene(paragraph bool, w, h float64, m scene.Matrix) *scene.Text {
	out := &scene.Text{M: m, Opacity: 1}
	if paragraph {
		out.W, out.H = math.Abs(w), math.Abs(h)
	}
	if t == nil {
		return out
	}
	for i, p := range t.Paras {
		size := 12.0
		if len(p.Runs) > 0 {
			size = p.Runs[0].Style.Latin.Size
		}
		s := p.Style
		sp := scene.Paragraph{Align: s.Align}
		unit := normalLead // font sizes in one unit of Line, Before and After
		switch s.LineMethod {
		case 1: // points; the same length unit as everywhere else in the file is assumed
			unit = percentUnit * textUnit / size
			t.note("Line spacing given in points may differ.")
		case 2:
			unit = 1
		}
		sp.LineHeight = s.Line * unit
		if sp.LineHeight <= 0 || sp.LineHeight > 100 {
			sp.LineHeight = normalLead
		}
		// "Before paragraph" takes the place of the line spacing at the first line: 100 % with
		// 100 % line spacing adds nothing.
		if i > 0 && !p.Soft {
			sp.SpaceBefore = (s.Before - s.Line) * unit * size
		}
		if i+1 < len(t.Paras) && !t.Paras[i+1].Soft {
			sp.SpaceAfter = s.After * unit * size
		}
		if paragraph {
			sp.LeftIndent = s.Left + s.Rest
			sp.FirstIndent = s.First - s.Rest
			sp.RightIndent = s.Right
		}
		for _, r := range p.Runs {
			sp.Spans = append(sp.Spans, r.spans(s)...)
		}
		out.Paras = append(out.Paras, sp)
	}
	return out
}

func (r textRun) spans(p paraStyle) []scene.Span {
	f := r.Style.Latin
	sp := scene.Span{
		Text: r.Text, Font: f.Font, Weight: f.Weight, Bold: f.Weight >= 600, Italic: f.Italic,
		Size: f.Size, Fill: r.Style.Fill, Stroke: r.Style.Stroke,
		Underline: f.Underline, Strike: f.Strike,
		CharSpace: p.CharSpace, WordSpace: p.WordSpace,
		DX: r.Style.DX, DY: r.Style.DY, Rotate: r.Style.Rotate,
	}
	switch f.Script { // shifts are in the em of the smaller letters
	case 1:
		sp.Size *= scriptSize
		sp.DY -= 0.4
	case 2:
		sp.Size *= scriptSize
		sp.DY += 0.72
	}
	switch f.Case {
	case 1:
		return smallCapSpans(sp)
	case 2:
		sp.Text = strings.ToUpper(sp.Text)
	}
	return []scene.Span{sp}
}

// smallCapSpans draws lower-case letters as smaller capitals.
func smallCapSpans(sp scene.Span) []scene.Span {
	var out []scene.Span
	was := false
	for _, r := range sp.Text {
		low := unicode.IsLower(r)
		if len(out) == 0 || low != was {
			n := sp
			n.Text = ""
			if low {
				n.Size *= smallCaps
			}
			out = append(out, n)
			was = low
		}
		out[len(out)-1].Text += strings.ToUpper(string(r))
	}
	if out == nil {
		out = []scene.Span{sp}
	}
	return out
}
