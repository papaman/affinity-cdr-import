package fonts

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// Dir is a Source that searches font folders. The folders are scanned at the first Find; the
// names are kept in a cache file, so later runs only look at new and changed files.
type Dir struct {
	Dirs  []string
	Files []string // single files, e.g. from the Windows registry
	Cache string   // cache file, "" = none

	once  sync.Once
	fonts []*Font
	fam   map[string][]*Font
	alias map[string][]*Font
	mu    sync.Mutex
	fall  map[rune]*Font
}

// System searches the installed fonts of this computer.
func System() *Dir {
	d := &Dir{}
	d.Dirs, d.Files = systemFonts()
	if c, err := os.UserCacheDir(); err == nil {
		d.Cache = filepath.Join(c, "cdr2affinity", "fonts-1.json")
	}
	return d
}

// NewDir searches the given folders and their subfolders, without a cache file.
func NewDir(dirs ...string) *Dir { return &Dir{Dirs: dirs} }

type cached struct {
	Size, Time int64
	Fonts      []Info
}

func isFont(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".ttf", ".otf", ".ttc", ".otc":
		return true
	}
	return false
}

func (d *Dir) scan() {
	type file struct {
		path string
		c    cached
	}
	var files []*file
	seen := map[string]bool{}
	add := func(p string, fi os.FileInfo) {
		k := p
		if runtime.GOOS == "windows" {
			k = strings.ToLower(p)
		}
		if fi == nil || fi.IsDir() || seen[k] {
			return
		}
		seen[k] = true
		files = append(files, &file{p, cached{Size: fi.Size(), Time: fi.ModTime().UnixNano()}})
	}
	for _, dir := range d.Dirs {
		filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() && isFont(p) {
				fi, err := e.Info()
				if err == nil && fi.Mode()&os.ModeSymlink != 0 {
					fi, err = os.Stat(p)
				}
				if err == nil {
					add(p, fi)
				}
			}
			return nil
		})
	}
	for _, p := range d.Files {
		if isFont(p) {
			if fi, err := os.Stat(p); err == nil {
				add(p, fi)
			}
		}
	}
	old := map[string]cached{}
	if d.Cache != "" {
		if b, err := os.ReadFile(d.Cache); err == nil {
			if json.Unmarshal(b, &old) != nil {
				old = map[string]cached{}
			}
		}
	}
	var wg sync.WaitGroup
	sem := make(chan bool, 4*runtime.NumCPU())
	changed := len(old) != len(files)
	for _, f := range files {
		if o, ok := old[f.path]; ok && o.Size == f.c.Size && o.Time == f.c.Time {
			f.c = o
			continue
		}
		changed = true
		wg.Add(1)
		sem <- true
		go func() {
			defer func() { recover(); <-sem; wg.Done() }()
			f.c.Fonts, _ = readInfo(f.path)
		}()
	}
	wg.Wait()
	d.fam, d.alias, d.fall = map[string][]*Font{}, map[string][]*Font{}, map[rune]*Font{}
	next := map[string]cached{}
	for _, f := range files {
		next[f.path] = f.c
		for _, in := range f.c.Fonts {
			ft := &Font{Info: in}
			d.fonts = append(d.fonts, ft)
			for _, n := range in.Families {
				d.fam[n] = append(d.fam[n], ft)
			}
			for _, n := range in.Aliases {
				d.alias[n] = append(d.alias[n], ft)
			}
		}
	}
	if changed && d.Cache != "" {
		if b, err := json.Marshal(next); err == nil && os.MkdirAll(filepath.Dir(d.Cache), 0o755) == nil {
			tmp := d.Cache + ".tmp"
			if os.WriteFile(tmp, b, 0o644) == nil {
				os.Rename(tmp, d.Cache)
			}
		}
	}
}

// Fonts lists everything that was found.
func (d *Dir) Fonts() []*Font { d.once.Do(d.scan); return d.fonts }

func pick(l []*Font, italic bool, weight, width int) *Font {
	var best *Font
	bs := math.Inf(1)
	for _, f := range l {
		s := math.Abs(float64(f.Weight - weight))
		if (f.Weight < 500) != (weight < 500) {
			s += 50
		}
		if f.Italic != italic {
			s += 2000
		}
		s += 300 * math.Abs(float64(f.Width-width))
		if f.Variable {
			s++ // prefer a static font of the same style
		}
		if s < bs {
			best, bs = f, s
		}
	}
	return best
}

var weightWords = map[string]int{
	"thin": 100, "hairline": 100, "extralight": 200, "ultralight": 200, "light": 300, "book": 400,
	"regular": 400, "roman": 400, "normal": 400, "medium": 500, "semibold": 600, "demibold": 600,
	"demi": 600, "bold": 700, "extrabold": 800, "ultrabold": 800, "heavy": 900, "black": 900,
}
var widthWords = map[string]int{
	"ultracondensed": 1, "extracondensed": 2, "condensed": 3, "cond": 3, "narrow": 3, "cn": 3,
	"semicondensed": 4, "semiexpanded": 6, "expanded": 7, "extended": 7, "wide": 7,
}

// substitutes lists fonts with the same or similar metrics.
var substitutes = map[string][]string{
	"arial":              {"Liberation Sans", "Arimo", "Helvetica", "Nimbus Sans", "FreeSans"},
	"helvetica":          {"Arial", "Liberation Sans", "Arimo", "Nimbus Sans", "FreeSans"},
	"helveticaneue":      {"Arial", "Liberation Sans"},
	"swiss721bt":         {"Arial", "Liberation Sans"},
	"arialnarrow":        {"Liberation Sans Narrow", "Arial Narrow", "Roboto Condensed", "Arial"},
	"arialblack":         {"Inter Black", "Arial"},
	"timesnewroman":      {"Liberation Serif", "Tinos", "Times", "Nimbus Roman", "FreeSerif"},
	"times":              {"Times New Roman", "Liberation Serif", "Tinos"},
	"timesnewromanps":    {"Times New Roman", "Liberation Serif"},
	"couriernew":         {"Liberation Mono", "Cousine", "Courier", "FreeMono"},
	"courier":            {"Courier New", "Liberation Mono"},
	"calibri":            {"Carlito"},
	"cambria":            {"Caladea"},
	"georgia":            {"Gelasio", "Times New Roman"},
	"verdana":            {"DejaVu Sans"},
	"tahoma":             {"Verdana", "DejaVu Sans"},
	"segoeui":            {"Selawik", "Open Sans", "Arial"},
	"palatinolinotype":   {"Palatino", "TeX Gyre Pagella", "Times New Roman"},
	"bookantiqua":        {"Palatino Linotype", "Times New Roman"},
	"garamond":           {"EB Garamond", "Times New Roman"},
	"centurygothic":      {"URW Gothic", "TeX Gyre Adventor"},
	"avantgardebkbt":     {"Century Gothic", "URW Gothic"},
	"futura":             {"Century Gothic"},
	"futurabkbt":         {"Century Gothic"},
	"impact":             {"Anton", "Arial"},
	"comicsansms":        {"Comic Neue"},
	"trebuchetms":        {"Fira Sans", "Arial"},
	"franklingothicbook": {"Libre Franklin", "Arial"},
}

func (d *Dir) family(name string, italic bool, weight int) *Font {
	k := fold(name)
	if l := d.fam[k]; l != nil {
		return pick(l, italic, weight, 5)
	}
	// A full name, such as "Arial Bold": the name decides the style.
	if l := d.alias[k]; l != nil {
		return pick(l, italic || l[0].Italic, weight, 5)
	}
	return nil
}

// Find implements Source.
func (d *Dir) Find(family string, bold, italic bool, weight int) (*Font, bool) {
	d.once.Do(d.scan)
	if weight == 0 {
		weight = 400
		if bold {
			weight = 700
		}
	}
	if f := d.family(family, italic, weight); f != nil {
		return f, true
	}
	// "Family SemiBold Condensed Italic": take the style words off the end.
	words := strings.FieldsFunc(family, func(r rune) bool { return r == ' ' || r == '-' || r == '_' })
	w, wd, it := weight, 5, italic
	for len(words) > 1 {
		s := strings.ToLower(words[len(words)-1])
		if v, ok := weightWords[s]; ok {
			w = v
		} else if v, ok := widthWords[s]; ok {
			wd = v
		} else if s == "italic" || s == "oblique" {
			it = true
		} else {
			break
		}
		words = words[:len(words)-1]
		if l := d.fam[fold(strings.Join(words, " "))]; l != nil {
			f := pick(l, it, w, wd)
			return f, f.Italic == it && f.Width == wd && f.Weight/100 == w/100
		}
	}
	base := fold(strings.Join(words, " "))
	try := append(append([]string(nil), substitutes[fold(family)]...), substitutes[base]...)
	low := strings.ToLower(family)
	has := func(l ...string) bool {
		for _, s := range l {
			if strings.Contains(low, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("mono", "courier", "consol", "typewriter"):
		try = append(try, "Courier New", "Liberation Mono", "DejaVu Sans Mono")
	case has("serif", "times", "roman", "garamond", "baskerville", "bodoni", "caslon", "century sch", "palatino", "minion", "didot") && !has("sans"):
		try = append(try, "Times New Roman", "Liberation Serif", "DejaVu Serif")
	case wd < 5 || has("condensed", "narrow"):
		try = append(try, "Arial Narrow", "Liberation Sans Narrow")
	}
	try = append(try, "Arial", "Liberation Sans", "Helvetica", "Segoe UI", "DejaVu Sans", "Noto Sans", "FreeSans")
	for _, n := range try {
		if f := d.family(n, it, w); f != nil && f.Load() == nil {
			return f, false
		}
	}
	l := append([]*Font(nil), d.fonts...)
	sort.SliceStable(l, func(i, j int) bool { return l[i].Path < l[j].Path })
	for _, f := range l {
		if f.GlyphID('a') != 0 {
			return f, false
		}
	}
	return nil, false
}

// Fallback implements FallbackSource.
func (d *Dir) Fallback(r rune, bold, italic bool, weight int) *Font {
	d.once.Do(d.scan)
	for _, n := range []string{"Arial", "Liberation Sans", "Segoe UI", "Tahoma", "DejaVu Sans", "Noto Sans",
		"Segoe UI Symbol", "Segoe UI Emoji", "Arial Unicode MS", "Microsoft YaHei", "MS Gothic", "Malgun Gothic", "FreeSans", "FreeSerif"} {
		if weight == 0 && bold {
			weight = 700
		} else if weight == 0 {
			weight = 400
		}
		if f := d.family(n, italic, weight); f != nil && f.GlyphID(r) != 0 {
			return f
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if f, ok := d.fall[r]; ok {
		return f
	}
	d.fall[r] = nil
	for i, f := range d.fonts {
		if i > 400 {
			break
		}
		unused := f.data == nil
		if f.GlyphID(r) != 0 {
			d.fall[r] = f
			break
		}
		if unused { // do not keep files in memory that were only looked at
			f.reset()
		}
	}
	return d.fall[r]
}

func (f *Font) reset() { *f = Font{Info: f.Info} }
