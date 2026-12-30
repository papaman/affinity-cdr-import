// Package scene is the neutral drawing model between the CDR reader and the PDF writer.
//
// Units: points (1/72 inch). Axes: x right, y UP. Origin: bottom-left corner of the page.
// Objects may lie anywhere, also far outside the page (CorelDRAW pasteboard); never drop them.
// Painting order: index 0 of any slice is painted first (is at the back).
package scene

type Point struct{ X, Y float64 }

// Matrix maps x' = A*x + C*y + E ; y' = B*x + D*y + F (same order as PDF "a b c d e f cm").
type Matrix struct{ A, B, C, D, E, F float64 }

var Identity = Matrix{A: 1, D: 1}

func (m Matrix) Apply(p Point) Point {
	return Point{m.A*p.X + m.C*p.Y + m.E, m.B*p.X + m.D*p.Y + m.F}
}

// Then returns the matrix that applies m first and n after it.
func (m Matrix) Then(n Matrix) Matrix {
	return Matrix{
		A: m.A*n.A + m.B*n.C, B: m.A*n.B + m.B*n.D,
		C: m.C*n.A + m.D*n.C, D: m.C*n.B + m.D*n.D,
		E: m.E*n.A + m.F*n.C + n.E, F: m.E*n.B + m.F*n.D + n.F,
	}
}

type Document struct {
	Title    string
	Pages    []*Page
	Warnings []string // plain-language notes on things that could not be converted exactly
	Report   Report   // what to check afterwards
}

type Page struct {
	Name          string
	Width, Height float64
	Layers        []*Layer // [0] is the back-most layer
	View          *Rect    // visible area when it is not the page itself, see ShowAll
}

type Layer struct {
	Name     string
	Hidden   bool
	Locked   bool
	NoPrint  bool
	Children []Node
}

// Node is one of *Group, *Path, *Text, *Image.
type Node interface{ isNode() }

// Group is a Corel group, or a PowerClip when Clip is set (Clip is in page space).
type Group struct {
	Name     string
	Clip     *PathData // nil = no clip
	Opacity  float64   // 0..1, 1 = opaque
	Blend    string    // PDF blend mode name, "" = Normal
	Children []Node
}

type SegKind uint8

const (
	MoveTo SegKind = iota
	LineTo
	CurveTo // P[0], P[1] controls, P[2] end
	Close
)

type Seg struct {
	Kind SegKind
	P    [3]Point // MoveTo/LineTo use P[0]
}

type PathData struct {
	Segs    []Seg
	NonZero bool // false = even-odd (CorelDRAW default)
}

type Path struct {
	Name          string
	Data          PathData // page space
	Fill          *Fill    // nil = no fill
	Stroke        *Stroke  // nil = no outline
	StrokeBehind  bool     // outline is painted behind the fill
	Opacity       float64  // uniform, 0..1, 1 = opaque
	Blend         string
	OverprintFill bool
	OverprintLine bool
}

type ColorKind uint8

const (
	CMYK         ColorKind = iota // V[0..3] 0..1
	RGB                           // V[0..2] 0..1
	Gray                          // V[0] 0..1, 0 = black, 1 = white
	Lab                           // V[0] L 0..100, V[1] a, V[2] b
	Spot                          // SpotName + Tint, with the CMYK alternate for 100% tint in V[0..3]
	Registration                  // PDF /All
)

type Color struct {
	Kind     ColorKind
	V        [4]float64
	SpotName string  // exact name, e.g. "CutContour"
	Tint     float64 // 0..1, for Spot
}

type FillKind uint8

const (
	Solid FillKind = iota
	Linear
	Radial
	Conical
	Square
	Bitmap // tiled bitmap pattern
)

type Stop struct {
	Offset  float64 // 0..1
	Color   Color
	Opacity float64
}

type Fill struct {
	Kind  FillKind
	Color Color
	// Gradients, in page space. Linear: P0 start, P1 end. Radial/Conical/Square: P0 centre
	// (offset 0), P1 a point on the outer edge (offset 1).
	P0, P1 Point
	Stops  []Stop // sorted by Offset, at least two
	// Bitmap: Image is one tile; TileM maps the unit square (0..1, y up) to the first tile in page space.
	Image *ImageData
	TileM Matrix
}

type Stroke struct {
	Width      float64 // points, 0 = hairline
	Color      Color
	Cap        int // PDF: 0 butt, 1 round, 2 square
	Join       int // PDF: 0 miter, 1 round, 2 bevel
	MiterLimit float64
	Dash       []float64 // points, on/off
	// Nib (calligraphic pens): NibScale 1 = round pen, else height/width of the nib; angle in degrees.
	NibScale, NibAngle float64
	// Arrow heads already placed in page space and filled with Color.
	Arrows []PathData
}

// ImageData holds undecoded pixels, top row first, no row padding.
type ImageData struct {
	W, H  int
	Comps int    // 1 gray, 3 RGB, 4 CMYK (0 = no ink)
	Bits  int    // 8, or 1 for Comps==1 (packed MSB first, rows padded to bytes)
	Pix   []byte // raw samples; ignored when JPEG is set
	JPEG  []byte
	Alpha []byte // nil or W*H bytes, 255 = opaque
	// 1-bit images with a transparent paper: Mask true = Pix is a stencil; 1 bits are painted with MaskColor.
	Mask      bool
	MaskColor Color
}

type Image struct {
	Name    string
	Data    *ImageData // share the pointer when the same bitmap is used twice
	M       Matrix     // maps the unit square (y up, image top at y=1) to page space
	Clip    *PathData  // page space crop, nil = none
	Opacity float64
	Blend   string
}

type Align int

const (
	Left Align = iota
	Center
	Right
	Justify
	ForceJustify
)

type Span struct {
	Text      string // UTF-8, no line breaks
	Font      string // Windows family name, e.g. "Arial"
	Bold      bool
	Italic    bool
	Weight    int     // 100..900, 0 = from Bold
	Size      float64 // points, before Text.M
	Fill      *Fill
	Stroke    *Stroke
	Underline bool
	Strike    bool
	CharSpace float64 // extra space after each character, fraction of a space's width
	WordSpace float64 // multiplier of a space's width, 1 = normal
	DX, DY    float64 // shift in em
	Rotate    float64 // degrees
}

type Paragraph struct {
	Spans                                []Span
	Align                                Align
	LineHeight                           float64 // multiple of font size, 0 = 1.2 (CorelDRAW 100%)
	SpaceBefore                          float64 // points
	SpaceAfter                           float64
	FirstIndent, LeftIndent, RightIndent float64
}

// Text: artistic text (Frame W,H = 0) has its first baseline's alignment point at the origin of M.
// Paragraph text has a frame whose top-left corner is the origin of M, extending W right and H down.
type Text struct {
	Name    string
	M       Matrix // text space (points) to page space
	W, H    float64
	Paras   []Paragraph
	Path    *PathData // text on a path (page space), nil = none
	Opacity float64
	Blend   string
}

func (*Group) isNode() {}
func (*Path) isNode()  {}
func (*Text) isNode()  {}
func (*Image) isNode() {}
