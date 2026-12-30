package scene

// Report is what the user should check after a conversion. The reader and the writer fill it in
// through Document.Report; the shell only shows it.
type Report struct {
	SavedBy string    // e.g. "CorelDRAW 2025", "" = unknown
	Pages   int       // pages written
	Spots   []SpotUse // named spot colours, sorted by name
	Fonts   []FontUse // fonts of live or outlined text, sorted by name
	Notes   []string  // plain-language notes on things that could not be converted exactly
}

// SpotUse counts the objects that use a named spot colour, such as CutContour.
type SpotUse struct {
	Name     string
	Outlines int     // objects with this colour as outline
	Fills    int     // objects with this colour in the fill
	Hidden   int     // objects among them on a layer that is hidden or does not print
	Length   float64 // total length of those outlines in points
	Cut      bool    // the name is a usual name for a cutting line
}

// FontUse tells what happened to a font.
type FontUse struct {
	Name     string // family and style as in the drawing
	Missing  bool   // family or style not installed, or damaged; Used was taken instead
	Used     string // font that was used when Missing, "" = none, the text is missing
	Outlined bool   // the text became curves because the font cannot or may not be embedded
}
