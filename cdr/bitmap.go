// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"errors"
	"fmt"

	"cdr2affinity/scene"
)

// rimage is the header of one picture inside a bmp record.
type rimage struct {
	model, w, h, bpp, stride int
	data                     []byte
	palette                  []uint32
}

const riHeader = 14 // "RI", size, 0, offset of the data

// readRImage reads the picture header after its "RI" part, the palette and the pixels.
func readRImage(r *rd, mask bool) (im rimage, err error) {
	im.model = int(r.u32())
	r.skip(4)
	im.w, im.h = int(r.u32()), int(r.u32())
	r.skip(4)
	im.bpp = int(r.u32())
	r.skip(4)
	size := int(r.u32())
	r.skip(32)
	if !mask && im.bpp < 24 && im.model != 5 && im.model != 6 {
		r.skip(2)
		n := int(r.u16())
		for i := 0; i < n && r.left() >= 3; i++ {
			b, g, d := r.u8(), r.u8(), r.u8()
			im.palette = append(im.palette, uint32(b)|uint32(g)<<8|uint32(d)<<16)
		}
	}
	if im.palette != nil && im.bpp <= 8 && im.bpp&(im.bpp-1) != 0 {
		return im, errors.New("the picture header is damaged")
	}
	if r.bad || im.w <= 0 || im.h <= 0 || im.w > 1<<20 || im.h > 1<<20 || im.bpp <= 0 || im.bpp > 64 {
		return im, errors.New("the picture header is damaged")
	}
	if size > r.left() {
		size = r.left()
	}
	im.data = r.take(size)
	im.stride = size / im.h
	if im.stride < (im.w*im.bpp+7)/8 {
		return im, errors.New("the picture is cut off")
	}
	return im, nil
}

// decodeBitmap decodes a bmp record (without its id) into img. mono is true for black and white pictures: their
// bits are 1 where the picture is black.
func decodeBitmap(b []byte, img *scene.ImageData) (mono bool, note string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("the picture is damaged")
		}
	}()
	r := newRd(b)
	r.skip(pictureStart(b))
	im, err := readRImage(r, false)
	if err != nil {
		return false, "", err
	}
	mono, note, err = im.pixels(img)
	if err != nil {
		return mono, note, err
	}
	// a picture of 8 bits with the same size may follow: the transparency
	if r.left() > riHeader+64 && r.b[r.o] == 'R' && r.b[r.o+1] == 'I' {
		r.skip(riHeader)
		m, err := readRImage(r, true)
		if err == nil && m.w == im.w && m.h == im.h && (m.bpp == 8 || m.bpp == 1) {
			a := make([]byte, m.w*m.h)
			opaque := true
			for y := 0; y < m.h; y++ {
				src := m.data[(m.h-1-y)*m.stride:]
				dst := a[y*m.w : (y+1)*m.w]
				if m.bpp == 8 {
					copy(dst, src)
				} else {
					for x := range dst {
						if src[x>>3]&(0x80>>(x&7)) != 0 {
							dst[x] = 255
						}
					}
				}
				for _, v := range dst {
					if v != 255 {
						opaque = false
						break
					}
				}
			}
			if !opaque {
				img.Alpha = a
			}
		} else {
			note = "The transparency of a picture could not be read."
		}
	}
	return mono, note, nil
}

// pixels converts to top row first without padding.
func (im *rimage) pixels(img *scene.ImageData) (mono bool, note string, err error) {
	w, h := im.w, im.h
	img.W, img.H, img.Bits = w, h, 8
	row := func(y int) []byte { return im.data[(h-1-y)*im.stride : (h-y)*im.stride] }
	switch {
	case im.model == 6 || im.bpp == 1 && im.palette == nil:
		n := (w + 7) / 8
		img.Comps, img.Bits = 1, 1
		img.Pix = make([]byte, n*h)
		last := byte(0xff << (n*8 - w))
		for y := 0; y < h; y++ {
			dst := img.Pix[y*n : (y+1)*n]
			for i, v := range row(y)[:n] {
				dst[i] = ^v
			}
			dst[n-1] &= last
		}
		return true, "", nil
	case im.palette != nil && im.bpp <= 8:
		if w*h > 1<<29 {
			return false, "", errors.New("the picture is too big")
		}
		img.Comps = 3
		img.Pix = make([]byte, w*h*3)
		for y := 0; y < h; y++ {
			src, dst := row(y), img.Pix[y*w*3:]
			for x := 0; x < w; x++ {
				bit := x * im.bpp
				i := int(src[bit>>3]>>(8-im.bpp-bit&7)) & (1<<im.bpp - 1)
				if i >= len(im.palette) {
					i = len(im.palette) - 1
				}
				v := im.palette[i]
				dst[x*3], dst[x*3+1], dst[x*3+2] = byte(v>>16), byte(v>>8), byte(v)
			}
		}
		return false, "", nil
	}
	// step: bytes of a pixel, wide: bytes of a sample (the high byte is used)
	wide := 1
	comps := 3
	switch im.model {
	case 5:
		comps = 1
	case 3:
		comps = 4
	}
	if im.bpp == comps*16 {
		wide = 2
		note = "A picture with 16 bits for each colour is converted to 8 bits."
	}
	step := im.bpp / 8
	if im.bpp%8 != 0 || step < comps*wide {
		return false, "", fmt.Errorf("a picture of an unknown kind (model %d, %d bits)", im.model, im.bpp)
	}
	img.Comps = comps
	img.Pix = make([]byte, w*h*comps)
	var conv func(a, b, c byte) (byte, byte, byte)
	switch im.model {
	case 1, 10: // blue, green, red
		conv = func(a, b, c byte) (byte, byte, byte) { return c, b, a }
	case 2: // CMY
		conv = func(a, b, c byte) (byte, byte, byte) { return 255 - a, 255 - b, 255 - c }
	case 3, 5:
	case 11: // Lab
		cache := map[[3]byte][3]byte{}
		conv = func(a, b, c byte) (byte, byte, byte) {
			k := [3]byte{a, b, c}
			v, ok := cache[k]
			if !ok {
				r, g, l := toRGB(lab(float64(a)*100/255, float64(b)-128, float64(c)-128))
				v = [3]byte{byte(r*255 + 0.5), byte(g*255 + 0.5), byte(l*255 + 0.5)}
				if len(cache) < 1<<20 {
					cache[k] = v
				}
			}
			return v[0], v[1], v[2]
		}
		note = "A picture in Lab colours is converted to RGB."
	default:
		conv = func(a, b, c byte) (byte, byte, byte) { return c, b, a }
		note = "A picture uses a rare colour model; please check its colours."
	}
	for y := 0; y < h; y++ {
		src, dst := row(y), img.Pix[y*w*comps:(y+1)*w*comps]
		if conv == nil && wide == 1 && step == comps {
			copy(dst, src)
			continue
		}
		for x, i, o := 0, wide-1, 0; x < w; x, i, o = x+1, i+step, o+comps {
			if conv != nil {
				dst[o], dst[o+1], dst[o+2] = conv(src[i], src[i+wide], src[i+2*wide])
			} else {
				for c := 0; c < comps; c++ {
					dst[o+c] = src[i+c*wide]
				}
			}
		}
	}
	return false, note, nil
}

// twoColour is a bmpf record: a pattern of one bit for each pixel.
type twoColour struct {
	w, h int
	bits []byte
}

func parseTwoColour(b []byte) (id uint32, p twoColour, ok bool) {
	r := newRd(b)
	id = r.u32()
	if r.u32() != 40 {
		return id, p, false
	}
	p.w, p.h = int(r.u32()), int(r.u32())
	r.skip(2)
	bpp := r.u16()
	r.skip(4)
	size := int(r.u32())
	if r.bad || bpp != 1 || p.w <= 0 || p.h <= 0 || p.w > 1<<12 || p.h > 1<<12 || size <= 0 || size > r.left() {
		return id, p, false
	}
	p.bits = r.b[len(r.b)-size:]
	return id, p, (p.w+7)/8*p.h <= size
}

// image paints the pattern: 1 bits in the background colour.
func (p twoColour) image(fg, bg scene.Color) *scene.ImageData {
	img := &scene.ImageData{W: p.w, H: p.h, Bits: 8, Comps: 3}
	px := func(c scene.Color) []byte {
		if img.Comps == 4 {
			v := toCMYK(c)
			return []byte{byte(v[0]*255 + 0.5), byte(v[1]*255 + 0.5), byte(v[2]*255 + 0.5), byte(v[3]*255 + 0.5)}
		}
		r, g, b := toRGB(c)
		return []byte{byte(r*255 + 0.5), byte(g*255 + 0.5), byte(b*255 + 0.5)}
	}
	if fg.Kind != scene.RGB && bg.Kind != scene.RGB {
		img.Comps = 4
	}
	f, b := px(fg), px(bg)
	stride := (p.w + 7) / 8
	for y := p.h - 1; y >= 0; y-- {
		row := p.bits[y*stride:]
		for x := 0; x < p.w; x++ {
			if row[x>>3]&(0x80>>(x&7)) != 0 {
				img.Pix = append(img.Pix, b...)
			} else {
				img.Pix = append(img.Pix, f...)
			}
		}
	}
	return img
}
