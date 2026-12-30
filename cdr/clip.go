// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"math"
	"slices"

	"cdr2affinity/scene"
)

// PowerClips. The frame names its contents by the "spnd" number of a group or object, which may
// stand anywhere in the file. No real drawing with a PowerClip was seen yet, so nothing is taken
// for granted: contents that cannot be cropped are shown whole, with a note.

const (
	noteClip        = "A PowerClip is converted to a clipped group; please check it."
	noteClipMissing = "The contents of a PowerClip were not found; the frame is empty."
	noteClipLoop    = "A PowerClip contains itself; the inner frame is empty."
	noteClipShared  = "Several PowerClips use the same contents; they are shown in one of them only."
	noteClipLoose   = "The contents of a PowerClip could not be cropped and are shown whole; please check them."
	noteClipOutside = "The contents of a PowerClip lie outside of its frame and are shown whole; please check them."
	noteClipDeep    = "PowerClips are nested too deep; some contents may be missing or not cropped."
	noteClipTwice   = "Several groups have the same number as the contents of a PowerClip; please check it."
)

const maxClipDepth = 50

type clips struct {
	ready  bool
	lists  map[uint32]chunk    // contents by number
	frames map[uint32]int      // how many frames refer to a number
	within map[uint32][]uint32 // numbers of the lists around those frames
	open   map[uint32]bool     // contents that are being built
	framed map[uint32]bool     // contents that were drawn with a frame
	frame  uint32              // contents of the object that is being built, 0 = none

	page    *pageClips
	waiting []waitingClip
}

// pageClips is what happened on one page. The objects of a master layer are drawn on many pages.
type pageClips struct {
	view  scene.Matrix
	shown map[uint32]bool
	tries map[uint32]int
	built map[uint32]*scene.Group // built, but not drawn yet
}

// waitingClip keeps the place of contents in their layer, for the case that no frame draws them.
type waitingClip struct {
	id   uint32
	at   *scene.Group
	page *pageClips
}

func (b *builder) startClipPage() {
	b.clip.page = &pageClips{view: b.page, shown: map[uint32]bool{}, tries: map[uint32]int{}, built: map[uint32]*scene.Group{}}
}

// spread reads the "spnd" number of an object or group.
func (b *builder) spread(parts []chunk) (uint32, bool) {
	k, ok := find(parts, "spnd")
	if !ok {
		return 0, false
	}
	d, err := b.c.data(k)
	return le32(d), err == nil && len(d) >= 4
}

func sameChunk(a, b chunk) bool {
	return len(a.body) > 0 && len(a.body) == len(b.body) && &a.body[0] == &b.body[0]
}

// findClips looks through the whole file for PowerClip frames and the lists they refer to.
func (b *builder) findClips() {
	c := &b.clip
	if c.ready {
		return
	}
	c.ready = true
	c.lists, c.frames, c.within = map[uint32]chunk{}, map[uint32]int{}, map[uint32][]uint32{}
	c.open, c.framed = map[uint32]bool{}, map[uint32]bool{}
	twice := map[uint32]bool{}
	var walk func(cs []chunk, around []uint32, depth int)
	walk = func(cs []chunk, around []uint32, depth int) {
		if depth > maxDepth {
			return
		}
		for _, k := range cs {
			switch {
			case !k.list || k.id == "stlt" || k.id == "trfl" || k.id == "npps":
			case k.id == "lgob":
				if o, ok := b.loda(k.children()); ok {
					if id := clipID(o.args); id != 0 {
						c.frames[id]++
						c.within[id] = append(c.within[id], around...)
					}
				}
			case k.id == "grp " || k.id == "lnkg" || k.id == "obj ":
				parts, in := k.children(), around
				if id, ok := b.spread(parts); ok && id != 0 {
					// texts have such a number too: a group is the better choice
					have, dup := c.lists[id]
					switch {
					case !dup || have.id == "obj " && k.id != "obj ":
						c.lists[id] = k
					case k.id != "obj ":
						twice[id] = true
					}
					in = append(slices.Clone(around), id)
				}
				walk(parts, in, depth+1)
			default:
				walk(k.children(), around, depth+1)
			}
		}
	}
	walk(b.root, nil, 0)
	for id := range twice {
		if c.frames[id] > 0 {
			b.note(noteClipTwice)
		}
	}
}

func clipID(args map[uint32][]byte) uint32 {
	if args[0x1f45] == nil {
		return 0
	}
	return collectEffects(args).ClipID
}

// clipContent tells whether a group or object belongs into a frame. It returns the empty group that
// keeps its place.
func (b *builder) clipContent(k chunk, parts []chunk) (scene.Node, bool) {
	b.findClips()
	c := &b.clip
	if len(c.frames) == 0 {
		return nil, false
	}
	if parts == nil {
		parts = k.children()
	}
	id, ok := b.spread(parts)
	if !ok || c.frames[id] == 0 || !sameChunk(c.lists[id], k) {
		return nil, false
	}
	at := &scene.Group{Opacity: 1}
	c.waiting = append(c.waiting, waitingClip{id, at, c.page})
	return holder{Group: at}, true
}

// buildClip builds the contents with this number. It returns nil when they are not to be drawn here.
func (b *builder) buildClip(id uint32) *scene.Group {
	b.findClips()
	c := &b.clip
	if g := c.page.built[id]; g != nil {
		return g
	}
	k, ok := c.lists[id]
	switch {
	case !ok:
		b.note(noteClipMissing)
		return nil
	case c.open[id]:
		b.note(noteClipLoop)
		return nil
	case c.page.shown[id]:
		b.note(noteClipShared)
		return nil
	case len(c.open) >= maxClipDepth:
		b.note(noteClipDeep)
		return nil
	}
	c.open[id] = true
	defer delete(c.open, id)
	var g *scene.Group
	if k.id == "obj " {
		g = &scene.Group{Opacity: 1, Children: b.safeObject(k)}
	} else {
		g, _ = b.group(k.children(), 1).(*scene.Group)
	}
	if g == nil {
		g = &scene.Group{Opacity: 1}
	}
	c.page.built[id] = g
	return g
}

// drawnClip marks contents as drawn with a frame.
func (b *builder) drawnClip(id uint32) {
	b.clip.framed[id] = true
	b.clip.page.shown[id] = true
	delete(b.clip.page.built, id)
}

// clipTo crops the contents of a frame to its area. whole means that they do not fit in there and
// are not cropped. It returns nil when there is nothing to draw in this frame.
func (b *builder) clipTo(area scene.PathData, id uint32) (in *scene.Group, whole bool) {
	in = b.buildClip(id)
	if in == nil {
		return nil, false
	}
	c := &b.clip
	c.page.tries[id]++
	frame, art := bounds(area.Segs), reach(in.Children)
	if !art.empty() && !art.meets(frame) {
		if c.page.tries[id] < c.frames[id] {
			return nil, false // another frame has the same contents and may fit better
		}
		b.drawnClip(id)
		b.note(noteClipOutside)
		return in, true
	}
	b.drawnClip(id)
	if len(in.Children) == 0 {
		return nil, false
	}
	b.note(noteClip)
	in.Clip = &area
	return in, false
}

func (b box) meets(o box) bool {
	return b.x0 <= o.x1 && o.x0 <= b.x1 && b.y0 <= o.y1 && o.y0 <= b.y1
}

// reach is the box around objects whose pictures are not loaded yet.
func reach(ns []scene.Node) box {
	r := emptyBox()
	add := func(x0, y0, x1, y1 float64) {
		if x0 <= x1 && y0 <= y1 {
			r.add(scene.Point{X: x0, Y: y0})
			r.add(scene.Point{X: x1, Y: y1})
		}
	}
	for _, n := range ns {
		var g *scene.Group
		switch x := n.(type) {
		case holder:
			g = x.Group
		case *scene.Group:
			g = x
		default:
			q := scene.Bounds([]scene.Node{n})
			add(q.X0, q.Y0, q.X1, q.Y1)
			continue
		}
		q := reach(g.Children)
		if g.Clip != nil {
			c := bounds(g.Clip.Segs)
			q = box{math.Max(q.x0, c.x0), math.Max(q.y0, c.y0), math.Min(q.x1, c.x1), math.Min(q.y1, c.y1)}
		}
		add(q.x0, q.y0, q.x1, q.y1)
	}
	return r
}

// closedParts gives the parts of a path that have an inside.
func closedParts(segs []scene.Seg) (closed []scene.Seg, all bool) {
	all = true
	for _, s := range subpaths(segs) {
		if isClosed(s) {
			closed = append(closed, s...)
		} else {
			all = false
		}
	}
	return closed, all
}

// powerClip builds a frame with its contents, nil when it is to be drawn as a plain shape.
func (b *builder) powerClip(p *scene.Path, id uint32, t transparency) []scene.Node {
	area, all := closedParts(p.Data.Segs)
	if q := bounds(area); q.empty() || q.x1-q.x0 < 1e-6 || q.y1-q.y0 < 1e-6 {
		return nil // no area: clipObject shows the contents
	}
	in, whole := b.clipTo(scene.PathData{Segs: area, NonZero: p.Data.NonZero}, id)
	if in == nil {
		return nil
	}
	if p.Fill == nil && p.Stroke == nil {
		if p.Name != "" {
			in.Name = p.Name
		}
		if t.none() {
			return []scene.Node{in}
		}
		return b.combine(p.Name, []scene.Node{in}, nil, false, false, t)
	}
	// The outline is never cropped: a cutting line has to keep its full width.
	var art []scene.Node
	if p.Fill != nil {
		f := *p
		f.Stroke, f.StrokeBehind = nil, false
		if !all {
			f.Data.Segs = area
		}
		art = append(art, &f)
	}
	art = append(art, in)
	var line scene.Node
	if p.Stroke != nil {
		l := *p
		l.Fill, l.StrokeBehind = nil, false
		line = &l
	}
	out := b.combine(p.Name, art, line, spotLine(p), p.StrokeBehind && p.Fill != nil, t)
	if g, ok := out[0].(*scene.Group); ok && whole && t.none() && len(out) == 1 {
		return g.Children
	}
	return out
}

// clipObject builds an object. If it is a frame whose contents were not drawn, they follow whole.
func (b *builder) clipObject(k chunk) []scene.Node {
	was := b.clip.frame
	b.clip.frame = 0
	defer func() { b.clip.frame = was }()
	out := b.object(k)
	return b.looseClip(out, b.clip.frame)
}

// looseClip adds the contents of a frame that has no area to crop them to.
func (b *builder) looseClip(out []scene.Node, id uint32) []scene.Node {
	if id == 0 {
		return out
	}
	b.findClips()
	c := &b.clip
	if _, ok := c.lists[id]; !ok || c.open[id] || c.page.shown[id] || c.page.built[id] != nil || len(c.open) >= maxClipDepth {
		return out // done, or there is a note already
	}
	in := b.buildClip(id)
	b.drawnClip(id)
	if in == nil || len(in.Children) == 0 {
		return out
	}
	b.note(noteClipLoose)
	return append(out, in)
}

// clipPicture crops contents to a picture that is their frame.
func (b *builder) clipPicture(out []scene.Node, pic, id uint32) []scene.Node {
	if id == 0 || len(out) != 1 {
		return out
	}
	h, ok := out[0].(holder)
	if !ok || len(h.Children) != 1 {
		return out
	}
	im, ok := h.Children[0].(*scene.Image)
	if !ok {
		return out
	}
	area := scene.PathData{}
	if im.Clip != nil {
		area = *im.Clip
	} else {
		p := &path{}
		p.move(0, 0)
		p.line(1, 0)
		p.line(1, 1)
		p.line(0, 1)
		p.close()
		area.Segs = transformSegs(p.segs, im.M)
	}
	in, _ := b.clipTo(area, id)
	if in == nil {
		return out
	}
	t := *h.fade // for the picture and the contents together
	*h.fade = transparency{Opacity: 1, Target: targetBoth}
	if t.Gradient != nil {
		t.Opacity, t.Gradient = meanOpacity(t.Gradient), nil
		b.note(evenTransparency)
	}
	g := &scene.Group{Name: h.Name, Opacity: 1, Children: []scene.Node{h, in}}
	p := b.picture(pic)
	p.fixup = append(p.fixup, func(bool, bool) { // the outline goes on top
		if len(h.Children) == 1 {
			if one, ok := h.Children[0].(*scene.Group); ok {
				h.Children = one.Children
			}
		}
		var line scene.Node
		spot := false
		if n := len(h.Children); n > 0 {
			if l, ok := h.Children[n-1].(*scene.Path); ok && l.Stroke != nil {
				h.Children = h.Children[:n-1]
				line, spot = l, spotLine(l)
			}
		}
		h.line = nil // it is a part of its own now
		if out, ok := b.combine(h.Name, []scene.Node{h, in}, line, spot, false, t)[0].(*scene.Group); ok {
			*g = *out
		}
	})
	return []scene.Node{g}
}

// placeClips puts contents that no frame has drawn at their own place in the layer.
func (b *builder) placeClips() {
	c := &b.clip
	byID := map[uint32][]waitingClip{}
	for _, w := range c.waiting {
		byID[w.id] = append(byID[w.id], w)
	}
	seen := map[uint32]bool{}
	var place func(id uint32)
	place = func(id uint32) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, outer := range c.within[id] { // the frame may be inside of other contents
			place(outer)
		}
		if c.framed[id] {
			return
		}
		for _, w := range byID[id] {
			c.page, b.page = w.page, w.page.view
			if in := b.buildClip(id); in != nil && len(in.Children) > 0 {
				w.at.Children = []scene.Node{in}
				w.page.shown[id] = true
				b.note(noteClipLoose)
			}
			delete(w.page.built, id)
		}
	}
	for i := 0; i < len(c.waiting); i++ { // more can be added on the way
		w := c.waiting[i]
		if !slices.ContainsFunc(byID[w.id], func(o waitingClip) bool { return o.at == w.at }) {
			byID[w.id] = append(byID[w.id], w)
		}
		place(w.id)
	}
}
