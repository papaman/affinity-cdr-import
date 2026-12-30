// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

// Package cdr reads CorelDRAW 2024 files into the scene model.
//
// The knowledge of the format comes from libcdr (MPL-2.0) and from own study of the files.
package cdr

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"cdr2affinity/scene"
)

// Open reads a CorelDRAW file.
func Open(path string) (doc *scene.Document, err error) {
	defer func() {
		if r := recover(); r != nil {
			doc, err = nil, fmt.Errorf("the file is damaged and cannot be read (%v)", r)
		}
	}()
	c, err := openContainer(path)
	if err != nil {
		return nil, err
	}
	defer c.close()
	b := newBuilder(c)
	b.doc.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if err := b.run(); err != nil {
		return nil, err
	}
	return b.doc, nil
}

type builder struct {
	c       *container
	doc     *scene.Document
	version int
	palette map[int]paletteEntry
	sheet   map[string]*jsonStyle
	fills   map[uint32]*fillStyle
	lines   map[uint32]*lineStyle
	arrows  map[uint32][]scene.Seg
	twoCol  map[uint32]twoColour
	images  map[uint32]*picture
	bitmaps []chunk
	parsed  map[string]*jsonStyle // style texts seen before

	w, h    float64
	page    scene.Matrix       // file coordinates in points to page space
	masters map[string][]chunk // objects of the master layers, by the GUID of the layer
	placed  map[string]bool    // master layers that a page uses

	notes     []string // in order of appearance
	noteCount map[string]int

	clip    clips // PowerClips
	root    []chunk
	desktop map[*scene.Layer]bool // left out when nothing is on it

	newer newer // checks for files of CorelDRAW 2025 and later
}

// picture is a bitmap that is used in the drawing. Its data is loaded at the end, in the order
// of the file.
type picture struct {
	data  *scene.ImageData
	fixup []func(ok, mono bool)
	tiles map[string]*scene.ImageData
}

func newBuilder(c *container) *builder {
	return &builder{
		c: c, doc: &scene.Document{},
		fills: map[uint32]*fillStyle{}, lines: map[uint32]*lineStyle{},
		arrows: map[uint32][]scene.Seg{}, twoCol: map[uint32]twoColour{}, images: map[uint32]*picture{},
		parsed: map[string]*jsonStyle{}, masters: map[string][]chunk{}, placed: map[string]bool{},
		noteCount: map[string]int{}, desktop: map[*scene.Layer]bool{},
	}
}

func (b *builder) note(s string) {
	if s == "" {
		return
	}
	if b.noteCount[s] == 0 {
		b.notes = append(b.notes, s)
	}
	b.noteCount[s]++
}

func (b *builder) run() error {
	b.root = splitChunks(b.c.root)
	if b.c.rootErr != nil || len(b.c.root) >= 8 && int64(le32(b.c.root[4:])) > int64(len(b.c.root)-8) {
		b.note("The file is damaged: a part of the drawing is missing.")
	}
	top := chunk{}
	for _, k := range b.root {
		if k.list && len(k.id) == 4 && strings.EqualFold(k.id[:3], "cdr") {
			top = k
			break
		}
	}
	if !top.list {
		return errNotCDR
	}
	parts := top.children()
	if v, ok := find(parts, "vrsn"); ok {
		if d, err := b.c.data(v); err == nil && len(d) >= 2 {
			b.version = int(d[0]) | int(d[1])<<8
		}
	}
	if b.version >= minVersion {
		b.doc.Report.SavedBy = "CorelDRAW " + versionName(b.version)
	}
	switch {
	case b.version == 0:
		b.note("The version of the file could not be read.")
	case b.version < minVersion:
		return errOld("CorelDRAW " + versionName(b.version))
	case b.version < newVersion:
		b.note("This file was saved by CorelDRAW " + versionName(b.version) + ". It is older than version 2024; please check the result carefully, or save it as version 2024.")
	case b.version > maxVersion:
		b.note("This file was saved by a newer CorelDRAW than this program knows (" + versionName(b.version) + "); please check the result carefully.")
	case b.isNewer():
		b.note("This file was saved by CorelDRAW " + versionName(b.version) + ". Files of this version have not been tested with real drawings yet; please compare the result with the original.")
	}
	if b.isNewer() {
		b.c.newer = true
		b.newer.scan(b.root)
	}
	b.palette = parseDocPalette(b.c.optional("color/docPalette.xml"))
	b.sheet = parseStyleSheet(b.c.optional("styles/document.cdss"))

	var pages []chunk
	for _, k := range parts {
		switch {
		case k.id == "page" && k.list:
			pages = append(pages, k)
		case k.id == "sytr" && k.list && len(k.children()) > 0:
			b.note("The file contains symbols; check that they are all there.")
		case k.list:
			b.collect(k, 0)
		default:
			b.record(k)
		}
	}
	if b.w <= 0 || b.h <= 0 {
		b.w, b.h = 595.276, 841.89
		b.note("The page size could not be read; A4 is used.")
	}
	if len(pages) == 0 {
		return fmt.Errorf("the file has no pages that can be read")
	}
	b.c.pages = int64(len(pages))
	for _, k := range pages {
		b.readPage(k)
	}
	if len(b.doc.Pages) == 0 {
		return fmt.Errorf("the file has no pages that can be read")
	}
	b.placeClips()
	for guid, l := range b.masters {
		if guid != "" && !b.placed[guid] && holdsObjects(l) {
			b.note(lostMaster)
		}
	}
	b.loadPictures()
	b.note(b.newer.report())
	if b.c.damaged() {
		b.note("The file is damaged: a part of the drawing may be missing or wrong.")
	}
	b.finish()
	return nil
}

func versionName(v int) string {
	switch v / 100 {
	case 13:
		return "X3"
	case 14:
		return "X4"
	case 15:
		return "X5"
	case 16:
		return "X6"
	case 17:
		return "X7"
	case 18:
		return "X8"
	}
	if v > maxVersion {
		return "version " + fmt.Sprint(v/100)
	}
	if v/100 == 24 && v >= 2430 {
		return "2023"
	}
	if v >= 1900 {
		return fmt.Sprint(1998 + v/100 + b2i(v/100 >= 25)) // 19 = 2017 ... 25 = 2024
	}
	return fmt.Sprint(v / 100)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (b *builder) finish() {
	const most = 40 // a badly damaged file can give hundreds
	for i, s := range b.notes {
		if i == most {
			b.doc.Warnings = append(b.doc.Warnings, fmt.Sprintf("There are %d more kinds of problems; the file is probably damaged.", len(b.notes)-most))
			break
		}
		if n := b.noteCount[s]; n > 1 {
			s = fmt.Sprintf("%s (%d times)", s, n)
		}
		b.doc.Warnings = append(b.doc.Warnings, s)
	}
}

// collect reads the document-wide records: styles, bitmaps, page size.
func (b *builder) collect(k chunk, depth int) {
	if depth > 8 {
		return
	}
	for _, c := range k.children() {
		if c.list {
			if c.id != "stlt" {
				b.collect(c, depth+1)
			}
		} else {
			b.record(c)
		}
	}
}

func (b *builder) record(k chunk) {
	switch k.id {
	case "bmp ":
		b.bitmaps = append(b.bitmaps, k)
		return
	case "mcfg", "fild", "outl", "arrw", "bmpf":
	default:
		return
	}
	d, err := b.c.data(k)
	if err != nil {
		b.note("The file is damaged: a colour, outline or setting could not be read.")
		return
	}
	if b.isNewer() {
		d = b.newer.record(k.id, d)
	}
	switch k.id {
	case "mcfg":
		r := newRd(d)
		r.skip(12)
		w, h := float64(r.i32())*unit, float64(r.i32())*unit
		if !r.bad && w > 0 && h > 0 {
			b.w, b.h = w, h
		}
	case "fild":
		id, f := parseFill(d, b.palette)
		f.odd = b.isNewer() && oddFill(d, f)
		b.fills[id] = f
	case "outl":
		id, l := parseOutline(d, b.palette)
		l.odd = b.isNewer() && oddLine(d, l)
		b.lines[id] = l
	case "arrw":
		if id, a, ok := readArrow(d); ok {
			b.arrows[id] = a
		} else {
			b.arrows[id] = nil
		}
	case "bmpf":
		if id, p, ok := parseTwoColour(d); ok {
			b.twoCol[id] = p
		}
	}
}

// object is a decoded loda record.
type object struct {
	kind uint32
	args map[uint32][]byte
}

func parseLoda(d []byte) (o object, ok bool) {
	r := newRd(d)
	length, n := r.u32(), r.u32()
	args, types := r.u32(), r.u32()
	o.kind = r.u32()
	o.args = map[uint32][]byte{}
	if r.bad {
		return o, false
	}
	if int64(length) < int64(len(d)) {
		d = d[:length]
	}
	size := int64(len(d))
	if n > 4096 || int64(n)*4 > size || int64(args)+int64(n)*4 > size || int64(types)+int64(n)*4 > size {
		return o, false
	}
	off := make([]uint32, n)
	for i := range off {
		off[i] = le32(d[int(args)+4*i:])
	}
	// an argument ends where the next thing starts
	ends := append(slices.Clone(off), args, types, uint32(size))
	slices.Sort(ends)
	for i, s := range off {
		typ := le32(d[int(types)+4*(int(n)-1-i):])
		if int64(s) >= size {
			continue
		}
		k, _ := slices.BinarySearch(ends, s+1)
		e := ends[k]
		if _, dup := o.args[typ]; !dup {
			o.args[typ] = d[s:e]
		}
	}
	return o, true
}

func (o object) u32(id uint32) uint32 { return le32(o.args[id]) }

func (o object) name() string { return utf16z(o.args[0x3e8]) }

func parseTransform(d []byte) (m scene.Matrix, ok, odd bool) {
	m = scene.Identity
	r := newRd(d)
	r.skip(4)
	n, start := int(r.u32()), int(r.u32())
	if r.bad || start > len(d) || n < 0 || n > (len(d)-start)/4 {
		return m, false, false
	}
	for i := 0; i < n; i++ {
		s := int(le32(d[start+4*i:]))
		if s > len(d) {
			return m, false, odd
		}
		a := newRd(skipNewEntries(d[s:]))
		a.skip(8)
		if a.u16() != 8 {
			odd = true
			continue
		}
		a.skip(6)
		var v [6]float64
		for j := range v {
			v[j] = a.f64()
			a.bad = a.bad || math.Abs(v[j]) > 1e12
		}
		if a.bad {
			return m, false, odd
		}
		m = m.Then(scene.Matrix{A: v[0], C: v[1], E: v[2] * unit, B: v[3], D: v[4], F: v[5] * unit})
	}
	return m, true, odd
}

const (
	flagHidden  = 0x100
	flagLocked  = 0x10
	flagNoPrint = 0x08
	flagMaster  = 0x10000
)

func (b *builder) readPage(k chunk) {
	parts := k.children()
	var flags uint32
	w, h := b.w, b.h
	name := ""
	for _, c := range parts {
		if c.id == "flgs" {
			if d, err := b.c.data(c); err == nil {
				flags = le32(d)
			}
		}
		if c.id == "lgob" {
			if o, ok := b.loda(c.children()); ok {
				name = o.name()
				if s := o.args[0x4aba]; len(s) >= 8 {
					r := newRd(s)
					if pw, ph := float64(r.i32())*unit, float64(r.i32())*unit; pw > 0 && ph > 0 {
						w, h = pw, ph
					}
				}
			}
		}
	}
	b.page = scene.Matrix{A: 1, D: 1, E: w / 2, F: h / 2}
	b.startClipPage()
	master := flags&flagMaster != 0
	p := &scene.Page{Name: name, Width: w, Height: h}
	for _, g := range parts {
		if g.id != "gobj" || !g.list {
			continue
		}
		for _, l := range g.children() {
			if l.id != "layr" || !l.list {
				if l.list {
					b.unknownList(l)
				}
				continue
			}
			layer, guid, kind := b.readLayer(l, master)
			if kind == 11 || kind == 12 {
				continue
			}
			if master {
				if b.masters[guid] = l.children(); guid == "" && holdsObjects(l.children()) {
					b.note(lostMaster)
				}
				continue
			}
			if kind == 17 {
				if len(layer.Children) == 0 {
					continue
				}
				b.desktop[layer] = true
			}
			p.Layers = append(p.Layers, layer)
		}
	}
	for _, s := range b.c.streams {
		if s != nil && len(s.mem) > 64<<20 {
			s.mem, s.loaded = nil, false // not needed any more, and easy to read again
		}
	}
	if master {
		return
	}
	if p.Name == "" {
		p.Name = fmt.Sprintf("Page %d", len(b.doc.Pages)+1)
	}
	reverse(p.Layers)
	b.doc.Pages = append(b.doc.Pages, p)
}

func reverse[T any](s []T) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

func (b *builder) loda(cs []chunk) (object, bool) {
	k, ok := find(cs, "loda")
	if !ok {
		return object{}, false
	}
	d, err := b.c.data(k)
	if err != nil {
		return object{}, false
	}
	if b.isNewer() {
		return b.newer.loda(d)
	}
	return parseLoda(d)
}

func (b *builder) readLayer(k chunk, master bool) (l *scene.Layer, guid string, kind uint32) {
	l = &scene.Layer{}
	parts := k.children()
	var flags uint32
	for _, c := range parts {
		switch c.id {
		case "flgs":
			if d, err := b.c.data(c); err == nil {
				flags = le32(d)
			}
		case "lgob":
			if o, ok := b.loda(c.children()); ok {
				kind, l.Name, guid = o.kind, o.name(), string(o.args[0x9c72])
			}
		}
	}
	l.Hidden = flags&flagHidden != 0
	l.Locked = flags&flagLocked != 0
	l.NoPrint = flags&flagNoPrint != 0
	if l.Name == "" {
		if kind == 17 {
			l.Name = "Desktop"
		} else {
			l.Name = "Layer"
		}
	}
	if kind == 11 || kind == 12 {
		return l, guid, kind
	}
	if master {
		return l, guid, kind // drawn on every page
	}
	if flags&flagMaster != 0 && guid != "" {
		b.placed[guid] = true
		l.Children = b.nodes(b.masters[guid], 0)
	}
	l.Children = append(l.Children, b.nodes(parts, 0)...)
	return l, guid, kind
}

const maxDepth = 200

// nodes builds the objects of a layer or group. The file lists the front object first.
func (b *builder) nodes(cs []chunk, depth int) []scene.Node {
	if depth > maxDepth {
		b.note("Groups are nested too deep; some objects are missing.")
		return nil
	}
	var out []scene.Node
	for i := len(cs) - 1; i >= 0; i-- {
		k := cs[i]
		if !k.list || k.id == "lgob" {
			continue
		}
		switch k.id {
		case "obj ":
			if at, ok := b.clipContent(k, nil); ok {
				out = append(out, at)
				continue
			}
			out = append(out, b.safeObject(k)...)
		case "grp ", "lnkg":
			b.note(chunkNote(k.id))
			parts := k.children()
			if at, ok := b.clipContent(k, parts); ok {
				out = append(out, at) // drawn with its frame
				continue
			}
			if g := b.group(parts, depth); g != nil {
				out = append(out, g)
			}
		case "npps", "trfl":
		default:
			b.unknownList(k)
		}
	}
	return out
}

func (b *builder) group(parts []chunk, depth int) scene.Node {
	g := &scene.Group{Opacity: 1}
	var clip uint32
	t := transparency{Opacity: 1}
	if c, ok := find(parts, "lgob"); ok {
		if o, ok := b.loda(c.children()); ok {
			clip = clipID(o.args)
			g.Name = o.name()
			b.note(collectEffects(o.args).Note)
			t = b.transparencyOf(o, b.objectStyle(o).transparency, emptyBox(), scene.Identity)
		}
	}
	g.Children = b.looseClip(b.nodes(parts, depth+1), clip)
	if len(g.Children) == 0 {
		return nil
	}
	return b.blendNodes(g.Name, []scene.Node{g}, t)
}

func (b *builder) safeObject(k chunk) (out []scene.Node) {
	defer func() {
		if r := recover(); r != nil {
			b.note("An object is damaged and is missing.")
			out = nil
		}
	}()
	if out = b.clipObject(k); !possible(out) {
		b.note("The position or size of an object is impossible; the object is missing.")
		return nil
	}
	return out
}

const damagedObject = "The data of an object could not be read; the object is missing or incomplete."

func (b *builder) object(k chunk) []scene.Node {
	parts := k.children()
	lg, ok := find(parts, "lgob")
	if !ok {
		return nil
	}
	inner := lg.children()
	o, ok := b.loda(inner)
	if !ok {
		b.note(damagedObject)
		return nil
	}
	b.clip.frame = clipID(o.args)
	skip, note := objectNote(o.kind)
	b.note(note)
	if skip {
		return nil
	}
	fx := collectEffects(o.args)
	b.note(fx.Note)
	if fx.Skip {
		return nil
	}
	m := scene.Identity
	if t, ok := find(inner, "trfl"); ok {
		for _, c := range t.children() {
			if c.id != "trfd" {
				continue
			}
			d, err := b.c.data(c)
			t, ok, odd := parseTransform(d)
			if err != nil || !ok {
				b.note(damagedObject)
			}
			if odd {
				b.note("A distortion, envelope or perspective of an object is not converted.")
			}
			m = m.Then(t)
		}
	}
	m = m.Then(b.page)

	st := b.objectStyle(o)
	name := o.name()
	geom := o.args[0x1e]
	good := true
	local := &path{}
	switch o.kind {
	case 1:
		local, good = readRectangle(geom)
	case 2:
		local, good = readEllipse(geom)
	case 3:
		local, good = readCurve(geom)
	case 0x25:
		local, good = readPathObject(geom)
	case 0x14:
		local, good = readPolygon(geom, o.args[0x2af8])
	case 0x26:
		for _, c := range parts {
			if c.id != "npps" {
				continue
			}
			for _, q := range c.children() {
				if q.id == "ppdt" {
					d, err := b.c.data(q)
					if b.isNewer() {
						d = b.newer.spline(d)
					}
					good = err == nil && readSpline(d, local) && good
				}
			}
		}
	case 4, 6:
		return b.text(o, parts, st, m, name)
	case 5:
		return b.clipPicture(b.bitmap(o, geom, st, m, name), le32(geom[min(48, len(geom)):]), fx.ClipID)
	default:
		return nil
	}
	if !good {
		b.note(damagedObject)
	}
	if len(local.segs) == 0 {
		return nil
	}
	if b.isNewer() {
		b.checkBox(parts, transformSegs(local.segs, m))
	}
	return b.shape(o, inner, local.segs, st, m, name, fx)
}

// style is the resolved style of an object.
type style struct {
	fill              *fillStyle
	line              *lineStyle
	overFill, overOut bool
	nonZero           bool
	justify           int
	transparency      *jsonTransparency // of the object itself, nil = none
}

func (b *builder) objectStyle(o object) style {
	var s style
	js := &jsonStyle{}
	if a := o.args[0xc9]; len(a) >= 8 {
		n := min(int64(le32(a[4:])), int64(len(a)-8))
		text := string(a[8 : 8+n])
		if b.isNewer() {
			text = styleText(a)
		}
		key := string(o.args[0xc8]) + "\x00\x00" + text // the same text can lie over different styles
		if have := b.parsed[key]; have != nil {
			js = have
		} else {
			if !usable(json.Unmarshal([]byte(text), js)) {
				js = &jsonStyle{}
			}
			js.ownFill, js.ownLine = js.Fill.Type != "", js.Outline.Width != ""
			js.ownFillColor, js.ownLineColor = js.Fill.Primary != "", js.Outline.Color != ""
			js.inherit(b.sheetStyle(string(js.Parent)))
			js.inherit(b.sheetStyle(string(js.Based)))
			js.inherit(b.sheetStyle(utf16z(o.args[0xc8])))
			js.inherit(b.sheet["~graphic~"])
			b.parsed[key] = js
		}
	} else {
		js.inherit(b.sheetStyle(utf16z(o.args[0xc8])))
		js.inherit(b.sheet["~graphic~"])
	}
	if id := o.u32(0x14); id != 0 {
		s.fill = b.fills[id]
	}
	if s.fill == nil || s.fill.bad {
		if f := js.Fill.style(); f != nil && (s.fill == nil || !f.bad) {
			s.fill = f
		}
	}
	if s.fill == nil && o.u32(0x14) != 0 {
		b.note("The fill of an object is not in the file; the object has no fill.")
	}
	if id := o.u32(0x0a); id != 0 {
		s.line = b.lines[id]
	}
	if s.line == nil || s.line.bad {
		if l := js.Outline.style(); l != nil && (s.line == nil || !l.bad) {
			s.line = l
		}
	}
	if b.isNewer() {
		b.newer.compare(&s, js)
	}
	if s.line == nil && o.u32(0x0a) != 0 {
		b.note("The outline of an object is not in the file; the object has no outline.")
	}
	s.overFill = js.Fill.Overprint == "1"
	s.overOut = js.Outline.Overprint == "1"
	s.nonZero = js.Fill.Winding == "1" || o.u32(0x36b1) != 0
	if js.Transparency.set() {
		s.transparency = js.Transparency
	}
	s.justify = int(js.Outline.Justification.num())
	return s
}

func (b *builder) sheetStyle(name string) *jsonStyle {
	if name == "" {
		return nil
	}
	s := b.sheet[name]
	for p, i := s, 0; p != nil && i < 20; i++ {
		next := b.sheet[string(p.Parent)]
		if next == nil {
			next = b.sheet[string(p.Based)]
		}
		if next == p {
			break
		}
		if next != nil {
			s.inherit(next)
		}
		p = next
	}
	return s
}

// scaleOf gives the size change of an object, for outlines that scale with it.
func scaleOf(m scene.Matrix) float64 {
	return math.Max(math.Hypot(m.A, m.B), math.Hypot(m.C, m.D))
}

func (b *builder) stroke(l *lineStyle, page []scene.Seg, m scene.Matrix) *scene.Stroke {
	if l != nil && l.bad {
		b.note("An outline could not be read exactly; please check its width and colour.")
	}
	if !l.visible() {
		return nil
	}
	scale := 1.0
	if l.typ&0x20 != 0 {
		scale = scaleOf(m)
	}
	s := &scene.Stroke{
		Width: l.width * scale, Color: l.color, MiterLimit: miterLimit(l.miter),
		NibScale: 1, NibAngle: l.angle,
	}
	if l.cap == 1 || l.cap == 2 {
		s.Cap = l.cap
	}
	if l.join == 1 || l.join == 2 {
		s.Join = l.join
	}
	if l.stretch > 0 {
		s.NibScale = l.stretch
	}
	if s.NibScale == 1 {
		s.NibAngle = 0
	}
	if l.typ&4 != 0 {
		sum := 0.0
		for _, d := range l.dash {
			v := d * math.Max(s.Width, 0.05)
			s.Dash = append(s.Dash, v)
			sum += v
		}
		if sum == 0 {
			s.Dash = nil
		}
	}
	if l.arrow != [2]uint32{} {
		if p0, d0, p1, d1, ok := lineEnds(page); ok {
			size := 2 * math.Max(s.Width, 0.014*72)
			if a := b.arrows[l.arrow[0]]; len(a) > 0 {
				s.Arrows = append(s.Arrows, placeArrow(a, p0, d0, size, false))
			} else if l.arrow[0] != 0 {
				b.note("An arrow head could not be read.")
			}
			if a := b.arrows[l.arrow[1]]; len(a) > 0 {
				s.Arrows = append(s.Arrows, placeArrow(a, p1, d1, size, true))
			} else if l.arrow[1] != 0 {
				b.note("An arrow head could not be read.")
			}
		}
	}
	return s
}

// shape builds the nodes of a vector object.
func (b *builder) shape(o object, inner []chunk, segs []scene.Seg, st style, m scene.Matrix, name string, fx effects) []scene.Node {
	lb := bounds(segs)
	page := transformSegs(segs, m)
	p := &scene.Path{Name: name, Opacity: 1, OverprintFill: st.overFill, OverprintLine: st.overOut}
	p.Data = scene.PathData{Segs: page, NonZero: st.nonZero}
	ft := scene.Identity
	if c, ok := find(inner, "ftil"); ok && st.fill != nil && st.fill.typ > 1 {
		if d, err := b.c.data(c); err == nil {
			r := newRd(d)
			var v [6]float64
			for i := range v {
				v[i] = r.f64()
			}
			if !r.bad {
				ft = scene.Matrix{A: v[0], C: v[1], E: v[2] * unit, B: v[3], D: v[4], F: v[5] * unit}
			}
		}
	}
	closed := anyClosed(page)
	if closed {
		p.Fill = b.fill(st.fill, lb, ft, m)
	}
	p.Stroke = b.stroke(st.line, page, m)
	if p.Stroke != nil {
		p.StrokeBehind = st.line.typ&0x10 != 0
		if st.justify != 0 {
			b.note("An outline that lies only inside or outside of its shape is centred on the edge instead.")
		}
	}
	tb := lb
	if fx.ClipContainer {
		tb = emptyBox() // frame and contents fade together
	}
	t := b.transparencyOf(o, st.transparency, tb, m)
	b.fadePath(p, &t)
	if fx.ClipContainer {
		if n := b.powerClip(p, fx.ClipID, t); n != nil {
			return n
		}
	}
	if p.Fill == nil {
		if p.Stroke == nil {
			return []scene.Node{p}
		}
		return b.combine(name, nil, p, spotLine(p), false, t)
	}
	// CorelDRAW fills only the closed parts of a curve.
	var only []scene.Seg
	open := false
	for _, s := range subpaths(page) {
		if isClosed(s) {
			only = append(only, s...)
		} else {
			open = true
		}
	}
	if !open && (t.none() || p.Stroke != nil && t.Target == targetBoth && !(spotLine(p) && t.Opacity < 1)) {
		p.Opacity, p.Blend = t.Opacity, t.Blend
		return []scene.Node{p}
	}
	f := *p
	f.Data.Segs = only
	f.Stroke = nil
	if p.Stroke == nil {
		return b.combine(name, []scene.Node{&f}, nil, false, false, t)
	}
	line := *p
	line.Fill = nil
	line.StrokeBehind = false
	if !t.none() {
		return b.combine(name, []scene.Node{&f}, &line, spotLine(p), p.StrokeBehind, t)
	}
	if p.StrokeBehind {
		return []scene.Node{&line, &f}
	}
	return []scene.Node{&f, &line}
}

// fill places a fill on an object. lb: box of the object before its transform m.
func (b *builder) fill(f *fillStyle, lb box, ft, m scene.Matrix) *scene.Fill {
	if f == nil || f.typ == 0 {
		return nil
	}
	if f.bad {
		b.note("A fill could not be read exactly; please check its colour.")
	}
	solid := &scene.Fill{Kind: scene.Solid, Color: f.c1}
	switch f.typ {
	case 1:
		return solid
	case 2:
		if len(f.grad.stops) < 2 || lb.empty() {
			return solid
		}
		if g := b.gradient(&f.grad, lb, ft.Then(m)); g != nil && within(farFill, g.P0, g.P1) {
			return g
		} else if g != nil {
			b.note("A fill could not be read exactly; please check its colour.")
		}
		return solid
	case 7, 8:
		if t, ok := b.twoCol[f.pat.id]; ok && f.pat.w > 0 && f.pat.h > 0 {
			b.note("A pattern fill is converted; please check its position.")
			return &scene.Fill{Kind: scene.Bitmap, Color: f.c1, Image: t.image(f.c1, f.c2), TileM: tileMatrix(f.pat, lb, ft, m)}
		}
		b.note("A two-colour pattern fill is converted to a plain colour.")
		solid.Color = f.c2
		return solid
	case 9, 11:
		if f.pat.w > 0 && f.pat.h > 0 && f.pat.id != 0 {
			fill := &scene.Fill{Kind: scene.Bitmap, Color: gray(0.5), TileM: tileMatrix(f.pat, lb, ft, m)}
			pic := b.picture(f.pat.id)
			fill.Image = pic.data
			pic.fixup = append(pic.fixup, func(ok, mono bool) {
				if !ok {
					fill.Kind, fill.Image = scene.Solid, nil
					b.note("A pattern fill is converted to a plain colour.")
				} else {
					b.note("A pattern fill is converted; please check its position.")
				}
			})
			return fill
		}
	}
	b.note("A pattern fill is converted to a plain colour.")
	return solid
}

func tileMatrix(p pattern, lb box, ft, m scene.Matrix) scene.Matrix {
	t := scene.Matrix{A: p.w, D: p.h}
	if p.flags&4 != 0 { // the pattern is transformed with the object
		return t.Then(ft).Then(scene.Matrix{A: 1, D: 1, E: lb.x0, F: lb.y0}).Then(m)
	}
	pb := emptyBox()
	for _, q := range []scene.Point{{X: lb.x0, Y: lb.y0}, {X: lb.x1, Y: lb.y0}, {X: lb.x0, Y: lb.y1}, {X: lb.x1, Y: lb.y1}} {
		pb.add(m.Apply(q))
	}
	return t.Then(ft).Then(scene.Matrix{A: 1, D: 1, E: pb.x0, F: pb.y0})
}

func (b *builder) gradient(g *gradient, lb box, m scene.Matrix) *scene.Fill {
	w, h := math.Max(lb.x1-lb.x0, 1e-6), math.Max(lb.y1-lb.y0, 1e-6)
	c := scene.Point{X: (lb.x0 + lb.x1) / 2, Y: (lb.y0 + lb.y1) / 2}
	sin, cos := math.Sincos(g.angle)
	var v scene.Point // the axis of a linear gradient, from start to end
	radius := math.Hypot(w, h) / 2
	if g.hasM {
		c.X += g.dx * w
		c.Y += g.dy * h
		v = scene.Point{X: g.m[0] * w, Y: g.m[1] * h}
		radius *= math.Hypot(g.m[0], g.m[1])
		a, d := math.Hypot(g.m[0], g.m[1]), math.Hypot(g.m[2], g.m[3])
		if g.kind != 1 && math.Abs(a-d) > 0.02*math.Max(a, d) {
			b.note("An elliptical gradient is converted to a circular one.")
		}
	} else {
		pad := math.Max(1-2*g.edge, 0.01)
		l := (math.Abs(w*cos) + math.Abs(h*sin)) * pad
		v = scene.Point{X: cos * l, Y: sin * l}
		if g.kind != 1 {
			c.X += g.cx * w
			c.Y += g.cy * h
			radius = math.Hypot(w/2+math.Abs(g.cx)*w, h/2+math.Abs(g.cy)*h) * pad
		}
	}
	if g.spread != 0 {
		b.note("A gradient that repeats is converted to one that runs once.")
	}
	f := &scene.Fill{Color: g.stops[0].c, Stops: gradientStops(g.stops)}
	switch g.kind {
	case 2, 3, 4:
		f.Kind = map[int]scene.FillKind{2: scene.Radial, 3: scene.Conical, 4: scene.Square}[g.kind]
		if g.kind == 4 {
			radius = radius / math.Hypot(w, h) * math.Max(w, h)
		}
		n := math.Hypot(v.X, v.Y)
		if n < 1e-9 {
			v, n = scene.Point{X: 1}, 1
		}
		det := math.Sqrt(math.Abs(m.A*m.D - m.B*m.C))
		f.P0 = m.Apply(c)
		q := m.Apply(scene.Point{X: c.X + v.X, Y: c.Y + v.Y})
		if k := math.Hypot(q.X-f.P0.X, q.Y-f.P0.Y); k > 1e-9 && det > 0 {
			s := radius * det / k
			f.P1 = scene.Point{X: f.P0.X + (q.X-f.P0.X)*s, Y: f.P0.Y + (q.Y-f.P0.Y)*s}
		} else {
			return nil
		}
		if g.kind != 3 { // the start colour is at the outer edge
			reverse(f.Stops)
			for i := range f.Stops {
				f.Stops[i].Offset = 1 - f.Stops[i].Offset
			}
		}
		return f
	}
	f.Kind = scene.Linear
	n2 := v.X*v.X + v.Y*v.Y
	det := m.A*m.D - m.B*m.C
	if n2 < 1e-12 || math.Abs(det) < 1e-18 {
		return nil
	}
	// The lines of equal colour stay straight and parallel in any transform; the new axis is
	// at right angles to them.
	gx, gy := v.X/n2, v.Y/n2
	qx, qy := (m.D*gx-m.B*gy)/det, (-m.C*gx+m.A*gy)/det
	k := qx*qx + qy*qy
	f.P0 = m.Apply(scene.Point{X: c.X - v.X/2, Y: c.Y - v.Y/2})
	f.P1 = scene.Point{X: f.P0.X + qx/k, Y: f.P0.Y + qy/k}
	return f
}

// gradientStops sorts the stops and turns midpoints other than 50 % into stops of their own.
func gradientStops(in []gradStop) []scene.Stop {
	s := append([]gradStop(nil), in...)
	for i := 1; i < len(s); i++ { // nearly always sorted
		for j := i; j > 0 && s[j].off < s[j-1].off; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	var out []scene.Stop
	for i, g := range s {
		out = append(out, scene.Stop{Offset: g.off, Color: g.c, Opacity: g.alpha})
		if i+1 < len(s) && math.Abs(g.mid-0.5) > 0.005 && g.mid > 0 && g.mid < 1 {
			n := s[i+1]
			out = append(out, scene.Stop{Offset: g.off + g.mid*(n.off-g.off), Color: mix(g.c, n.c), Opacity: (g.alpha + n.alpha) / 2})
		}
	}
	return out
}

func mix(a, b scene.Color) scene.Color {
	if a.Kind != b.Kind || a.SpotName != b.SpotName {
		if a.Kind == scene.RGB || b.Kind == scene.RGB {
			r, g, l := toRGB(a)
			a = rgb(r, g, l)
			r, g, l = toRGB(b)
			b = rgb(r, g, l)
		} else {
			flat := func(c scene.Color) scene.Color {
				v := toCMYK(c)
				t := 1.0
				if c.Kind == scene.Spot {
					t = c.Tint
				}
				return cmyk(v[0]*t, v[1]*t, v[2]*t, v[3]*t)
			}
			a, b = flat(a), flat(b)
		}
	}
	c := a
	c.Tint = (a.Tint + b.Tint) / 2
	for i := range c.V {
		c.V[i] = (a.V[i] + b.V[i]) / 2
	}
	return c
}

func (b *builder) text(o object, parts []chunk, st style, m scene.Matrix, name string) []scene.Node {
	k, ok := find(parts, "txsm")
	if !ok {
		b.note("A text could not be read and is missing.")
		return nil
	}
	d, err := b.c.data(k)
	if err != nil {
		b.note(damagedObject)
		return nil
	}
	t, err := b.readText(d)
	if err != nil || t == nil {
		b.note("A text could not be read and is missing.")
		return nil
	}
	w, h := 0.0, 0.0
	if o.kind == 6 {
		r := newRd(o.args[0x1e])
		r.skip(4)
		w, h = float64(r.i32())*unit, float64(r.i32())*unit
	}
	var line *scene.Stroke
	if o.u32(0x0a) != 0 && st.line.visible() {
		line = b.stroke(st.line, nil, m)
	}
	behind := t.objectLine(line, line != nil && st.line.typ&0x10 != 0, scaleOf(m))
	s := t.toScene(o.kind == 6, w, h, m)
	if s == nil {
		return nil
	}
	for _, n := range t.Notes {
		b.note(n)
	}
	s.Name, s.Opacity = name, 1
	return b.fadeText(s, behind, b.transparencyOf(o, st.transparency, emptyBox(), m))
}

func (b *builder) picture(id uint32) *picture {
	p := b.images[id]
	if p == nil {
		p = &picture{data: &scene.ImageData{}}
		b.images[id] = p
	}
	return p
}

func (b *builder) bitmap(o object, geom []byte, st style, m scene.Matrix, name string) []scene.Node {
	r := newRd(geom)
	x1, y1 := float64(r.i32())*unit, float64(r.i32())*unit
	x2, y2 := float64(r.i32())*unit, float64(r.i32())*unit
	r.skip(32)
	id := r.u32()
	if r.bad {
		b.note(damagedObject)
		return nil
	}
	r.skip(20)
	pts, types := readPoints(r, int(r.u32()&0xffff))
	crop := nodesToPath(pts, types).segs
	x1, x2 = math.Min(x1, x2), math.Max(x1, x2)
	y1, y2 = math.Min(y1, y2), math.Max(y1, y2)
	if r.bad || x2-x1 <= 0 || y2-y1 <= 0 {
		b.note(damagedObject)
	}
	if x2-x1 <= 0 || y2-y1 <= 0 {
		return nil
	}
	img := &scene.Image{Name: name, Opacity: 1}
	img.M = scene.Matrix{A: x2 - x1, D: y2 - y1, E: x1, F: y1}.Then(m)
	if len(crop) > 0 && !sameRect(crop, box{x1, y1, x2, y2}) {
		img.Clip = &scene.PathData{Segs: transformSegs(crop, m)}
	}
	if len(crop) == 0 {
		p := &path{}
		p.move(x1, y1)
		p.line(x2, y1)
		p.line(x2, y2)
		p.line(x1, y2)
		p.close()
		crop = p.segs
	}
	t := b.transparencyOf(o, st.transparency, box{x1, y1, x2, y2}, m)
	frame := transformSegs(crop, m)
	pic := b.picture(id)
	img.Data = pic.data

	g := &scene.Group{Name: name, Opacity: 1, Children: []scene.Node{img}}
	line := b.stroke(st.line, frame, m)
	pic.fixup = append(pic.fixup, func(ok, mono bool) {
		if !ok {
			g.Children = nil
		}
		t := t
		if !ok {
			t.Gradient = nil
		}
		if !ok || !mono {
			if ok {
				b.fadeImage(img, &t)
			}
			if line == nil {
				g.Children = b.combine(name, g.Children, nil, false, false, t)
				return
			}
			edge := &scene.Path{Name: name, Data: scene.PathData{Segs: frame}, Stroke: line, Opacity: 1}
			g.Children = b.combine(name, g.Children, edge, spotLine(edge), false, t)
			return
		}
		// a black and white picture: black in the outline colour, white in the fill colour
		ink := black
		if line != nil {
			ink = line.Color
		}
		img.Data = pic.stencil(ink)
		b.fadeImage(img, &t)
		var paper []scene.Node
		if st.fill != nil && st.fill.typ != 0 {
			back := &scene.Path{Name: name, Data: scene.PathData{Segs: frame}, Opacity: 1}
			back.Fill = &scene.Fill{Kind: scene.Solid, Color: st.fill.c1}
			paper = append(paper, back)
		}
		g.Children = b.combine(name, paper, img, false, false, t)
	})
	return []scene.Node{holder{g, line, &t}}
}

// holder is a group for the parts of one picture. flatten removes it when one part is left.
type holder struct {
	*scene.Group
	line *scene.Stroke // the outline, which is added when the picture is loaded
	fade *transparency // applied when the picture is loaded
}

// stencil gives the black and white picture in one ink colour. Pictures of the same colour are shared.
func (p *picture) stencil(ink scene.Color) *scene.ImageData {
	key := fmt.Sprint(ink)
	if d := p.tiles[key]; d != nil {
		return d
	}
	d := *p.data
	d.Mask, d.MaskColor = true, ink
	if p.tiles == nil {
		p.tiles = map[string]*scene.ImageData{}
	}
	p.tiles[key] = &d
	return &d
}

// sameRect tells whether a path is just the edge of a box. One pixel of difference does not count.
func sameRect(s []scene.Seg, b box) bool {
	if len(s) > 6 || len(s) < 5 {
		return false
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.02 }
	for _, g := range s {
		if g.Kind == scene.CurveTo {
			return false
		}
		if g.Kind == scene.Close {
			continue
		}
		p := g.P[0]
		if !(near(p.X, b.x0) || near(p.X, b.x1)) || !(near(p.Y, b.y0) || near(p.Y, b.y1)) {
			return false
		}
	}
	c := bounds(s)
	return near(c.x0, b.x0) && near(c.x1, b.x1) && near(c.y0, b.y0) && near(c.y1, b.y1)
}

// loadPictures reads the bitmaps that are used, in one pass through their stream.
func (b *builder) loadPictures() {
	sortByPosition(b.bitmaps)
	done := map[uint32]bool{}
	for _, k := range b.bitmaps {
		id, err := b.pictureID(k)
		p := b.images[id]
		if err != nil || p == nil || done[id] {
			if err != nil {
				b.note("The file is damaged: a picture could not be read.")
			}
			continue
		}
		done[id] = true
		mono := false
		d, err := b.pictureData(k)
		if err == nil {
			var note string
			mono, note, err = decodeBitmap(d, p.data)
			b.note(note)
		}
		if err != nil {
			b.note("A picture could not be read and is missing: " + err.Error() + ".")
		}
		for _, f := range p.fixup {
			f(err == nil, mono)
		}
	}
	for id, p := range b.images {
		if !done[id] {
			b.note("A picture is not in the file and is missing.")
			for _, f := range p.fixup {
				f(false, false)
			}
		}
	}
	for _, p := range b.doc.Pages {
		for _, l := range p.Layers {
			l.Children = flatten(l.Children)
		}
		p.Layers = slices.DeleteFunc(p.Layers, func(l *scene.Layer) bool { return b.desktop[l] && len(l.Children) == 0 })
	}
}

// pictureID reads only the start of a bmp record; pictures that are not used are never loaded.
func (b *builder) pictureID(k chunk) (uint32, error) {
	s, off, n, ok := k.ref()
	if !ok {
		d, err := b.c.data(k)
		return le32(d), err
	}
	d, err := b.c.read(s, off, min(n, 4))
	return le32(d), err
}

// pictureData reads a bmp record without its id.
func (b *builder) pictureData(k chunk) ([]byte, error) {
	s, off, n, ok := k.ref()
	if !ok || n < 4 {
		d, err := b.c.data(k)
		return d[min(4, len(d)):], err
	}
	return b.c.read(s, off+4, n-4)
}

// flatten removes the helper groups of pictures that hold just one object, or none.
func flatten(in []scene.Node) []scene.Node {
	var out []scene.Node
	for _, n := range in {
		switch g := n.(type) {
		case holder:
			if len(g.Children) > 1 {
				out = append(out, g.Group)
			} else {
				out = append(out, g.Children...)
			}
		case *scene.Group:
			if g.Children = flatten(g.Children); len(g.Children) > 0 {
				out = append(out, g)
			}
		default:
			out = append(out, n)
		}
	}
	return out
}
