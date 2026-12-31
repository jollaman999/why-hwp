# why-hwp-engine

`why-hwp convert` and `why-hwp svg2png` run [rhwp](https://github.com/edwardkim/rhwp)
and [resvg](https://github.com/linebender/resvg) without a word processor or a
browser. Both are Rust, so they are built here into one WebAssembly module
(WASI preview 1) that the Go program runs with
[wazero](https://github.com/tetratelabs/wazero). The module is committed as
`internal/engine/engine.wasm.gz` so that `go build` and `go install` need no Rust
toolchain.

This directory holds what is needed to rebuild that file.

| File | What |
|------|------|
| `src/` | The engine: argument parsing and the commands below, on top of rhwp's library API |
| `patch-rhwp.sh` | Changes rhwp needs to build and run under WASI, then applies `patches/` |
| `patches/` | Diffs against rhwp: layout fixes found by comparing with Hancom Office 2024, and change tracking and memos between HWP and HWPX |
| `vendor/fontdb/` | fontdb 0.23.0 with the changes listed below, used in place of the crates.io copy |
| `vendor/rustybuzz/` | rustybuzz 0.20.1 with the change listed below, used in place of the crates.io copy |
| `build.sh` | Fetches rhwp, patches it, builds, writes `engine.wasm.gz` and its SHA-256 |
| `Cargo.lock` | Exact crate versions (rhwp's own lock file, then `cargo update`) |
| `list-crates.py` | Writes `LICENSES/CRATES.md` |
| `font-sums.py` | Writes `internal/engine/fontsums.txt`, the SHA-256 of the fonts the host may download |
| `LICENSES/` | License texts (rhwp, resvg, tiny-skia, IJG, Latin Modern Math) and the list of linked crates |

## Commands

The host mounts `/in` (read), `/out` (write), `/fonts` (font cache, laid out
like rhwp's `~/.cache/rhwp`; webfonts go in `/fonts/webfonts`) and `/dl`
(downloaded fonts). It sets `HOME=/home`, `RHWP_WEBFONT_OFFLINE=1` and
`WHY_HWP_TZ_OFFSET_MIN` (local UTC offset in minutes, 540 for Korea).

For `convert` and `font-plan` the host also mounts the computer's font folders
read-only as `/hostfonts-0`, `/hostfonts-1`, ... and lists them in
`RHWP_FONT_PATH`. fontdb's `load_system_fonts` finds nothing under WASI, so
this is how installed fonts reach rhwp; `font-plan` leaves out fonts found
there.

Exit codes: 0 success, 1 failure (one line on stderr), 2 usage.

| Command | Does |
|---------|------|
| `convert --to hwp\|hwpx\|pdf\|txt --in <file> --out <file>` | Converts. PDF fonts come from `/fonts` and the `RHWP_FONT_PATH` folders |
| `font-plan --in <file>` | Prints the fonts the document needs that neither `/fonts` nor the `RHWP_FONT_PATH` folders have, plus the PDF fallback font below when it is needed: `[{"url":..., "sha256":... or null}]` |
| `font-install --url <url> --file <file>` | Checks a downloaded font against rhwp's font ledger (or the Tinos files below) and stores it in `/fonts` |
| `inspect --in <file>` | Prints `{"notes":[...],"personal":[...],"hidden":[...],"instructions":[...]}`: the headers, footers, notes, captions and hidden comments, the personal data rhwp's `detect_values` finds in every text (values masked), and what its `detect_hidden_text` and `scan_injection` find. Every item has `section` and `para`, the top-level paragraph that holds it. Needs `/in` only |
| `pagemap --in <file>` | Prints what each page holds, laid out as for `render`: `{"pages":[{"page":1,"section":0,"items":[...]}]}`. An item is a body paragraph (`{"kind":"para","para":n}`, with `"partial":true` when only some of its lines are on the page), a table (`"kind":"table"` with `para`, `control`, rows `row_start` to `row_end` (excluded), the `header_rows` repeated above them and the `cells` cut on the page with the cell paragraphs `para_first` to `para_last` shown there, or `"empty":true` with both 0 when none of the cell's lines is on the page) or another object (`{"kind":"other","para":n}`). Needs the same mounts as `convert` to PDF |
| `svg2png --in <svg> --out <png> --width <px> --height <px> [--font <file> ...]` | Draws the SVG on white at that size, with only the given fonts |
| `version` | `why-hwp-engine <version> rhwp <commit> resvg <version>` |

rhwp downloads fonts from a fixed list of public URLs (its font ledger), but its
HTTP client cannot run inside WebAssembly. Since rhwp v0.9.3 the client is a
feature of its own (`native-webfont-download`), and the engine is built without
it. So the host does the download:
`font-plan` lists the URLs, the host fetches them into `/dl`, and `font-install`
verifies and caches each one. Some fonts are only asked for once another one is
present, so the host repeats plan and install until the plan comes back empty.

rhwp's PDF stage leaves out a text run when no family in its `font-family`
list is in the font database. The lists end in `serif`, `sans-serif` or
`monospace`, which rhwp points at Noto Serif CJK KR, Noto Sans CJK KR and
Noto Sans Mono CJK KR, so on a computer without those fonts a run whose named
fonts are all missing disappears. When one of the three is not available,
`font-plan` also asks for rhwp's public Noto Sans KR (its generic webfont), and
`convert` points the missing generic families at it. Its cache folder is added
at the end of `RHWP_FONT_PATH`, so it only supplies characters no other font
has.

## What the patch changes in rhwp

rhwp is pinned to commit `d29161a12171a8dab4982089752b25414fd2bd4f` (v0.9.3).
`patch-rhwp.sh` changes it in five ways:

1. rhwp writes `target_arch = "wasm32"` to mean its browser build and switches
   off PDF export, fonts and file access there. WASI is also wasm32, so every
   such condition becomes `all(target_arch = "wasm32", target_os = "unknown")`.
2. fontdb memory-maps font files by default, which fails under WASI and gives
   PDFs without fonts. Memory mapping is turned off in `usvg` and the vendored
   `svg2pdf`.
3. Memo times are saved in local time through `chrono::Local`, which is UTC
   under WASI. The WASI build reads the offset from `WHY_HWP_TZ_OFFSET_MIN`.
4. The webfont supply gains a way to report the URLs an offline run missed and
   to accept a font downloaded by the host.
5. Every `patches/*.patch` is applied with `git apply --unidiff-zero`, in name
   order (below).

The first four are a script rather than a diff because the first one rewrites
445 lines in 66 files: a pattern says what was done in one line and still
applies when rhwp moves those lines. A step that finds neither the old nor the
new text fails, and so does step 5 when a patch does not apply, so an rhwp
change cannot slip past the script. When it is done it writes the SHA-256 of
itself and the patches to `.why-hwp-patched` in the rhwp tree. Running it again
on that tree does nothing, and a tree patched with another version of the
script or the patches is refused.

## Layout patches

`patches/rhwp-layout.patch` changes how rhwp lays out and measures text. Each
change was found by comparing word positions in rhwp's PDF with the PDF Hancom
Office 2024 prints from the same document, on a computer that has the
document's fonts, so that font substitution is not the cause. With it, 11 of 18
test documents have every word within 1 pt of Hancom Office's position, up from 6.

| Change | Before |
|--------|--------|
| HCR Batang (함초롬바탕) box-drawing characters (U+2500-U+257F) advance 970/1000 em, as the font's `hmtx` gives for all 128 of them and Hancom Office prints them. Hancom's own line-drawing private-use characters, which display as these, keep their half-em advance | rhwp's verified symbol widths had no entry for them |
| Bold text measures a character with the regular face's advance when the bold width table lacks it and the glyph is not known to be missing | Such characters fell through to the bold face's missing-width path |
| A table or picture caption paragraph with a bullet head draws its bullet before the text (rhwp does this itself since v0.9.1, commit 050e78455; only the test is kept) | The caption text was laid out without the bullet |
| The first line of an hwpx single column, when its stored line position equals the paragraph's spacing-before, does not add that spacing again (rhwp does this itself since v0.9.2, from the spacing the stored first line shows; the patch no longer changes it) | The spacing-before was counted twice at the top of the column |
| Text output puts a space after a list bullet | The bullet and the first word were joined in `txt` output |
| PDF font fallback looks for a missing character in the rest of the SVG `font-family` list before the font database order | The database order alone chose the substitute |
| "한컴 윤고딕 250" is measured with the Haan YGodic 250 widths (rhwp does this itself since v0.9.1, commit c87e50142; only the test is kept) | The Korean name matched no width table |
| Glyphs under negative letter spacing are fitted to their natural advance | Only positive spacing was taken out of the glyph fit |
| An ASCII bullet (`-`) takes a half-em cell, other bullets a full em (rhwp does this itself since v0.9.2 for a bullet that does not ask for its glyph's own width; only the test is kept) | ASCII bullets took the glyph's own width |
| A space after Latin text advances with the Hangul em and width ratio when they differ from the Latin ones | It used the Latin em and ratio |
| Equation arrows are drawn as glyphs of the equation font list (HyhwpEQ, Latin Modern Math, ...); HYhwpEQ equations in the current format keep a thin space after a function name such as `sin` | Arrows were drawn as generic math symbols, and the thin space was dropped |

`patches/rhwp-layout2.patch` is applied after it and was found the same way.
With both, 12 of 18 test documents pass.

| Change | Before |
|--------|--------|
| Converting an HWP5 document to HWPX writes its print settings (`DOC_DATA`: print method such as 2-up, zoom, crop marks) to `settings.xml` as `PrintInfo`, the way Hancom Office saves them (rhwp does this itself since v0.9.3, commit 1c95ffb43; only the tests are kept). The 40-page test document set to print two pages per sheet prints on 20 pages, as its HWP original does | Only crop marks were carried over, so Hancom Office printed the HWPX one page per sheet |
| A paragraph-anchored table whose host paragraph holds only spaces sits at the top of the paragraph when the stored line positions show the space line was pushed below the table (the gap before the line equals the table's offset, outer margins and height) | The space line was placed first and the table drawn one line lower |
| Bold HCI Poppy `·` (U+00B7) advances 384/1000 em, like the regular face | It was measured with the substitute font's width, pulling the next character about 2.8 pt left |
| A space inside a Latin run of a stored line advances with the Hangul em and width ratio, as one after a Latin run already did | The space kept the Latin em and ratio |
| Wingdings U+F0FC (check mark) advances 1609/2048 em, the width in the font's `hmtx` | It was measured with the full width of the substitute `✔` |
| The invisible text drawn over a vector `·`, kept so the character can be found and copied, carries the run's `font-family` | It had no `font-family` |

`patches/rhwp-layout3.patch` is applied after `rhwp-layout2.patch` and changes
which glyph rhwp draws when a symbol font is missing or present. With all
three, 13 of 18 test documents pass.

| Change | Before |
|--------|--------|
| When the PDF font database has no HyhwpEQ or HancomEQN, equation private-use characters of that face are drawn as the characters they stand for (`a`, `<`, `α`, ...) in the default equation fonts, as rhwp's Skia renderer already does | The private-use code points went to PDF font fallback, which picked whatever installed font covered them (on the Linux test computer: OpenSymbol, Font Awesome, Meslo, Adwaita) |
| A Wingdings private-use character (U+F020-U+F0FF) that the run's font lacks is drawn as itself in Wingdings when a Wingdings font is found and has the glyph, as Hancom Office prints it. Without Wingdings the Unicode substitute (such as `✔`) is kept. rhwp v0.9.1 draws the Wingdings bullet U+F09F as an ellipse of its own (commit ce3629235); with a Wingdings font found, the font draws it instead, as Hancom Office 2024 prints it | The Unicode substitute was always drawn, in the run's font, so its width and position differed from Hancom Office's Wingdings glyph |

`patches/rhwp-layout4.patch` is applied after `rhwp-layout3.patch`. With all
four, 15 of 18 test documents pass: 13 have every word within 1 pt, and 2
whose pages hold no words in Hancom Office's PDF (a chart and a watermark) are
judged by comparing the page pictures. Counted the same way, the first three
patches give 14.

| Change | Before |
|--------|--------|
| Superscript and subscript characters are 0.64 em in size, raised 0.44 em or lowered 0.12 em, as Hancom Office 2024 prints them, in every document except HWP 3.0 ones (rhwp does this itself since v0.9.2 for HWP5 and HWPX documents; only the tests are kept) | These values were used only with the 2024 layout generation; other documents got 0.7 em, raised 0.3 em, which left a superscript `*` 1.8 pt from Hancom Office's position |
| A bold character of an HFT font that is not ASCII and is measured with a known original-font width advances 0.05 em more, as other bold HFT characters do (bold HCI Poppy `·`: 0.434 em). ASCII keeps its plain advance, as bold HCI Poppy `=` does in Hancom Office's print | The character had no bold advance, so the text after each bold `·` sat about 0.7 pt to the left |
| The right quote `’` (U+2019) of the 필기 font advances 500/1000 em | It was measured with the substitute font's width |
| Malgun Gothic arrows (U+2190-U+2199, U+21D2, U+21D4) advance 1946/2048 em, the width in the font's `hmtx` | They took a full em |
| A document set to print two pages per sheet (print method 4) whose pages are all A4 portrait exports to PDF as landscape sheets with two pages side by side: scaled by 0.71, the left page at the left edge, the right page at half the sheet width, both at the top. Measured on a document without memos printed two-up by Hancom Office 2024. Links, named destinations and the entries of the PDF outline rhwp v0.9.2 writes move with their page. Other print methods and paper sizes stay one page per sheet | The PDF had one page per sheet (40 pages where Hancom Office prints 20) |
| Supplied (downloaded) fonts are checked against the limits of rhwp's Skia font catalog (256 font files, 32 MiB a file) together with the host font folders only when rhwp is built with Skia. Without Skia, as in this engine, the supplied fonts are checked alone | Host font folders were counted against the limit first, so with a large font folder downloaded fonts such as HCR Batang and HCR Dotum were dropped and text fell back to other fonts |
| The invisible text drawn over a vector `·` is fitted to the same glyph width as visible characters. So is the invisible text over rhwp v0.9.1's ellipse for the Wingdings bullet U+F09F, which also gets the run's `font-family` and size | It took the substitute font's own width, so the word box read from the PDF ended about 2 pt short |

`patches/rhwp-layout5.patch` is applied after `rhwp-layout4.patch`. The count
stays at 15 of 18, and two of the three documents that fail come closer. In the
equation document every word of Hancom Office's PDF has a partner (38 had
none), the largest deviation is 1.48 pt instead of 2.30 pt and 5 word edges are
more than 1 pt off instead of 16. In the 40-page document printed two pages per
sheet the largest deviation is 4.85 pt instead of 8.30 pt and 235 word edges are
more than 1 pt off instead of 411.

| Change | Before |
|--------|--------|
| A fraction in a superscript of an HYhwpEQ equation is placed by the line and fraction frames at each of the 15 body sizes that have a line frame (6 pt to 16 pt, 18, 20, 22 and 24 pt). The frames of sizes that were not measured follow the rule all measured ones follow: the height is the size rounded to a whole pixel at 96 dpi, the math axis is the middle of the frame and the baseline is 0.36 em below it | Only seven body sizes had a frame for it. At 11 pt the numerator and denominator sat 1.8 pt and 2.3 pt below Hancom Office's |
| The name of an HYhwpEQ `lim` shares the math axis of the body line, and the lower limit sits right under the name's line frame | The name was 1.2 pt and the lower limit 1.4 pt above Hancom Office's |
| The cells of an HYhwpEQ `cases` row are aligned by the middle of their frames | They were aligned by their baselines, which put a cell next to one with a superscript 1.2 pt to 1.6 pt below Hancom Office's |
| In a PDF, the equation parts Hancom Office paints with HyhwpEQ glyphs are painted with those glyphs when the font database holds HyhwpEQ: fraction, radical and overline rules up to 9 em long, radical signs, parentheses of text height, braces, a tall left brace without a right one (a top, a middle and a bottom part with an extender in each gap) and the upright letters of function names. Without the font they are drawn as paths, as before | They were always drawn as paths, so the 38 words Hancom Office's PDF holds for them had no partner |
| A right-aligned line leaves trailing ideographic spaces (U+3000) out of the width it aligns, as it does trailing spaces | The ideographic space was aligned with the text, which left the line about 6.5 pt to the left on the two-up sheet |
| `–` (U+2013), `≥` (U+2265), `「` and `」` (U+300C, U+300D) of an HFT font advance a full em | `–` advanced half an em, and the text after such a character sat 3.5 pt to 5 pt to the left on the two-up sheet |

`patches/rhwp-layout6.patch` is applied after `rhwp-layout5.patch`. The count
stays at 15 of 18. In the 40-page document printed two pages per sheet 115 word
edges are more than 1 pt off instead of 235, none of them vertically (50 were),
and the largest deviation is 4.82 pt instead of 4.85 pt. In the third failing
document the largest deviation is 3.47 pt instead of 3.54 pt. The PDFs of the
other 16 documents are the same byte for byte.

The first two changes bring the 40-page document to 109 such edges. The third
moves the HFT text of that document and of the third failing one, and in this
comparison it gains and loses. The scale that fits the right-hand pages of the
two-up sheets to Hancom Office's pages is 0.7100 to 0.7103 instead of 0.7093 to
0.7103, and on four of the five pages with chart labels that Hancom Office
draws as outlines the labels lie within 0.25 pt to 0.50 pt of its shapes
instead of 0.38 pt to 0.88 pt. But one line that was about 1 pt to the right
(two edges at 1.01 pt and 1.03 pt) is 1.06 pt to 1.12 pt to the right (8 more
edges), and three words have no partner where every word had one: a `」` that
was read from the PDF as a word of its own is read as part of the word around
it, at the same place, and one chart label no longer passes the outline check.
rhwp's test `issue_7445_hft_glyph_paint_frame` asserts the older rule for a
document laid out as Hangul 2020 prints it and fails on that assertion with
this patch; the patch leaves the test as it is.

| Change | Before |
|--------|--------|
| The double quotes `“` and `”` (U+201C, U+201D) of the plain 한양중고딕 (Hanyang Junggothic) HFT font advance 375/1000 em, the width in the font's advance table and in the Type 3 font Hancom Office prints | They advanced half an em, so the text after each quote sat 0.125 em to the right. On two pages of the two-up document 76 word edges were more than 1 pt off |
| The first line of a paragraph that follows an empty paragraph holding one top-and-bottom picture sits at the bottom of the picture's band, when the picture takes the empty paragraph's own line and the stored first line of the next paragraph is at that place. The paragraph's spacing before is spent inside the band | The spacing before was added below the band a second time. The lines after two such pictures of the two-up document were more than 1 pt low (50 word edges) |
| In a PDF, glyphs of an HFT font are painted through the printer's precise device matrix until the document's first solid fill. What counts as that fill follows Hancom Office 2024 for every document: a table cell or paragraph background counts. TrueType text stays in the logical frame: rhwp since v0.9.1 also projects a declared TrueType face, one the session selects as TrueType and one supplied as TrueType (commits 64f7bb449, 8ad1c5c08), which Hancom Office 2024 does not; with them footnote.hwp and footnote.hwpx were 1.40 pt off on Windows instead of 0.76 pt. rhwp v0.9.2 adds one more such case, a TrueType source the session selects whose own program is not the one drawn (`source_dc_frame`); it stays in the logical frame too | It followed the document's layout generation, and outside the 2024 generation such backgrounds did not count. A document whose only fills are backgrounds kept the matrix, a 0.99946 x 0.99891 scale on each group of HFT glyphs of an A4 page, on every page |

`patches/rhwp-layout7.patch` is applied after `rhwp-layout6.patch`. The count
stays at 15 of 18. In the 40-page document printed two pages per sheet 28 word
edges are more than 1 pt off instead of 115: gone are the 82 on its last two
pages and 5 in a table cell of page 28 whose text ends in a dagger. The
largest deviation stays at 4.82 pt. The PDFs of the other 17 documents are the
same byte for byte.

The last change matters most where the document's fonts are not installed. On
a Linux computer without them, with default settings, 9 of 18 documents pass
before and after. The largest deviation of the two footnote documents is
4.61 pt instead of 11.99 pt, the two-up document has 152 word edges more than
1 pt off instead of 252, and the PDFs of the other 15 documents are the same
byte for byte.

The documents printed for the first change were HWP5 and HWPX ones, so a
document whose source is an HWP 3.0 file keeps the older condition. rhwp's test
of that condition (`hft_outline_font_contract`) passes as it is, and the PDFs
of 12 HWP 3.0 samples of rhwp are the same byte for byte with and without this
patch.

Ten of the 28 edges that remain are on one line of page 8, after a pair of
bold `‘` `’` of the 한양중고딕 (Hanyang Junggothic) HFT font. Giving the bold
quotes the widths of the plain ones (225/1000 em) brings all ten within 1 pt,
but rhwp's test `declared_hft_quote_preserves_ttf_and_unmeasured_style_boundaries`
(`issue_7445_original_font_program_ownership`) asserts that the font's own
width table is not used for a bold quote, so the patch leaves the bold quotes
as they are.

| Change | Before |
|--------|--------|
| ASCII punctuation in Hangul text is measured with the font of the character shape's Latin slot whenever that font differs from the Hangul one, as Hancom Office 2024 always prints it. Checked by printing test documents that differ only in the pair of fonts: the character before the punctuation, whether the Latin font has Hangul glyphs and whether either font is an HFT font make no difference. A document whose source is an HWP 3.0 file is left as it was. Since rhwp v0.9.2 rhwp itself uses the Latin slot when both fonts are TrueType (rhwp #8684); the patch covers the other pairs | The Latin font was used only when its width table holds no Hangul. With a Latin font that has Hangul glyphs as well, the punctuation was measured with the Hangul font's widths. On the last two pages of the two-up document the words after such punctuation were 1.0 pt to 3.2 pt off (82 word edges) |
| The dagger `†` (U+2020) of an HFT font advances a full em when no width is known for it, like the HFT symbols of `rhwp-layout5.patch` | It was measured as narrow punctuation, and the centred text of a table cell that ends in a dagger sat 1.1 pt to 1.2 pt to the right |
| `․` and `‧` (U+2024, U+2027) that the document's font lacks advance 178/1024 em, the width of the font Hancom Office takes them from (Haansoft Batang), also when the document's font is not installed and another font is displayed in its place. The patch also gave Batang the same entry for `‧`; rhwp v0.9.2 has it itself, so that part is gone | When the document's font was replaced, the two characters advanced a full em or 0.3 em. On Linux a word that holds a `․` was 11.99 pt off in the two footnote documents |

`rhwp-layout8.patch`, which measured the number of a footnote or endnote
marker with the metrics of the font its run asks for, is gone since rhwp
v0.9.1: rhwp lays the number out with its run's whole style itself (rhwp
commit 050e78455).

The patches also add rhwp unit tests for these changes. They are zero-context
diffs because the surrounding rhwp lines contain em dashes, which this
repository's commit check refuses. The comment at the top of each file lists
the changes by source file. To change one, apply it to a tree that
`patch-rhwp.sh` produced up to that patch, edit, and write a new diff with
`git diff -U0`.

A later patch may change lines an earlier patch wrote, so a patched tree cannot
be recognised patch by patch; `.why-hwp-patched` tells instead. After editing a
patch, delete `wasm/rhwp-src` before building: the old tree is refused with
`was patched with other patches; start from a clean rhwp tree`.

## Change-tracking patches

rhwp v0.9.3 reads the change-tracking range tags in an HWP body but keeps the
DocInfo records that describe them as raw bytes, writes no change tracking to
HWPX and ignores the change marks of HWPX. rhwp left change tracking out of its
1.0.0 scope (edwardkim/rhwp#8022), so why-hwp carries five patches, applied
after the layout patches and following the same rules. Each was checked against
what Hancom Office 2024 writes from the same input, using rhwp's public sample
`issue5169_viewtext_changetracking.hwp` (229 change records), a
public HWP with 30 and an HWPX made with `why-hwp apply` (4).

`patches/rhwp-trackchange.patch` carries tracked changes from HWP into HWPX.
The TRACK_CHANGE and TRACK_CHANGE_AUTHOR records are read into the model (the
raw records stay, so an HWP save is unchanged). Insertion (0x10) and deletion
(0x11) range tags become `hp:insertBegin`/`End` and `hp:deleteBegin`/`End`,
character (0x12) and paragraph (0x13) shape change tags become
`hp:run/@charTcId` and `hp:p/@paraTcId`, the header gets `hh:trackChanges` and
`hh:trackChangeAuthors` (a shape number is copied as it is: Hancom Office writes
paragraph shape numbers one lower, but only because it leaves the first
paragraph shape of an HWP out of the HWPX, which this export does not), and a paragraph joined by a tracked deletion of the
break before it is written `merged="1"`. rhwp leaves hidden tracked changes out
of the document it lays out, so an export of a document that is still as
loaded reads the file again with them kept. The 229 and 30 change records, which
became 0 before, are kept, and `why-hwp text -view markup` of the HWPX is the
same as of the HWPX Hancom Office saves from the same HWP.

`patches/rhwp-trackchange2.patch` writes the memos of an HWP to HWPX as Hancom
Office does. The memo `hp:fieldBegin` gets `zorder` (the memo number) and
`fieldid` (the memo field code), and its `hp:fieldEnd` gets the same `fieldid`;
Hancom Office drops a memo end without it when it saves the HWPX again.
The patch also built `hh:memoProperties` from the MEMO_SHAPE records and read
`secPr/@memoShapeIDRef` from the section definition; rhwp v0.9.1 does both
itself (rhwp commit d7873c65b), so that part is gone.

`patches/rhwp-trackchange3.patch` carries tracked changes from HWPX into HWP.
`hh:trackChanges` and `hh:trackChangeAuthors` are read into the model, the
change marks become range tags of kind 0x10 to 0x13 and `merged="1"` goes to
the paragraph header, in the order Hancom Office writes them in HWP for the same
HWPX. An HWP save writes TRACK_CHANGE_AUTHOR and TRACK_CHANGE records from the
model when there are no raw ones, and ID_MAPPINGS counts them. As for HWP, an
export of an HWPX that is still as loaded reads the file again so that hidden
deleted text stays inside its range tags. An HWPX document with hidden tracked
changes that was edited after loading has only the document without them, and
writing it would lose them unnoticed, so its export fails with "the document
was edited after loading and its hidden tracked changes cannot be written".
`why-hwp convert` does not edit, so this guards other uses of the library. The
4-change HWPX becomes an HWP that Hancom Office opens with the same 4 changes,
deleted text not joined to the text around it, and HWP to HWPX to HWP keeps the
229 and 30 change records.

`rhwp-ztrackchange4.patch`, which wrote the memo shape a section uses
(`secPr/@memoShapeIDRef`) into the HWP section definition at byte 30, is gone
since rhwp v0.9.1, which writes it there itself (rhwp commit d7873c65b).

`patches/rhwp-ztrackchange5.patch`, applied after the other change-tracking patches, pairs an HWPX `fieldEnd`
with the open `fieldBegin` whose id is its `beginIDRef`. It closed the last
open one, so in the HWPX Hancom Office saves from the 229-change-record sample, where
memo 1 and memo 3 begin in the same paragraph and memo 1 ends there, the end
went to memo 3 in the HWP and the HWPX written from it. Hancom Office now reads
the end as memo 1's, as in the HWP it writes itself. Of the 18 documents no
output changes, and neither does any HWP or HWPX written from rhwp's 783
public HWPX samples.
Since rhwp v0.9.2 the HWPX parser pairs a `fieldEnd` this way itself, so the
patch now holds only its two tests.

`patches/rhwp-zzzz-insertbreak.patch` keeps an inserted paragraph break when
the insertion also covers text and the paragraph has other changes. Hancom
Office writes such a range with `paraend="0"`, so its HWPX no longer says that
the break is new, and rejecting the change there leaves an empty paragraph.
The patch writes `paraend="1"`. In the 229-change-record sample this is four
paragraphs: rejecting all changes of the converted HWPX with `why-hwp changes`
now gives the text Hancom Office 2024 gives when it rejects them in the HWP.
Hancom Office opens an HWPX with these marks, but rejecting there still leaves
the four empty paragraphs.

`patches/rhwp-zzzzz-trackbreak.patch` keeps the change of a paragraph break
when the paragraph has other changes. Hancom Office writes `paraend="0"` then,
and the HWP made from such an HWPX left the break unchanged. An empty insertion
at the end of a paragraph now takes the break, and so does the last deletion
when it ends there and the next paragraph has `merged="1"`. In rhwp sample
issue5169, an HWP and the HWPX Hancom Office wrote from it, the HWP written
from the HWPX now has the ranges of the first HWP but for four insertions of
text and break, which the HWPX does not tell from insertions of the text.
Hancom Office itself loses five of its deletions when it saves the HWPX as HWP.

`patches/rhwp-zzzzz-trackcomment.patch` reads an HWPX hidden comment as the
control it is in HWP, 8 units of the text. It was left out of the count, so an
HWP save moved it to the end of the paragraph, or into the place of the next
control, away from the changes around it.

`patches/rhwp-zzzzz-zhiddencomment.patch` writes the hidden comment of an HWP
with the records Hancom Office 2024 writes: rhwp had its paragraphs one level
too deep and a shorter list header.

`patches/rhwp-zzzzzz-changes.patch` converts what is written in less usual
ways:

- Hancom Office can write the end of a change once more where the character
  shape changes (rhwp sample issue9026). The second end made a new range from
  the start of the paragraph, so text nobody changed became an insertion or a
  deletion in the HWP. It is skipped now.
- A change that covers only the end of a field (rhwp sample issue7587) went to
  HWPX as an empty range after `fieldEnd`, and why-hwp refused the result. The
  marks at a place are now written before the `fieldEnd` there.
- `merged="true"` is the same as `merged="1"`.
- The bodies of memos in captions and in hidden comments are written to HWP and
  read from it.
- A text box whose only paragraph is deleted along with its break keeps an
  empty paragraph; the HWP had none, and could not be opened again.

Of the 18 documents the layout patches were measured with, the PDF, TXT and
HWP outputs are the same byte for byte before and after the three patches. The
HWPX outputs differ only for the two HWP documents with memos, by the memo
attributes and `hh:memoProperties` above, and Hancom Office prints those HWPX
files with every word where it prints the originals.

## Equation text patch

`patches/rhwp-zeqn1.patch` is applied after the change-tracking patches and
before the patches below. It makes the text of an equation in a PDF made
without the HyhwpEQ font the same as with it. Hancom Office's PDF, and the
engine's when HyhwpEQ is installed, hold the font's own codes (private-use
digits, italic letters, operators and structure parts, such as U+E034 for `1`)
at HyhwpEQ's advances. Without the font, `rhwp-layout3.patch` draws those
glyphs as the characters they stand for in other fonts, so the PDF held `1`,
`a`, `+` at those fonts' advances and nothing for the structure parts, which
are drawn as paths. The comparison never pairs a changed letter or digit, so
on Linux 106 of the 267 words of Hancom Office's PDF of math.hwpx had no
partner.

| Change | Before |
|--------|--------|
| When the PDF font database has no HyhwpEQ, each glyph of it is drawn as the paths of the character it stands for, in the fonts `rhwp-layout3.patch` uses, and written over them once more, transparent, in "RHWP Equation Text". That is a TrueType face the engine generates with one box glyph for each code it paints with HyhwpEQ, at HyhwpEQ's advance, and HyhwpEQ's ascender, descender and line gap (820, 204 and 152 of 1024). Structure parts keep their paths and get the same transparent text. The generated face is never used as a fallback for other text | The PDF text held the substitute characters at the substitute fonts' advances, and nothing for the structure parts |

The generated face holds numbers only, no outline or byte of HyhwpEQ. Its
advances are those of rhwp's equation glyph table, which come from the `hmtx`
of HYHWPEQ.TTF, and from the same table the advances of the legacy percent
(853 of 1024) and of the eight structure glyphs whose ink boxes
`rhwp-layout5.patch` already holds (rule 512, radical sign 1024, braces 594,
brace parts 506). The drawing does not change. On Linux math.hwpx passes
(0.81 pt, every word paired) and 16 of 18 documents pass with all the patches
here applied, up from 15 (11 up from 10 without `rhwp-zlayout4.patch`); only
its PDF changes. On Windows, where HyhwpEQ is installed, 17 of 18 pass as before
and the 54 outputs of the 18 documents are the same byte for byte.

## Layout patches applied last

These patches are applied after the change-tracking patches above and follow
the same rules. Like the counts above, the ones here are measured on a
Windows computer with Hancom Office 2024, whose fonts the engine finds and
uses. On the same computer with the fonts Hancom Office installs left out,
11 of 18 documents passed before these patches; the documents that need them
use fonts such as Haan YGodic 250, HY Gyeonmyeongjo and Human Myeongjo, which
are not free to redistribute.

`patches/rhwp-zlayout1.patch` raises the count on Windows from 15 to 16 of 18:
fdi-2025q2.hwp, 3.47 pt off before, is within 0.83 pt. On Linux 9 of 18 pass
before and after; the same document goes from 2.73 pt to 2.06 pt. Only the
PDFs of fdi-2025q2.hwp and of the two-up document change.

| Change | Before |
|--------|--------|
| A single character whose advance comes from rhwp's table of original HFT glyph widths (the widths of Hancom Office's Type 3 fonts) is drawn fitted to that advance with `textLength`, as ASCII letters and digits are. The substitute glyph is stretched, so its ink is wider than Hancom Office's (3.24 pt against 1.8 pt for the quote below) while its box matches | It was drawn with the substitute font's own width and its box ended short: the Pilgi (필기) `’` advances 0.5 em, and Malgun Gothic draws it 0.23 em wide |

`patches/rhwp-zlayout2.patch` raises the count on Windows to 17 of 18:
math.hwpx, 1.48 pt off before, is within 0.82 pt. On Linux 9 of 18 pass before
and after; math.hwpx could not pass there without the HyhwpEQ equation font,
which 126 of its words use, until `rhwp-zeqn1.patch` (see above). Only the PDFs of math.hwpx, fdi-2025q2.hwp and the two-up document
change.

| Change | Before |
|--------|--------|
| ASCII punctuation whose font slot names an HFT font is drawn fitted to its laid-out advance, as ASCII letters and digits are | It was drawn with the substitute font's own width: `(` in Hanyang Sinmyeongjo (한양신명조) advances 4.32 pt at 10.93 pt and Malgun Gothic draws it 3.33 pt wide |

`patches/rhwp-zlayout3.patch` leaves the count at 17 of 18 on Windows and 9 of
18 on Linux. The two-up document, the one that still fails on Windows, goes
from 4.78 pt to 2.41 pt (from 6.27 pt to 4.95 pt on Linux), and only its PDF
changes. What is left there: a full-width HFT symbol drawn by a substitute font
has a half-em glyph box where Hancom Office's has a full em, so its ink is in
place and its box edges are not; and a line of bold Human Myeongjo with 2 %
letter spacing whose Hangul spacing Hancom Office varies, for a reason not
found, is 1.27 pt off.

| Change | Before |
|--------|--------|
| Bold Hanyang Junggothic (한양중고딕) curly quotes advance as the HFT program gives them (225/1000 em for `‘` `’`, 375/1000 for `“` `”`), as the regular face's do | The bold face used the substitute font's widths, and each quote moved the rest of its line by 0.5 pt |
| A full-width HFT symbol (`–`, `†`, `※`) drawn by a substitute font is centred in its em cell, as Hancom Office centres the HFT glyph. The cell is a full em by rhwp's fallback rule or, since rhwp v0.9.1, by the HFT program's own width table | It was drawn at the left of the cell |

`patches/rhwp-zlayout4.patch` raises the count on Linux from 10 to 15 of 18
and, on Windows without the fonts Hancom Office installs, from 11 to 14. With
those fonts installed nothing changes: all 18 PDFs are the same byte for byte.
A font that is not installed is replaced for drawing only; lines are still laid
out with the widths rhwp knows for the original font, so every character
starts where Hancom Office puts it, and what moved was where it ended:

| Document | Character | Hancom Office | Before | After |
|----------|-----------|---------------|--------|-------|
| fdi-2025q2.hwp | DotumChe (돋움체) `.` | 4.98 pt | 2.70 pt (HCR Dotum) | 5.00 pt |
| gov-audit-opinion.hwpx | Gulim (굴림) `.` | 3.99 pt | 2.89 pt (Noto Sans KR) | 4.00 pt |
| el-school.hwp | Haan YGodic 250 `소` | 10.79 pt | 11.64 pt (HCR Dotum) | 10.80 pt |
| oss-result.hwpx | Wingdings `ü`, drawn as `✔` | 8.67 pt | 10.67 pt (HCR Dotum) | 8.64 pt |
| footnote.hwp | footnote number `3` | 7.99 pt | 6.66 pt (Noto Sans KR) | 8.00 pt |

| Change | Before |
|--------|--------|
| A character whose font is replaced for drawing is fitted with `textLength` to the advance its line was laid out with, whatever the character | Only ASCII letters, digits and some quotes were fitted; the rest took the substitute font's own width |
| A footnote number whose font is not installed is fitted the same way: since rhwp v0.9.1 it is drawn as the text run it was laid out with (rhwp commit 050e78455), and the patch no longer draws it itself | It named the missing font with no fallback, so the PDF stage drew it with its default font |

fdi-2025q2.hwp is still 1.34 pt off on Linux, now upright: the substitute's
ascent and descent differ from the original font's, so the word box Hancom
Office's print is compared with sits higher or lower while the baseline is
within 0.10 pt.

`patches/rhwp-zlayout5.patch` leaves the count at 17 of 18 on Windows and 16
of 18 on Linux. The two-up document goes from 2.41 pt to 1.29 pt on Windows
and from 3.22 pt to 1.35 pt on Linux; its full-width HFT symbols go from up to
2.41 pt (3.22 pt on Linux) to 0.31 pt on both. Only its PDF changes, on either
system.

| Change | Before |
|--------|--------|
| The centred symbol of `rhwp-zlayout3.patch` gets an invisible copy fitted to its em cell, and the visible glyph, which keeps its own width, is drawn as outlines: the patched svg2pdf draws a `<text>` whose id starts with `rhwp-outline-text-` as outlines even when text is embedded. Hancom Office prints such a glyph the same way, as outlines under invisible Type 3 text one cell wide. The PDF text box is the cell, the ink stays centred and the text is extracted once. These symbols are HFT slots, which `rhwp-zlayout4.patch` does not fit | The glyph was text, so its PDF box was the substitute's own advance: `–` in Malgun Gothic Bold is 0.51 em wide in a 1 em cell, 2.4 pt short at each side |

What is left in that document:

- 1.29 pt on Windows and 1.35 pt on Linux at "어지러움", a bold Human
  Myeongjo word with 98 % width and 2 % letter spacing, which
  `rhwp-zlayout7.patch` explains and removes.
- Linux, 216 chart labels only in the candidate: Hancom Office draws chart
  text as outlines of Malgun Gothic and Calibri, and a candidate word without
  a partner passes only where the reference draws the same shape. Windows
  draws the 371 labels with the same fonts and all pass; Linux draws them with
  HCR Dotum and Noto Sans KR.

`patches/rhwp-zlayout7.patch` takes the two-up document from 1.29 pt to
0.88 pt on Windows and from 1.35 pt to 1.00 pt on Linux, so all 18 pass on
Windows (17 before) and 16 of 18 still pass on Linux. Four other PDFs change
on both systems (biz-plan.hwp, el-school.hwp, english.hwp, fdi-2025q2.hwp);
their largest deviations stay the same except el-school.hwp on Windows, 0.35
to 0.32 pt.

Hancom Office prints TrueType text through a 600 dpi GDI font and its PDF draws
that font with a horizontal scale (`Tz`) of `lfWidth / tmAveCharWidth`, where
`lfWidth` is the width ratio times the regular face's `xAvgCharWidth` at the
point size and `tmAveCharWidth` is the drawn face's at the rounded em, plus
one pixel for synthesized bold. Each glyph advances by the laid-out distance
between device pixels, except a full-width glyph whose laid-out distance is
exactly the em: it gets no adjustment in the PDF and advances by its scaled
width. HFT text does the same with `Tz` equal to the ratio. Every word, and
every change of script, starts a new run at its laid-out place, so the
shortfall adds up only inside a word. Measured on synthetic documents printed
by Hancom Office 2024 (휴먼명조, 바탕, 맑은 고딕, 함초롬바탕, Arial and
한양신명조 at 10-14 pt, ratio 90-100 %, letter spacing -3 to +10 %, bold and
not):

| Case | `Tf`, `Tz` in the PDF | Glyph advance where the laid-out step is the em |
|------|-----------------------|-----------------------------------------------|
| 휴먼명조 bold 14 pt, 98 %, +2 % | 117, 95 (57/60) | 111.15 px (13.34 pt) instead of 117 (14.04 pt) |
| 휴먼명조 14 pt, 98 %, +2 % | 117, 96.61 (57/59) | 113.03 px |
| 휴먼명조 bold 12 pt, 95 %, +5 % | 100, 94.12 (48/51) | 94.12 px |
| 바탕 bold 14 pt, 98 %, +2 % | 117, 95 | 111.15 px |
| 맑은 고딕 Bold 14 pt, 98 %, +2 % | 117, 92.98 (53/57) | 108.79 px |
| 함초롬바탕 14 pt, 100 %, +3 % | 117, 100 | none: its Hangul advance is 0.97 em |
| 한양신명조 (HFT) 14 pt, 98 %, +2 % | 117, 98 | 114.66 px |
| 휴먼명조 bold 14 pt, 98 %, 0 % | 117, 95 | none: laid out 114 and 115 px apart |

| Change | Before |
|--------|--------|
| A run with a width ratio is drawn at those origins inside each word and, for TrueType, at that `Tz`. The `xAvgCharWidth` comes from a table of the TrueType faces installed with Windows 11 and Hancom Office 2024 (OS/2 values only); a slot not declared HFT whose face is in it is taken as TrueType, as HWP 5 documents seldom declare the type | Every glyph was drawn at its laid-out place and at the ratio: "어지러움" ended 1.8 pt (1.3 pt on the two-up sheet) past Hancom Office's |

On synthetic lines where the rule applies, rhwp went from 1.4-9.6 pt off
Hancom Office's print (13 pt for bold Malgun Gothic) to within 0.3 pt, on both
systems except the Malgun Gothic line on Linux. What is left:

- On Linux, a face that the font environment replaces without keeping the
  original name (Malgun Gothic) is looked up under the substitute's name, which
  the table does not have, so such a line keeps the old drawing: a bold Malgun
  Gothic line at 98 % and +2 % is 13 pt off at its end on Linux and 0.10 pt on
  Windows.
- Linux, 1.00 pt at "또는" (p11) of the two-up document, unchanged by this
  patch; it was behind the 1.35 pt.

`patches/rhwp-zlayout8.patch` raises the count on Linux from 16 to 17 of 18
and, on Windows without the fonts Hancom Office installs, from 16 to 18 of 18.
With those fonts installed nothing changes: all 54 outputs of the 18 documents
are the same byte for byte.

A PDF reader makes a word's box from the /Ascent and /Descent of its font's
descriptor (poppler takes them as they are, ignores FontBBox and the embedded
font's own tables, and uses 0.95 and -0.35 when they are missing), and the
comparison takes the middle of that box. Hancom Office and svg2pdf both write a
TrueType face's OS/2 sTypoAscender and sTypoDescender there. A glyph drawn with
a substitute so got the substitute's values (HCR Dotum 830/-170) instead of the
original font's: on page 4 of fdi-2025q2.hwp the baselines are within 0.10 pt of
Hancom Office's, but the box middles of the HY헤드라인M and 휴먼명조 titles moved
0.43 pt down and those of the Malgun Gothic table 0.37 pt up.

| Change | Before |
|--------|--------|
| A run drawn with a display substitute names its original face first in its `font-family` list when rhwp knows that face's sTypoAscender and sTypoDescender, read from the font files (gulim.ttc, batang.ttc, malgun.ttf, malgunbd.ttf, times.ttf, wingding.ttf, Hancom Office's H2*, HY*, HANYGO2*0, HYHWPEQ and HMK* TrueType files, NanumGothic; numbers only). The face is not installed, so the substitute is still the one drawn. A metric face that names a measuring rule (`MalgunGothic-HancomBoldDecoration`) is named by the family it measures | The list started with the substitute |
| When the font database has no face of the family a text names first, the patched svg2pdf gives that text's glyphs a font object of their own whose descriptor holds the family's values, from a lookup rhwp passes in `ConversionOptions::source_vertical_metrics`. When the family is installed, a glyph it lacks is drawn with a fallback face that keeps its own values, as in Hancom Office's PDF (footnote.hwp: `❏` `❍` in 휴먼명조 text are drawn with Haansoft Batang at 858/-141) | Every glyph of a face shared one font object with the face's own values |

| Document | Linux before | Linux after | Windows without Hancom fonts before | after |
|----------|--------------|-------------|-------------------------------------|-------|
| fdi-2025q2.hwp | 1.34 pt | 0.83 pt | 1.44 pt | 0.83 pt |
| biz-plan.hwp | 0.86 pt | 0.86 pt | 1.23 pt | 0.85 pt |

When the original face is not installed, a glyph it would lack still gets its
values, while Hancom Office gives such a glyph the values of the face it draws it
with. rhwp's width tables show when the original face has no width for a
character, but only sometimes name the face Hancom Office draws it with, so
this is left as is: in footnote.hwp on Linux `❏` gets 휴먼명조's 859.4/-140.6
instead of Haansoft Batang's 858.4/-141.6, which moves its box 0.015 pt.

`patches/rhwp-zlayout9.patch` fits a symbol that rhwp lays out with its source
program's width but draws as its display substitute. Wingdings U+F0FC is laid
out 1609/2048 em wide and, without Wingdings, drawn as `✔` from whatever face
has it. The glyph was fitted to that width only when the run's own face was
missing too, so on Linux with Malgun Gothic supplied and Wingdings not,
oss-result.hwpx drew `✔` 10.67 pt wide in HCR Dotum where Hancom Office's
Wingdings `ü` is 8.67 pt: 2.03 pt off, the one document of 18 that failed.

| Change | Before |
|--------|--------|
| A one-to-one display substitute of a symbol with a source program width (`implicit_symbol_advance_em`) gets `textLength` at that width, whether or not the run's face is installed. A symbol drawn with its own program (a supplied Wingdings) is left alone | Fitted only when the run's face was drawn by a display substitute |

| Fonts | before | after |
|-------|--------|-------|
| Linux, none supplied | 17 of 18 | 17 of 18, same bytes |
| Linux, Calibri and Malgun Gothic | 17 of 18 (oss-result.hwpx 2.03 pt) | 18 of 18 (0.47 pt) |
| Linux, Calibri, Malgun Gothic and Wingdings | 18 of 18 | 18 of 18, same bytes |
| Linux, the Windows font folder | 18 of 18 | 18 of 18 |
| Windows | 18 of 18 | 18 of 18 |

On Windows and with the Windows font folder only el-school.hwp changes: its
`►` (the Haansoft Batang program U+F02FC, 0.5 em) was 14.05 pt wide and is now
7.21 pt, where Hancom Office's is 7.03 pt. The reference has another code
point there, so the verdict does not count it either way.

## Text box height patch

`patches/rhwp-zzzzzz-boxgrow.patch` draws a text box as tall as its text.
Hancom Office 2024 grows a box whose size is not protected when it opens a
document, to the lines plus the inner margins, and moves the text after it.
What it saves has the first height in `hp:sz` and the grown one in `hp:curSz`
only. rhwp took `hp:sz` and cut the text off at the bottom of the box. The
patch adds `DocumentCore::why_hwp_grow_text_boxes`, which `render`, PDF output
and `pagemap` call before they draw. It looks at rectangles whose text has no
stored lines, as after an edit, or whose current height is larger than the
common one, and lays the pages out again when one grew. HWP and HWPX output
does not call it, so what is written stays the same.

The same patch draws a box that takes the room of whole lines
(`textWrap="TOP_AND_BOTTOM"`, placed by its paragraph) above the text of its
paragraph. The stored first line comes after the room of the box, which rhwp
took into account for pictures only: it drew the box over the text and left
the room above it empty. When a box grows, the stored lines after it on the
page move down with it. Lines nobody stored were drawn from the top of the
paragraph, under the box; they are moved below it when they are drawn. Boxes
from a file with and without stored lines are now at the heights and the text
at the places Hancom Office 2024 prints them.

## Text around boxes patch

`patches/rhwp-zzzzzzz-bandlines.patch` is about the paragraphs around a box or
picture that takes the room of whole lines. rhwp draws the lines of such a
paragraph at their stored positions and lets those of other paragraphs follow
the flow. When a paragraph above has no stored lines, as after an edit, it
works out the positions of the lines below again, and three things went wrong:

- A table counted with the height in the file, not with the rows and text a
  tool has put into it since.
- The room of the box itself, which the first stored line below it leaves, was
  dropped.
- The room of text that was taken out or got shorter was kept.

The box and its text then stood over the paragraph before or a gap below it.
Three more concern files nobody edited: the room of a box was added to the flow
again when the stored lines leave it between two lines of the paragraph, or
when the paragraph before has a picture above its text, and a box in a
paragraph without stored lines did not count its top margin. The page breaks of
the 2342 sample documents of rhwp stay the same.

Hancom Office 2024 printed more than 40 documents made for this, with rows and paragraphs
added, deleted, made longer and shorter, and with boxes at different offsets.
Every line is now within 1.5 points of its print. It takes no position from the
stored lines that are left after an edit, so `TestRenderEditedAroundBox` in
`internal/engine` compares an edited document with the same one without any.

## Left-out parts patch

`patches/rhwp-zzzzzzz-leftout.patch` keeps two things from failing the PDF of a
whole document: a picture whose data is broken, and a link on turned, vertical
or overlapping text, for which rhwp has no area to click. The picture is left
out, as in PNG output, and the text of the link is drawn without the link. The
engine says so on stderr, and `warnLeftOut` in `internal/engine` passes that on
as a warning. Of the 2342 sample documents of rhwp, 30 gave no PDF for one of
these reasons.

## Proofreading mark patch

`patches/rhwp-zzz-proofmarks.patch` is the source part of rhwp pull request
10665, which rhwp took in after v0.9.3; drop it when moving to a release that
has it. Of the proofreading marks, v0.9.3 keeps only the delete and
replace marks: attach, sign and line marks got field ID 0 in the HWP and were
gone from the HWPX written back from it. The patch writes the IDs that the pull
request found in files Hancom Office 2024 saved: `%unk` in the control header,
and `%%*a`, `%sig` or `%%*L` in the text, chosen by the field command. It also
keeps `zorder`. `TestProofMarksSurviveConversion` in `cmd/why-hwp` takes every kind of mark
`apply` writes to HWP, back to HWPX and to HWP again.

## Text reading patches

`patches/rhwp-zzz-hiddentext.patch` makes `detect_hidden_text` look at headers,
footers, footnotes, endnotes, captions and the text boxes of grouped shapes.
v0.9.3 follows tables and single text boxes only. Such text is compared with
the color of the page where nothing else can be behind it: no picture on any
page of the document and none in the headers and notes of the section.
Elsewhere only its size is checked.

`patches/rhwp-zzz-newnumber.patch` concerns HWP files that store a new number
(`nwno`) with the character code of an automatic number. rhwp put a space in the
text for both, but a new number shows nothing, so the paragraph got a space it
does not have.

`patches/rhwp-zzzzz-zgroupcaption.patch` concerns HWP groups whose caption
holds a shape. The first shape in the caption was taken for the group, and the
group lost its shapes with their text.

## Long document patch

`patches/rhwp-zzzz-storedline.patch` keeps rhwp from walking back through the
section for every paragraph that has no stored line. The result was not used
for such a paragraph, and the time grew with the square of the paragraph
count: 40000 paragraphs took 50 s to convert to HWP in v0.7.0 and take 28 s,
four times as long as 10000. The HWP, HWPX, text and PDF of the 18 documents
are the same bytes with and without it.

`patches/rhwp-zzzzz-tablerows.patch` does the same for a table with thousands
of rows. The code that measures and lays out a row went through every cell of
the table to find those of the row, and did so again for each page the table
spans. An index of the cells by row, opened for as long as the table is
borrowed (`renderer/layout/table_rows.rs`), answers these questions instead,
and what holds for a whole table, such as its raw row heights and the frames of
its closing rows, is worked out once. `DocumentCore::index_tables` keeps the
indexes open while `convert` goes through the pages. Measured on an 8-core PC
with a table of four columns, start of the program included:

| Rows | To | v0.8.0 | Now |
| --- | --- | --- | --- |
| 2000 | HWP | 6.9 s | 4.3 s |
| 2000 | TXT | 9.3 s | 6.3 s |
| 4000 | HWP | 16.6 s | 8.9 s |
| 8000 | HWP | not measured | 19.0 s |
| 1000 | PDF | 16.6 s | 14.0 s |

The PDF gains from the font index below as well. The HWP, HWPX, text and PDF of
the 18 documents, and those of the tables above, are the same bytes as from
v0.8.0.

## Page map patch

`patches/rhwp-zzpagemap1.patch`, applied after every other patch, adds
`DocumentCore::page_map` for the `pagemap` command. It only reads the
pagination result and changes nothing rendering reads, so the pages `render`
draws stay the same.

| What | From |
|------|------|
| Body paragraphs | `FullParagraph` and `PartialParagraph` items; paragraphs rhwp keeps outside the column items (text beside a table, hidden empty lines) go to the page `dump-pages` gives them |
| Table rows | `Table` (every row) and `PartialTable` (`start_row` to `end_row`); `header_rows` counts the leading header rows rhwp repeats above a continuation |
| Cell paragraphs of a cut cell | `start_cut`/`end_cut` count content units (lines and nested table rows) of each cell, not paragraphs. The patch turns them into cell paragraphs with rhwp's own `partial_table_cell_probe_plan`, which computes the cut window with the same formula as the renderer, after building the page tree so the units are those rendering used. A paragraph with a cut line is given whole |
| Marked empty | A cell of one row whose cut window holds no unit on the page, such as a short cell drawn whole before the break of its row: `why_hwp_partial_cell_window`, appended to `table_partial.rs`, takes the steps of `partial_table_cell_probe_plan` to get the window |
| Given whole | A rowspan cell across the cut, a cell the cut window cannot be read for otherwise, and every cell of a fragment whose rows are those of a table inside a transparent 1x1 wrapper (`row_cursor_is_nested`) |
| Left out | Endnotes (their paragraphs are not body paragraphs; the note belongs to the paragraph that holds it) and footnotes |

## Font supply patch

`patches/rhwp-zfont1.patch` gives Times New Roman a free substitute with the
same character widths. rhwp's ledger has no rule for it, since the font may not
be redistributed, so on a computer without it, such as most Linux
computers, its text took the document's substitute font,
HCR Dotum (함초롬돋움) for english.hwp, and moved: 1.96 pt off Hancom Office's
print, against 0.39 pt with the Windows Times New Roman files.

| Change | Before |
|--------|--------|
| A document font named Times New Roman (or TimesNewRomanPSMT) that is not installed is mapped onto Tinos 1.340 (SIL OFL 1.1). An installed Tinos is used; otherwise its regular, bold, italic and bold italic files are supplied from Google Fonts at the commit rhwp pins for Noto Serif, `ofl/tinos/` there, each checked against a SHA-256 in the patch. The mapping names the family `Tinos`, which the PDF stage looks fonts up by | It fell back to the document's substitute font, or Noto Sans KR |

Tinos's advance widths are those of Times New Roman for every character the
two have in common below U+0370, in all four styles (compared from the `hmtx`
tables of the Windows files). When a Tinos file is neither installed nor
cached, the patch reports every missing file to the host and Times New Roman
falls back as before, so with `WHY_HWP_OFFLINE=1` or a failed download the
PDF is the same as without the patch. Times New Roman installed on the computer is used as
before, so on Windows nothing changes. On Linux english.hwp passes
(0.39 pt) and 10 of 18 documents pass, up from 9; only its PDF changes.

The same patch keeps rhwp (since v0.9.1) from replacing an HFT source with a
TrueType program on a computer with Hancom Office's fonts. Hancom Office 2024
prints an HFT source with its own HFT program, as a Type 3 font.

| Change | Before |
|--------|--------|
| An HFT source (declared HFT, or an untyped name rhwp knows as HFT) does not take the TrueType that Hancom Office installs under another family name: rhwp v0.9.1 looks up Hanyang Junggothic (한양중고딕) as HY중고딕, the name of H2GTRM.TTF (commit 2bb86f50d) | The 한양중고딕 text of the two-up document was drawn with H2GTRM |
| An installed font that the document declares as the substitute of an HFT source does not stop the supply of that source, as it does for other fonts since rhwp v0.9.1 | With Haansoft Batang (한컴바탕) installed, 한양중고딕 was not mapped to the supplied font, and the two-up document was 2.01 pt off on Windows instead of 0.88 pt |

## fontdb

Without memory mapping, fontdb 0.23 reads the whole font file from disk every
time a face's data is asked for, and usvg asks about a dozen times per glyph.
With 20-30 MB Korean fonts that made PDF export 25-35 times slower than
native rhwp. Loading a font folder had the same cost: fontdb read every file
in it whole to learn each face's names and style, and one PDF export loads
the host font folders four times (once in `font-plan`, three times in
`convert`), so a 475 MB Linux font folder meant about 2 GB of reads per PDF.

`vendor/fontdb` is fontdb 0.23.0 from crates.io (MIT, `LICENSE` kept) with four
changes in `src/lib.rs`, the first three used under WASI only:

1. `Source::File` data is read once per file and kept for the rest of the
   process.
2. `load_font_file` and `load_fonts_dir` read only the start of a font file
   (its table directories) and the `name`, `OS/2` and `post` tables, which are
   all fontdb takes a face's details from, and keep the faces found per file
   for the rest of the process. A file whose table directory lies past the
   first 16 KB is read whole as before. The faces are the same as from the
   whole file; a unit test checks this for a font, a collection, a table
   running past the end of the file and files that are not fonts.
3. `with_name_table`, new, gives the `name` table of a face without reading
   the rest of its file.
   `patches/rhwp-zzz-fontaliases.patch` has rhwp use it to learn the other
   family names of every installed font. rhwp read each font file whole for
   that and, by change 1, kept it. With 505 MB of fonts installed, the PDF of
   three sample documents takes 0.38-0.50 GB of memory where v0.7.0 took
   2.4-3.2 GB, part of it saved by keeping the engine's memory out of the Go
   heap.

4. `query` looks a family name up in an index of the faces by name instead of
   comparing it with the names of every face. usvg queries for each piece of
   text, and with 505 MB of fonts installed that took a third of the time of a
   PDF. The index is dropped when a face is added or removed.

`Cargo.toml` swaps it in with `[patch.crates-io]`, so usvg, resvg and
rhwp's vendored svg2pdf all use it. For the second change, the functions that
read a face's names and style take the three tables instead of the parsed
font. The only other edits are dropping the
dev-dependencies, which serve upstream tests that are not copied, and turning
an em dash in a doc comment into a hyphen for this repository's commit check.

It is a copy in the repository rather than a patch applied at build time
because cargo needs the `[patch]` path to exist before it resolves, so a
patch would have to fetch the crate outside cargo. The copy is about 65 KB.
To see the change, compare it with the registry copy:

```sh
diff -r ~/.cargo/registry/src/index.crates.io-*/fontdb-0.23.0/src vendor/fontdb/src
```

The changes have unit tests that run natively (the test build turns them on
for every target):

```sh
cd wasm
cargo test -p fontdb --lib
```

## rustybuzz

usvg opens the font again for every piece of text it shapes, and each time
rustybuzz 0.20 reads every subtable of every GSUB and GPOS lookup of the font
and goes through their coverage tables, to build a digest of the glyphs each
lookup covers. A text uses few of the lookups. In a native profile of a document with a
1,000-row table this took about a fifth of the time of the PDF.

`vendor/rustybuzz` is rustybuzz 0.20.1 from crates.io (MIT, `LICENSE` kept)
with one change, in `src/hb/ot_layout_common.rs` and the two files under
`src/hb/ot/layout/` that use the lookups: the subtables and the digest of a
lookup are read when a text first uses it. The shaping is the same. The
subtables are kept in a `OnceLock` as `'static`, with one `unsafe` that changes
only the lifetime, because a `OnceLock` of a borrowed type would not fit the
lifetimes the rest of rustybuzz uses. The other edits are dropping the example
and the dev-dependencies, which are not copied, and turning em dashes in two
comments into hyphens for this repository's commit check. The copy is about
1.4 MB, most of it tables. To see the change:

```sh
diff -r ~/.cargo/registry/src/index.crates.io-*/rustybuzz-0.20.1/src vendor/rustybuzz/src
```

## Font hashes

rhwp tells font programs apart by the SHA-256 of the whole file. The PDF of a
document whose fonts are not installed has several CJK fonts of 20-30 MB
hashed, about two thirds of the time of a one-page PDF in a native profile on a
CPU without SHA instructions. `patches/rhwp-zzz-hostsha.patch` and
`src/fonts.rs` have the host compute it: the module imports `sha256` from
`why_hwp`, which `hostSHA256` in `internal/engine/engine.go` provides, so
another WASI runtime needs that function too. The hashes are the same, and a font
is hashed once per run.

With this and the rustybuzz change the PDF of a one-page document takes 1.1 s
instead of 1.8 s, that of a 1,000-row table 5.3 s instead of 7.2 s and that of a
4,000-row table 20 s instead of 25 s, with the same bytes.

## Rebuilding

Needs Rust 1.93.1 or newer with the `wasm32-wasip1` target, git, perl and gzip.
The committed `engine.wasm.gz` was built with rustc 1.101.0 (4fe83d837). No C
compiler is needed for `wasm32-wasip1` any more: the only crate that compiled C
was `ring`, which came with rhwp's HTTP client and is no longer linked.

```sh
rustup target add wasm32-wasip1
wasm/build.sh
```

`build.sh` puts the rhwp source in `wasm/rhwp-src` (only the paths the build
reads, about 115 MB) and reuses it on the next run. The rhwp repository is large;
if you already have a clone, `RHWP_GIT=/path/to/rhwp wasm/build.sh` takes the
pinned commit from it with `git archive` instead of fetching.
`RHWP_SRC` puts the source somewhere else and `CARGO_TARGET_DIR` moves the
build directory. A clean build takes about 10 minutes.

gzip runs with `-n`, so the same `.wasm` always gives the same `.gz`.

To move to a newer rhwp, change `RHWP_COMMIT` in `build.sh`, delete
`wasm/rhwp-src`, and copy rhwp's `Cargo.lock` over `wasm/Cargo.lock` before
building once without `--locked`; run `cargo update` in `wasm/` for the current
crate versions. Then regenerate the crate list:

```sh
cd wasm
cargo metadata --locked --format-version 1 --filter-platform wasm32-wasip1 \
  | python3 list-crates.py > LICENSES/CRATES.md
```

## Licenses

The engine links rhwp (MIT, `LICENSES/rhwp-LICENSE`), resvg (Apache-2.0 or MIT,
`LICENSES/resvg-LICENSE-MIT`), tiny-skia (BSD-3-Clause,
`LICENSES/tiny-skia-LICENSE`) and the other crates listed with their licenses in
`LICENSES/CRATES.md`. rhwp embeds a subset of the Latin Modern Math font for
equations (GUST Font License, `LICENSES/LatinModernMath-GUST-FONT-LICENSE.txt`).
Fonts downloaded at run time keep their own licenses; rhwp's ledger records them, and Tinos, which `rhwp-zfont1.patch` adds, is under the SIL Open Font License 1.1.

This software is based in part on the work of the Independent JPEG Group.
rhwp's vendored JPEG decoder (`rhwp-zune-jpeg`) and encoder
(`rhwp-jpeg-encoder`) contain IJG-derived code; the IJG terms are in
`LICENSES/IJG-LICENSE`.
