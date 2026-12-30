// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"math"
	"unicode/utf16"
)

// rd reads little-endian values from a byte slice. Reading past the end gives zero values and
// sets bad, so a damaged file can never cause a panic.
type rd struct {
	b   []byte
	o   int
	bad bool
}

func newRd(b []byte) *rd { return &rd{b: b} }

func (r *rd) left() int { return len(r.b) - r.o }

func (r *rd) take(n int) []byte {
	if n < 0 || n > r.left() {
		r.bad = true
		r.o = len(r.b)
		return nil
	}
	v := r.b[r.o : r.o+n]
	r.o += n
	return v
}

func (r *rd) skip(n int) { r.take(n) }

func (r *rd) u8() uint8 {
	if v := r.take(1); v != nil {
		return v[0]
	}
	return 0
}

func (r *rd) u16() uint16 {
	if v := r.take(2); v != nil {
		return binary.LittleEndian.Uint16(v)
	}
	return 0
}

func (r *rd) u32() uint32 {
	if v := r.take(4); v != nil {
		return binary.LittleEndian.Uint32(v)
	}
	return 0
}

func (r *rd) i32() int32 { return int32(r.u32()) }

func (r *rd) f64() float64 {
	v := r.take(8)
	if v == nil {
		return 0
	}
	f := math.Float64frombits(binary.LittleEndian.Uint64(v))
	if math.IsNaN(f) || math.IsInf(f, 0) {
		r.bad = true
		return 0
	}
	return f
}

// str16 reads a character count and that many UTF-16 characters.
func (r *rd) str16() string {
	n := r.u32()
	if int64(n)*2 > int64(r.left()) {
		r.bad = true
		return ""
	}
	return utf16z(r.take(int(n) * 2))
}

// utf16z decodes UTF-16LE up to the first zero character.
func utf16z(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

func le32(b []byte) uint32 {
	if len(b) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(b)
}
