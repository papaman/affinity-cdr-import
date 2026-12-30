package main

import (
	"bufio"
	"io"
	"os"

	"cdr2affinity/cdr"
	"cdr2affinity/fonts"
	"cdr2affinity/pdf"
	"cdr2affinity/scene"
	"cdr2affinity/shell"
)

// convert reads a CDR drawing and writes it as a PDF.
func convert(in string, out io.Writer) (warnings []string, err error) {
	if err := checkKind(in); err != nil {
		return nil, err
	}
	doc, err := cdr.Open(in)
	if err != nil {
		return nil, err
	}
	if !shell.KeepPage() {
		scene.ShowAll(doc)
	}
	b := bufio.NewWriterSize(out, 1<<20)
	if err := pdf.Write(b, doc, fonts.System()); err != nil {
		return nil, err
	}
	return doc.Warnings, b.Flush()
}

// checkKind refuses files that cannot be CorelDRAW drawings: a CDR is a ZIP package, or RIFF
// before version X4.
func checkKind(in string) error {
	f, err := os.Open(in)
	if err != nil {
		return err
	}
	defer f.Close()
	var b [4]byte
	if _, err := io.ReadFull(f, b[:]); err != nil || string(b[:]) != "PK\x03\x04" && string(b[:]) != "RIFF" {
		return shell.ErrNotCDR
	}
	return nil
}
