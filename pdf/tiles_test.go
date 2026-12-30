package pdf

import (
	"strings"
	"testing"

	"cdr2affinity/scene"
)

// Tiles so small that their number is beyond exact counting must become a pattern: counting them one
// by one would never end.
func TestTinyTiles(t *testing.T) {
	im := &scene.ImageData{W: 1, H: 1, Comps: 1, Bits: 8, Pix: []byte{9}}
	const x, w = 1 << 60, 1 << 9 // x+1 is x here
	s, _ := render(t, nil, &scene.Path{Data: square(x, 0, w, 0.5), Opacity: 1,
		Fill: &scene.Fill{Kind: scene.Bitmap, Image: im, TileM: scene.Matrix{A: 2, D: 1}}})
	if !strings.Contains(s, "/PatternType 1") {
		t.Error("no pattern")
	}
}
