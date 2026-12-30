// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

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

func joinNotes(notes ...string) string {
	var out []string
	for _, n := range notes {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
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
