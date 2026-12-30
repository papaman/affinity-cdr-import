# The CorelDRAW 2024 file format, as far as this program knows it

Working notes. Later sections correct earlier ones.

## Container and records (CoreVersion 2510, RIFF 'CDRS', libcdr m_version 2800)
Starting point: libcdr 0.1.11 (CDRParser.cpp, CDRContentCollector.cpp, CDRStylesCollector.cpp, CommonParser.cpp), MPL-2.0.
Samples: two private CorelDRAW 2024 drawings, called A (about 9,000 objects) and B (about 1,260 objects) below. CorelDRAW's own pictures of a drawing are in previews/page1.png and previews/thumbnail.png.
- ZIP: content/root.dat RIFF tree; content/dataFileList.dat lists stream names in content/data/. A leaf chunk of length 0x10 in root.dat is a redirect: i32 stream (−1 = inline value in the chunk), u32 length, u32 offset, u32.
- coords i32/254000 inch, y up, ORIGIN AT PAGE CENTRE. mcfg: skip 12, i32 width, i32 height. Pages: LIST page; master page first.
- order: libcdr treats objects as stored front-to-back (m_reverseOrder); verify against previews.
- trfl/trfd: per object transforms, args; skip 8, u16 type 8, skip 6, six doubles v0 v1 x0 v3 v4 y0 (x0,y0 /254000). Object transforms are already absolute (group transforms not applied for v>=400, see collectTransform).
- loda: u32 chunkLength,numArgs,startOfArgs,startOfArgTypes,chunkType; arg types are stored reversed. 0x1e geometry, 0x14 fill id, 0x0a outline id, 0xc8/0xc9 style, 0x3e8 name UTF-16LE, 0x1f40 transparency (block 0x514,len 0x75: probably a fild-like body with fillType byte/uniform value/reference; needs decoding), 0x64 trafo, 0x7d0 layer colour. chunkTypes 1 rect 2 ellipse 3 curve 4 artistic text 5 bitmap 6 paragraph text 0x14 polygon 0x25 path 0x26 (38) spline: geometry in LIST npps (ppid, ppdt), 31 = token placeholder without geometry, 11 grid layer, 12 guides layer, 17 desktop layer, 0 group/layer/page, 0x0a OLE.
- fild: u32 id, 24 extra bytes (u32 0x960? ,u32 16, GUID) that libcdr 0.1.11 misses, then u32 0x514, u32 len, u16 fillType ....
- colour record: u16 model, u16 palette, 4 bytes, u32 value. model 2 CMYK100, 3 CMYK255, 5 RGB (B,G,R order), 9 gray, 0x12 Lab, 0x14/0x15/0x19 spot/registration/user ink (GUID of palette follows; names in color/docPalette.xml by fixedID).
- outl: u32 id then blocks (u32 tag,u32 len): 0x0b GUID, 3, 2 (colour, may hold named spot record), 1 (len 0x82 main outline). In block 2 a named spot starts with tag 0x0b, length-prefixed UTF-16LE name e.g. "CutContour", then the alternatives (RGB/CMYK/Lab). libcdr decodes these WRONG.
- Expected: 1,461 objects with a CutContour outline in A, 38 in B; names CutContour and CutContour2.
## What Affinity does with a PDF (tested with Affinity 3.3.3)
- PDF page = Corel page; objects outside MediaBox are imported in place, any distance. UserUnit ignored: do not use.
- OCG layer => Affinity layer (hidden honoured; nested BDC => nested layer). Form XObject => Group (nested ok). q path W n ... Q => clipped group. /Separation => spot ("Named") colour. Type0/CIDFontType2 + ToUnicode => live editable text, Greek ok; one Tj per line is best.

## Text and effects
Marks: [P] proven on the samples, [L] from public sources (libcdr, re-lab oletoy, CorelDRAW SDK enums), [G] guess.
Pitfall: in an obj/grp list the chunks flgs, spid, bbox, obbx, usdn come BEFORE lgob{loda,...}; spnd/txsm/ttil belong to the same list. Do not pair a loda with the bbox after it.
## Text (cdr/text.go)
- [P] All 62 texts (1,179 characters) decode completely. All are artistic text, one paragraph, one line, left aligned: everything else below is untested on real data.
- [P] trfd x0,y0 (= the frame matrix in txsm) is the start of the first baseline of left-aligned artistic text (bbox left +0..0.1 em, bottom ~ -0.01..-0.2 em, top ~ +0.72 em).
- [P] spnd value (inline redirect: stream -1, length 4, value) = frame id in txsm.
- [P] Character record: u64, bit 0 = UTF-16 unit, bits 16.. = 2 * run number. Greek is stored as UTF-16 and ASCII as 1 byte. [L] 1-byte characters >= 0x80 use the run's charset.
- [P] Run: u16 characters, u16 flag1, u16 flag2; flag2&4: u32 n + n UTF-16 (language); then u32 length + JSON. Run JSON is laid over the paragraph JSON. Run charset "0" does not replace the paragraph's charset [L].
- [P] JSON numbers are strings. size 1/254000 inch; 1000000 = 100 %. weight = cdrFontStyle bits [L] (0x40 normal, 0x80 italic, 0x1000 bold, 0x2000 bold italic ...). Missing paragraph.justify = left.
- [L] justify 1 left 2 centre 3 right 4 justify 5 force (libcdr; the SDK enum has 2 right, 3 centre: check). script 1 sub 2 super, effect 1 small caps 2 all caps [G that JSON uses the SDK numbers], underline/strikeout 0..6, spacingMethod 0 % of character height, 1 points, 2 % of point size.
- [L] h_shift/v_shift 1/100 em, angle 1/1000000 degree. Text on path: 48 parameter bytes in the frame, then 24 bytes a character after the text (shift x, y, rotation, 12 unknown).
- [G] beforeParaSpacing replaces line spacing at a paragraph's first line (100 % adds nothing); sub/superscript 50 % size; small caps 75 %.
## Transparency (cdr/transparency.go), arg 0x1f40, offsets from the start of the argument (body = -8)
[T] = public notes of TraceDraw (CLEANROOM.md), checked there against real files; not seen in our own samples.
- [P] u32 0x514, u32 0x75, @8 u8 kind 5, @9 u32 id, @85 u32 merge mode, @89 u32 target. Only 11 objects of the two samples have the argument, all alike: type 0, start and end 0, mode 9 (Multiply), target 2 (both). The style JSON (arg 0xc9) has "transparency":{"mode":"9"} on exactly these 11, and "mode" 0 or nothing on all others.
- [P] The default style "~graphic~" of one sample has mode 9, yet its 1200 objects with an empty "transparency" have no argument. So a transparency of a style sheet is not inherited.
- [T] @69 f64 is the uniform value in percent (versions 16 and later). [Corel API] 0 = opaque, 100 = clear; merge mode numbers are cdrMergeMode, target is 0 fill, 1 outline, 2 both.
- [T] A gradient transparency is a fill of greys; white = opaque, black = clear. From version 16 it is in the style JSON, "transparency":{"fill":{...}}, with a target (that the key is called "target", and that the fill has the keys of a normal fill, is assumed). A uniform one has fill type 1 there; the amount may be only in the argument.
- [T] Groups have no transparency of their own; it is stored on each member. (Neither sample has one on a group.) The program still handles it.
- [L, shifted by 5 from the version 12 layout in oletoy; unproven] @45 u32 type (0 uniform 1 linear 2 radial 3 conical 4 square 7 two-colour 9 bitmap 10 full colour 11 texture), @77 f64 end %, @117 u32 fill id. @41 may be a fill id too (non-zero in all 11, but not the object's own fill). Such a fill is only used when all its colours are grey.
- [T] kind 1 = lens, then u32 id and the lens type (3 = invert). Where "frozen" is kept is unknown.
- libcdr's readOpacity (u16 at 14, /1000) reads 0 here and is WRONG for these files (it would make them invisible).

## PowerClip
- [P] There is no PowerClip in A or B (no arg 0x1f45).
- [L] arg 0x1f45 on the frame object = u32 spnd id of the group with the contents (oletoy "Container"). Not seen in a new file; where that group stands is unknown, so cdr/clip.go accepts any place in the file.
- [P] In A and B only texts have a spnd (51 + 11, none on a group). Its numbers are not those of arg 0x64 and are unique in the file.
- [S, titles only] tracedraw pull requests [1450](https://github.com/igtoth/tracedraw/pull/1450) "clip groups hold their number plus one; clip containers from version 11" and [1295](https://github.com/igtoth/tracedraw/pull/1295) "clip frames written as clip containers, as the files hold them". Their texts could not be read (tried twice, 30 December 2026: limit of the fetch service), so it is unclear which number is one higher and in which direction. The program does not guess: a neighbouring number may belong to a text, which would then be cropped. If contents are not found in a real file, look at the numbers +1 and -1 first.
- The part of tracedraw's [cdr-format.md](https://github.com/tracedraw/tracedraw/blob/main/docs/cdr-format.md) from character 100,000 on (stored copy of 22 November 2026) says nothing on PowerClip, spnd, transparency or 2600/2700. The very end of the page was not seen.
- [G] Contents are placed on the page like all other objects, without a transform from the frame. "Lock contents to frame" is not looked at.
- [L, Corel help] Any object can be a frame, also text. Contents that are not locked may lie completely outside of the frame and are then invisible. The program shows them whole, with a note, because a wrong guess about their place would look the same.
- Order: fill, contents, outline (outline, fill, contents when the outline is behind the fill). The outline is never cropped. Contents without a usable frame (text, group, open curve, damaged) are shown whole, with a note. Contents used by several frames are drawn once a page.
- [P] 0x4ae2 = {1,1,0} is not a PowerClip: it sits on every direct member (frame rectangle, two groups, centre line) of 25 plain groups, and all members lie inside the rectangle. Meaning unknown, safe to ignore.
## Other args
- [P] 0x36b1 = 1 is the non-zero winding fill rule (matches fill.winding "1" in the JSON on 775 + 3,113 objects, no exception).
- [P] 0x2eea appears exactly on objects with a gradient fill (11 + 74): u32 id, u32 1, 4 x i32 box.
- 0x9c40/41/42/44/68/72/90 and spid (GUID per object): no drawing effect found. flgs, usdn: inline values. No lnkg/lnkt in the samples.
## Effects that need a warning
- lnkt in LIST lnkg [L]: pairs of spnd ids that link two objects. [G] blends, contours, shadows and extrudes are such links between a control object and a group. objectNote() and chunkNote() in effects.go give the texts.
- loda chunk types [L]: 0x0a OLE (also chunks olel, ole2), 0x20 mesh fill (also arg 0x4ace), 0x32c8/0x32c9 text wrap. Tables and symbols: no known marker; unknown chunk types are reported and skipped, unknown args are reported.
- trfd entry type 0x10 (not 8) = distortion/envelope [L]: warn, do not apply.

## Shapes, fills and outlines
- JSON outline `width` "0" means NO outline, also with `type` "0" (the binary outl record of the same objects has line type 1 = none). It is not a hairline. Real hairlines have width 762.
- JSON outline `type` is "0" or missing, never another value, in the samples: "0" with a width above 0 is visible in 1,342 objects (the outl record agrees), "0" with width 0 is invisible. So only the width decides, for shapes and for letters. All 100 letter styles of the samples have width 0, so visible text outlines are tested with made-up files only.
- So the 1,461 / 38 objects named above are objects whose JSON has a CutContour colour; 5 / 1 of them have the outline switched off. Visible ones: 1,456 / 37.
- Marks as above. [P] `obbx` = exact geometry box (first 4 x i32), `bbox` the same: 8,929 + 1,230 objects match within 0.1 pt. A perfect test for shape decoding.
- [P] Objects, groups and layers are stored front to back; checked against both thumbnails.
- [P] Redirect with stream -1: value of `len` bytes at offset 8 (flgs, usdn, spnd, vrsn, fver).
- [P] Version blocks inside records: u32 version tag (0x514 = 1300, 0x640 = 1600, 0x6a4 = 1700, 0x960 = 2400), u32 length, data. fild = id, block 0x960 (GUID), block 0x514 {u16 type, block 0x514 body, gradients also block 0x6a4}.
- [P] Colour list: entries u8 tag, u32 length, data, ended by tag 0 length 0. 1 = 12-byte colour, 6 = Lab value, 7 = palette GUID, 0x0b = u16 palette index, 0x0c = spot name (the true one), 8 = GUID, long palette name, u8, u16 tint %, u32 count, alternates. 3 = name, count, alternates. JSON "CMYK255" and "CMYK100" both count to 255; only "CMYK" is percent.
- [P] outl block 3 = miter limit angle in 1e-6 degree. Block 1: u16 type, cap, join, i32 width, u16 stretch, i32 angle at offset 12 (libcdr is off by 2), 6 doubles, colour, 14 bytes, u16 dash count, 20 bytes dashes, 2 arrow ids, 6 bytes. Type bits 1 none, 2 solid, 4 dashed, 0x10 behind fill, 0x20 scale with object (width x largest axis scale).
- [P, linear] Gradient block 0x6a4: 8 doubles dx, dy, a, b, 0, -b, a, 0 (y down), 16 bytes, then 5 bytes a stop: u8 alpha, u16 ?, u16 midpoint %. A unit gradient on the box of the object: centre moved by dx, dy shares of the box; axis = (a*w, -b*h) with y up. [G] radial and square use half the diagonal as radius; [L] their start colour is at the outer edge.
- [P] ppdt: u16 n, u32 closed, points, u32 marks. closed 1 = uniform cubic B-spline running round; 0 = clamped open spline.
- [P] bmp: u32 id, 50 bytes, header (model, 1, w, h, 1, bpp, stride, size, 32 bytes), pixels bottom row first, BGR; then optional "RI" + 12 bytes, the same header and an 8-bit mask, 255 = opaque. Bitmap object 0x1e: i32 x 4 image box, i32 x 4 crop box, 16 bytes, id at offset 48, 20 bytes, u32 count, crop path.
- [G] Layer flgs: 0x100 hidden, 0x10 locked, 0x08 not printed, 0x10000 master (read off the default layers only). Arg 0x9c72 = GUID that links a page's copy of a master layer to the master.

## CorelDRAW 2025 and 2026
No real file of these versions was available. [P] here means proven on the 2024 samples, [S] stated by a public source and not checked, [G] guess. Pages read on 30 December 2026.

Versions
- [S] One drawing saved in versions 23 to 27 has `vrsn` and CoreVersion 2300, 2400, 2430, 2510, 2600 and 2700, and form letter T for 26 and U for 27 ([tracedraw](https://github.com/tracedraw/tracedraw/blob/main/docs/cdr-format.md)). 2025 = 26, 2026 = 27; 2720 was reported for a later 2026 update, source not found again. [P] 2024 = 2510, `CDRS`.
- Sources do not agree on form letters (tracedraw had R for 26 before). The reader takes any `CDR?` and uses only `vrsn`.

What is the same or changed
- [S] A program that turns 2025 files into 2022 files changes only version numbers: the form letter, `fver`, `vrsn`, the text version in `txsm` from 14 to 13, the header of `mcfg` from 2100 to 1300, and CoreVersion and DocFormatterId in META-INF/metadata.xml ([conversor-coreldraw](https://github.com/arquitetolegal/conversor-coreldraw)). [P] Our 2024 files already have text version 14 (u32 at 20 in `txsm`) and `mcfg` tag 0x834 = 2100, so by this source 2025 = 2024 in both places.
- [S] Container: root.dat and content/data as before, from X8 to 2026 ([LibCDR](https://github.com/Ulyanique/LibCDR)). No source tells of a new compression or encryption. That no change is reported does not prove that there is none.
- [S] The 16-byte block 0x960 between the id and the body of a fill is in 2025 files too ([vectorcraft 2107](https://github.com/storytold/vectorcraft/pull/2107)). [P] The 2024 samples have it in every `fild`.
- [S] Blend settings, argument 3000 (0xbb8), from version 23 on, seen in version 27: u32 flags at 44, i32 rotation in 1e-6 degree at 48, f64 colour acceleration at 56, f64 object acceleration at 64, factor 1.3^(s/4) (tracedraw). Not used here.
- [G] New tags 0xa28 = 2600 and 0xa8c = 2700 would follow the rule "tag = version that added the block". No source shows one.
- The lists of new features for [2025](https://www.coreldraw.com/en/support/updates/cdgs2025/update.html) (26.1, 26.2) and [2026](https://help.coreldraw.com/CorelDRAW/540111192/Documentation-Mac/CorelDRAW-en/CorelDRAW-CorelDRAW-Graphics-Suite-Marcht-2026-Update.html) say nothing about the file format.
- Not read, because the fetch service limits visits to GitHub (151 tried twice, cdrDSave once more, 30 December 2026): [tracedraw 151](https://github.com/igtoth/tracedraw/pull/151) "read and write versions 23 to 27" and [cdrDSave](https://github.com/sunpole/cdrDSave). [vectorcraft 2890](https://github.com/storytold/vectorcraft/pull/2890) has no format facts on these versions.

What the reader does for `vrsn` above 2510 (cdr/newer.go)
- A block with a tag from 2520 to 3990 that is a multiple of 10 is skipped wherever blocks can stand, also at the start of arguments and geometry.
- [P] Binary fill and outline agree with the style JSON on all objects of the samples that have both (type, colour, visible or not). In newer files a record that is read like one of 2024 is kept when they differ, with a note. The JSON is used when the record has another length or senseless values, and for a spot colour that only the JSON names.
- [P] `obbx` fits every shape. In newer files a difference is reported.
- Text is read as in 2024. If that does not fit, the pieces are searched by what they prove about themselves: the length in front of each JSON, and the letter table, where the text size = letters + letters with bit 0.
- [G] A record of 20 to 32 bytes that starts like a redirect and fits in its stream is a redirect with added numbers.
- Unknown tags, arguments and records go into one note, with their numbers.

Look at this in the first real file of 2025 or 2026
1. The notes of the conversion: unknown tags, settings and records; "fills", "outlines", "shapes" or "texts" that may be wrong.
2. The form letter, `vrsn`, `fver`, the list of files in the ZIP and their compression methods.
3. Length and tags of `fild` (0x960, 0x514) and `outl` (0x0b, 3, 2, 1; block 1 has 130 bytes), and the first tag of `mcfg` (0x834).
4. `loda`: new arguments; 0x1f40 = 125 bytes with length 0x75 inside.
5. `txsm`: u32 at 20 (14?) and 4 zero bytes left at the end.
6. Leaf records in root.dat: still 16 bytes, last number 0.
7. The first tag of a `trfd` entry (0x6cc, length 0x38) and "RI" at byte 40 of `bmp `.
8. A page picture made by CorelDRAW next to the PDF.
