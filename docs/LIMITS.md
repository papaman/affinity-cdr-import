# What converts and what does not

This list is for version 1.1. "Made-up files" are small test files that this project writes itself. They show that the program does what was planned, not that every real drawing converts well.

## CorelDRAW versions

| Saved by | State |
|---|---|
| CorelDRAW 2024 | Tested with real drawings |
| CorelDRAW 2025, 2026 | Should open, with a note. Tested only with made-up files, never with real drawings |
| Later than 2026 | Tried, with a note. Not tested with real drawings |
| CorelDRAW X6 to 2023 | Tried, with a note. Not tested with real drawings |
| Before X6 | Not supported. Save the file in a newer version |

If a file of CorelDRAW 2025 or later has data that the program does not know, that data is left out and the check report says so.

## Seen working on real drawings in Affinity 3.3.3

- Rectangles, ellipses, curves and splines
- Nested groups and layers
- Solid CMYK and RGB fills, linear gradients
- Outlines, and `CutContour` / `CutContour2` as spot colours
- Single-line artistic text, Greek and Latin, as live text
- RGB pictures with crops and transparency masks
- Artwork as far as 38 m from side to side
- A file of 1.36 GB

## Built, but not yet proven on a real drawing

PowerClips and transparency are tested only with made-up files. PowerClips and transparency from a made-up test sheet look right in Affinity 3.3.3 and stay editable, and `CutContour` stays a spot colour.

- PowerClips in closed shapes and pictures
- Uniform and gradient transparency, merge modes other than Multiply
- Radial, conical and square gradients, bitmap patterns
- Paragraph text, several lines or styles in one text, text on a path
- Dashed lines, arrow heads, calligraphic pens
- CMYK and black-and-white pictures
- Several pages, master pages, hidden and locked layers

## Converted approximately, with a note

- Outlines placed inside or outside the shape are centred on it
- Dashed or slanted outlines of live text are drawn as even, solid lines
- A text with a wide outline behind its letters becomes two texts
- Vector patterns become a plain colour
- Repeating gradients run once; elliptical ones become round
- PowerClips in texts, groups and open curves: the contents are shown whole, not cropped
- Pattern transparency is evened out, and so is a gradient transparency on text, on a PowerClip or on an object with a gradient fill
- A gradient transparency on a filled shape is used for the fill, not for its outline
- Merge modes that PDF does not have become Normal
- An outline in a spot colour, such as `CutContour`, stays solid when its object is transparent

## Not converted

- Lenses, distortions, envelopes and mesh fills
- Live effects such as shadows, blends, contours and extrudes
- Tables, symbols and embedded (OLE) objects
- Bullets, drop caps, columns and text wrap
- Guides and grids

## The program itself

Folder conversion ran on Windows 11 with `--batch`. The new windows ran only in Wine, not yet on a real Windows PC.

The check report lists what the program noticed. It cannot find every mistake, so compare important jobs with the original.

Back to [how to use it](USER-GUIDE.md).
