// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"cdr2affinity/scene"
)

// transparency is the decoded loda argument 0x1f40.
type transparency struct {
	Opacity  float64     // uniform, 1 = opaque
	Blend    string      // PDF blend mode, "" = Normal
	Gradient *scene.Fill // fountain transparency: Stops[i].Opacity counts, the colours do not
	Note     string      // plain-language warning, "" = converted exactly
}

// Offsets in the body of argument 0x1f40, which follows the header u32 0x514, u32 length.
const (
	tpKind   = 0  // u8: 5 = transparency, 1..4 = lens
	tpID     = 1  // u32
	tpType   = 37 // u32: 0 uniform, 1 linear, 2 radial, 3 conical, 4 square, 7.. patterns
	tpStart  = 61 // f64, percent
	tpEnd    = 69 // f64, percent
	tpMode   = 77 // u32: cdrMergeMode
	tpTarget = 81 // u32: 0 fill, 1 outline, 2 both
	tpFill   = 109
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

func joinNotes(notes ...string) string {
	var out []string
	for _, n := range notes {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

// decodeTransparency decodes the transparency or lens of an object. fillByID may be nil; a gradient
// it returns must already be in page space.
func decodeTransparency(arg []byte, fillByID func(uint32) *scene.Fill) transparency {
	t := transparency{Opacity: 1}
	const unread = "The transparency of an object could not be read; it is drawn opaque."
	if len(arg) < 9 || binary.LittleEndian.Uint32(arg) != 0x514 {
		t.Note = unread
		return t
	}
	b := arg[8:]
	if n := binary.LittleEndian.Uint32(arg[4:]); uint64(n) < uint64(len(b)) {
		b = b[:n]
	}
	if len(b) == 0 {
		t.Note = unread
		return t
	}
	if k := b[tpKind]; k != 5 {
		if k >= 1 && k <= 4 {
			t.Note = "A lens effect is not converted; the object is drawn without it."
		} else {
			t.Note = unread
		}
		return t
	}
	if len(b) < tpSize {
		t.Note = unread
		return t
	}
	u32 := func(o int) uint32 { return binary.LittleEndian.Uint32(b[o:]) }

	mode := u32(tpMode)
	if blend, ok := mergeModes[mode]; ok {
		t.Blend = blend
	} else {
		name := mergeNames[mode]
		if name == "" {
			name = fmt.Sprintf("number %d", mode)
		}
		t.Note = fmt.Sprintf("The merge mode %s does not exist in PDF; Normal is used.", name)
	}

	start, ok1 := percentAt(b, tpStart)
	end, ok2 := percentAt(b, tpEnd)
	kind := u32(tpType)
	if kind == 0 {
		if !ok1 {
			t.Note = joinNotes(t.Note, unread)
			return t
		}
		t.Opacity = 1 - start
		if start > 0 {
			t.Note = joinNotes(t.Note, fmt.Sprintf("An object has %.0f %% transparency; please check it.", start*100))
			if u32(tpTarget) != 2 {
				t.Note = joinNotes(t.Note, "It was set for the fill or the outline only, but is used for both.")
			}
		}
		return t
	}
	if kind <= 4 && fillByID != nil && len(b) >= tpFill+4 {
		if id := u32(tpFill); id != 0 {
			if g := opacityGradient(fillByID(id)); g != nil {
				t.Gradient = g
				t.Note = joinNotes(t.Note, "An object has a gradient transparency; please check it.")
				return t
			}
		}
	}
	what := "gradient"
	if kind > 4 {
		what = "pattern"
	}
	if ok1 && ok2 {
		t.Opacity = 1 - (start+end)/2
		t.Note = joinNotes(t.Note, fmt.Sprintf("A %s transparency is converted to an even one of %.0f %%.", what, (start+end)*50))
	} else {
		t.Note = joinNotes(t.Note, fmt.Sprintf("A %s transparency is not converted; the object is drawn opaque.", what))
	}
	return t
}

// percentAt reads a percentage as 0..1. Values between 0 and 1 are taken as a fraction already.
func percentAt(b []byte, o int) (float64, bool) {
	v := math.Float64frombits(binary.LittleEndian.Uint64(b[o:]))
	if !(v >= 0 && v <= 100) {
		return 0, false
	}
	if v > 0 && v < 1e-6 {
		return 0, false // not a percentage: another kind of value sits here
	}
	if v < 1 {
		return v, true
	}
	return v / 100, true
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
		g.Stops[i].Opacity = min(max(lightness(g.Stops[i].Color), 0), 1)
	}
	return &g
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

// effects tells what other loda arguments say about an object.
type effects struct {
	// ClipContainer: the object is a PowerClip frame. Its contents are the group whose "spnd"
	// chunk has the value ClipID.
	ClipContainer bool
	ClipID        uint32
	// ContentOf is never set: no argument on the contents names the frame. The reader has to look
	// for the group with the matching "spnd" value.
	ContentOf uint32
	Skip      bool // draw nothing for this object
	Note      string
}

// quietArgs are the arguments that need no warning here.
var quietArgs = map[uint32]bool{
	0x0a: true, 0x14: true, 0x1e: true, 0x28: true, 0x64: true, 0xc8: true, 0xc9: true, // basics
	0x3e8: true, 0x7d0: true, 0x1f40: true, 0x3e81: true, 0x3e8f: true,
	0x2af8: true, // polygon
	0x2ee0: true, // always 0
	0x2eea: true, // box of a gradient fill
	0x2efe: true, // rotation
	0x36b1: true, // 1 = non-zero winding fill
	0x4ae2: true, // {1,1,0} on the members of some groups, not a PowerClip
	0x9c40: true, 0x9c41: true, 0x9c42: true, 0x9c44: true, 0x9c68: true, 0x9c72: true, 0x9c90: true,
}

func collectEffects(args map[uint32][]byte) effects {
	var e effects
	if a, ok := args[0x1f45]; ok {
		// Newer files put u32 0x514, u32 length in front of many arguments.
		if len(a) >= 12 && binary.LittleEndian.Uint32(a) == 0x514 {
			a = a[8:]
		}
		if len(a) >= 4 {
			e.ClipID = binary.LittleEndian.Uint32(a)
			e.ClipContainer = e.ClipID != 0
		} else {
			e.Note = "A PowerClip could not be read; its contents are not cropped."
		}
	}
	if _, ok := args[0x4ace]; ok {
		e.Note = joinNotes(e.Note, "A mesh fill is not converted.")
	}
	if a, ok := args[0x32c9]; ok && len(a) >= 4 && binary.LittleEndian.Uint32(a) != 0 {
		e.Note = joinNotes(e.Note, "Text does not wrap around an object any more.")
	}
	var unknown []string
	for id := range args {
		if !quietArgs[id] && id != 0x1f45 && id != 0x4ace && id != 0x32c8 && id != 0x32c9 {
			unknown = append(unknown, fmt.Sprintf("0x%04x", id))
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		e.Note = joinNotes(e.Note, "An object has settings this program does not know ("+strings.Join(unknown, ", ")+"); please check it.")
	}
	return e
}

// objectNote judges a loda chunk type. skip means that the object has no shape to draw; note is a
// warning for the user, "" for the types that are read normally.
func objectNote(chunkType uint32) (skip bool, note string) {
	switch chunkType {
	case 0, 1, 2, 3, 4, 5, 6, 0x14, 0x25, 0x26:
		return false, ""
	case 0x0b, 0x0c, 0x11, 31: // grid, guides and desktop layers; token placeholder
		return true, ""
	case 0x0a:
		return true, "An embedded (OLE) object is not converted."
	case 0x20:
		return true, "A mesh fill object is not converted."
	}
	return true, fmt.Sprintf("An object of an unknown kind (%d) is not converted.", chunkType)
}

// chunkNote gives a warning for RIFF chunks or list names that belong to effects which this
// program does not draw, "" for all others.
func chunkNote(fourcc string) string {
	switch fourcc {
	case "lnkg", "lnkt":
		return "Linked effects (blend, contour, shadow or extrude) may be missing or incomplete."
	case "olel", "ole2":
		return "An embedded (OLE) object is not converted."
	}
	return ""
}
