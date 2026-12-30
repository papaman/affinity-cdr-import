package shell

import (
	"os"
	"path/filepath"
	"testing"
)

// A wrong AUMID must give an error, not a crash. This also runs every COM call before the last.
func TestActivateUnknownApp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Δοκιμή.pdf")
	os.WriteFile(p, []byte("%PDF"), 0o600)
	err := activateForFile("CDRtoAffinity.NotThere_0000000000000!App", p)
	if err == nil {
		t.Fatal("no error")
	}
	t.Log(err)
	t.Log("Affinity packages:", affinityAUMIDs(), "programs:", affinityExes())
}

// A PDF that another program holds open is not replaced; the new one gets the next name.
func TestStoreInUse(t *testing.T) {
	d := t.TempDir()
	s := &Store{Dir: filepath.Join(d, "out"), Lock: withMutex}
	in := mk(t, d, "Σχέδιο.cdr")
	p, _, err := s.Convert(fake, in)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p) // Go opens files without FILE_SHARE_DELETE
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	q, _, err := s.Convert(fake, in)
	if err != nil || filepath.Base(q) != "Σχέδιο (2).pdf" {
		t.Fatal(q, err)
	}
}

func TestDeleteTreeGuard(t *testing.T) {
	for _, k := range []string{"", `Software`, regClasses, regClasses + `\.cdr`} {
		if deleteTree(k) == nil {
			t.Fatal("would delete", k)
		}
	}
}
