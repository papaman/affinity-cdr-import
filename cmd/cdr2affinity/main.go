// Command cdr2affinity opens CorelDRAW drawings in Affinity by converting them to PDF.
//
// Build:
//
//	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o "CDR to Affinity.exe" ./cmd/cdr2affinity
package main

//go:generate go run ../mkres -o rsrc_windows_amd64.syso -ico icon.ico

import (
	"os"
	"runtime/debug"

	"cdr2affinity/shell"
)

func main() {
	debug.SetGCPercent(25) // drawings can hold gigabytes of pictures
	os.Exit(shell.Main(convert, os.Args[1:]))
}
