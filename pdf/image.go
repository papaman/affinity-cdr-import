package pdf

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"hash/adler32"
	"io"
	"math"
	"runtime"
	"sync"

	"cdr2affinity/scene"
)

func (c *content) image(im *scene.Image) {
	if im.Data == nil {
		return
	}
	k := alpha(im.Opacity, im.Blend)
	clip := im.Clip
	if clip != nil && covers(clip, im.M) {
		clip = nil
	}
	if clip != nil {
		c.gs(gsKey{})
		c.push()
		c.clip(clip)
	}
	c.gs(k)
	if im.Data.Mask {
		c.set(&c.st.fill, c.color(im.Data.MaskColor, false))
	}
	c.put(im.Data, im.M)
	if clip != nil {
		c.pop()
	}
}

// covers reports whether the clip is just the outline of the image itself.
func covers(d *scene.PathData, m scene.Matrix) bool {
	inv, ok := invert(m)
	if !ok {
		return false
	}
	corners := map[[2]int]bool{}
	for _, s := range d.Segs {
		if s.Kind == scene.Close {
			continue
		}
		if s.Kind == scene.CurveTo {
			return false
		}
		q := inv.Apply(s.P[0])
		x, y := math.Round(q.X), math.Round(q.Y)
		if math.Abs(q.X-x) > 1e-4 || math.Abs(q.Y-y) > 1e-4 || x < 0 || x > 1 || y < 0 || y > 1 {
			return false
		}
		corners[[2]int{int(x), int(y)}] = true
	}
	return len(corners) == 4 && len(d.Segs) <= 6
}

func (c *content) put(im *scene.ImageData, m scene.Matrix) {
	r, ok := c.w.images[im]
	if !ok {
		r = c.w.writeImage(im)
		c.w.images[im] = r
	}
	if r == "" {
		return
	}
	n := "I" + r[:len(r)-4]
	c.use("XObject", n, r)
	c.op("q " + matrix(m) + " cm /" + n + " Do Q")
}

// jpegInfo reads the frame header.
func jpegInfo(b []byte) (w, h, comps int, adobe bool) {
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			i++
			continue
		}
		m := b[i+1]
		if m == 0xFF {
			i++
			continue
		}
		if m == 0 || m == 1 || m >= 0xD0 && m <= 0xD8 {
			i += 2
			continue
		}
		if m == 0xDA || m == 0xD9 {
			break
		}
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if m == 0xEE && n >= 14 && i+9 <= len(b) && string(b[i+4:i+9]) == "Adobe" {
			adobe = true
		}
		if m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC && i+10 <= len(b) {
			h, w, comps = int(binary.BigEndian.Uint16(b[i+5:])), int(binary.BigEndian.Uint16(b[i+7:])), int(b[i+9])
		}
		i += 2 + n
	}
	return
}

func (w *writer) writeImage(im *scene.ImageData) string {
	W, H, comps, bits := im.W, im.H, im.Comps, im.Bits
	adobe := false
	if im.JPEG != nil {
		W, H, comps, adobe = jpegInfo(im.JPEG)
		bits = 8
	}
	if bits == 0 {
		bits = 8
	}
	space, ok := map[int]string{1: "/DeviceGray", 3: "/DeviceRGB", 4: "/DeviceCMYK"}[comps]
	if W <= 0 || H <= 0 || !ok && !im.Mask {
		w.warn("An image could not be written: its data are damaged.")
		return ""
	}
	extra := ""
	if im.Alpha != nil && !im.Mask {
		id := w.alloc()
		aw, ah := im.W, im.H
		if aw <= 0 || ah <= 0 {
			aw, ah = W, H
		}
		w.pixels(id, fmt.Sprintf("/Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/DeviceGray/BitsPerComponent 8", aw, ah), im.Alpha, aw, ah, 1, 8)
		extra = "/SMask " + ref(id)
	}
	id := w.alloc()
	dict := fmt.Sprintf("/Type/XObject/Subtype/Image/Width %d/Height %d", W, H)
	switch {
	case im.JPEG != nil:
		if comps == 4 && adobe { // Adobe programs store CMYK inverted
			extra += "/Decode[1 0 1 0 1 0 1 0]"
		}
		w.stream(id, dict+"/ColorSpace"+space+"/BitsPerComponent 8/Filter/DCTDecode"+extra, im.JPEG)
	case im.Mask:
		w.pixels(id, dict+"/ImageMask true/BitsPerComponent 1/Decode[1 0]", im.Pix, W, H, 1, 1)
	default:
		w.pixels(id, dict+"/ColorSpace"+space+fmt.Sprintf("/BitsPerComponent %d", bits)+extra, im.Pix, W, H, comps, bits)
	}
	return ref(id)
}

// pixels compresses raw rows straight into the file, blocks of rows in parallel. 8-bit data get
// PNG row filters, which makes photos clearly smaller.
func (w *writer) pixels(id int, dict string, pix []byte, W, H, comps, bits int) {
	length := w.alloc()
	row := (W*comps*bits + 7) / 8
	filter := bits == 8
	w.begin(id)
	fmt.Fprintf(w, "<<%s/Filter/FlateDecode", dict)
	if filter {
		fmt.Fprintf(w, "/DecodeParms<</Predictor 15/Colors %d/Columns %d>>", comps, W)
	}
	fmt.Fprintf(w, "/Length %s>>stream\n", ref(length))
	start := w.pos
	w.Write([]byte{0x78, 0x9C})
	type block struct {
		z   []byte
		sum uint32
		n   int
	}
	rows := max(1, (1<<20)/row)
	queue := make(chan chan block, runtime.NumCPU()+1)
	go func() {
		defer close(queue)
		for y := 0; y < H; y += rows {
			res := make(chan block, 1)
			queue <- res
			go func(y0, y1 int) { res <- pack(pix, row, comps, y0, y1, filter) }(y, min(y+rows, H))
		}
	}()
	sum := uint32(1)
	for res := range queue {
		b := <-res
		w.Write(b.z)
		sum = adlerJoin(sum, b.sum, b.n)
	}
	w.Write(binary.BigEndian.AppendUint32([]byte{0x03, 0x00}, sum)) // empty last block
	n := w.pos - start
	io.WriteString(w, "\nendstream\nendobj\n")
	w.object(length, fmt.Sprint(n))
}

var flaters = sync.Pool{New: func() any { z, _ := flate.NewWriter(nil, 5); return z }}

func pack(pix []byte, row, bpp, y0, y1 int, filter bool) (b struct {
	z   []byte
	sum uint32
	n   int
}) {
	line := func(y int) []byte { // short data are filled up with zeros
		if y < 0 || y*row >= len(pix) {
			return make([]byte, row)
		}
		if (y+1)*row > len(pix) {
			l := make([]byte, row)
			copy(l, pix[y*row:])
			return l
		}
		return pix[y*row : (y+1)*row]
	}
	var out bytes.Buffer
	z := flaters.Get().(*flate.Writer) // big: about 0.6 MB each
	defer flaters.Put(z)
	z.Reset(&out)
	h := adler32.New()
	t := io.MultiWriter(z, h)
	sub, up := make([]byte, row+1), make([]byte, row+1)
	sub[0], up[0] = 1, 2
	none := make([]byte, row+1)
	for y := y0; y < y1; y++ {
		cur := line(y)
		if !filter {
			t.Write(cur)
			b.n += row
			continue
		}
		prev := line(y - 1)
		copy(none[1:], cur)
		var c0, c1, c2 int
		for i, v := range cur {
			var left byte
			if i >= bpp {
				left = cur[i-bpp]
			}
			s, u := v-left, v-prev[i]
			sub[i+1], up[i+1] = s, u
			c0 += abs8(v)
			c1 += abs8(s)
			c2 += abs8(u)
		}
		switch {
		case c0 <= c1 && c0 <= c2:
			t.Write(none)
		case c1 < c2:
			t.Write(sub)
		default:
			t.Write(up)
		}
		b.n += row + 1
	}
	z.Flush()
	b.z, b.sum = out.Bytes(), h.Sum32()
	return b
}

func abs8(v byte) int {
	if v >= 128 {
		return 256 - int(v)
	}
	return int(v)
}

// adlerJoin gives the checksum of two joined blocks; n is the length of the second one.
func adlerJoin(a, b uint32, n int) uint32 {
	const m = 65521
	rem := uint64(n % m)
	a1, a2 := uint64(a&0xFFFF), uint64(a>>16)
	b1, b2 := uint64(b&0xFFFF), uint64(b>>16)
	s1 := (a1 + b1 + m - 1) % m
	s2 := (rem*a1 + a2 + b2 + m - rem) % m
	return uint32(s2<<16 | s1)
}
