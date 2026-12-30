# What converts and what does not

## CorelDRAW versions

| Saved by | State |
|---|---|
| CorelDRAW 2024 | Tested with real drawings |
| CorelDRAW 2025, 2026 and later | Should open, with a note. Not tested yet |
| CorelDRAW X6 to 2023 | Tried, with a note. Not tested yet |
| Before X6 | Not supported. Save the file in a newer version |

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

- PowerClips
- Uniform and gradient transparency, merge modes other than Multiply
- Radial, conical and square gradients, bitmap patterns
- Paragraph text, several lines or styles in one text, text on a path
- Dashed lines, arrow heads, calligraphic pens
- CMYK and black-and-white pictures
- Several pages, master pages, hidden and locked layers

## Converted approximately, with a note

- Outlines placed inside or outside the shape are centred on it
- Vector patterns become a plain colour
- Repeating gradients run once; elliptical ones become round
- Pattern transparency is evened out

## Not converted

- Lenses, distortions, envelopes and mesh fills
- Live effects such as shadows, blends, contours and extrudes
- Tables, symbols and embedded (OLE) objects
- Bullets, drop caps, columns and text wrap
- Guides and grids
