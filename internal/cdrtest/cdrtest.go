// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

// Package cdrtest writes made-up CorelDRAW files and looks into the PDF files made from them.
// It is used by tests only. The files have the structure of real CorelDRAW 2024 files. For the
// other versions only the version numbers differ: what CorelDRAW really changed there is not known.
package cdrtest

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"math"
	"unicode/utf16"
)

const (
	Inch  = 254000 // file units
	point = Inch / 72.0

	Block1300 = 0x514 // version tags of the blocks inside records
	Block1700 = 0x6a4
)

// Put writes values in little-endian order; int counts as 32 bits, a string as its bytes.
func Put(v ...any) []byte {
	var b bytes.Buffer
	for _, x := range v {
		switch x := x.(type) {
		case string:
			b.WriteString(x)
		case int:
			binary.Write(&b, binary.LittleEndian, int32(x))
		default:
			binary.Write(&b, binary.LittleEndian, x)
		}
	}
	return b.Bytes()
}

// Wide gives a text in UTF-16.
func Wide(s string) []byte { return Put(utf16.Encode([]rune(s))) }

// Rec is a record with its data inside.
func Rec(id string, d []byte) []byte { return append(Put(id, len(d)), d...) }

func List(id string, parts ...[]byte) []byte {
	return Rec("LIST", append([]byte(id), bytes.Join(parts, nil)...))
}

// Inline is a record whose value of up to 8 bytes sits in the redirect itself.
func Inline(id string, n int, v uint32) []byte { return Rec(id, Put(-1, n, v, 0)) }

// Ref is a record whose data lie in a stream.
func Ref(id string, stream, off, n int) []byte { return Rec(id, Put(stream, n, off, 0)) }

// Arg is an argument of a loda record.
type Arg struct {
	ID   uint32
	Data []byte
}

func NewArg(id uint32, data []byte) Arg { return Arg{id, data} }

func Loda(kind int, args ...Arg) []byte {
	n := len(args)
	pos := 20
	var data []byte
	var off []uint32
	for _, a := range args {
		off = append(off, uint32(pos))
		data = append(data, a.Data...)
		pos += len(a.Data)
	}
	b := append(Put(pos+8*n, n, pos, pos+4*n, kind), data...)
	b = append(b, Put(off)...)
	for i := n - 1; i >= 0; i-- {
		b = append(b, Put(args[i].ID)...)
	}
	return Rec("loda", b)
}

// Matrix is a transform in the order of the file: x' = m[0]x + m[1]y + m[2], y' = m[3]x + m[4]y + m[5].
type Matrix [6]float64

// At moves an object; inches from the centre of the page.
func At(x, y float64) Matrix { return Matrix{1, 0, x * Inch, 0, 1, y * Inch} }

func Trfl(m Matrix) []byte {
	return List("trfl", Rec("trfd", Put(0, 1, 12, 16, make([]byte, 8), uint16(8), make([]byte, 6), m)))
}

// Obj is a drawing object. more goes behind the lgob list, as text and spline data do.
func Obj(kind int, m Matrix, args []Arg, more ...[]byte) []byte {
	return List("obj ", append([][]byte{Inline("flgs", 4, 0), Inline("usdn", 4, 1),
		List("lgob", Loda(kind, args...), Trfl(m))}, more...)...)
}

// Group is a group of objects, the front one first.
func Group(args []Arg, objs ...[]byte) []byte {
	return List("grp ", append([][]byte{Inline("flgs", 4, 0), List("lgob", Loda(0, args...), Trfl(At(0, 0)))}, objs...)...)
}

// Layer flags
const (
	Hidden  = 0x100
	Locked  = 0x10
	NoPrint = 0x08
)

func Layer(kind int, name string, flags uint32, objs ...[]byte) []byte {
	return List("layr", append([][]byte{Inline("flgs", 4, flags), List("lgob", Loda(kind, Name(name)))}, objs...)...)
}

// Page: the back layer comes last.
func Page(master bool, name string, layers ...[]byte) []byte {
	var flags uint32
	if master {
		flags = 0x10000
	}
	return List("page", Inline("flgs", 4, flags), List("gobj", layers...), List("lgob", Loda(0, Name(name))))
}

func Name(s string) Arg        { return Arg{0x3e8, append(Wide(s), 0, 0)} }
func FillID(id int) Arg        { return Arg{0x14, Put(id)} }
func OutlineID(id int) Arg     { return Arg{0x0a, Put(id)} }
func JSON(s string) Arg        { return Arg{0xc9, append(Put(1, len(s)), s...)} }
func StyleName(s string) Arg   { return Arg{0xc8, append(Wide(s), 0, 0)} }
func ClipContent(id int) Arg   { return Arg{0x1f45, Put(id)} }
func SpreadID(id int) []byte   { return Inline("spnd", 4, uint32(id)) }
func inches(v float64) int     { return int(math.Round(v * Inch)) }
func Ellipse(w, h float64) Arg { return Arg{0x1e, Put(inches(w), inches(h), 0, 0, 0)} }

func Rectangle(w, h float64) Arg {
	return Arg{0x1e, Put(w*Inch, h*Inch, 1.0, 1.0, byte(0), make([]byte, 7), make([]byte, 96))}
}

// Node of a curve in inches. Types: 0 move, 0x40 line, 0x80 curve, 0xc0 control point, +8 closes.
type Node struct {
	X, Y float64
	Type byte
}

func NewNode(x, y float64, typ byte) Node { return Node{x, y, typ} }

func Curve(nodes ...Node) Arg {
	b := Put(len(nodes))
	for _, n := range nodes {
		b = append(b, Put(inches(n.X), inches(n.Y))...)
	}
	for _, n := range nodes {
		b = append(b, n.Type)
	}
	return Arg{0x1e, b}
}

// Picture places bitmap id in a box from 0,0 and crops it to a part of it.
func Picture(id int, w, h, crop float64) Arg {
	c := Curve(Node{0, 0, 8}, Node{crop, 0, 0x40}, Node{crop, h, 0x40}, Node{0, h, 0x40}, Node{0, 0, 0x48})
	return Arg{0x1e, append(Put(0, 0, inches(w), inches(h), 0, 0, inches(w), inches(h), make([]byte, 16), id, make([]byte, 20)), c.Data...)}
}

// Transparency is an even transparency in percent with a merge mode (0 = normal, 9 = multiply).
func Transparency(percent float64, mode int) Arg {
	b := make([]byte, 0x75)
	b[0] = 5
	copy(b[1:], Put(1))
	copy(b[61:], Put(percent))
	copy(b[69:], Put(percent))
	copy(b[77:], Put(mode, 2))
	return Arg{0x1f40, append(Put(Block1300, len(b)), b...)}
}

// ---- colours, fills, outlines

func TLV(tag byte, d []byte) []byte { return append(Put(tag, len(d)), d...) }

// Color is a colour list with a plain colour: model 2 CMYK in percent, 5 RGB with blue first.
func Color(model uint16, v uint32) []byte {
	return append(TLV(1, Put(model, uint16(0), 0, v)), TLV(0, nil)...)
}

// Spot is a named colour with a CMYK alternate in percent.
func Spot(name string, tint uint16, cmyk uint32) []byte {
	b := TLV(1, Put(uint16(0x19), uint16(0), 0, uint32(tint)<<16|1))
	b = append(b, TLV(0x0c, Put(len(Wide(name))/2, Wide(name)))...)
	b = append(b, TLV(8, Put(make([]byte, 16), len(Wide(name))/2, Wide(name), byte(0), tint, 1, Color(2, cmyk)))...)
	return append(b, TLV(0, nil)...)
}

func Block(tag uint32, d []byte) []byte { return append(Put(tag, len(d)), d...) }

// Fill is a fild record. typ 1: body is a colour, 2: body is a Gradient.
func Fill(version uint32, id int, typ uint16, body []byte, more ...[]byte) []byte {
	in := append(Put(typ), Block(Block1300, body)...)
	in = append(in, bytes.Join(more, nil)...)
	return Rec("fild", Put(id, Block(version/100*100, make([]byte, 16)), Block(Block1300, in)))
}

// Gradient of two colours; kind 1 linear, 2 radial, 3 conical, 4 square.
func Gradient(kind byte, from, to []byte) []byte {
	return Put(kind, make([]byte, 17), int16(0), 0, 0, 0, uint16(256), 0, byte(50), byte(0), uint16(2),
		from, uint16(0), to, uint16(100))
}

// GradientMatrix is the block that puts the gradient over the whole object, from left to right.
func GradientMatrix() []byte {
	return Block(Block1700, Put(0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0, 0.0, make([]byte, 16),
		byte(255), uint16(0), uint16(50), byte(255), uint16(0), uint16(50)))
}

// Outline is an outl record; typ 1 none, 2 solid, 4 dashed; width in points.
func Outline(id int, typ uint16, width float64, dash []uint16, color []byte) []byte {
	d := Put(typ, uint16(1), uint16(2), int(math.Round(width*point)), uint16(100), 0, 1.0, 0.0, 0.0, 0.0, 1.0, 0.0,
		uint16(0), make([]byte, 6), uint32(0), make([]byte, 14), uint16(len(dash)), dash,
		make([]byte, 20-2*len(dash)), 0, 0, make([]byte, 10))
	return Rec("outl", Put(id, Block(0x0b, make([]byte, 16)), Block(3, Put(45000000)), Block(2, color), Block(1, d), make([]byte, 8)))
}

// RGB24 is a bmp record of w x h pixels, all with a different colour, with a mask when alpha is set.
func RGB24(id, w, h int, alpha bool) []byte {
	head := func(model, bpp, stride int) []byte {
		return Put(model, 1, w, h, 1, bpp, stride, stride*h, make([]byte, 32))
	}
	stride := (3*w + 3) / 4 * 4
	pix := make([]byte, stride*h)
	for y := range h {
		for x := range w {
			copy(pix[y*stride+3*x:], []byte{byte(40 * x), byte(40 * y), byte(200 - 10*x)})
		}
	}
	b := Put(id, make([]byte, 50), head(1, 24, stride), pix)
	if alpha {
		stride = (w + 3) / 4 * 4
		m := bytes.Repeat([]byte{255}, stride*h)
		m[0] = 0
		b = append(b, Put("RI", make([]byte, 12), head(5, 8, stride), m)...)
	}
	return Rec("bmp ", append(b, make([]byte, 40)...))
}

// Text is the record of an artistic text of one line and one style (JSON).
func Text(text, style string, m Matrix) []byte {
	b := Put(1, make([]byte, 37), 1, 7, m, make([]byte, 12), 1, make([]byte, 6), len(style), style, 1, uint16(1), 0)
	u := utf16.Encode([]rune(text))
	var desc, data []byte
	for _, c := range u {
		if c >= 0x80 {
			desc, data = append(desc, Put(1, 0)...), append(data, Put(c)...)
		} else {
			desc, data = append(desc, Put(0, 0)...), append(data, byte(c))
		}
	}
	return Rec("txsm", Put(b, len(u), desc, len(data), data, byte(0), 0))
}

// ---- the file

// Root is content/root.dat with all data inside. Parts: lists like bmpt and doc, then the pages.
func Root(version uint32, parts ...[]byte) []byte {
	head := append([]byte("CDRS"), Put(Inline("fver", 8, 0), Inline("vrsn", 2, version))...)
	return Rec("RIFF", append(head, bytes.Join(parts, nil)...))
}

// Doc is the list with the page size (inches), fills and outlines.
func Doc(w, h float64, fills, outlines [][]byte) []byte {
	return List("doc ", Rec("mcfg", Put(make([]byte, 12), inches(w), inches(h), make([]byte, 40))),
		List("filt", List("filc", fills...)), List("otlt", outlines...))
}

// Split moves the data of all records into streams, as CorelDRAW does, and returns the new root.dat
// with the other files of content/.
func Split(root []byte) map[string][]byte {
	names := []string{"Bitmaps.dat", "data1.dat", "masterPage.dat"}
	data := make([][]byte, 3)
	pages := 0
	var walk func(b []byte, s, depth int) []byte
	walk = func(b []byte, s, depth int) (out []byte) {
		for o := 0; o+8 <= len(b); {
			id, n := string(b[o:o+4]), int(binary.LittleEndian.Uint32(b[o+4:]))
			body := b[o+8 : o+8+n]
			o += 8 + n
			switch {
			case id == "LIST" || id == "RIFF":
				kind := string(body[:4])
				if depth == 1 {
					switch kind {
					case "bmpt":
						s = 0
					case "page":
						if s = 2 + pages; pages > 0 {
							names = append(names, "page"+string(rune('0'+pages))+".dat")
							data = append(data, nil)
						}
						pages++
					default:
						s = 1
					}
				}
				out = append(out, Rec(id, append([]byte(kind), walk(body[4:], s, depth+1)...))...)
			case n == 16: // a redirect already
				out = append(out, Rec(id, body)...)
			default:
				out = append(out, Ref(id, s, len(data[s]), n)...)
				data[s] = append(data[s], body...)
			}
		}
		return out
	}
	files := map[string][]byte{"content/root.dat": walk(root, 1, 0)}
	list := ""
	for i, n := range names {
		list += n + "\n"
		files["content/data/"+n] = data[i]
	}
	files["content/dataFileList.dat"] = []byte(list)
	return files
}

// Zip packs the files as a CDR file. The order of the files is always the same.
func Zip(files map[string][]byte) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(n string, d []byte, method uint16) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: n, Method: method})
		if err == nil {
			_, err = w.Write(d)
		}
		if err != nil {
			panic(err)
		}
	}
	add("mimetype", []byte("application/x-vnd.corel.zcf.draw.document+zip"), zip.Store)
	for _, n := range sorted(files) {
		add(n, files[n], zip.Deflate)
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return b.Bytes()
}
