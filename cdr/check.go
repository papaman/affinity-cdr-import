// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"errors"
	"fmt"
	"io"
	"math"

	"cdr2affinity/scene"
)

// Limits for damaged and hostile files. Real drawings stay far away from them.

var errBomb = errors.New("the file is damaged: its contents would be impossibly large")

// isBomb: more than limit bytes that come from nearly nothing. DEFLATE gives at most 1:1032; root.dat of the
// real files has about 1:8, and only an empty white picture comes near 1:1000.
func isBomb(unpacked, packed, limit uint64) bool {
	return unpacked > limit && unpacked/400 > packed
}

// serve counts what the records give out. In a sound file each piece of data belongs to one record that is
// read a few times (once a page for master layers); records that all point to the same data would
// grow without end.
func (c *container) serve(n int64) error {
	c.served += n
	if c.served > 8*max(c.size, int64(len(c.root)))*(1+c.pages)+16<<20 {
		return errBomb
	}
	return nil
}

func (c *container) read(stream int, off, n int64) ([]byte, error) {
	if stream >= len(c.streams) || c.streams[stream] == nil {
		return nil, fmt.Errorf("data stream %d is missing", stream)
	}
	s := c.streams[stream]
	cost := n
	if s.ranged && off < s.pos {
		cost += off // read again from the start
	}
	if err := c.serve(cost); err != nil {
		return nil, err
	}
	return s.read(off, n)
}

// damaged reports whether a stream that was used has an error, such as a wrong checksum.
func (c *container) damaged() bool {
	for _, s := range c.streams {
		if s == nil {
			continue
		}
		if s.err != nil {
			return true
		}
		// the checksum comes at the end of the stream
		if s.rc != nil && s.size()-s.pos < 64<<20 {
			if _, err := io.Copy(io.Discard, s.rc); err != nil {
				return true
			}
		}
	}
	return false
}

const (
	// The file keeps the box of each object in 32-bit numbers, so nothing real is farther than 0.61
	// million points from the centre of the page.
	farObject = 2e6
	farFill   = 1e9
)

func within(limit float64, p ...scene.Point) bool {
	for _, q := range p {
		if !(math.Abs(q.X) <= limit && math.Abs(q.Y) <= limit) { // also NaN
			return false
		}
	}
	return true
}

func pathWithin(d *scene.PathData) bool {
	if d == nil {
		return true
	}
	for i := range d.Segs {
		if !within(farObject, d.Segs[i].P[:]...) {
			return false
		}
	}
	return true
}

// possible checks the places of the nodes of one object. One object at an absurd place would make the page so
// big that nothing else can be seen.
func possible(nodes []scene.Node) bool {
	for _, n := range nodes {
		switch x := n.(type) {
		case *scene.Path:
			if !pathWithin(&x.Data) || x.Stroke != nil && !(x.Stroke.Width <= farObject) {
				return false
			}
		case holder:
			if !possible(x.Children) {
				return false
			}
		case *scene.Image:
			for _, p := range []scene.Point{{}, {X: 1}, {Y: 1}, {X: 1, Y: 1}} {
				if !within(farObject, x.M.Apply(p)) {
					return false
				}
			}
			if !pathWithin(x.Clip) {
				return false
			}
		case *scene.Text:
			for _, p := range []scene.Point{{}, {X: 1}, {Y: 1}, {X: x.W, Y: -x.H}} {
				if !within(farObject, x.M.Apply(p)) {
					return false
				}
			}
		}
	}
	return true
}

const lostMaster = "Objects on a master layer could not be placed on the pages and are missing."

func holdsObjects(cs []chunk) bool {
	for _, k := range cs {
		if k.list && (k.id == "obj " || k.id == "grp " || k.id == "layr") {
			return true
		}
	}
	return false
}

// unknownList notes a list that is passed over.
func (b *builder) unknownList(k chunk) {
	if note := chunkNote(k.id); note != "" {
		b.note(note)
	} else if holdsObjects(k.children()) {
		b.note("Some objects lie in a part of the file that this program does not know; they are missing.")
	}
}
