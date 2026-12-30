# Building and code overview

You need [Go](https://go.dev/dl/) 1.27 or later. There are no other dependencies, and any operating system can build the Windows program.

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags "-H windowsgui -s -w" -o "CDR to Affinity.exe" ./cmd/cdr2affinity
```

On Windows, in PowerShell:

```powershell
go build -trimpath -ldflags "-H windowsgui -s -w" -o "CDR to Affinity.exe" ./cmd/cdr2affinity
```

The ready program for users is `download/CDR to Affinity.exe`. Build it again after each change to the code.

`go generate ./cmd/cdr2affinity` makes the icon, version and manifest file again.

## Tests

```sh
go vet ./...
go test ./...
```

One test needs private drawings that are not in this repository. It is skipped unless `CDR_SAMPLES` names a folder with them.

On Linux and macOS, `go run ./cmd/cdr2affinity --convert in.cdr out.pdf` converts a file, which is handy while developing.

## Packages

| Folder | What it does |
|---|---|
| `cdr` | Reads the CDR file: container, shapes, colours, text, pictures, effects |
| `scene` | The drawing in memory, between reader and writer; also enlarges the page to show all artwork |
| `pdf` | Writes the PDF |
| `fonts` | Finds installed fonts and prepares them for the PDF |
| `shell` | Windows part: windows, installing, opening in Affinity, the folder with PDFs |
| `cmd/cdr2affinity` | The program |
| `cmd/mkres` | Makes the icon, version and manifest file |

## How CDR things become Affinity things

| CorelDRAW | PDF | Affinity |
|---|---|---|
| Layer | Optional content group | Layer |
| Group | Form XObject | Group |
| PowerClip | Clipping path around a group | Clipped group |
| Named spot colour | Separation colour space | Global spot colour |
| Text | Embedded font with Unicode map | Live text |

## Never activate a running Affinity

`shell/affinity_windows.go` starts `Affinity.exe` with the file name. Do not replace this with `IApplicationActivationManager::ActivateForFile` or by opening the PDF with the default program: when Affinity 3.3.3 was already running, that route made it crash in every test, and unsaved work would be lost.
