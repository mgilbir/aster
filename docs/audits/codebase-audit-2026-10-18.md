# Codebase audit — 2026-10-18

**Scope.** The whole repository at commit `3505fa2` (main after PR #139): the public package, `cmd/`, every package under `internal/`, the docs, scripts and CI. That is about 140k lines of non-test Go, and all of it was read. Fourteen reviewers each read one slice in full, in a detached worktree of `3505fa2`, and checked behaviour against upstream (Vega 6.4.0 and Vega-Lite 6.4.3/5.8.0 in the pinned node 24.21.0, and the d3 sources). The lead read the public surface and the execution path, wrote the system map, and calibrated severities across slices. The lead also re-ran the headline claim of every Critical finding and of the most consequential High and Medium ones, independently of the reviewers; those carry **CONFIRMED-R(lead)**.

The owner's main checkout carries uncommitted work on `fix/typeconfusion-seed20742` (`internal/vegalite/scale.go`, `CHANGELOG.md`, `docs/testing.md`). Line numbers in this report are at `3505fa2`. The `scale.go` diff was reviewed separately (C41).

**Threat model and bar.** The attacker controls the spec, the data a Loader returns, the SVG given to `SVGToPNG`/`SVGToPDF`, and fonts given to `WithFont` (`docs/security.md:7`). The bars for resource findings come from the docs:
- `docs/limits.md`: each budget is "charged *before* its allocation", and "a render that would exceed a bound fails … instead of exhausting the host";
- `WithTimeout` "bounds one call from start to finish".

Behaviour that matches upstream is filed only when it is a safety issue.

**Relation to the 2026-10-11 audit.** That audit's C1–C109 were re-checked slice by slice. Almost all fixes hold. Where a fix proved too narrow, the new finding says so and cites the old ID (C76, C80, C88, C33, C64, C66, C67, C100, C96, D8, D9). These IDs (C1…) are new and independent of the old ones; old IDs are always written as "2026-10-11 Cnn".

**Labels.**
- **CONFIRMED-R(lead)**: re-run by the lead, with the numbers given.
- **CONFIRMED-R**: reproduced by the slice reviewer with a scratch test, the CLI, or a node-vs-engine comparison.
- **CONFIRMED-T**: traced through code, not run.
- **PLAUSIBLE**: suspected, not proven.

**Evidence.** Every reproducer named below lives in the reviewer's worktree `/tmp/aster-audit-1018/wt-NN`, as `zz_audit_*_test.go` files plus spec folders. The per-slice reports, with longer evidence, are in `/tmp/aster-audit-1018/findings/NN-*.md`; finding `SNN-k` there corresponds to the ID given here. None of this is in the repository.

---

## 1. Summary

**Counts:** Critical 6 · High 8 · Medium 40 · Low 84 · Info 34 (172 findings).

**One sentence:** the engine's correctness against upstream is excellent where it has been measured (byte-identical on thousands of specs, 816k d3-format calls, 2,948 vectors). The weak point is the promise that *every* allocation is charged before it happens. Several whole stages charge nothing in bytes: the Vega-Lite compiler, jsval's walkers, expression-environment state, SVG-input parsing, and CSS matching. Six small inputs take the process to an OOM kill or to gigabytes under `WithMemoryLimit`.

| ID | Sev | Area | Issue | Location | Status |
|---|---|---|---|---|---|
| C1 | Critical | jsval/expr | `AsString`/`Relate` stringify shared-reference arrays unbounded and unmetered; a small Vega spec is OOM-killed under `-memory-limit 256MiB -timeout 10s` | internal/jsval/value.go:405-445; relate.go:7-15 | CONFIRMED-R(lead) |
| C2 | Critical | raster (SVG input) | CSS class-token fan-out builds a k×rules candidate list before any bound; a 1.2 MB SVG at 64 MiB/2 s ran 1m45s and peaked at 1.16 GB | internal/raster/css.go:643-660 | CONFIRMED-R(lead) |
| C3 | Critical | vegalite | A `format.parse` key of k dotted pieces compiles to a quadratic access expression allocated in one step; an 8 KB spec makes 56 MB of Vega and 377 MB allocated under `WithMemoryLimit(256 MiB)` | internal/vegalite/fieldpath.go:183-200 | CONFIRMED-R(lead) |
| C4 | Critical | vega/expr | Every `geoShape()`/`pathShape()` call is kept in `runView.shapes` uncharged; a 1.2 KB spec succeeds at 900 MB RSS under `-memory-limit 64MiB` | internal/vega/env_geo.go:107-156 | CONFIRMED-R(lead) |
| C5 | Critical | vega/expr | `modify()` change sets (a map of N tuples per call) are kept uncharged until postrun; 4,000 rows reach 2 GiB under 64 MiB limits | internal/vega/env_data.go:72-196 | CONFIRMED-R |
| C6 | Critical | vegalite | `jsReplaceAll` expands `` $` `` with no charge and no poll; a 12 KB labelExpr compiles to 6 MB with 2,061 work steps, and the deadline is overrun by seconds at larger sizes | internal/vegalite/dyn.go:890-931 | CONFIRMED-R(lead) |
| C7 | High | svg | The SVG size cap is checked only before each item; one text item with line breaks returns a 46 MB SVG under a 16 MiB cap, with err=nil and a 210 MiB heap | internal/svg/render.go:182-191; textimg.go:46-60 | CONFIRMED-R(lead) |
| C8 | High | raster (SVG input) | The parsed SVG tree is not charged, and text character runs are not counted as elements: ~29× the input (60 MiB → 1.7 GB under 64 MiB) | internal/raster/dom.go:589-626,802-815 | CONFIRMED-R |
| C9 | High | vegalite | Three optimizer/parse passes hold O(n²) memory with no charge; 186–262 KB specs reach 1.4–1.9 GB under 256 MiB, and at the transform cap the process is OOM-killed | internal/vegalite/optimize.go:272-302,189-218; dataparse.go:426 | CONFIRMED-R |
| C10 | High | vegalite | Selections × views is unbounded: every top-level selection is copied into every unit; a ~37 KB spec with 400 views was OOM-killed | internal/vegalite/normalize.go:476-523,1346-1392 | CONFIRMED-R |
| C11 | High | vegalite | `prefixGenerator` joins every prefix of a dotted field (quadratic bytes, linear charge); a 64 KB `as` allocates 1.56 GB | internal/vegalite/fieldpath.go:275-295 | CONFIRMED-R |
| C12 | High | raster (SVG input) | "Selector-matching steps" do not bound CSS time: one step scans unbounded attributes, and ctx is polled every 256 elements (8.6 s at a 200 ms timeout) | internal/raster/css.go:444-514,623-701 | CONFIRMED-R |
| C13 | High | jsval | `jsval.Equal` is exponential on shared-reference values and never polls (depth 5 ≈ 100 s) | internal/jsval/value.go:464-513 | CONFIRMED-R (unit); spec reach PLAUSIBLE |
| C14 | High | test gates | `ok|differ` expectation alternatives are platform-blind, so 10 cases (wordcloud's only oracle check among them) can never fail | expect_test.go:96-105; testdata/oracle-expect.txt:4-8 | CONFIRMED-R; CONFIRMED-T(lead) |
| C15 | Medium | public API | A Loader panic during an image fetch for PNG/PDF kills the process; the fetch goroutine has no recover | internal/imageref/imageref.go:204-222 | CONFIRMED-R; CONFIRMED-T(lead) |
| C16 | Medium | public API | A nil `*FileLoader` inside a `FallbackLoader` passes `New`, then nil-derefs data loads, crashes image loads, and wedges `Close` (2026-10-11 C76 too narrow) | aster.go:153-157; internal/loader/loader.go:248-250 | CONFIRMED-R |
| C17 | Medium | public API | If the Loader's `Close` panics, `Converter.Close` panics and every later `Close` blocks forever | calls.go:75-88,117-124 | CONFIRMED-R |
| C18 | Medium | loader/SSRF | With a caller `DialContext`, the private-address check runs after connect, and a failed dial's error names the address: a port oracle (2026-10-11 C88 too narrow) | internal/loader/http.go:435-449 | CONFIRMED-R |
| C19 | Medium | images | 8 parallel image fetches each snapshot the remaining allowance, so a call reads several times its loaded-bytes bound (2026-10-11 C80 too narrow) | images.go:209-257; imageref.go:173 | CONFIRMED-R |
| C20 | Medium | images/raster | A progressive JPEG decodes at ~15 B/px but is charged 3 B/px (192 KiB file → 240 MiB) | internal/imageref/imageref.go:143-166; internal/raster/image.go:131-143 | CONFIRMED-R |
| C21 | Medium | vega | Crossfilter/resolvefilter, facet grouping and nest/stratify loops never charge work or poll (4.6 s with no poll) | internal/vega/ops_crossfilter.go:31-88; ops_facet.go:112-163; ops_hier.go:18-32 | CONFIRMED-R |
| C22 | Medium | raster (SVG input) | SVG parsing never polls the deadline (40 MiB: 1.9 s at a 100 ms timeout) | internal/raster/dom.go:556-861 | CONFIRMED-R |
| C23 | Medium | raster | Text layout keeps ~350 B per character outside every budget (3 MiB input → 368 MiB) | internal/raster/text.go:61-318 | CONFIRMED-R |
| C24 | Medium | svg | Child marks are insertion-sorted by zindex (quadratic), and the writer never polls for marks without items (err=nil 3 s past the deadline) | internal/svg/render.go:186-236 | CONFIRMED-R |
| C25 | Medium | scale | Ordinal/band lookup of array/object domain values is linear, so N values cost O(N²) and are metered as N | internal/scale/ordinal.go:57-112 | CONFIRMED-R |
| C26 | Medium | vegalite | Sibling time-unit merging is quadratic in time, and the timeUnit chain has poll gaps up to ~1 s | internal/vegalite/optimize.go:290-296,405-429 | CONFIRMED-R |
| C27 | Medium | raster/text | The PNG shaper's face cache keeps every system face it has seen, defeating the 64-face bound | internal/raster/font.go:77-81,212-221 | CONFIRMED-R |
| C28 | Medium | loader | Each `HTTPLoader` clones the caller's transport and never closes it: idle connections pile up per loader | internal/loader/http.go:308-382 | CONFIRMED-R |
| C29 | Medium | transforms | `distinct` leaves the tuple-store memo set, so a later `argmax` returns another field's extent (the *minimum*) | internal/transforms/measure.go:420,490 | CONFIRMED-R(lead) |
| C30 | Medium | PDF | A `mix-blend-mode` element is composited at the alpha left by the previous sibling (opaque red drawn at 20%) | internal/svgpdf/render.go:413-430; colourgroup.go:162-167 | CONFIRMED-R |
| C31 | Medium | fonts/PNG | PNG rounds the weight to a multiple of 100 before matching, so it draws a different face from layout and PDF | internal/raster/font.go:182-193 | CONFIRMED-R |
| C32 | Medium | vega | `gradient()` on scales without ticks uses only the domain's ends (threshold, bin-ordinal lose interior stops) | internal/vega/gradient.go:52 | CONFIRMED-R |
| C33 | Medium | vega | `modify()` is not id-based: removing a tuple removes every equal row, and an insert of a present tuple duplicates it | internal/vega/env_data.go:111-181 | CONFIRMED-R |
| C34 | Medium | format | `config.locale.number` members are read as strict arrays: `"grouping":"3"` formats 1234567.891 as `$.89` | internal/format/numlocale.go:169-183 | CONFIRMED-R |
| C35 | Medium | transforms | Glue applies definition defaults upstream never applies (wordcloud `fontSizeRange`, sample `size` 1000) | internal/vega/ops_wordcloud.go:54-56; ops_transform.go:361 | CONFIRMED-R |
| C36 | Medium | transforms | Sort ties in `stack` and the hierarchy layouts are not broken by tuple id | internal/transforms/stack.go:174; internal/vega/ops_hier.go:50-55 | CONFIRMED-R |
| C37 | Medium | transforms | Hierarchy `sum` adds children forward where d3 adds them in reverse (last-bit layout differences) | internal/transforms/hierarchy/node.go:178-186 | CONFIRMED-R |
| C38 | Medium | expr | `split(str, regexp, limit)` counts skipped empty matches against the limit (wrong pieces) | internal/expr/fn_regexp.go:295-323 | CONFIRMED-R |
| C39 | Medium | loader/jsval | A UTF-8 BOM makes loaded JSON a syntax error and corrupts the first CSV header; upstream's HTTP path strips it | internal/jsval/json.go:268 (no strip anywhere) | CONFIRMED-T |
| C40 | Medium | vegalite | The scale type is read as its text where upstream compares strictly: `"type":["log"]` silently draws a log scale | internal/vegalite/scale.go:229-244; model.go:328-363 | CONFIRMED-R |
| C41 | Medium | vegalite | The owner's uncommitted seed-20742 diff fixes its mutants, not the class (10/10 probes still diverge) | working tree internal/vegalite/scale.go | CONFIRMED-R |
| C42 | Medium | PDF | Text stroke is silently dropped in PDF (upstream strokes text) | internal/svgpdf/text.go:194-196,242-245 | CONFIRMED-R |
| C43 | Medium | PDF | In the default embed mode, text in any CFF/OTF font is neither searchable nor selectable | internal/svgpdf/fonts.go:121-126; text.go:262-267 | CONFIRMED-R |
| C44 | Medium | PDF/limits | `VegaToPDF` refuses charts SVG/PNG render (fixed 64 MiB input bound), and `WithMemoryLimit` cannot raise it | aster.go:872; internal/svgpdf/limits.go:54-61 | CONFIRMED-R |
| C45 | Medium | fonts | System fonts are indexed under one family name per face ("Calibri Light", "Microsoft JhengHei" not found) | internal/text/system.go:203-264 | CONFIRMED-R |
| C46 | Medium | raster | A sub-pixel stroke painted with a gradient is drawn 1/width too heavy (alpha 255 vs 51) | internal/raster/render.go:1371-1383 | CONFIRMED-R |
| C47 | Medium | vegalite | The compiler's dependency tokenizer rejects identifiers Vega accepts (Nl, Pc, ZWJ); a second lexer that drifted | internal/vegalite/exprdeps.go:104-107,189 | CONFIRMED-R |
| C48 | Medium | vega | The Vega parser accepts specs upstream rejects (DOM-event handlers never parsed; `.forEach` sites lenient) | internal/vega/parse_view.go:341-366; parse_data.go:256-261; parse_mark.go:203,282 | CONFIRMED-R |
| C49 | Medium | CLI | Positional arguments are silently ignored: `aster svg chart.vl.json -o out.svg` reads stdin and drops `-o` | cmd/aster/main.go:82-91,593-598 | CONFIRMED-R |
| C50 | Medium | test gates | "Both fail" counts as agreement even when the engine's error is a recovered panic, so the nightly search cannot find compiler panics | vltypeconfusion_oracle_test.go:150; compare_test.go:207; sweep_test.go:202,236 | CONFIRMED-R |
| C51 | Medium | test gates | resvg reference gates pass vacuously when resvg-napi fails to load, and the error is cached as resvg's answer (2026-10-11 C67 too narrow) | testdata/oracle-node/oracle.mjs:232-259; internal/raster/ref_test.go:28-30 | CONFIRMED-R |
| C52 | Medium | test gates | svgdiff's 0.5 tolerance applies to bbox-unit gradient coordinates and rotate angles (x2 at 60% compares "equal") | internal/svgdiff/svgdiff.go:230-235 | CONFIRMED-R |
| C53 | Medium | test gates | The full memory matrix accepts any outcome at 2× the budget, not ErrLimit | memcheck_test.go:535-541,650-655 | CONFIRMED-R |
| C54 | Medium | test gates | The type-confusion mutation vocabulary cannot produce the remaining divergence classes, so "nightly clean" overstates parity | vltypeconfusion_oracle_test.go:35-39 | CONFIRMED-T |
| C55 | Low | public API | Nil options (`New(nil)`, `VegaLiteToSVG(spec, nil)`) and a zero `Converter{}` panic outside any recover | aster.go:129-131,300-319; calls.go:207 | CONFIRMED-R |
| C56 | Low | public API | An invalid `WithScale`/`WithPDFText` is rejected only after the whole render, Loader traffic included | aster.go:661-663,855-865 | CONFIRMED-R |
| C57 | Low | public API | `WithFontPalette("Typo", 0)` is accepted silently, where the other family options fail `New` | options.go:252-256; aster.go:562-564 | CONFIRMED-R |
| C58 | Low | errors | A `*budget.Stop` recovered by `recoverInto` skips `stageErr`, so the message lacks the stage and "timed out after" | aster.go:213-221 | PLAUSIBLE |
| C59 | Low | CLI | A non-JSON or empty input gets the useless hint "pass -from vega or -from vega-lite" | cmd/aster/main.go:293-296,633-635 | CONFIRMED-R |
| C60 | Low | docs | CONTRIBUTING's oracle command fails on a clean clone (missing fetch-corpora/record-vectors; D9 too narrow) | CONTRIBUTING.md:13-17; docs/testing.md:7-11 | CONFIRMED-T |
| C61 | Low | docs | testing.md counts drifted again: 29→31 fuzz targets, 113→119 cycles (D8 regressed) | docs/testing.md:97,99 | CONFIRMED-R |
| C62 | Low | docs | loading-data.md's `BaseURL …@3.2.1/data/` 404s on Vega-Lite's `data/…` URLs | docs/loading-data.md:12 | CONFIRMED-R |
| C63 | Low | CI | `scripts/fuzz.sh` counts a seed-corpus failure as a pass when its message mentions a deadline | scripts/fuzz.sh:47-52 | CONFIRMED-R |
| C64 | Low | CI | benchgate checks only top-level benchmark names, so a renamed sub-benchmark or alternative leaves the gate silently | scripts/benchgate.sh:189 | CONFIRMED-T |
| C65 | Low | doc tests | TestDocsLinks skips root/`.github` path spans, and its slugs differ from GitHub's (`_`, `-1`) | docs_links_test.go:23-26,151-156 | CONFIRMED-R |
| C66 | Low | CI | TestFixedLimitsDocMatchesCode is skipped under `-short`, which is all PR CI runs | limits_fixed_doc_test.go:26-28; .github/workflows/ci.yml:58 | CONFIRMED-T |
| C67 | Low | oracle/DX | The pinned node 24 is not enforced (oracle runs silently under v26), and the vector fingerprint omits the node version | internal/oracle/oracle.go:330-374; scripts/record-upstream-vectors.sh:122-200 | CONFIRMED-R |
| C68 | Low | CLI/docs | cli.md's `-font Inter=…` example changes nothing for a typical spec, and the CLI has no default-family flag | docs/cli.md:18,45; cmd/aster/main.go:252-263 | CONFIRMED-R |
| C69 | Low | CLI | `aster compile` HTML-escapes `<`, `>`, `&` as `<`…, unlike the library and upstream | cmd/aster/main.go:584-590 | CONFIRMED-R |
| C70 | Low | CLI/loader | A FileLoader miss names neither its root nor the other loaders' errors | cmd/aster/main.go:331; internal/loader | CONFIRMED-R |
| C71 | Low | test gates | An expectation entry whose case no longer exists is never reported | expect_test.go:62,96 | CONFIRMED-R |
| C72 | Low | test gates | Replay floors leave ~50% slack; raster TestCorpus and the VL warnings test have no floor | internal/scale/upstream_test.go:531; internal/raster/corpus_test.go | CONFIRMED-R |
| C73 | Low | test gates | The differential fuzzer does not fail on `panic-vegalite` | fuzz_test.go:161,213-218 | CONFIRMED-T |
| C74 | Low | test gates | The corpus comparison skips the compiled-Vega check when the engine fails to compile | compare_test.go:231-238 | CONFIRMED-T |
| C75 | Low | test gates | `go test` serves a cached pass for TestRecursionsAreBounded after recursion.allow is edited | recursion_audit_test.go:18 | CONFIRMED-R |
| C76 | Low | test gates | known-divergences lines under a mistyped package/arch are never checked | internal/upstream/upstream.go:265-273 | CONFIRMED-T |
| C77 | Low | oracle | The oracle cache key omits dataset-urls.json and the data roots | internal/oracle/oracle.go:134-150 | CONFIRMED-T |
| C78 | Low | test gates | `go test -short` silently skips every upstream-parity gate, and nothing says so | Makefile:11; internal/upstream/upstream.go:216-236 | CONFIRMED-R |
| C79 | Low | vegalite | Selection `views` matching reads the unit path as text: an unnamed unit matches "undefined", and numbers match | internal/vegalite/normalize.go:482,498,506 | CONFIRMED-R |
| C80 | Low | vegalite | Event selectors: an inherited-key mark type ("constructor"), and Go `TrimSpace` vs JS `trim` | internal/vegalite/eventselector.go:46,199 | CONFIRMED-R |
| C81 | Low | vegalite | A legacy selection named after an Object.prototype member compiles where upstream throws | internal/vegalite/normalize.go:408-419 | CONFIRMED-R |
| C82 | Low | vegalite 5.8 | `mergeNamed` returns `a` on a null second config's signals; vega-util 1.17 throws | internal/vegalite/config.go:261-268 | CONFIRMED-R |
| C83 | Low | vegalite 5.8 | 5.8 output uses 6.x's `stringValue` (escapes every U+2028/9; 1.17 only the first) | internal/jsval/stringvalue.go:36-37 | CONFIRMED-R |
| C84 | Low | vegalite | A timer selection whose source data is missing compiles silently | internal/vegalite/selection.go:784-803 | PLAUSIBLE |
| C85 | Low | vegalite | `normalizeStack` is passed to `formatCustomType`; upstream does not pass it | internal/vegalite/format.go:29 | CONFIRMED-R |
| C86 | Low | vegalite | Array titles joined with `AsString` print `null` where JS `join` prints "" (`mergeTitle`, facet headers) | internal/vegalite/common.go:262; header.go:122-126 | CONFIRMED-R |
| C87 | Low | vegalite | `MergeAggregates` keys on the full group-by text, not upstream's 32-bit `hash()` for 250+ chars | internal/vegalite/optimize.go:379 | CONFIRMED-R |
| C88 | Low | vegalite | Layered independent axes count orients in a Go map (missing = 0, not NaN), giving `orient: ""` | internal/vegalite/axis.go:118,155-162 | CONFIRMED-R |
| C89 | Low | vegalite | An undefined channel is spelled `""` where upstream reads the key `"undefined"` | internal/vegalite/markencode.go:153,168; common.go:121-143 | CONFIRMED-R |
| C90 | Low | vegalite/scale | Go `strings.ToLower` vs JS `toLowerCase` (`"quantİtative"` compiles; `color("Whİte")` parses) | internal/vegalite/defs.go:17,489; internal/scale/color/jsutil.go:12; schemes.go:73,87; vegainterp.go:31 | CONFIRMED-R |
| C91 | Low | vegalite | `config.fieldTitle` and the shape channel's discretizing check read text where upstream is strict | internal/vegalite/channeldef.go:329,756 | CONFIRMED-R |
| C92 | Low | vega | Internal handles (`$ref`, `$shape`) can be spelled by a spec and its data | internal/vega/parse_mark.go:112-120; env_geo.go:159-174 | CONFIRMED-R |
| C93 | Low | vega | An encoder `range` reference interpolates strings numerically (`NaN` vs `redNaN`) | internal/vega/parse_encode.go:721-739 | CONFIRMED-R |
| C94 | Low | vega/guides | `bandPosition: 0` places `tickExtra` at the first band; upstream tests truthiness | internal/vega/parse_encode.go:408 | CONFIRMED-R |
| C95 | Low | scene | The test-only `{"$num": …}` encoding is honoured for live values (`width="Infinity"`) | internal/scene/json.go:169-188; props.go:480-487 | CONFIRMED-R |
| C96 | Low | svg | A text mark whose `x`/`y` is an array or object is translated as a number; upstream concatenates | internal/svg/textimg.go:30 | CONFIRMED-R |
| C97 | Low | guides | Axis explicit `values` with `tickCount` ≤ 0 bypasses the 100k guide-tick refusal | internal/vega/guides/ticks.go:69-70 | CONFIRMED-R |
| C98 | Low | expr | The string literal `'then'` parses as a signal reference (2026-10-11 C96 follow-up too broad) | internal/expr/parse.go:861 | CONFIRMED-R |
| C99 | Low | expr/jsval | Number parsing outside JSON still misreads >800-digit literals (9284cc2 too narrow) | internal/jsval/number.go:178; internal/expr/parse.go:433; fn_string.go:168,216 | CONFIRMED-R |
| C100 | Low | expr | `clamp(v, lo, hi)` evaluates its arguments in the wrong order | internal/expr/functions.go:254 | CONFIRMED-T |
| C101 | Low | expr | `clampRange`/`flush`/`bandspace`/uniform distributions coerce before comparing | internal/expr/fn_seq.go:280-321; fn_env.go:169-179; fn_stats.go:237-257 | CONFIRMED-R |
| C102 | Low | expr | `internKey` keys by kind+String(): distinct objects collapse, and a Date and its number stay apart | internal/expr/fn_selection.go:426-431 | CONFIRMED-T |
| C103 | Low | jsval | `AsString` silently writes "" past MaxValueDepth; expr raises ErrLimit for the same value | internal/jsval/value.go:407-410 | CONFIRMED-T |
| C104 | Low | expr | `parseInt` with a non-power-of-two radix rounds exactly; V8 does not | internal/expr/fn_string.go:219-229 | CONFIRMED-R |
| C105 | Low | expr | The tokenizer accepts astral identifier characters upstream rejects | internal/expr/parse.go:182-195 | CONFIRMED-R |
| C106 | Low | expr | `timeSequence` builds up to 4 M dates before charging | internal/expr/fn_time.go:309-319 | CONFIRMED-T |
| C107 | Low | PNG | `WithQuantizePNG` charges a fixed ~15.7 MiB, which fails small-limit renders | internal/pngopt/quantize.go:138-141 | CONFIRMED-R |
| C108 | Low | raster | Bicubic pattern sampling converts out-of-range floats to uint8, so output differs on amd64 vs arm64 | internal/raster/pattern.go:272-287 | CONFIRMED-R |
| C109 | Low | raster | A `currentColor` gradient is cached per gradient, so the first user's colour sticks | internal/raster/render.go:1663-1735 | CONFIRMED-R |
| C110 | Low | raster | Clip masks inside one element stay charged until it ends (spurious ErrLimit with many markers) | internal/raster/render.go:531-537,860-870 | CONFIRMED-R |
| C111 | Low | raster | A `<use>` cycle fails the render with a vague ErrLimit; resvg skips the element | internal/raster/render.go:539-541,752-766; bbox.go:167-169 | CONFIRMED-R |
| C112 | Low | fonts | A generic family mid-list (`sans-serif, 'Liberation Serif'`) is skipped | internal/text/fontset.go:209-221 | CONFIRMED-R |
| C113 | Low | fonts | FontData's program cache pins evicted system faces (393 vs bound 64) | internal/text/text.go:626-643 | CONFIRMED-R |
| C114 | Low | PDF | CIDSet omits composite components the subset embeds | internal/svgpdf/fonts.go:303-309 | CONFIRMED-T |
| C115 | Low | PDF | Group `opacity` on SVG input is applied per leaf, not once | internal/svgpdf/render.go:562-565 | CONFIRMED-T |
| C116 | Low | PDF | A malformed kept glyph fails the whole PDF instead of falling back | internal/svgpdf/fonts.go:287-290 | PLAUSIBLE |
| C117 | Low | docs | fonts.md/limits.md overstate "never overflows", the 3 MiB width cache and the 64-face bound | docs/fonts.md:3; docs/limits.md:215-217 | CONFIRMED-T |
| C118 | Low | format | A time locale without `dateTime`/`date`/`time` fails the render; Vega renders it | internal/format/timelocale.go:168-198 | CONFIRMED-R |
| C119 | Low | format | Times are not TimeClipped at format/floor entry points (`utcFormat(-0.5)` in 1969) | internal/format/vegaformat.go:450,466; units.go:494-498; interval.go:95-99 | CONFIRMED-R |
| C120 | Low | format | `%j %U %W %V`/dayofyear/week use civil day counts; d3 uses minute-truncated counts | internal/format/timeformat.go:205-299; units.go:234-421 | CONFIRMED-R |
| C121 | Low | format | `String(date)` in a non-UTC zone prints an abbreviation (`EST`), not V8's long name | internal/format/datetostring.go:48-51 | CONFIRMED-R |
| C122 | Low | geo | Circle clipping treats a NaN determinant as an intersection (`== 0` vs `!x`) | internal/geo/clipcircle.go:83 | CONFIRMED-R |
| C123 | Low | format | `ParseDate` treats U+0085 as space and does not stop at NUL (2026-10-11 C100 too narrow) | internal/format/datestring.go:273,346-361 | CONFIRMED-R |
| C124 | Low | format/guides | A time-format label is built in full before it is charged (64× the specifier) | internal/format/timeformat.go:28-31,145; guides/scalehelpers.go:62-66 | CONFIRMED-R |
| C125 | Low | transforms | `nest` leaves ignore a `values` field d3 treats as children | internal/transforms/hierarchy/build.go:66-71 | CONFIRMED-R |
| C126 | Low | transforms | Pivot `count` counts NaN values, and a negative `limit` is ignored | internal/transforms/pivot.go:70,85-93 | CONFIRMED-R |
| C127 | Low | transforms | Impute `median` drops `""`; d3 counts it as 0 | internal/transforms/impute.go:43-46 | CONFIRMED-R |
| C128 | Low | transforms | `exponential`: strings coerced (upstream concatenates), and a later falsy param doesn't reset | internal/transforms/measure.go:181,299 | CONFIRMED-R |
| C129 | Low | transforms | Pie `sort` over 64+ tuples with a missing value doesn't follow V8's sort | internal/transforms/pie.go:88-99 | CONFIRMED-R |
| C130 | Low | transforms | Aggregate with mismatched `fields`/`ops` lengths is silently accepted | internal/vega/ops_transform.go:581-610 | CONFIRMED-R |
| C131 | Low | transforms | Three upstream warnings are never reported (regression skip, log extent, inferUnits) | internal/transforms/regression.go:72,87; timeunit.go:60 | CONFIRMED-R |
| C132 | Low | transforms | Bin refuses `base` ≤ 1 or Infinity, which upstream bins with | internal/transforms/bin.go:69-74 | CONFIRMED-R |
| C133 | Low | transforms | Force (non-finite node) and wordcloud (spiral cap) silently skip instead of returning ErrLimit | internal/transforms/force/quadtree.go:58,238-249; wordcloud/layout.go:183 | CONFIRMED-R/T |
| C134 | Low | transforms | Density/KDE under-reserve rows for a reversed extent (244 made vs 41 reserved; 2026-10-11 C64 too narrow) | internal/transforms/density.go:151-162 | CONFIRMED-R |
| C135 | Low | transforms | Object.prototype names as data values diverge from upstream's plain-object maps | internal/transforms/countpattern.go:104-118; pivot.go:43-50; impute.go:96-130 | CONFIRMED-R |
| C136 | Low | transforms | Lookup with `values: []` fails; upstream treats it as given | internal/transforms/lookup.go:82 | CONFIRMED-R |
| C137 | Low | jsmath/docs | jsmath's "x86-64 differs rarely" is wrong (17/18 functions, 0.02–0.75%), and `-live` fails on every x86-64 host | internal/jsmath/jsmath.go:19-25; vectors_test.go:26 | CONFIRMED-R |
| C138 | Low | scale | Scale `interpolate` accepts 15 of d3's names (`number-array` etc. fail the call); the doc lists a nonexistent `value` | internal/scale/vegainterp.go:30-74 | CONFIRMED-T |
| C139 | Info | textcut/docs | `textcut.Cut` "at most n bytes" returns n+3 | internal/textcut/textcut.go:22-29 | CONFIRMED-T |
| C140 | Info | dead code | `quantizePNG`/`quantizeOrRecodePNG` in pngopt.go are test-only | pngopt.go:6-10 | CONFIRMED-T |
| C141 | Info | loader | `FileLoader.Close` on an unused loader opens its base directory | internal/loader/loader.go:196-207 | CONFIRMED-T |
| C142 | Info | docs | Error lists omit `WithPixelWorkLimit(0)`/`WithProjection`; "data: goes through the Loader" means Sanitize only | docs/api.md:67; docs/errors.md; images.go:201-207 | CONFIRMED-T |
| C143 | Info | CLI | No `aster version`; `-version` means the VL compiler | cmd/aster/main.go:103-145 | CONFIRMED-R |
| C144 | Info | CLI | `compile -timezone` is accepted and changes nothing | cmd/aster/main.go:148,550 | CONFIRMED-R |
| C145 | Info | CLI/docs | Flag-package errors lack the documented `aster:` prefix | docs/cli.md:67; cmd/aster/main.go:149-156 | CONFIRMED-R |
| C146 | Info | CHANGELOG | v0.2.0 announces an `ErrPrivateAddress` that is not exported | CHANGELOG.md:26 | CONFIRMED-T |
| C147 | Info | DX | Onboarding nits: `aster` binary not git-ignored, vendor-datasets MkdirAll first, "works offline" | .gitignore; cmd/vendor-datasets/main.go:35,86-88 | CONFIRMED-T |
| C148 | Info | docs/tools | Stale fmacheck comment (`filter*.go`), enginebench's hard-coded dataset URLs | scripts/fmacheck.sh:11-12,79; internal/cmd/enginebench/main.go:261 | CONFIRMED-T |
| C149 | Info | dead code | `cp.deeper()` result discarded in `mapLayer` | internal/vegalite/normalize.go:880 | CONFIRMED-T |
| C150 | Info | vegalite | Projection fit source dedupe is quadratic (as upstream) | internal/vegalite/projection.go:194-205 | CONFIRMED-R |
| C151 | Info | vega | The log-domain warning stringifies the whole domain before cutting | internal/vega/ops_scale.go:388 | CONFIRMED-T |
| C152 | Info | svg | `uriAllowed` folds Unicode (Kelvin sign), so it rejects more than upstream (safe direction) | internal/svg/sanitize.go:113 | CONFIRMED-R |
| C153 | Info | test gates | `TestNoRawMarkup` matches only bare-identifier `lit(x)` | internal/svg/structure_test.go:193-226 | CONFIRMED-T |
| C154 | Info | jsval | Integer-like keys keep document order in ParseJSON/AppendJSON | internal/jsval/json.go:705-709,864-890 | CONFIRMED-T |
| C155 | Info | jsval | Lone surrogates: U+FFFD in JSON, WTF-8 in expr; AppendJSON writes WTF-8 raw | internal/jsval/json.go:608-622 | CONFIRMED-T |
| C156 | Info | expr | Arrays, strings and colours have no inherited members on read | internal/expr/compile.go:807-833 | CONFIRMED-T |
| C157 | Info | raster/docs | The raster package doc says unimplemented filter primitives draw transparent black | internal/raster/raster.go:7,20-23 | CONFIRMED-T |
| C158 | Info | PNG | `RecodeImage` re-encodes an opaque image to identical bytes | internal/pngopt/recode.go:108-116 | CONFIRMED-T |
| C159 | Info | PDF | The header says 1.4, but ActualText is PDF 1.5 | internal/svgpdf/pdfdoc.go:133-136,203 | CONFIRMED-T |
| C160 | Info | fonts | An instance's CSS weight is the requested axis value, not the clamped one | internal/text/face.go:206-208 | CONFIRMED-T |
| C161 | Info | format | UTC isoweek for years 0–99 does not follow vega-time's mapping | internal/format/units.go:252-257 | CONFIRMED-R |
| C162 | Info | format | Fractional `grouping` sizes are truncated | internal/format/numlocale.go:127 | CONFIRMED-R |
| C163 | Info | geo | `Projection.Copy` skips falsy params (misread upstream); no caller | internal/geo/projection.go:609-615 | CONFIRMED-T |
| C164 | Info | docs | The graticule's 4,194,304-point refusal is missing from limits.md | internal/geo/graticule.go:16,116 | CONFIRMED-T |
| C165 | Info | geo | TopoJSON edge shapes (`line()` padding, non-object collection members) diverge | internal/geo/topojson.go:255-267,433-435 | CONFIRMED-T |
| C166 | Info | format | >4,096 `%c`/`%x`/`%X` expansions silently drop the rest | internal/format/timeformat.go:85 | CONFIRMED-T |
| C167 | Info | transforms | Small parameter-coercion differences (bin `interval`, label `offset`, treemap `ratio`, pie NaN start) | internal/vega/ops_transform.go:472,493; ops_label.go:56 | CONFIRMED-T |
| C168 | Info | scale/docs | scale's doc says transcendentals come from Go's math | internal/scale/doc.go:36-37 | CONFIRMED-T |
| C169 | Info | scale | Second copies of jsmath/jsval functions in scale (two in doc.go); `jsCompare` orders UTF-8 | internal/scale/doc.go:78-126; discretizing.go:577 | CONFIRMED-T |
| C170 | Info | dead code | ~400 lines of scale with no production caller (Radial, Zoom, Basis, d3 TickFormat) | internal/scale/radial.go; tickformat.go; interpolate.go | CONFIRMED-T |
| C171 | Info | docs | jssort names V8 11.3/Node 20; the oracle pins node 24 | internal/jssort/jssort.go:9 | CONFIRMED-T |
| C172 | Info | comments | `renderSVG` says SignalWrites are "set only by the tests' signal sweep"; public `WithSignal` sets them | aster.go:369-370 | CONFIRMED-T(lead) |

---

## 2. System map

### Layers

`docs/architecture.md`'s layer list is test-checked (`TestPackageLayers`) and accurate:

```
jsval → vegalite → vega (+guides, layout) → scene → svg → raster | svgpdf
```

Supporting packages: expr, transforms, scale, format and geo underneath; budget, bcache and loader at the foundation. Every output is produced **from the SVG string**: PNG and PDF re-parse what `svg.Render` wrote. No JS, WASM or CGO.

### The real execution path of one call

All quotes are at `3505fa2`.

1. **Entry (`calls.go:268-289`).** `call(c, rc, f)` → `c.enter()` (lifecycle count) → `opContext(rc.ctx)`. The per-call context is built in this order:
   - the caller's ctx, cancelled by `c.base`;
   - `WithTimeoutCause(…, errTimeout)`;
   - a `budget.Ledger`;
   - a text-shaping budget;
   - a `callReport`, which holds the error handler;
   - a `callImages` table (`calls.go:203-226`).

   `withRender` installs the handler and marshals `WithSignal` values to JSON. After `f` returns, `if err == nil && ctx.Err() != nil` discards late output (`calls.go:282`).
2. **Spec intake.**
   - `checkSpecSize` refuses a spec larger than `n/16` with `WithMemoryLimit` (`aster.go:503-512`).
   - `jsval.ParseJSONContext(ctx, spec, MaxParseBytes)` follows.
   - Vega-Lite goes through `compileVegaLite` → `vegalite.Compile(ctx…)`. The compiler charges **work steps** (`cc.work`, which polls ctx) and counts views, but charges **no bytes** to the ledger. This is the root of C3, C6, C9, C10 and C11.
3. **Vega runtime (`internal/vega/view.go:282-352`).**
   - `mergeConfigWork` → `parseView(spec, scope)` → `scope.toRuntime()` → `newView` → `v.build(flow)` → `v.run()` (rank-ordered pulse propagation, mirroring vega-dataflow).
   - Then, for each `WithSignal`, `v.g.update(n, value)` and another full `v.run()`. Signal writes are applied *after* a complete first run at default values, as `view.signal()` on a running view does.
   - Panics are recovered into typed errors (`parseError`, `opError`, `budget.Stop`, other → "internal error").
   - Expressions compile to Go closures over a whitelisted function table (`internal/expr`). Their strings and arrays are charged to a per-call string budget. Values that reach `jsval`'s own walkers (`AsString`, `Equal`, `Relate`) are not (C1, C13).
4. **SVG write (`aster.go:401-497`).**
   - `svg.Render(ctx, scene, so)`, with hooks:
     - `so.Href` runs `SanitizeURL` → `Loader.Sanitize` (once per URL) → `SanitizeURL` again;
     - `so.Image` runs `callImages.resolve` → `Sanitize`, and fetches only when a size is needed.
   - `MaxBytes` (`n/4`, or 128 MiB) is checked in `tick()` before each item of a non-nested mark only (C7).
   - Escaping goes through one writer (`appendEscaped`), and the structure tests can fail. This holds (reviewer 08 planted a bug and 830 checks failed).
5. **PNG (`aster.go:652-746`).** `raster.RenderPNG(svgString)`:
   - parses the SVG into a DOM (uncharged; C8, C22) and applies CSS (C2, C12);
   - renders with canvas, path-point, filter and pixel-work budgets;
   - fetches images through `imageref.Fetch`, which runs 8 goroutines, the only goroutines the engine starts (C15, C19);
   - then `pngopt` (recode/quantize).
6. **PDF (`aster.go:841-890`).** `svgpdf.ConvertWithUsage(svg, measurer, Limits{MaxImagePixels, MaxPixelOps})`. The other svgpdf bounds are fixed constants (C44). Output goes through pdf0, with fonts subset by `fontsubset`.
7. **Errors.** Upstream-logged problems go through `callReport`. With no `WithErrorHandler`, a `*LoadError` or an expression error fails the call; warnings are cut to 1 KiB and dropped. A limit is always fatal. Panics are recovered by `recoverInto` on the calling goroutine only (C15).
8. **Lifecycle (`calls.go:34-173`).**
   - `Close` cancels `c.base`, waits for in-flight calls, then closes the Loader if it is an `io.Closer`.
   - Re-entrancy from a callback is detected by goroutine id (`goid()` parses `runtime.Stack`).
   - `idle` is closed after `closeLoader` with no `defer` (C17).

### Key invariants: where enforced vs. assumed

| Invariant (as documented) | Where enforced | Where it is assumed but not enforced |
|---|---|---|
| Every budget is charged before its allocation (limits.md, ADR 0010) | Vega operators (rows, items, tuples), expr string/array builders, raster canvases/points/filters, geo resampling, transforms' grids | VL compiler bytes (C3, C6, C9–C11); jsval walkers (C1, C13); expr env state (C4, C5); SVG writer within an item (C7); SVG-input DOM, CSS, text layout (C2, C8, C12, C23); parallel image fetch (C19); JPEG decode (C20) |
| `WithTimeout` bounds a call from start to finish | `budget.Meter` polls in most loops; JSON parse every 16 KiB | SVG-input parse (C22); CSS per 256 elements (C12); crossfilter/facet/nest (C21); z-sort (C24); `jsReplaceAll` and single huge `Grow`s (C3, C6) |
| Panics never take the host down | `recoverInto` on public methods; `vega.Render`'s recover | `imageref.Fetch` goroutines (C15); nil options before `call` (C55); Loader `Close` (C17) |
| Output equals upstream's byte for byte | Corpus oracle (1,438 specs), sweeps, upstream vector replay, VL type-confusion differential | Gates with coarse "agreement" (C14, C50–C52, C54); Vega (not VL) input has no invalid-input policy (C48) |
| Layout, PNG and PDF use the same face | Layout and PDF share `text.CSSFont` matching | PNG rebuilds a CSS string with weight rounding (C31) |
| JS value semantics (strict vs coercing, `toLowerCase`, array-likes, object keys) | `jsRealm`/`omap`/`isInheritedKey`, `expr.jsLower`, `RelatePrimitives` | `AsString()` used as the default reading (C40, C86, C88, C89, C91); Go `strings.ToLower` (C90); strict `Items()` for array-likes (C34); Go maps for JS objects (C80, C81, C135) |

### What is sound (stated once)

These areas were checked and found sound:
- **Escaping.** SVG escaping and injection resistance: a sweep of 68 channels × 12 marks with hostile values, which fails when a bug is planted. PDF string, name and link escaping.
- **SSRF with the default transport.** Checked pre-connect on the dialed address; no connection is made to private targets.
- **FileLoader containment.** Traversal, symlinks and `os.Root` all hold.
- **Lifecycle.** Close and concurrency are clean under `-race`.
- **Numeric fidelity.** d3-format: 0 differences in 816k calls. d3-time intervals: 0 differences across 10 zones. d3-scale continuous: bit-exact on 546 edge configurations. jssort matches V8 TimSort. The V8 vector replay passes on amd64.
- **Vega-Lite compiler faithfulness.** Byte-identical on targeted oracle specs: escaping of dotted/bracketed fields, name collisions, facets, stacks, selections.
- **Dataflow scheduler and pulse semantics.**
- **Hostile fonts.** 8,294 real TTFs parse and subset, and 30k mutated `SubsetFont` inputs gave no panic.
- **Prior fixes.** All 2026-10-11 fixes not listed above as "too narrow" still hold.

---

## 3. Findings

Each entry gives the location, the issue, a concrete scenario, the status with evidence, and a direction. Medium and above are detailed; Low and Info are shorter.

### 3.1 Critical

#### C1 [Critical] [boundary] `jsval.Value.AsString`/`Relate` stringify shared-reference arrays with no bound and no meter
- **Location:**
  - internal/jsval/value.go:405-445 (`asString`; the `KindArr` case builds into an unbounded `strings.Builder`)
  - internal/jsval/relate.go:7-15 (`primitive` → `AsString`)
  - Reached from internal/scene/text.go:123 (text marks), internal/expr/fn_selection.go:426-431 (`internKey`), `vega.configureDomain` → `transforms.Greater` → `jsval.Relate`, and about 550 other `.AsString()` sites.
- **Scenario:**
  - Signals `big = sequence(1000000)` (charged, ~24 MB) and `r = [big, big, … ×400]`. The second one is nearly free, because the array holds references.
  - A text mark with `"text": {"signal": "r"}` stringifies `r` to about 2.8 GB.
  - The expression layer's own `String()` is bounded (`MaxStringLength`, string budget), but these runtime callers use jsval directly, which is not.
  - Through a scale domain (`Relate` of nested shared arrays), `-timeout 2s` returned only after 20.8 s, and one level deeper it was OOM-killed.
  - Upstream builds the same string, but V8 throws "Invalid string length" at about 512 MiB; aster has no ceiling.
- **Status:** CONFIRMED-R(lead). `/tmp/aster-audit-1018/aster-lead svg -memory-limit 256MiB -timeout 10s -i wt-09/zz_audit_text_spec.json` under `MemoryMax=3G` was **Killed, exit 137**, at max RSS 3.16 GB after 15 s. The reviewer also reproduced it through `vlSelectionResolve` and a scale domain (`findings/09`, S09-1).
- **Direction:** give jsval's walkers (AsString, StringValue, AppendJSON, Relate's `primitive`) a bounded, metered form that takes ctx and a byte cap and stops building past it, as `vega.logText` already does. Restrict the unmetered form to parse-time, tree-shaped values. Add shared-reference (DAG) values to the metering class guard (`metering_test.go`) and to the bounded corpus.

#### C2 [Critical] [boundary] CSS class-token fan-out builds the candidate list before any bound is checked
- **Location:** internal/raster/css.go:643-660. The loop `for _, f := range strings.Fields(cl) { a.cand = append(a.cand, a.ix.byClass[f]...) }` runs first; `a.budget -= len(a.cand)` comes only after it.
- **Scenario:** `SVGToPNG` of a `<style>` holding 100,000 `.a{fill:red}` rules (1.2 MB, within MaxStyleBytes and MaxCSSRules), plus one `<rect class="a a a … a">`. The list grows to k × 100,000 ints. ctx is polled every 256 elements, and this document has two.
- **Status:** CONFIRMED-R(lead). `TestZZAudit10_CSSClassFanout` (wt-10) ran under `WithMemoryLimit(64 MiB)` and `WithTimeout(2s)`:

  | tokens | time | peak heap | error |
  |---|---|---|---|
  | 100 | 9.1 s | 270 MiB | DeadlineExceeded |
  | 400 | **1 m 45 s** | **1,162 MiB** | DeadlineExceeded |
  | 800 | 1 m 37 s | 2,273 MiB | ErrLimit |

  The reviewer's 2,000-token variant was OOM-killed at 2 GiB in 1.4 s.
- **Direction:** dedupe class tokens per element, charge candidates before appending, and poll ctx inside `apply`. See C12 for making a "step" O(1).

#### C3 [Critical] [boundary] A many-dotted `format.parse` key compiles to a quadratic access expression, allocated in one step
- **Location:** internal/vegalite/fieldpath.go:183-200 (`accessPathWithDatumPieces`; `b.Grow` at :200).
- **Scenario:** `{"data":{"values":[…],"format":{"parse":{"a.a.a…(k pieces)":"number"}}}, …}`. Each piece contributes a guard over every prefix, so the output is O(k²) bytes. There is no byte charge, and the single `Grow` cannot be interrupted.
- **Status:** CONFIRMED-R(lead). `VegaLiteToVega` with `WithMemoryLimit(256<<20)` succeeded every time:

  | k | spec | time | allocated | output |
  |---|---|---|---|---|
  | 1000 | 2.1 KB | 24 ms | 25 MB | 3.5 MB |
  | 2000 | 4.1 KB | 110 ms | 97 MB | 14 MB |
  | 4000 | 8.1 KB | 290 ms | 377 MB | 56 MB |

  The reviewer measured 16 KB → 1.45 GB, and a 32 KB spec was OOM-killed. Upstream builds the same string but stops at V8's string limit.
- **Direction:** give the compiler a byte meter: charge every string builder and output node to the ledger before growing. Alternatively, cap generated strings at V8's limit with upstream's RangeError text, so outputs below the limit stay byte-identical (an owner decision; see §6).

#### C4 [Critical] [boundary] `geoShape()`/`pathShape()` handles accumulate in `runView.shapes` for the whole render, uncharged
- **Location:** internal/vega/env_geo.go:107-122 (`GeoShape`), :128-149 (`PathShape`), :153-156 (`newShape` appends to `v.shapes`).
- **Scenario:** a formula `[geoShape('p', null), … ×50]` over a `sequence` of N rows. Each call allocates a `geo.Shape`, a closure and a `{$shape: n}` object, and the slice keeps them all alive. Shape-channel encoders re-evaluate on every re-encode, so they grow it too.
- **Status:** CONFIRMED-R(lead). A 1,188-byte spec with N=60,000, through `aster-lead svg -memory-limit 64MiB`, **succeeded at 902 MB RSS**. With N=100,000 the row limit fired, but only after RSS had reached 1.39 GB. The reviewer's unit run reached 1,304 MiB with err=nil.
- **Direction:** charge each handle to the ledger when it is made. Better, make the handle carry its generator (a Go value), so it becomes garbage once unreferenced; this also fixes C92.

#### C5 [Critical] [boundary] `modify()` change sets are kept outside every budget until postrun, and are applied quadratically without polls
- **Location:** internal/vega/env_data.go:72-149 (`Modify` builds `set := map[jsval.Key]struct{}{}` from every removed item at :106; `pc.inserts/mods/removes` grow per call) and :153-196 (`applyChanges`, rows × removes, with no meter).
- **Scenario:** a data set of N rows, and a formula elsewhere calling `modify('d', null, data('d'))` once per row. That keeps N maps of N entries alive.
- **Status:** CONFIRMED-R (wt-07 `TestZZ07ModifyGap`, with the limits `WithMemoryLimit(64 MiB)` derives):
  - N=4,000: peak 2,066 MiB, err=nil.
  - N=6,000: OOM-killed at 3 GiB.
  - The props variant ran 3.47 s with no poll.
- **Direction:** charge each recorded change set (items and work) and meter `applyChanges`. Representing removals as tuple-id sets, as upstream does, fixes this together with C33.

#### C6 [Critical] [boundary] `jsReplaceAll` expands `` $` `` with no charge and no poll
- **Location:** internal/vegalite/dyn.go:890-931. The `` case '`': b.WriteString(s[:start]) `` branch writes the whole prefix once per match. It is reached from header.go:306, axis.go:995 and legend.go:903.
- **Scenario:** a facet header with `"format":"$`"` and a `labelExpr` of n × `datum.label`. The format text becomes the replacement and is expanded per occurrence: O(n²) bytes, no work charge.
- **Status:** CONFIRMED-R(lead). `TestAudit04LabelExprReplaceBlowup`, n=1000 (12 KB labelExpr): 6.0 MB output, 31 MB allocated, **ledger work 2,061**. The reviewer measured a 132 KB spec allocating 3.5 GB and running 2.1 s past a 100 ms deadline.
- **Direction:** charge the builder by bytes written and poll per match; one byte meter in the compiler fixes C3, C6, C9 and C11 together (Design tension 1).

### 3.2 High

#### C7 [High] [boundary] The SVG size cap is checked only between items; one item can produce any size
- **Location:**
  - internal/svg/render.go:182-191: `tick()` is the only check, before each item of a non-nested mark. It never runs after the last item, for nested marks, for defs, or at the end.
  - internal/svg/textimg.go:46-60: the per-line `<tspan>` loop.
  - internal/scene/text.go:122-127: `strings.Split` runs on every call.
- **Scenario:** one text item with `"lineBreak":"\n"` and 2.09 M `\n`. Each 2-byte JSON escape becomes a 22-byte `<tspan x="0" dy="13"/>`.
- **Status:** CONFIRMED-R(lead). `TestAuditTspanAllOutputs` (wt-08), `WithMemoryLimit(64 MiB)`, so the SVG cap is 16 MiB:
  - SVG: **45,980,743 bytes, err=nil**, peak 210 MiB.
  - PNG: fails at the canvas limit after a 427 MiB peak.
  - PDF: fails at 1 M elements after 360 MiB.

  With default options, a 60 MB spec was OOM-killed at 3 GiB. No test exercises `ErrTooLarge` (`grep` finds none), so this guard has never been seen to fail.
- **Direction:** make the writer own the bound: a sticky error on any append past `MaxBytes`, plus a ctx poll keyed on bytes written. Iterate lines without materialising the split three times. Add a test that expects `ErrTooLarge` for one oversized item.

#### C8 [High] [boundary] SVG input to `SVGToPNG` is parsed into an uncharged tree; character runs are not even counted as elements
- **Location:**
  - internal/raster/dom.go:589-598 and :617-626: `tagChars` nodes, which never increment `doc.count`; only start tags count, at :802.
  - :806-815: nodes, attributes and `rawAttr` copies are uncharged.
  - internal/raster/limits.go:121-126: `MaxInputBytes` (256 MiB) and `MaxElements` (4 M) are fixed, not derived from `WithMemoryLimit`.
- **Scenario:** `<text display="none">` followed by `a<b/>` × N. Each 5 input bytes become a ~130-byte node.
- **Status:** CONFIRMED-R (wt-10 `TestZZAudit10_DOMTextChunks`, `WithMemoryLimit(64 MiB)`, every run succeeding):

  | input | peak heap |
  |---|---|
  | 5 MiB | 138 MiB |
  | 20 MiB | 559 MiB |
  | 60 MiB | 1,738 MiB |

  The 160 MiB case was OOM-killed. 3.9 M empty `<g/>` (14 MiB) peak at 526 MiB.
- **Direction:** count character nodes against `MaxElements`, charge nodes and attribute copies to the ledger as they are built, and derive the input and element caps from `WithMemoryLimit`, as the spec cap already is.

#### C9 [High] [boundary] Three Vega-Lite optimizer/parse passes hold quadratic memory that no budget charges
- **Location:**
  - internal/vegalite/optimize.go:272-302 (`removeDuplicateTimeUnitsFn` clones the field set per recursion frame, :291);
  - optimize.go:189-218 with datanodes.go:152-155 (`moveParseUp`/`parseNode.merge`; absorbed nodes stay reachable from `bottomUp`'s `sorted`);
  - dataparse.go:426 with datanodes.go:41-47 (`cloneAP` deep-copies the ancestor parse per child).
- **Scenario:** each pass has its own trigger:
  - N chained `timeUnit` transforms;
  - N `filter`s on distinct fields;
  - N `calculate`s × M layer children.
- **Status:** CONFIRMED-R (wt-05 `TestZZAudit05MemoryLimitBypass`, public API, `WithMemoryLimit(256 MiB)`, every run err=nil):

  | family | spec | time | peak heap |
  |---|---|---|---|
  | filter | 244 KB | 7.1 s | 1,939 MB |
  | timeunit | 262 KB | 2.8 s | 1,460 MB |
  | ap-layers | 186 KB | 3.5 s | 1,448 MB |

  At the 10,000-transform cap and at 8,000 layers the process was SIGKILLed under 3 GB. Heap profiles taken mid-compile put 95–99% of in-use memory in these three sites.
- **Direction:** linear-memory forms with the same output (ADR 0011):
  - one shared set per walk, with an add/remove count;
  - merge parses in place and drop absorbed nodes;
  - copy-on-write for ancestor parses.

  Then add these families to `TestCompileAllocGrowsLinearly` and the deadline guards.

#### C10 [High] [boundary] Selections × views is not bounded
- **Location:** internal/vegalite/normalize.go:476-523 (every top-level selection param is pushed into every unit) and :1346-1392 (`countViews` ignores `params`).
- **Scenario:** S top-level `{"name":"sI","select":"point"}` params plus a `repeat` over U fields.
- **Status:** CONFIRMED-R (wt-04 `TestAudit04SelectionsTimesViews`):
  - S=400, U=64 (13.6 KB): 18.5 MB of output, 328 MB allocated.
  - S=1000, U=400 (about 37 KB, well under the 65,536-view cap): OOM-killed at 3 GB within the default 30 s timeout.
- **Direction:** count each unit as 1 plus the selections it will receive in the pre-build budget, or charge compiler output bytes (Design tension 1).

#### C11 [High] [boundary] `prefixGenerator` materialises every prefix of every dotted field
- **Location:** internal/vegalite/fieldpath.go:275-295 (`out[strings.Join(wrapped[:i+1], "")] = true`). It is reached from `fieldIntersection`, which the optimizer calls (optimize.go:208, :237).
- **Scenario:** `calculate … as:"a.a.a…(k pieces)"` followed by a filter that triggers an implicit date parse, so `moveParseUp` calls `fieldIntersection`.
- **Status:** CONFIRMED-R:
  - k=32,000 (a 64 KB `as`): 1,565 MB allocated in 3.8 s.
  - k=16,000: 399 MB.
  - pprof puts 97.5% of allocation in this function.
- **Direction:** answer "do two sets share a path prefix?" by comparing piece sequences, or with incremental hashes of the exact `[y]` wrapping. Memory then stays O(pieces).

#### C12 [High] [boundary] CSS "selector-matching steps" do not bound CSS time
- **Location:**
  - internal/raster/css.go:444-453 (`rawAttr` is a linear scan);
  - :463-493 (up to 32 sub-selectors per compound, each a scan, plus `strings.Fields` for `~=`);
  - :509-514 (one budget unit per `matchAt`);
  - :623-628 (ctx polled every 256 elements);
  - :662-701 (a per-element map and stable sort of all matches).
- **Scenario and status:** CONFIRMED-R:
  - **Attribute scan.** 20,000 rules of `[z]`×32 against one rect with N attributes, at `WithTimeout(200ms)`:

    | N | time | result |
    |---|---|---|
    | 1,000 | 0.79 s | DeadlineExceeded |
    | 4,000 | 2.39 s | DeadlineExceeded |
    | 16,000 | 8.6 s | DeadlineExceeded |

  - **Many matches.** 100,000 `rect{…}` rules × 900 rects take 3.9 s at a 200 ms timeout.
  - All of these stay within the documented 100 M steps.
- **Direction:** pre-index each element once (an attribute map and a class token set), charge each step by what it scans, poll inside matching, and charge the per-element sort and map.

#### C13 [High] [boundary] `jsval.Equal` is exponential on shared-reference values and never polls
- **Location:** internal/jsval/value.go:464-513. `KindArr` has no shortcut for an identical backing array, while `KindObj` has `x == y`. The same pattern appears in `StringValue` (stringvalue.go:24), `AppendJSON` (json.go:803) and `vega.looseEqualDepth` (env_data.go:34).
- **Scenario:** `b1=[b0×100] … b4=[b3×100]` is only 401 arrays, but `Equal(b4,b4)` walks 10⁸ leaves; `b5` walks 10¹⁰.
- **Status:** CONFIRMED-R at unit level (`TestZZAuditEqualDAG`): depth 4 takes 0.99 s; depth 5 ≈ 100 s, depth 6 ≈ 3 h by extrapolation.

  Spec-level reach is PLAUSIBLE. The runtime callers are:
  - `setItemProp` on tracked re-encodes;
  - the scale padding check (ops_scale.go:247);
  - `modify()`.

  The reviewer's spec hit C1 first.
- **Direction:** short-circuit on identical backing arrays, and meter or bound the number of nodes visited for runtime callers.

#### C14 [High] [test gates] `ok|differ` expectation alternatives are not tied to a platform, so those cases can never fail
- **Location:** expect_test.go:96-105 (`slices.Contains(strings.Split(want, "|"), r.status)`); testdata/oracle-expect.txt:4-8; testdata/sweeps/locales.txt:4-5, values.txt:4, wild.txt:3-4.
- **Scenario:** 10 entries carry `differ|ok`/`ok|differ` with a platform reason. Either outcome passes on every platform. `vg-gallery/word-cloud` is the only spec anywhere that exercises the `wordcloud` transform.
- **Status:** CONFIRMED-R (reviewer plant). `wp.Padding` was forced to 9, giving 370 SVG diffs. `TestCompareWithNode` still PASSED, and so did the internal svg, vega and wordcloud packages. The lead traced the matching lines (CONFIRMED-T(lead)).
- **Direction:** key each alternative to the oracle's version string (pango/cairo/arch), so exactly one status is expected per platform. Add a platform-independent wordcloud check (compare the transform's output tuples).

### 3.3 Medium

**Bounds, lifecycle and safety (C15–C28)**

- **C15 — A Loader panic during an image fetch kills the process.**
  - **Location:** internal/imageref/imageref.go:204-222. The `go func()` has no recover, and it is the only goroutine the engine starts (`grep 'go func'` in non-test engine code).
  - **Scenario:** a Loader whose `Load` panics (for example on a nil map in the caller's cache), plus any `<image>` rendered to PNG or PDF. The same panic on a *data* load returns `vega: internal error: …`. security.md:13 says "the public API recovers panics as a last resort".
  - **Status:** CONFIRMED-R (wt-01 `TestZZAuditLoaderPanicImagePNG` crashes the test binary); CONFIRMED-T(lead).
  - **Direction:** recover inside `trackedLoader.Load`/`Sanitize`, so every user callback has one panic contract whatever goroutine runs it.
- **C16 — A nil child in a `FallbackLoader` passes `New` (2026-10-11 C76 fix too narrow).**
  - **Location:** aster.go:153-157 checks only the top-level Loader; internal/loader/loader.go:248-250.
  - **Scenario:** `fl, _ := aster.NewFileLoader(dir)` (error dropped), then `New(WithLoader(NewFallbackLoader(fl, NewHTTPLoader(nil))))`, the composition loading-data.md documents. `New` returns ok; a data load fails with a nil dereference; an image load crashes the process (C15); `Close` panics and wedges (C17).
  - **Status:** CONFIRMED-R (`TestZZAuditFallbackTypedNilChild`).
  - **Direction:** refuse nil children in `NewFallbackLoader` and in `New`'s walk; make `(*FileLoader)(nil)` methods return errors.
- **C17 — A panicking Loader `Close` wedges `Converter.Close`.**
  - **Location:** calls.go:82-88, 117-124, 75-78. `close(idle)` follows `closeLoader` with no `defer`.
  - **Scenario:** the first `Close` panics; `loaderOnce` is spent, `idle` is never closed, and a second `Close` blocks forever.
  - **Status:** CONFIRMED-R ("second Close still blocked after 3 s").
  - **Direction:** `defer close(idle)`, and recover the Loader's `Close` panic into the returned error.
- **C18 — A caller dial function turns the SSRF check into a port oracle (2026-10-11 C88 too narrow).**
  - **Location:** internal/loader/http.go:435-449 (`checkedDial` dials, then checks `RemoteAddr()`).
  - **Scenario:** `HTTPLoader{Client: &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{}).DialContext}}}` and a URL whose name resolves inward (`ip6-localhost`, `*.nip.io`).
    - An open port is connected to (the server sees it), then refused as "private".
    - A closed port returns `dial tcp [::1]:40553: connect: connection refused`, naming the address and the port state.
    - The default transport makes no connection at all.
  - **Status:** CONFIRMED-R (`TestZZAuditCustomDialerPortOracle`).
  - **Direction:** resolve in the loader and dial the vetted IP literally for every `*http.Transport`, keeping SNI and Host. At minimum, make every dial error opaque for non-literal hosts, and document that a SYN is sent.
- **C19 — Parallel image fetches overshoot the loaded-bytes allowance (2026-10-11 C80 too narrow).**
  - **Location:** images.go:209-257 (`left := ci.allowance - ci.used` is a snapshot, charged after the fetch); imageref.go:173 (`fetchParallelism = 8`).
  - **Status:** CONFIRMED-R. With an 8 MiB allowance the Loader returned 21 MiB. The default worst case is 8 × 32 MiB against 64 MiB.
  - **Direction:** reserve each fetch's cap from the allowance under the lock before calling Load, and return the unused part.
- **C20 — Progressive JPEG under-charge.**
  - **Location:** internal/imageref/imageref.go:143-166; internal/raster/image.go:131-143 (`decodedPixelBytes` charges 3 B/px for YCbCr).
  - **Scenario:** a 192 KiB progressive 4:4:4 JPEG of 4096² as a data URI in a spec. Decoding allocates 240 MiB against 48 MiB charged; at the default pixel cap it is ~960 MiB from under 1 MiB of input. PNG output only.
  - **Status:** CONFIRMED-R.
  - **Direction:** report the progressive flag and component count from `imageref.Config`, and charge 4×64 B per block per component.
- **C21 — Crossfilter/resolvefilter, facet grouping and nest/stratify never meter.**
  - **Location:** internal/vega/ops_crossfilter.go:31-50,84-88; ops_facet.go:112,147-163; ops_hier.go:18,32.
  - **Scenario:** a 1 M-row `sequence`, then a 30-field crossfilter.
  - **Status:** CONFIRMED-R. The worst gap between polls was 1.06 s, and 4.64 s with expression accessors. `TestDataflowOperatorsPollThroughout` does not list these operators.
  - **Direction:** charge `g.rows` in these loops, pass the meter into `GroupByKey`/`Nest`/`Stratify`, and extend the poll test.
- **C22 — SVG-input parsing never polls the deadline.**
  - **Location:** internal/raster/dom.go:556-861.
  - **Status:** CONFIRMED-R. 40 MiB of input at `WithTimeout(100ms)` returned after 1.90 s.
  - **Direction:** poll every ~16 KiB, as the JSON parser does.
- **C23 — Text layout keeps ~350 B per character uncharged.**
  - **Location:** internal/raster/text.go:61,87-115,250,318.
  - **Scenario:** one `<text x="0 0 0 …">` of 1 M characters (3 MiB), where every character is its own run, so the per-run glyph bound never applies.
  - **Status:** CONFIRMED-R. 368 MiB under `WithMemoryLimit(64 MiB)`, and the call succeeded.
  - **Direction:** charge the per-character arrays, or derive `maxTextChars` from the limit.
- **C24 — The SVG writer's z-index sort is quadratic and never polls for marks without items.**
  - **Location:** internal/svg/render.go:231-236 (insertion sort) and :186-189.
  - **Scenario:** 62,000 rule marks with descending zindex (1.9 MB spec).
  - **Status:** CONFIRMED-R. `WithTimeout(3s)` returned after 6.55 s. At unit level, `svg.Render` returned **err=nil** 3 s past a 100 ms deadline.
  - **Direction:** `slices.SortStableFunc` (as `scene.Mark.Ordered` already does), and poll per mark.
- **C25 — Ordinal/band lookup of by-reference domain values is O(N²), metered as N.**
  - **Location:** internal/scale/ordinal.go:57-69,103-112.
  - **Status:** CONFIRMED-R. N=64,000 one-element-array keys (864 KB) took 14.3 s; time grows 4× per doubling. The deadline holds (1.03 s at 1 s), so this is CPU amplification, not an escape.
  - **Direction:** add a hashable `jsval.RefKey` and intern by identity, as d3's InternMap does.
- **C26 — Sibling time-unit merges are quadratic in time; the timeUnit chain has ~1 s poll gaps.**
  - **Location:** internal/vegalite/optimize.go:405-429 with datanodes2.go:414-430; optimize.go:290-296.
  - **Status:** CONFIRMED-R. 4,000 layers took 7.35 s, ×4 per doubling. The poll gap reached 997 ms at 8k (GOGC=10), against a 200 ms design rule.
  - **Direction:** merge in place; shared-set walk as in C9; add the families to `complexitySpecs`/`deadlineSpecs`.
- **C27 — The PNG shaper's face cache grows without bound.**
  - **Location:** internal/raster/font.go:77-81,212-221 (keyed by `*text.Face`, add-only), against internal/text/fontset.go:48-59 (which evicts past 64).
  - **Status:** CONFIRMED-R. 78 → 144 → 210 → 276 entries over four rounds of cycling system families.
  - **Direction:** key by the Measurer's stable entry, bound it, or hook eviction.
- **C28 — Each `HTTPLoader` clones its transport and never closes the clone.**
  - **Location:** internal/loader/http.go:308-382 (`t.Clone()` at :338); HTTPLoader has no `Close`.
  - **Scenario:** a loader built per request around one shared `*http.Transport` (zero `IdleConnTimeout`).
  - **Status:** CONFIRMED-R. 50 loaders left 50 open connections, against 1 when the transport is used as given.
  - **Direction:** share the derived transport per base transport, or give HTTPLoader a `Close` that `Converter.Close` reaches; at least set `IdleConnTimeout` on the clone.

**Correctness: wrong output on valid input (C29–C49)**

- **C29 — `distinct` leaves the tuple-store memo set, so a later argmin/argmax/min/max reuses another field's extent.**
  - **Location:** internal/transforms/measure.go:420 (memo) and :490 (`case opDistinct`).
  - **Scenario:** aggregate `fields [a,b,b,b]`, `ops [argmin,median,distinct,argmax]` over `[{a:0,b:9},{a:5,b:1},{a:3,b:4}]`.
  - **Status:** CONFIRMED-R(lead). Node gives `"bmax":{"a":0,"b":9}`; aster gives `"bmax":{"a":5,"b":1}`, the minimum (`wt-13/zz_audit/cmp.sh zz_audit/agg1.json d`).
  - **Direction:** clear `memo.owner` in `distinct` and `values`, as upstream's `values()` does; add this op order to the vectors.
- **C30 — A `mix-blend-mode` element in PDF is composited at the previous sibling's alpha.**
  - **Location:** internal/svgpdf/render.go:413-430 (`blended` draws the form without `setAlpha`); colourgroup.go:162-167.
  - **Scenario:** a VL layer of a rect at opacity 0.2, then a red `blend:"multiply"` rect. PDF gives (255,204,204) where PNG gives (255,0,0). A preceding `opacity="0"` sibling, which Vega writes for hidden marks, makes the blended mark vanish.
  - **Status:** CONFIRMED-R. This is new code from the 2026-10-11 C33 fix.
  - **Direction:** set alpha to 1 before every group `Do`; add a test with a translucent sibling.
- **C31 — PNG draws a different face from layout and PDF for weights that are not multiples of 100.**
  - **Location:** internal/raster/font.go:182 (`w := (req.Weight + 50) / 100 * 100`), then a CSS string round trip.
  - **Scenario:** faces at 300 and 900, `fontWeight: 549`. Layout and PDF use Black; PNG draws Light. With faces at 300 and 400, weights 301–349 make labels overflow their laid-out boxes. This contradicts fonts.md:3.
  - **Status:** CONFIRMED-R.
  - **Direction:** have the raster call `Measurer.ShapeFont` with the structured `CSSFont`, as svgpdf does. That also fixes the comma-in-family unquoting difference.
- **C32 — `gradient()` on scales without ticks keeps only the domain's ends.**
  - **Location:** internal/vega/gradient.go:52.
  - **Scenario:** a threshold scale with domain [0,10,20]: upstream gives `green,blue,black`, aster `green,black`. A bin-ordinal scale: `red,green,blue,red` vs `red,red`. Gradient legends and fills over these scales lose their interior stops.
  - **Status:** CONFIRMED-R.
  - **Direction:** start from a copy of `s.Domain()`, and replace it only for a `Ticker`.
- **C33 — `modify()` is value-based, where upstream is id-based.**
  - **Location:** internal/vega/env_data.go:111-120,123-125,174-181.
  - **Scenario:** removing `data('d')[0]` from `[{a:1},{a:1},{a:2}]` removes both `a:1` rows. Inserting a present tuple duplicates it. Mods apply to removed tuples.
  - **Status:** CONFIRMED-R.
  - **Direction:** use tuple-id change sets; this also fixes C5's memory.
- **C34 — `config.locale.number` members are read as strict arrays.**
  - **Location:** internal/format/numlocale.go:169-183.
  - **Scenario:** `"grouping":"3"` makes `format(1234567.891,'$,.2f')` print `$.89` (Vega: `$1,234,567.89`). A string `numerals` prints every digit as `undefined`.
  - **Status:** CONFIRMED-R end to end.
  - **Direction:** one JS array-like reader for config objects.
- **C35 — Transform glue applies definition defaults upstream never applies.**
  - **Location:** internal/vega/ops_wordcloud.go:54-56; ops_transform.go:361.
  - **Scenario:** a wordcloud with a `fontSize` field and no `fontSizeRange`: upstream draws raw sizes 1/100, aster 10/50. `sample` with no `size`: upstream outputs `[]`, aster samples 1000.
  - **Status:** CONFIRMED-R.
  - **Direction:** take defaults from the transform code (`_.x || d`), not from `Definition`; add an absent-parameter sweep against node.
- **C36 — Sort ties in `stack` and hierarchy layouts are not broken by tuple id.**
  - **Location:** internal/transforms/stack.go:174; internal/vega/ops_hier.go:50-55 (`hierarchy.Common.TupleID` is never set).
  - **Scenario:** after a `collect` sort, a stack sorted by a tied field gives y0 3,1,0 in node and 0,3,5 in aster. A tree's x positions swap.
  - **Status:** CONFIRMED-R.
  - **Direction:** `StableComparator`; wire `TupleID`; make `SortTuples` accept only id-stable comparators.
- **C37 — Hierarchy `sum` adds children forward; d3 adds them in reverse.**
  - **Location:** internal/transforms/hierarchy/node.go:178-186.
  - **Scenario:** a treemap y1 is 7.692307692307693 in node and 7.6923076923076925 in aster; the last bits differ for every derived coordinate. Visible in text, tooltips and data.
  - **Status:** CONFIRMED-R.
  - **Direction:** iterate children in reverse; add golden vectors with fractional values.
- **C38 — `split(str, regexp, limit)` counts skipped empty matches against the limit.**
  - **Location:** internal/expr/fn_regexp.go:295-323.
  - **Scenario:** `split('abc', regexp(''), 2)` gives `["a","bc"]`; node gives `["a","b"]`. `split('a,b,,c', /,*/, 3)` diverges the same way.
  - **Status:** CONFIRMED-R.
  - **Direction:** stop at `limit` pieces, not `limit` matches.
- **C39 — A UTF-8 BOM in loaded data is a JSON syntax error, and becomes part of the first CSV header.**
  - **Location:** internal/jsval/json.go:268. No BOM strip exists anywhere in the loader path.
  - **Scenario:** a data file exported by a Windows tool. Upstream's HTTP path (`response.text()`) strips the BOM.
  - **Status:** CONFIRMED-T.
  - **Direction:** strip one leading EF BB BF where loaded text is decoded; keep `ParseJSON` strict.
- **C40 — The Vega-Lite scale type is read as its text where upstream compares strictly.**
  - **Location:** internal/vegalite/scale.go:229-244; model.go:328-333,358-363 (`scaleTypeOf`/`getScaleType` use `AsString()`); about 15 downstream readers; channeldef.go:396-404 (the inverse case).
  - **Scenario:**
    - `"x":{"field":"a","type":"quantitative","scale":{"type":["log"]}}`: node warns and uses `linear`; aster silently draws a **log** scale.
    - `["band"]` on color is wrongly rejected, and on x wrongly accepted.
    - With no type, upstream infers quantitative from `["log"]`; aster infers nominal.

    These compile to a different chart without failing, so the 2026-10-14 reason for parking `mark:["bar"]` ("it fails safe") does not cover this class.
  - **Status:** CONFIRMED-R. 12 probes diverge in both 6.4 and 5.8 (wt-06 `zz06run.sh`).
  - **Direction:** keep the type as a `Value`; strict predicates for `===`/`Set.has`; coercing text only for the three keyed lookups. A `jsName{strict, key}` type would force each site to choose (Design tension 2).
- **C41 — The owner's uncommitted seed-20742 diff fixes its mutants, not the class.**
  - **Location:** the working tree's internal/vegalite/scale.go (`computeScaleType` returns a `Value`; `explicit: strictEq(...)`; a null-throwing range tie-breaker).
  - **Status:** CONFIRMED-R. Applied in a worktree: its 6 mutants match node and the 102 regressions pass, but 10/10 of C40's probes still diverge. `["ordinal"]` on a color datum only moves the divergence: range `category` vs node's `ramp`. The tie-breaker half is exact and general.
  - **Direction:** land it together with C40's strict predicates. The diff's comment and the CHANGELOG wording ("a scale `type` … is written as given") claim more generality than it has.
- **C42 — Text stroke is silently dropped in PDF.**
  - **Location:** internal/svgpdf/text.go:194-196 ("Vega does not stroke text"), :242-245.
  - **Scenario:** `stroke:"red", strokeWidth:4` on a text mark gives 1,890 red pixels in PNG and 0 in PDF. With `fill:"none"` the PDF draws nothing. Upstream does call `strokeText`, and svgpdf.go:7-9 promises "never a silent omission".
  - **Status:** CONFIRMED-R.
  - **Direction:** text render mode 1/2 with the stroke state, or stroked outlines.
- **C43 — In the default embed mode, text in any CFF/OTF font is neither searchable nor selectable.**
  - **Location:** internal/svgpdf/fonts.go:121-126; text.go:262-267 (the outline fallback writes no ActualText, unlike the colour path).
  - **Status:** CONFIRMED-R. `pdftotext` returns empty output for `WithFont("Src", SourceSerifPro.otf)`. pdf.md:3 promises selectable text.
  - **Direction:** wrap outline runs in ActualText, or embed CFF as FontFile3; document it.
- **C44 — `VegaToPDF`/`VegaLiteToPDF` refuse charts that SVG and PNG render, and `WithMemoryLimit` cannot raise the bound.**
  - **Location:** aster.go:872 passes only image and pixel bounds; internal/svgpdf/limits.go:54-61 fixes 64 MiB of input, 1 M elements, 10 M segments and 16 MiB of text.
  - **Scenario:** a 260k-point VL scatter makes a 67.9 MiB SVG. The PDF fails with "svgpdf: SVG input is 71238006 bytes" (the caller passed a VL spec).
  - **Status:** CONFIRMED-R.
  - **Direction:** derive the svgpdf limits from the converter's budgets, name the stage, and document it in limits.md.
- **C45 — System fonts are indexed under one family name per face.**
  - **Location:** internal/text/system.go:203-210 (name ID 16, else ID 1), :228-264 (the first record, any language).
  - **Scenario:** `"font":"Calibri Light"` (5 uses in the deneb corpus) falls back to Liberation; "Microsoft JhengHei" is indexed only as 微軟正黑體.
  - **Status:** CONFIRMED-R.
  - **Direction:** index every family name (IDs 1, 16, 21/22, all languages), as fontconfig and browsers do.
- **C46 — A sub-pixel stroke painted with a gradient or pattern is drawn 1/width too heavy.**
  - **Location:** internal/raster/render.go:1371-1383 (the hairline coverage is applied only to solid paints).
  - **Scenario:** width 0.2: solid black gives alpha 51, a black→black gradient gives alpha 255. VL `color: {gradient:…}` on line and rule marks reaches it.
  - **Status:** CONFIRMED-R for the inconsistency; the divergence from resvg is PLAUSIBLE (tiny-skia source unavailable).
  - **Direction:** scale shader paints by coverage (`alphaShader`).
- **C47 — The compiler's dependency tokenizer rejects identifiers Vega accepts.**
  - **Location:** internal/vegalite/exprdeps.go:104-107 (`unicode.IsLetter`/Mn/Mc only), :189; compare internal/expr/parse.go:182-195.
  - **Scenario:** `calculate … as:"Ⅻ"` then `datum.Ⅻ * 2`: node compiles; aster says "Unexpected token ILLEGAL". Conversely, U+2028 in a string literal and legacy octal `010` are read differently.
  - **Status:** CONFIRMED-R.
  - **Direction:** expose a dependency walk on internal/expr's AST, so there is one lexer.
- **C48 — The Vega parser accepts specs upstream rejects; there is no invalid-input policy for Vega.**
  - **Location:** internal/vega/parse_view.go:350-366 (DOM-event `update`s are never parsed); parse_data.go:256,261, parse_view.go:341, parse_mark.go:203,282 (`arrayOf` where upstream calls `.forEach`).
  - **Scenario:** `"on":[{"events":"click","update":"nosuch + 1"}]` renders; upstream throws "Unrecognized signal name". `"transform": {…}` as an object renders.
  - **Status:** CONFIRMED-R.
  - **Direction:** decide the policy (extend ADR 0013 to Vega or document leniency); a Vega type-confusion differential would find the rest.
- **C49 — The CLI silently ignores positional arguments.**
  - **Location:** cmd/aster/main.go:82-91 (no `fs.NArg()` check), :593-598 (an empty `-i` means stdin).
  - **Scenario:** `aster svg chart.vl.json -o out.svg` hangs on a terminal, or fails with a misleading `-from` hint. `aster svg -i chart.vl.json out.svg` exits 0, writes to stdout and never creates `out.svg`.
  - **Status:** CONFIRMED-R.
  - **Direction:** reject extra arguments with exit 2 (or accept one positional input), and do not read a TTY stdin implicitly.

**Verification gates (C50–C54)**

- **C50 — "Both fail" counts as agreement whatever the engine's error is, a recovered panic included.**
  - **Location:** vltypeconfusion_oracle_test.go:150; compare_test.go:207; sweep_test.go:202,236; vlcompile_oracle_test.go:34.
  - **Scenario:** a plant turned every VL `compileError` into a nil-dereference "internal error". The type-confusion (1,500 mutants), regression, invalid-structure and VL corpus gates all PASSED. The nightly ~800k-mutant search therefore cannot report a panic wherever node throws.
  - **Status:** CONFIRMED-R.
  - **Direction:** treat an engine internal error as a failure even when node throws.
- **C51 — The resvg reference gates pass vacuously when resvg-napi fails to load (2026-10-11 C67 too narrow).**
  - **Location:** testdata/oracle-node/oracle.mjs:232-259; internal/raster/ref_test.go:28-30; corpus_test.go:62-67; filterdivergence_test.go:186-189.
  - **Scenario:** the load failure is cached as "resvg rejects this SVG". Under `ASTER_ORACLE=require`, raster TestCorpus compared 0 images and passed; all 91 filter-divergence cases passed.
  - **Status:** CONFIRMED-R.
  - **Direction:** a separate, never-cached `oracleErr` field; fail when resvg is absent; a floor on compared images.
- **C52 — svgdiff's 0.5 tolerance applies to bbox-unit gradient coordinates and to rotate angles.**
  - **Location:** internal/svgdiff/svgdiff.go:230-235; compare_test.go:73.
  - **Scenario:** a plant moved gradient x2 to 60% and radial r to 25%. All 1,438 corpus specs still compared "equal".
  - **Status:** CONFIRMED-R.
  - **Direction:** exact or unit-aware tolerances for these attributes; add a mutation kind for them.
- **C53 — TestMemoryLimitHeap accepts any outcome at 2× the budget.**
  - **Location:** memcheck_test.go:535-541,650-655.
  - **Scenario:** a typo planted in a case's formula made it end in "error" with 0 MiB, and it PASSED.
  - **Status:** CONFIRMED-R.
  - **Direction:** require `limit` at scale ≥ 1.
- **C54 — The type-confusion vocabulary cannot reach the remaining divergence classes.**
  - **Location:** vltypeconfusion_oracle_test.go:35-39 (duplicated at internal/vegalite/typeconfusion_test.go:19-23).
  - **Scenario:** the fixed replacements never produce `[orig]`, `[[orig]]`, `null` inside arrays, case-mapped spellings, or keys renamed to `"undefined"`/`""`. Every divergence in C40, C41, C86, C88–C91 needs one of these, so "nightly clean" overstates parity.
  - **Status:** CONFIRMED-T.
  - **Direction:** add mutations derived from the original value. This reverses the 2026-10-14 parking decision, so it is the owner's call (§6).

### 3.4 Low

The location and status of each finding are in the §1 table. Each entry here gives the scenario (→ the result) and a direction (*Fix:*).

**Public API, CLI and docs**
- **C55** `aster.New(nil)`, `c.VegaLiteToSVG(spec, nil)` and `c.VegaLiteToPNG(spec, nil)` panic before `call` installs a recover. So does a zero `aster.Converter{}` (nil `c.base`). This bites conditional options built as `var o Option; if … { o = … }`. *Fix:* skip nil options or report them; methods on a Converter not built by New should return an error.
- **C56** `VegaLiteToPNG(specWithDataURL, WithScale(-1))` performs the Loader call, compile, render and SVG write before it rejects the scale. *Fix:* validate per-call options before `call`.
- **C57** `WithFontPalette("Typo", 0)` is accepted, while `WithDefaultFontFamily("Typo")` fails `New`. api.md says invalid options fail New. *Fix:* apply the same "family has a font" check.
- **C58** A `*budget.Stop` that `recoverInto` recovers (for example text shaping inside `svg.Render`) gives `aster: context deadline exceeded`, with no stage name and no "timed out after". errors.md says the message names the stage. PLAUSIBLE: not triggered deterministically. *Fix:* pass the stage into `recoverInto` and route it through `stageErr`.
- **C59** `aster svg < /dev/null` prints "…unexpected end of JSON input; pass -from vega or -from vega-lite"; `-from` cannot help with a parse error. *Fix:* add the hint only to the two "cannot tell" errors.
- **C60** CONTRIBUTING's `ASTER_ORACLE=require go test ./...` fails on a fresh clone: TestCorpusWild/Deneb and every TestUpstream* need `fetch-corpora.sh` and `record-upstream-vectors.sh`. D9 is fixed in check.sh, but not here. *Fix:* add both scripts, or point at `make check`.
- **C61** testing.md says "29 of them" (scripts/fuzz-targets.txt has 31) and "113 cycles" (the audit prints 119). D8 has regressed. *Fix:* pin the stated counts in a test, or drop them.
- **C62** `BaseURL: "…vega-datasets@3.2.1/data/"` turns `data/cars.json` into `…/data/data/cars.json`, a 404. cli.md and troubleshooting.md use `…@3.2.1/`. *Fix:* use one convention.
- **C63** `scripts/fuzz.sh` reads "context deadline exceeded" with no new input file as "ran out while minimizing", so a seed-corpus crasher whose failure is aster's own timeout error exits 0. *Fix:* any `--- FAIL:` or seed-corpus failure line fails, before the heuristic.
- **C64** benchgate's `-test.list "$(… | cut -d/ -f1)"` validates only the top-level name. A renamed alternative (`MeasureUncached`) or sub-benchmark (`bars-100`) leaves the gate with "no regression". *Fix:* require every base (benchmark, unit) row to appear in the head output.
- **C65** TestDocsLinks checks code-span paths only under 5 prefixes, so root `*.go`, `.github/…` and `Makefile` are unchecked. Its slug strips `_` and lacks GitHub's `-1` suffixes, giving false passes and false failures (shown by plants). *Fix:* widen the matcher and use GitHub's slug rules.
- **C66** TestFixedLimitsDocMatchesCode skips under `-short`, so a PR changing a fixed bound without changing limits.md passes PR CI and fails only after merge. *Fix:* run it in ci.yml (it needs no node; about 7 s).
- **C67** The oracle and vector recording run under any `node` on PATH. On the audit box that is v26.11.1, silently. The vector fingerprint omits the node version and is stamped even when a d3 clone failed. *Fix:* refuse a node that differs from `volta.node` unless overridden, stamp node version and arch, and don't stamp on a skip. (Reported by reviewers 02 and 03.)
- **C68** `-font Inter=Inter.ttf` changes nothing for a spec that says `sans-serif`; only the undocumented `-font sans-serif=FILE` works. *Fix:* add `-default-font` (WithDefaultFontFamily), or document it.
- **C69** `aster compile` writes the title `a<b & c>d` as `a<b & c>d` (`json.MarshalIndent` HTML-escapes); the library and upstream write it raw. *Fix:* `json.Indent`, or an Encoder with `SetEscapeHTML(false)`.
- **C70** `FileLoader failed to read "data/cars.json": statat …` names neither its root nor the fact that paths resolve against `-allow-file`, not the spec's directory. With several loaders only the last error is shown. *Fix:* name the root and join the children's errors.

**Verification gates**
- **C71** A planted `vg-fixtures/no-such-spec\tdiffer` entry passes. Renamed cases leave pre-accepted statuses behind for a future case of that name. *Fix:* on an unfiltered run, fail on every expectation id absent from the results.
- **C72** The replay floors leave large slack: D3Scale replays 1,809 vectors against a floor of 836, VegaTime 707/450, Pack 5,289/4,000. Raster TestCorpus has no floor (see C51), nor does the VL warnings test. *Fix:* floors equal to current counts.
- **C73** `panic-vegalite` is tallied apart, and only `panic` fails `ASTER_FUZZ`. *Fix:* fail on both.
- **C74** If node compiles and fails rendering while the engine fails compiling, the result is `both-error`/ok, and the compiled-Vega claim goes unchecked for that spec. *Fix:* add a `vega-differ` outcome.
- **C75** Editing scripts/recursion.allow still gets `ok (cached)`, because the subprocess's read is not a test-cache input. *Fix:* `os.ReadFile` the allowlist in the test.
- **C76** known-divergences lines under a mistyped package (`vega-statistic`) or arch (`x86_64`) are accepted and never asserted. *Fix:* validate the keys at load.
- **C77** The oracle cache key omits dataset-urls.json and the data roots, so edits leave stale answers (possibly a stale "both-error"). *Fix:* hash them into the fingerprint.
- **C78** The `-short` PR gate silently skips 38 of 239 root tests and every TestUpstream* when the vector cache is absent; only `-v` shows it. *Fix:* print a skipped-gates summary.

**Vega-Lite compiler (parity on edge input)**
- **C79** `views:["undefined"]` over an unnamed unit adds the selection in aster, because the path holds the string "undefined", not `undefined`. `views:[[1]]` matches a unit named "1". *Fix:* keep path Values and compare strictly.
- **C80** `"on":"constructor:click"` gives `{source:"constructor"}` in aster and `{source:"scope", marktype:"constructor"}` in node. `"﻿click"` is trimmed by JS but not by Go's TrimSpace (and the reverse for U+0085). *Fix:* use `isInheritedKey` and a JS-whitespace trim.
- **C81** `selection:{"constructor":{type:"single"}}` compiles; upstream throws `…push is not a function`. *Fix:* back `emptySelections`/`selectionPredicates` with `omap`.
- **C82** In 5.8 mode, `config.signals: null` compiles; vega-util 1.17 throws. *Fix:* reproduce the 1.17 TypeError in 5.8.
- **C83** 5.8 output escapes every U+2028/9 through 6.x's `stringValue`; vega-util 1.17 escapes only the first, and `[null]` differs. This contradicts compile.go:7 ("exactly 5.8"). *Fix:* add a 1.17 variant, or document it.
- **C84** A timer selection whose source data or transform is missing compiles silently; upstream throws a TypeError. PLAUSIBLE: no valid spec reaching it was found. *Fix:* throw as upstream does.
- **C85** A tooltip with a custom `formatType` on a normalized stack formats `end-start`; upstream formats the field. This affects VegaLiteToVega only. *Fix:* pass `false`, as upstream does.
- **C86** `mergeTitle` (common.go:262) and the facet header title (header.go:122-126) join with `AsString`: `["a",null]`+`"b"` gives `"a, null, b"`, where node gives `"a, , b"`. `joinItem` already exists. *Fix:* use it; grep for other join emulations.
- **C87** `MergeAggregates` keys on the full group-by text where upstream uses `hash()` (a 32-bit Java hash past 250 chars), so colliding group-bys (`"Aa…"`/`"BB…"`) merge differently. *Fix:* key with `hashOf`.
- **C88** Two layers with independent y and `config.axisY.orient:"foo"` emit `orient:""`; node emits `"foo"`, because Go map zero ≠ JS NaN. *Fix:* float counts with absent meaning NaN, or skip non-orients.
- **C89** `mark:{"undefined":"red"}` fills red in node and transparent in aster; `mark:{"":"red"}` is the reverse. *Fix:* use the key `"undefined"` (`jsKey` already encodes the rule).
- **C90** Go `strings.ToLower` is used where JS `toLowerCase` applies:
  - `"type":"quantİtative"` compiles where node throws;
  - `color("Whİte")` parses as white where d3 returns null;
  - the scheme `"vİridis"` resolves.

  The engine already has an exact `jsLower` (expr/fn_string.go:111), so there are two lowercase semantics. internal/csscolor should be checked too. *Fix:* move `jsLower` to jsval and use it everywhere (also `normalizeNamed`).
- **C91** `config.fieldTitle:["plain"]` and a shape `scale.type:["quantile"]` are read through `AsString()`; upstream is strict. The same class as C40. *Fix:* the strict view at the 6 `AsString()`-vs-literal sites (grep pattern in findings/06).

**Vega runtime, guides, scene, SVG**
- **C92** `"from":{"$ref":"$h1"}` joins a mark to an axis's internal ticks operator, and a data row `{"$shape":0}` binds another mark's path generator. Upstream errors. *Fix:* carry handles as Go values (with C4).
- **C93** `{"scale":"col","range":0.5}` over `["red","blue"]`: upstream gives `redNaN`, aster `NaN`; and `lerp` returns `lo` for a NaN fraction. *Fix:* `jsAdd(lo, f*(hi-lo))`.
- **C94** `bandPosition: 0` with `tickExtra`: aster places the extra tick at the first band, upstream at 0 (`if (enc.band)` is truthy-tested); the viewBox differs by 1. *Fix:* test truthiness.
- **C95** `"size":{"signal":"{'$num':'Infinity'}"}` gives `width="Infinity"` and fails PNG and PDF; upstream gives NaN and a normal document. *Fix:* honour `$num` only in the JSON loader.
- **C96** `"x":{"signal":"[5]"}, "dx":1`: upstream gives `translate(51,10)`, aster `translate(6,10)`. *Fix:* treat any non-number truthy raw value as a word in `wordTransform` and bounds.
- **C97** An axis with `tickCount:0` and 300k explicit `values` builds 300k ticks (0.85 s), until the scene-item budget stops it; limits.md says they are "refused before they are listed". *Fix:* apply `scale.MaxTicks` in `AxisTicks`.

**Expressions and jsval**
- **C98** `'then' + 'x'` gives `"undefinedx"` and a signal dependency on `then`; upstream gives `"thenx"`. Commit a15b0d5 used `disallowedProperties` instead of `objectProtoMembers`. *Fix:* use the prototype table; add a `'then'` test.
- **C99** The 1,783-digit literal that `ParseJSON` reads as 1e-323 reads as 0 via `StringToNumber`, expression literals, `parseFloat` and `+s`. *Fix:* one exported decimal→float routine (`shortNumber`).
- **C100** `clamp(warn('v'), warn('lo'), warn('hi'))` evaluates in the order v, lo, hi; upstream evaluates lo, hi, v. The difference is visible through warn order and side-effecting calls. *Fix:* evaluate `a[1], a[2], a[0]`.
- **C101** `flush(['10','9'], 9.1, …)` gives `"left"` in aster and `"right"` in node; `clampRange(['10','9'],0,100)` gives `[9,10]` vs `[10,9]`; `bandspace('0')` gives 0 vs 1. *Fix:* compare the raw values with string-aware relations.
- **C102** `vlSelectionResolve`'s InternSet keys every object as `"object:[object Object]"`: distinct objects collapse, equal-content arrays merge, and `datetime(5)`≠`5`. It is also C1's first path. *Fix:* key primitives by value (Dates by number) and containers by reference.
- **C103** A value nested 1,100 levels prints `""` in a text mark but raises ErrLimit in `'' + v`. *Fix:* one policy, or at least a warning.
- **C104** `parseInt('111…1', 3)` past 2^53 gives `8.722460550456008e+25`; V8 gives `…601e+25`. *Fix:* mirror V8's double accumulation for non-power-of-two radices, or document it.
- **C105** `datum.𝑥` parses in aster; upstream rejects astral identifier characters. *Fix:* test per UTF-16 unit with upstream's ranges.
- **C106** `timeSequence('millisecond', 0, 4e6)` under 64 MiB allocates 32 MB before the charge fails, about 2× the string budget, transiently. *Fix:* charge the computable count before generating.

**Raster and PNG**
- **C107** A 1000×1000 two-colour SVG at `WithMemoryLimit(16 MiB)` succeeds, but fails with `WithQuantizePNG(256)`: 15.7 MiB is charged up front for 65,536 colours. *Fix:* charge per distinct colour as the histogram grows, or fall back to unquantized output.
- **C108** A rotated pattern gives 662/3,600 opaque near-black pixels. Out-of-range float→uint8 wraps on amd64 and saturates on arm64, so the bytes are platform-dependent. *Fix:* clamp alpha first, then the channels.
- **C109** Two rects with `color` red and blue sharing a `stop-color="currentColor"` gradient both draw red. *Fix:* resolve the stop's own inherited colour, as usvg does.
- **C110** A 200-vertex `marker-mid` polyline on 1000² at 64 MiB fails with "clip and mask coverage needs more than 64 MiB": per-vertex masks stay charged until the element ends. *Fix:* release each mask when its scope ends.
- **C111** `<use href="#b" id="a"/><use href="#a" id="b"/>` fails the whole render with "element nesting too deep"; inside a bbox computation it is just "raster: limit exceeded". resvg skips the element. *Fix:* detect `<use>` cycles (`useLoop` exists) and skip; name the cause.

**Fonts and PDF**
- **C112** `"12px sans-serif, 'Liberation Serif'"` selects Liberation Serif; CSS stops at `sans-serif`. *Fix:* resolve sans-serif and the other generics in place, as serif and monospace already are.
- **C113** With 8,500 system fonts, 400 families named and FontData per face: `sysLoaded 64`, but 393 programs cached (62 MB, +101 MiB heap). *Fix:* key the program cache by face id and drop it on eviction.
- **C114** An accented glyph embeds its composite components, but CIDSet lists only `used`+0. ISO 19005 6.3.5 requires every CID present. *Fix:* build CIDSet from the kept closure.
- **C115** `SVGToPDF` of `<g opacity=".5">` around overlapping rects darkens the overlap; the PNG does not. pdf.md promises an error instead. *Fix:* use a transparency group, or refuse.
- **C116** A `WithFont` glyph with an overrun instruction length fails every embed-mode PDF in that font (glyph 0 is always kept). PLAUSIBLE: 8,294 real TTFs pass. *Fix:* fall back to outlines plus ActualText on a Subset error.
- **C117** fonts.md:3 "a label never overflows" is false under C31. limits.md:217's "measured widths 3 MiB" is 6 MiB with HarfBuzz metrics. The 64-face bound does not hold (C27, C113). *Fix:* correct the docs once the code is fixed.

**Formats, time and geo**
- **C118** A `config.locale.time` with names only and a `%B %Y` format: Vega renders `1 2020`; aster fails the render with "time locale "dateTime" must be a string". *Fix:* build `%c`/`%x`/`%X` lazily, as d3 does.
- **C119** `utcFormat(-0.5,…)` gives `1969-12-31 23:59:59.999` (Vega: `1970-01-01 …000`); `utcFormat(1.5,'%Q')` gives `1.5`; `millisecond.every(10).ceil(0.5)` gives 0, below its input. *Fix:* TimeClip once at format's exported entry points.
- **C120** Africa/Monrovia 1972-06-01: `%j %U %W` gives `153 22 22` in aster and `152 21 21` in d3; aster's own `Interval.Count` agrees with d3. *Fix:* derive these numbers from `Interval.Count`.
- **C121** `WithTimezone("America/New_York")` and `String(date)` print `(EST)`; V8 prints `(Eastern Standard Time)`. The divergence is noted only in a code comment. *Fix:* a CLDR long-name table, or document it in the WithTimezone godoc.
- **C122** In an orthographic LineString with a `"x"` coordinate, aster emits `LNaN,NaN` and polygons lose their clip arc, because the code tests `== 0` where d3 tests `!determinant`. *Fix:* `!truthy(determinant)`; the reviewer verified it makes the output identical to d3.
- **C123** `"2000-01-01\u0085"` parses in aster; V8 gives NaN. A NUL does not end the input. The 2026-10-11 C100 fix covered only timeparse.go. *Fix:* `isJSSpaceRune`, and end at NUL.
- **C124** A 1 MB specifier with 128-byte month names builds a 64 MB guide label before the ledger sees it; scalehelpers.go:62-66 claims "about a megabyte". *Fix:* format through `appendMax` with the ledger's room.

**Transforms**
- **C125** `nest` with a tuple `{k:"a", values:[…]}`: d3 makes children; aster makes a leaf. A string `values` throws upstream and renders here. *Fix:* apply the children accessor to leaves, or document it.
- **C126** Pivot `op: count` counts rows whose value is NaN (node x=1, aster x=2); `limit:-1` is ignored, where upstream's `slice(0,-1)` drops the last column. *Fix:* follow upstream's semantics.
- **C127** Impute `median` over `"", 10, 20` gives 15 in aster and 10 in node. *Fix:* use d3-array's numbers filter.
- **C128** `exponential` over the strings "1","2","4" at 0.5 gives 3 in aster and 0.1508… in node (concatenation). Params `[0.5, 0]` keep 0.5. *Fix:* keep raw values, and assign `expR` unconditionally.
- **C129** Pie `sort` over 80 tuples with missing values gives 27 different start angles, because aster uses `slices.SortStableFunc` where V8 uses TimSort. *Fix:* `jssort.Sort` for all n.
- **C130** `fields:[a,b]`, `ops:[sum]` gives `sum_a` and drops b; upstream errors "Unmatched number of fields and aggregate ops." *Fix:* reproduce the check.
- **C131** The regression-skip, log-extent and timeunit inferUnits warnings are never reported (node logs 3; the aster CLI prints none). *Fix:* thread `warn` into these transforms.
- **C132** `base: 0.5`, extent [0,10]: upstream makes 20 bins; aster errors "base must be greater than 1". *Fix:* rely on the bounded step search.
- **C133** A force node with `x:1e309` hangs node, while aster silently drops that node's position. The wordcloud spiral cap silently drops words on boards above ~11k px. Both contradict "exceeding one is an error". *Fix:* return ErrLimit, or document both in limits.md.
- **C134** `density` over the reversed extent [10,-10] makes 244 points against 41 reserved rows (a mixture: 819). The excess is charged only afterwards. *Fix:* reserve incrementally.
- **C135** countpattern lists "constructor" and "toString" (upstream drops them); pivot, kde, quantile and impute treat prototype-named keys as ordinary strings, where upstream drops or throws. *Fix:* owner's call (upstream bug); either a plain-object key helper, or the divergence list.
- **C136** Lookup with `values: []` and no `as` errors "Missing output field names."; upstream passes rows through. *Fix:* distinguish nil from empty.

**Scale and jsmath**
- **C137** Against node 24 on x86-64, 17 of 18 jsmath functions differ on 0.02–0.75% of arguments (including `Math.log10(92)` and `exp(-656)`). The doc says "only a few functions near ties", and the documented `-live` check fails 17 subtests with no hint that this is expected. *Fix:* correct the doc, and make `-live` arch-aware. The underlying question is Design tension 5.
- **C138** `"interpolate":"number-array"` (or `transform-css`, `transform-svg`, `zoom`) fails the call with "unrecognized interpolator"; vega-scale resolves any d3 name. The doc comment lists `value`, which neither side supports. *Fix:* support `number-array`, and document the rest.

### 3.5 Info

- **C139** textcut's "at most n bytes" returns up to n+3 (the ellipsis); errors.md and limits.md say 1 KiB.
- **C140** `quantizePNG`/`quantizeOrRecodePNG` (pngopt.go:6-10) are test-only and exercise a different entry point than the API's `QuantizeOrRecodeImage`. Move them to a test file.
- **C141** `FileLoader.Close` on an unused loader opens its base directory in order to close it.
- **C142** api.md:67 and errors.md omit `WithPixelWorkLimit(0)` (and errors.md omits `WithProjection`) among the errors from New. "Any other `data:` URL goes through the Loader" is true only of Sanitize: a returned data URI is decoded without `Load` and without being charged (images.go:201-207).
- **C143** There is no `aster version`; `-version` selects the VL compiler. troubleshooting.md's `go list -m` does not work for a CLI install; `go version -m $(which aster)` does.
- **C144** `compile -timezone` is accepted and validated but cannot change the output (DateTimes compile to `datetime()`).
- **C145** cli.md:67 says messages are "prefixed `aster:`"; flag-package errors (for example a missing `-theme` file) are not, and print the full usage.
- **C146** CHANGELOG v0.2.0 names an exported `ErrPrivateAddress`; api.md:127 says no sentinel exists, and none is exported.
- **C147** `.gitignore` misses the 43 MB `aster` binary that `go build ./cmd/aster` writes. vendor-datasets runs MkdirAll before reading its manifest. "Works offline" needs a warm module cache. vendor-datasets cites "v6.4.0" examples (the corpus is 6.4.3).
- **C148** fmacheck.sh's comment says `filter*.go`, but its regex names three files. enginebench hard-codes 3 of the 8 dataset-URL patterns.
- **C149** `cp.deeper()` at normalize.go:880 discards its result: it charges work, but its depth check is on a copy. Use `cp = cp.deeper()` or delete the line.
- **C150** Projection-fit source dedupe uses `contains` (quadratic, as upstream): 16,000 geo layers take 2.6 s, with polls fine.
- **C151** The log-scale warning stringifies the whole domain (`jsval.Arr(domain).String()`) before `textcut` reduces it to 1 KiB. Use `logText`.
- **C152** `uriAllowed` lowercases with Unicode rules, so `Kelvin-sign:` and `İ` schemes are rejected where upstream allows them. Safe direction only.
- **C153** `TestNoRawMarkup` matches only `lit(x)` with an identifier callee, so `(lit)(s)` and a type alias pass it. No live instance exists.
- **C154** `{"b":1,"1":2}` round-trips in document order; `JSON.stringify(JSON.parse())` puts `"1"` first. Affects `aster compile` text and data key enumeration.
- **C155** A lone surrogate is U+FFFD via JSON but kept (WTF-8) in expressions, and `AppendJSON` writes WTF-8 bytes raw where `JSON.stringify` escapes them.
- **C156** `datum.values.map`, `'brighter' in rgb('red')` and `.constructor` on arrays, strings and colours read as undefined or false; upstream sees inherited members.
- **C157** raster.go:20-23 says unimplemented filter primitives draw transparent black; all of them are now implemented. Line 7's "matches resvg 0.45" is no longer the rule for filters (ADR 0015).
- **C158** `RecodeImage` re-encodes opaque images to identical bytes, and returns the paletted result without a size comparison.
- **C159** The PDF header says 1.4, but ActualText (used for 2026-10-11 C58 conflicts and colour runs) is PDF 1.5, and pdfdoc.go:133-136 claims nothing beyond 1.4 is used.
- **C160** `WithFontInstance(f, {"wght":50})` on a 100–900 font draws at 100 but answers to CSS weight 50; `slnt` is not read as oblique.
- **C161** UTC isoweek for years 0–99 does not reproduce vega-time's `Date.UTC` mapping, though other 0–99 quirks are deliberately reproduced.
- **C162** Fractional `grouping` sizes are truncated (`[2.5]`: `1,23,45,67` vs d3's `12,34,567`).
- **C163** `Projection.Copy` skips falsy params, a misreading of upstream's setter check; it has no engine caller.
- **C164** limits.md's fixed-bounds table lacks the graticule's 4,194,304-point refusal.
- **C165** TopoJSON `line()` pads to 2 where topojson-client pushes once. A non-object GeometryCollection member fails the load where upstream makes a null-geometry feature.
- **C166** A specifier with more than 4,096 `%c`/`%x`/`%X` silently drops the rest; the bound is not in limits.md.
- **C167** Bin and timeunit `interval: 0|null|""` disables the upper bound (upstream: only `false`). Label `offset:null` gives `[0]` (upstream `[1]`). Treemap `ratio:null` gives phi (upstream 1). Pie NaN `startAngle` stays NaN (upstream 0). Quantile of `[∞,∞]` is written as undefined (upstream NaN).
- **C168** scale/doc.go:36-37 says Pow/Exp come from Go's math; every transcendental there is jsmath.
- **C169** scale/doc.go carries private `log10` and `jsPow` copies of jsmath (bit-identical on 20,000 vectors). `jsRound` is duplicated in color, and discretizing.go:577's `jsCompare` orders strings by UTF-8 bytes, not UTF-16 units.
- **C170** About 400 lines of scale have no production caller: `Radial`, the d3 `TickFormat` family, `Basis*`, `Discrete`, `Zoom`. They are kept for the replay, which the package doc does not say. An fmacheck.allow entry guards code nothing runs.
- **C171** jssort says "V8 11.3 as shipped in Node 20"; the oracle pins node 24 (the ported Torque is unchanged).
- **C172** aster.go:369-370: `// Set only by the tests' signal sweep (export_test.go).` sits above `SignalWrites: signalWritesFrom(ctx)`, but `withRender` sets the same context value for every public call with `WithSignal` (aster.go:276-296). The comment predates `WithSignal` going public.

---

## 4. Design tensions

These are the five structural issues behind most of the findings above. For each, the alternative I would weigh is at the end.

### T1. "Charged before allocating" is a per-site convention, so the bound holds only where someone remembered to charge
ADR 0010 states the rule well, and the Vega operator layer, the expression builders and the rasterizer's canvases follow it carefully. But the rule is enforced by convention at each allocation site, and whole stages never joined it:
- The **Vega-Lite compiler** meters steps and never bytes (C3, C6, C9, C10, C11).
- **jsval's walkers** (`AsString`, `Equal`, `Relate`, `AppendJSON`) are unmetered and called from about 550 sites (C1, C13).
- **Expression-environment methods** that *retain* Go state (`modify`'s pending sets, `geoShape` handles) sit outside the string budget (C4, C5).
- The **SVG writer** checks its cap between items (C7).
- **SVG-input parsing, CSS and text layout** charge nothing proportional to their work (C2, C8, C12, C22, C23).
- **Concurrent fetches** snapshot an allowance instead of reserving it (C19).

Every 2026-10-11 fix closed one site. This audit found eleven more sites of the same shape. Each is quadratic or fan-out *inside one allocation site*, so per-element charging elsewhere cannot see it.

*Alternative to weigh:* make the unbounded form the hard one to write:
- Use a `budget.Builder` (a strings.Builder that charges and polls) and ledger-aware collection helpers as the only way to grow input-proportional buffers. Back that with a lint, in the style of `fmacheck`/`recursionaudit`, that flags `strings.Builder`/`append`/`make` on input-sized values in engine packages unless allowlisted.
- Give the compiler and jsval a ctx+ledger parameter, and keep an unmetered form only for parse-time, tree-shaped values.
- Add hostile *shapes*, not just hostile sizes, to the bounded corpus and the metering guard: shared-reference DAGs, k-dotted paths, `$`` replacements, class-token fan-out, selections × views.

### T2. JavaScript value semantics are collapsed into Go types at the boundary
The engine reproduces V8 bit for bit where it set out to (numbers, sort, Math). But many sites read a JS value through the nearest Go convenience:
- `AsString()` where upstream uses `===`, `Set.has` or `switch` (C40, C91);
- `AsString()`+`Join` where upstream uses `Array.prototype.join` (C86);
- Go maps where upstream uses plain objects (C80, C81, C88, C135);
- `strings.ToLower`/`TrimSpace`/`unicode.IsSpace` where upstream uses `toLowerCase`/`trim` (C80, C90, C123);
- strict `Items()` where upstream reads any array-like (C34);
- `== 0` where upstream uses `!x` (C122);
- `""` where upstream uses the key `"undefined"` (C89).

Exact helpers already exist (`jsRealm`, `omap`, `isInheritedKey`, `joinItem`, `jsLower`, `jsKey`), but each is opt-in and some are package-private. That is why the nightly differential keeps finding one instance at a time, and why the uncommitted seed-20742 fix is instance-shaped (C41).

*Alternative to weigh:*
- A small exported `jsx`-style package that makes the choice explicit: a `jsName` with `.Strict()`/`.Key()`, `JSLower`/`JSTrim`, `ArrayLike(v)`, `Join(v)`, and an `Obj` type for "upstream `{}` used as a map".
- A vet check forbidding `AsString()` as an operand of `==`/`switch`/`contains` in `internal/vegalite`.
- A mutator that derives mutations from the value it replaces (C54), so the differential can reach each class.

### T3. Differential gates define "agreement" coarsely, and some cannot fail
The oracle infrastructure is the project's main strength, and several of its equivalences are coarser than they look:
- "both error" is agreement even when the engine's error is a recovered panic (C50);
- `a|b` statuses accept either outcome on every platform (C14);
- a pixel tolerance applies to unit-box and degree quantities (C52);
- an oracle-environment failure is cached as upstream's answer (C51);
- the memory matrix accepts any outcome (C53);
- expectation entries for vanished cases are never flagged (C71);
- floors have ~50% slack (C72);
- the node version that defines "upstream" is not enforced (C67);
- the PR gate skips all of it, invisibly (C78).

None of these is a bug today, but together they mean a regression in several areas would pass CI. The wordcloud transform is unchecked by anything (C14).

*Alternative to weigh:*
- Make agreement structural: compare error *kind* (thrown TypeError vs internal error vs limit), and key platform alternatives to the oracle's version string.
- Give the oracle a structured response (`answer` vs `oracleErr`, the latter never cached), and give every tolerance a unit.
- Share a vacuity helper ("≥ N compared, and each case reached the property it exists for").
- Pin node by refusing a mismatched version.

### T4. Identity is reconstructed from values instead of carried
Upstream relies on identity everywhere: tuple ids in change sets, `stableCompare` tie-breaks, InternMap by reference, and opaque handles that are JS objects. Aster drops identity at several boundaries and rebuilds it:
- `modify()` matches by field equality (C33) and keeps per-call maps (C5);
- stack and hierarchy sorts don't tie-break by id (C36);
- ordinal domains scan linearly for by-reference values (C25);
- `internKey` stringifies (C102, and C1's first path);
- internal handles are JSON a spec can spell (C92, C4).

*Alternative to weigh:* a first-class identity API in jsval (`RefKey(v)` that is hashable and O(1)), tuple-id change sets at the few observable places (`modify`/`setdata`, collect, stack, hierarchy), and handles as Go values carried beside the JSON.

### T5. Three readers of the same SVG, and two notions of "which V8"
- **Three readers.** Layout, PNG and PDF each turn font and paint properties into their own structures. PNG rebuilds a CSS string with weight rounding (C31), and PDF mirrors stream state that every caller must reconcile (C30). svgpdf's limits are fixed while every other stage scales with `WithMemoryLimit` (C44). *Alternative:* one shared reader from SVG presentation attributes to `text.CSSFont`/paint, used by both back ends; a sweep test asserting face(layout) = face(PNG) = face(PDF); one `paintObject` primitive in svgpdf that always sets alpha, blend and mask.
- **Which V8.** jsmath matches arm64 V8, where clang contracts to FMA. Node on x86-64 Linux, where CI's oracle and most server deployments run, differs on 0.02–0.75% of transcendental results in 17 of 18 functions (C137). *Alternative:* make it a conscious default: the current platform-independent choice, documented with measured rates, or a build-time x86-64 mode. Whichever is chosen, keep the other as a recorded baseline.

---

## 5. Expectation gaps

"Expected X, found Y", from the point of view of an API consumer, operator or contributor.

**Bounds and safety**
- Expected `WithMemoryLimit(n)` to bound a call's memory to roughly the documented "about nineteen times the spec". Found sub-kilobyte to 260 KB specs reaching 0.9–3 GB, or an OOM kill, through:
  - the VL compiler (C3, C9, C10, C11);
  - expression state (C4, C5);
  - jsval stringification (C1);
  - SVG output (C7);
  - SVG-input parsing (C8).
- Expected `WithTimeout` to stop SVG-input parsing, CSS matching, crossfilter, facet grouping and the z-sort within about a poll interval. Found overruns of 2–50× (C2, C12, C21, C22, C24).
- Expected `MaxBytes`/"SVG output 128 MiB | n/4" to bound the returned document. Found any single item unbounded (C7).
- Expected "100,000,000 selector-matching steps" to bound CSS time and memory. Found 1.16 GB and 1m45s within it (C2, C12).
- Expected "64 system font faces loaded at once" to hold for PNG and PDF. Found both caches pinning evicted faces (C27, C113).
- Expected the loaded-bytes allowance to hold while bytes are read. Found it checked after 8 parallel reads (C19).
- Expected "the public API recovers panics as a last resort" to cover a buggy Loader. Found a process crash for images (C15).
- Expected the SSRF guarantee with my own `*http.Transport` to match the default one. Found it post-connect, with the address and port state in the error (C18).
- Expected passing a shared `*http.Client` to share its pool. Found a clone per HTTPLoader that is never closed (C28).

**Fidelity**
- Expected PDF text to be searchable (pdf.md:3). Found nothing extractable for any CFF/OTF font in the default mode (C43).
- Expected PDF to fail rather than silently differ. Found text stroke and group opacity drawn differently (C42, C115), and blend alpha leaking between siblings (C30).
- Expected `VegaLiteToPDF` to render what `VegaLiteToPNG` renders. Found a fixed 64 MiB SVG bound with an "SVG input" message (C44).
- Expected text never to overflow (fonts.md:3). Found PNG choosing a different face for fractional weights (C31).
- Expected `"Calibri Light"` / `"Microsoft JhengHei"` with `WithSystemFonts` to resolve. Found one name indexed per face (C45).
- Expected one-element-array keywords to "fail safe" (the 2026-10-14 parking note). Found silent different charts (C40).
- Expected `config.locale.number.grouping: "3"` to group. Found the integer part deleted (C34).

**CLI and docs**
- Expected `aster svg chart.vl.json` to render the file, or to fail fast. Found it waits on stdin (C49).
- Expected `-font Inter=…` to make the chart use Inter. Found no effect without the spec naming Inter (C68).
- Expected `aster compile` to equal `VegaLiteToVega`'s text. Found HTML-escaped strings (C69).
- Expected the counts in testing.md to be current. Found them drifted a second time (C61).
- Expected CONTRIBUTING's oracle command to work on a fresh clone. Found it needs two more scripts (C60).

**Contributor tooling and gates**
- Expected `make check` to protect me from the wrong node. Found it runs under any node (C67).
- Expected `go test -short` to tell me what it skipped. Found silence (C78).
- Expected `ASTER_ORACLE=require` to fail if part of the oracle is missing. Found the resvg gates passing with 0 comparisons (C51).
- Expected `differ|ok` to mean one platform each. Found "either, anywhere" (C14).
- Expected the nightly type-confusion search to find compiler panics. Found them counted as agreement wherever node throws (C50).
- Expected the documented `-live` jsmath check to pass on my x86-64 machine. Found 17 failing subtests (C137).

**API shape**
- Expected `WithSignal` to set the state *before* the chart is rendered (RenderOption godoc: "sets a top-level signal … before the chart is rendered"). Found the spec fully run at default values first, then once more per signal (view.go:329-344). Two consequences follow (traced in view.go, not reproduced):
  - an error at the default value (a data load, an expression) fails the call even when the signal would avoid it;
  - three signals cost four runs.

  This matches `view.signal()` on a running view, but the godoc's "before" reads otherwise.
- Expected nil options to be ignored, as `WithLoader(nil)`/`WithContext(nil)` are. Found a panic outside any recover (C55).
- Expected invalid per-call options to fail before any work. Found them checked after the full render (C56).

---

## 6. Open questions

These need the owner. Code alone cannot settle them.

1. **Policy at upstream's own limits.** Should outputs above V8's string limit (C1, C3, C6) fail with upstream's `RangeError: Invalid string length`, keeping parity on both sides of the limit, or with `ErrLimit` at aster's smaller budgets? This decides how the compiler and jsval byte meters behave at the edge.
2. **Is SVG input meant to sit under `WithMemoryLimit`?** security.md says the attacker controls it, yet `MaxInputBytes`/`MaxElements` are fixed, and the svgpdf bounds are fixed even for Vega-generated SVG (C8, C44). Either the constants are the contract and limits.md should say so, or they should derive from n.
3. **Type-confusion scope.** Fixing C40/C91 and adding value-derived mutations (C54) reverses the 2026-10-14 decision to park one-element-array keywords. The premise of that decision (fail-safe) does not hold. Is parity on schema-invalid input that *compiles* still wanted (ADR 0013), and should the seed-20742 diff (C41) wait for the class fix?
4. **Vega input policy.** Should the Vega runtime fail where upstream throws, as ADR 0013 requires of Vega-Lite (C48), or is its leniency deliberate? The same question applies to upstream bugs aster "fixes" (C125's string `values`, C136, C135's prototype keys).
5. **Which V8 is "upstream"?** Is matching arm64 V8 a product decision, or an artefact of where the vectors were first recorded (C137, T5)?
6. **Is a Loader trusted code?** If its panics may crash the process, security.md should say so; otherwise C15 is the gap. The same question applies to a Loader's `Close` (C17).
7. **Should a failed data load default to a warning,** which is upstream's log level and what a browser shows, rather than a fatal `*LoadError`? The current choice is documented and deliberate; reviewer 07 notes the naming mismatch.
8. **Should resvg-only reference gates still run** now that ADR 0015 lets filters follow the spec over resvg? Fixing C51 makes them able to fail again, which may surface stale expectations.
9. **COLR inverted-mask forms** are cached per glyph size and turn, but written in absolute page coordinates (svgpdf colour.go:111). Reused at another position, the mask would be set under a non-identity transform. This needs Quartz or PDFium to check.
10. **Colour-font SVG glyphs** (colour.go:689-716) are gunzipped up to 256 MiB uncharged and re-parsed on every use when larger than the 64 MiB cache. This is reachable only via `WithFont`. It was traced, not reproduced (PLAUSIBLE); a reproducer would settle its severity.
11. **Can array- or object-valued ordinal domains arise** from Vega-Lite compilations with realistic data? That decides whether C25 is only a DoS concern or a real-chart performance issue.
12. **For ulp-level divergences** (C37 hierarchy sums, C104 parseInt), is bit-identity in data and tooltips a goal, or only in the rendered SVG at its printed precision?
