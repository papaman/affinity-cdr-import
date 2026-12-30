package main

import (
	"testing"

	"cdr2affinity/internal/cdrtest"
)

// FuzzConvert changes the page stream and root.dat of a whole drawing.
func FuzzConvert(f *testing.F) {
	files := cdrtest.Files(2510, true)
	f.Add(files["content/root.dat"], files["content/data/page1.dat"])
	f.Fuzz(func(t *testing.T, root, page []byte) {
		survive(t, cdrtest.Zip(with(with(files, "content/root.dat", root), "content/data/page1.dat", page)))
	})
}
