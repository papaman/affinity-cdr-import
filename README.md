# Affinity CDR Import

**CDR to Affinity** is a small Windows program that opens CorelDRAW drawings (`.cdr`) in Affinity as editable artwork. CorelDRAW is not needed.

The program reads the CDR file itself, writes a PDF that Affinity imports cleanly, and opens it in Affinity. Your CDR file is never changed, and nothing leaves your computer.

**What stays intact**

- Curves, shapes, groups and layers, with their names
- Spot colours such as `CutContour`, by their exact name, so cut lines still work
- CMYK and RGB colours, and gradients
- Live, editable text, Greek included, when the font is installed
- Pictures at full resolution
- Artwork outside the page, at its true size and position

**New in version 1.1**

- A check report after opening a file: cut lines, missing fonts, and what was not converted exactly
- **Convert a folder**: makes PDFs of all drawings in a folder
- Files of CorelDRAW 2025 and 2026 (tested with made-up files only)
- Better reading of PowerClips and transparency (tested with made-up files only)

See [all changes](CHANGELOG.md). If you have version 1.0, see [how to update](docs/USER-GUIDE.md#update-from-an-older-version).

## Quick start

1. [Download CDR to Affinity.exe](https://github.com/papaman/affinity-cdr-import/raw/main/download/CDR%20to%20Affinity.exe) (5.5 MB).
2. Run it. It is not signed, so Windows may warn you: choose **More info**, then **Run anyway**.
3. Click **Install**, then **Open Windows Settings**.
4. Click `.cdr`, choose **CDR to Affinity**, then **Set default**.

Now double-click a CDR file. Affinity shows its PDF Options window; click **OK**.

You need Windows 10 or 11 (64-bit) and Affinity. No administrator rights are needed.

## Documentation

- [How to use it](docs/USER-GUIDE.md): installing, updating, opening files, folders, the check report, settings, problems and solutions
- [Οδηγίες χρήσης στα ελληνικά](docs/USER-GUIDE.el.md)
- [What converts and what does not](docs/LIMITS.md): supported versions and features, and what is tested
- [Changes in each version](CHANGELOG.md)
- [Building and code overview](docs/DEVELOPING.md)
- [Notes on the CDR file format](docs/FILE-FORMAT.md)

## Status

Version 1.1.0.

- Five real CorelDRAW 2024 drawings, up to 1.36 GB, convert on Windows 11, and version 1.1 gives exactly the same PDFs as version 1.0. Three of them were opened and checked in Affinity 3.3.3.
- PowerClips, transparency and files of CorelDRAW 2025 and 2026 are tested only with made-up files, never with real drawings.
- Folder conversion ran on Windows 11 with `--batch`. The new windows ran only in Wine, not yet on a real Windows PC.

[The list of limits](docs/LIMITS.md) has the details. Check important jobs against the original before you print or cut.

## Licence

[Mozilla Public License 2.0](LICENSE). The CDR reader uses knowledge and logic from [libcdr](https://wiki.documentfoundation.org/DLP/Libraries/libcdr), which has the same licence.

CorelDRAW is a trademark of Corel Corporation, and Affinity of its owner. This project is not connected with either.
