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

## Quick start

1. [Download CDR to Affinity.exe](https://github.com/papaman/affinity-cdr-import/raw/main/download/CDR%20to%20Affinity.exe) (4.5 MB).
2. Run it. It is not signed, so Windows may warn you: choose **More info**, then **Run anyway**.
3. Click **Install**, then **Open Windows Settings**.
4. Click `.cdr`, choose **CDR to Affinity**, then **Set default**.

Now double-click a CDR file. Affinity shows its PDF Options window; click **OK**.

You need Windows 10 or 11 (64-bit) and Affinity. No administrator rights are needed.

## Documentation

- [How to use it](docs/USER-GUIDE.md): installing, opening files, settings, removing, problems and solutions
- [What converts and what does not](docs/LIMITS.md): supported versions and features, and what is tested
- [Building and code overview](docs/DEVELOPING.md)
- [Notes on the CDR file format](docs/FILE-FORMAT.md)

## Status

Version 1. It has been tried with CorelDRAW 2024 drawings, up to 1.36 GB, in Affinity 3.3.3 on Windows 11. PowerClips, transparency and some effects are not yet proven on real drawings: see [the list](docs/LIMITS.md). Check important jobs against the original before you print or cut.

## Licence

[Mozilla Public License 2.0](LICENSE). The CDR reader uses knowledge and logic from [libcdr](https://wiki.documentfoundation.org/DLP/Libraries/libcdr), which has the same licence.

CorelDRAW is a trademark of Corel Corporation, and Affinity of its owner. This project is not connected with either.
