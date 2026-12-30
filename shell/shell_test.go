package shell

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"cdr2affinity/scene"
)

func fake(in string, w io.Writer) (*scene.Report, error) {
	_, err := io.WriteString(w, "%PDF "+in)
	return &scene.Report{Notes: []string{"note"}}, err
}

func mk(t *testing.T, parts ...string) string {
	p := filepath.Join(parts...)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte("cdr"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestArgs(t *testing.T) {
	for _, c := range []struct {
		in  string
		cmd Command
		n   int
		bad bool
	}{
		{"", CmdWindow, 0, false}, {"Σχέδιο 1.cdr|b.cdr", CmdOpen, 2, false}, {"-odd.cdr", CmdOpen, 1, false},
		{"--convert|a|b", CmdConvert, 2, false}, {"--convert|a", 0, 0, true}, {"--install|--quiet", CmdInstall, 0, false},
		{"--install|--uninstall", 0, 0, true}, {"--install|x", 0, 0, true}, {"--nope", 0, 0, true},
		{"--|--x.cdr", CmdOpen, 1, false}, {"--quiet|a.cdr", CmdOpen, 1, false},
		{"--batch|d", CmdBatch, 1, false}, {"--batch|d|o|--subfolders", CmdBatch, 2, false}, {"--batch", 0, 0, true},
		{"--batch|a|b|c", 0, 0, true}, {"--subfolders|a.cdr", 0, 0, true}, {"--batch|d|--convert", 0, 0, true},
	} {
		var av []string
		if c.in != "" {
			av = strings.Split(c.in, "|")
		}
		a, err := ParseArgs(av)
		if (err != nil) != c.bad || !c.bad && (a.Cmd != c.cmd || len(a.Files) != c.n) {
			t.Errorf("%q: %+v %v", c.in, a, err)
		}
	}
}

func TestStore(t *testing.T) {
	d := t.TempDir()
	s := &Store{Dir: filepath.Join(d, "out")}
	a, b := mk(t, d, "α", "Λογότυπο.cdr"), mk(t, d, "β", "Λογότυπο.cdr")
	conv := func(in, want string) string {
		t.Helper()
		p, _, err := s.Convert(fake, in)
		if err != nil || filepath.Base(p) != want {
			t.Fatalf("got %s %v, want %s", p, err, want)
		}
		return p
	}
	p1 := conv(a, "Λογότυπο.pdf")
	conv(a, "Λογότυπο.pdf")           // same drawing: same name
	p2 := conv(b, "Λογότυπο (2).pdf") // another drawing with the same name
	os.WriteFile(p1, []byte("edited by the user"), 0o600)
	p3 := conv(a, "Λογότυπο (3).pdf") // an edited PDF is not replaced
	mine := mk(t, s.Dir, "saved by user.af")

	if err := s.Clean(false, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{p1, p2, p3, mine} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal("too early", err)
		}
	}
	s.Clean(false, time.Now().Add(31*24*time.Hour))
	for p, want := range map[string]bool{p1: true, p2: false, p3: false, mine: true, a: true, b: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s exists=%v", p, err == nil)
		}
	}
	os.Remove(p1)
	os.Remove(mine)
	conv(b, "Λογότυπο.pdf")
	s.Clean(true, time.Now())
	if _, err := os.Stat(s.Dir); err == nil {
		t.Error("empty folder should be gone")
	}
}

func TestStoreIndexCannotEscape(t *testing.T) {
	d := t.TempDir()
	s := &Store{Dir: filepath.Join(d, "out")}
	victim := mk(t, d, "victim.pdf")
	st, _ := os.Stat(victim)
	os.MkdirAll(s.Dir, 0o700)
	s.save([]indexEntry{{PDF: "../victim.pdf", Size: st.Size(), MTime: st.ModTime().UnixNano()}})
	s.Clean(true, time.Now())
	if _, err := os.Stat(victim); err != nil {
		t.Fatal(err)
	}
}

func TestConvertTo(t *testing.T) {
	d := t.TempDir()
	in, out := mk(t, d, "a.cdr"), filepath.Join(d, "o.pdf")
	if _, err := ConvertTo(fake, in, in); err == nil {
		t.Error("wrote over the CDR")
	}
	if w, err := ConvertTo(fake, in, out); err != nil || len(w.Notes) != 1 {
		t.Error(w, err)
	}
	bad := []Converter{
		func(string, io.Writer) (*scene.Report, error) { panic("x") },
		func(string, io.Writer) (*scene.Report, error) { return nil, errors.New("x") },
		func(string, io.Writer) (*scene.Report, error) { return nil, nil },
	}
	for i, c := range bad {
		if _, err := ConvertTo(c, in, out); err == nil {
			t.Error(i, "no error")
		}
	}
	if b, _ := os.ReadFile(out); !strings.HasPrefix(string(b), "%PDF") {
		t.Error("old PDF was lost")
	}
	if l, _ := filepath.Glob(filepath.Join(d, "~*")); len(l) != 0 {
		t.Error("left", l)
	}
	if b, _ := os.ReadFile(in); string(b) != "cdr" {
		t.Error("CDR changed")
	}
}

func TestPackages(t *testing.T) {
	got := rankPackages([]string{
		"Microsoft.Paint_1.0.0.0_x64__8wekyb3d8bbwe",
		"SerifEurope.AffinityPhoto2_2.6.0.0_x64__844sdzfcmm7k0",
		"SerifEurope.AffinityDesigner2_2.6.0.0_x64__844sdzfcmm7k0",
		"Canva.Affinity_3.3.3.0_x64__8a0j1tnjnt4a4",
		"Canva.Affinity_3.10.0.0_x64__8a0j1tnjnt4a4",
		"Canva.Affinity_3.10.0.0_x64__8a0j1tnjnt4a4",
	})
	if len(got) != 4 || versionOf(got[0]) != [4]int{3, 10} || familyOf(got[1]) != "Canva.Affinity_8a0j1tnjnt4a4" || familyRank(got[2]) != 2 {
		t.Error(got)
	}
	if exeRank("Affinity.exe") != 0 || exeRank("Affinity Designer 2.exe") != 1 || exeRank("AffinityCrash.exe") != -1 {
		t.Error("exeRank")
	}
}

func TestTexts(t *testing.T) {
	verbs := regexp.MustCompile(`%[a-z]`)
	en := reflect.ValueOf(english)
	for code, x := range texts {
		v := reflect.ValueOf(*x)
		for i := 0; i < v.NumField(); i++ {
			s, e := v.Field(i).String(), en.Field(i).String()
			if s == "" || !reflect.DeepEqual(verbs.FindAllString(s, -1), verbs.FindAllString(e, -1)) || strings.Count(s, "\n") != strings.Count(e, "\n") {
				t.Errorf("%s.%s: %q", code, v.Type().Field(i).Name, s)
			}
		}
	}
	if language("", 0x0408) != &greek || language("", 0x0409) != &english || language("en", 0x0408) != &english {
		t.Error("language")
	}
}

func TestRegistration(t *testing.T) {
	shared := 0
	for _, v := range registration(`C:\Χρήστης\x.exe`, &greek) {
		if !inOwnKey(v.Key) {
			shared++
			if v.Name == "" {
				t.Error("default value of a shared key:", v.Key)
			}
		}
	}
	if shared != 2 || inOwnKey(`Software\Classes\.cdr`) || inOwnKey(`Software\CDR to Affinity2`) {
		t.Error("shared keys", shared)
	}
	if got := parentKeys(`a\b\c`); !reflect.DeepEqual(got, []string{"a", `a\b`, `a\b\c`}) {
		t.Error(got)
	}
}
