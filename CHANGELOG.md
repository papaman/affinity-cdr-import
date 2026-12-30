# Changes

## 1.1.0 (2026-12-30)

**New**

- A check report after opening a file. It tells which cut lines were found, which fonts are missing, and what was not converted exactly.
- **Convert a folder**: makes PDFs of all CDR files in a folder, with or without its subfolders. You can also drop a folder on the program, or use `--batch`.
- Files of CorelDRAW 2025 and 2026 open, with a note. Data that the program does not know is left out and reported.

**Better**

- PowerClips: pictures can be frames too. Contents that cannot be cropped are shown whole, with a note.
- Transparency is read for fills, outlines, groups, pictures and text.
- An outline in a spot colour, such as `CutContour`, stays solid when its own object is transparent.
- Cut lines are no longer lost in some rare cases, for example when a picture is missing from the file.
- Damaged files give a clear message or a note more often.

**Not yet proven**

- PowerClips, transparency and files of CorelDRAW 2025 and 2026 are tested only with made-up files, never with real drawings.
- PowerClips and transparency from a made-up test sheet look right in Affinity 3.3.3 and stay editable, and `CutContour` stays a spot colour. No real drawing with them was available.
- Folder conversion ran on Windows 11 with `--batch`. The new windows ran only in Wine, not yet on a real Windows PC.

To update, see [the user guide](docs/USER-GUIDE.md#update-from-an-older-version). For the details, see [what converts and what does not](docs/LIMITS.md).

## 1.0.0 (2026-12-30)

First version.

- Opens CorelDRAW drawings in Affinity as editable artwork, by way of a PDF.
- Keeps curves, groups, layers, live text, pictures, colours and named spot colours such as `CutContour`.
- Shows artwork that lies outside the page.
- Installs for one Windows user, without administrator rights. The windows are in English and Greek.
- Tried with real CorelDRAW 2024 drawings, up to 1.36 GB, in Affinity 3.3.3 on Windows 11.
