# Aster codebase audit — 2026-07-07 (rev 2)

> **Deprecated:** this audit is of the QuickJS/WebAssembly engine (JS bridges, polyfills, the resvg WASM shim), which was removed in d1b6046 on 2026-10-01. None of its findings apply to the current code; see [docs-audit-2026-10-11.md](docs-audit-2026-10-11.md) and [ADR 0001](../adr/0001-pure-go-engine.md).

Adversarial, full-read audit of the `aster` library, CLI, WASM bridges, JS
polyfills, Rust shim, and build tooling at commit `7054288`. Scope: every
non-vendored `.go`/`.js`/`.rs`/build/doc file. This revision **supersedes the
earlier 2026-07-07 draft**: the codebase has since absorbed almost all of that
draft's findings (see §7 for the disposition of each), so everything below was
re-derived from the current tree. Findings marked CONFIRMED (empirical) were
exercised against the real runtime with throwaway probes; CONFIRMED (traced)
follow unambiguously from the quoted code; PLAUSIBLE need a runtime/network
condition not exercised here.

> **Remediation (2026-07-08):** findings addressed in the stacked PRs
> #20 (C1), #21 (C3/C4/C5/C8-part/C20), #22 (C2/C8-part/C9/C10/C19),
> #23 (C8-part/C12/C13/C15), #24 (C11/C17), #25 (C6/C7/C14/C16).
> C18 (CI): won't-fix — owner decision, no GitHub Actions for this repo
> (PR #26 closed unmerged).

---

## 1. Summary table

| ID | Sev | Area | Issue | Location | Status |
|----|-----|------|-------|----------|--------|
| C1 | **High** | Affordance / correctness | `WithTheme` is silently ignored for every config key Vega-Lite bakes into the compiled spec — `background`, `view.continuousWidth/Height`, … — because the theme is applied at `vega.parse`, never passed to `vegaLite.compile` | `internal/js/bridge.js:123-126`, `internal/runtime/runtime.go:397-403` | CONFIRMED (empirical) |
| C2 | **Med** | Lifecycle | Render after `Converter.Close()` → misleading `"WASM panic: … nil pointer dereference"`; `SVGToPNG` after Close silently *works* and leaks a fresh WASM runtime | `internal/runtime/runtime.go:423-435`, `aster.go:199-208` | CONFIRMED (empirical) |
| C3 | **Med** | Resource bounds | `HTTPLoader.Load` reads the response with an uncapped `io.ReadAll`; no size limit anywhere between an untrusted spec and process memory | `loader.go:111` | CONFIRMED (traced) |
| C4 | **Med** | Timeout coverage | `Sanitize` bridge callback gets `context.Background()` (no deadline) while `Load` gets one; with `BlockPrivateNetworks` a hung DNS lookup stalls a render past `WithTimeout`, unpreemptable by the watchdog | `internal/runtime/runtime.go:144-146`, `loader.go:173-181`, `internal/quickjs/quickjs.go:52-57` | CONFIRMED (traced) |
| C5 | **Med** | Affordance | `HTTPLoader.Load` silently discards a caller-supplied `http.Client.CheckRedirect` policy when installing its own | `loader.go:93-99` | CONFIRMED (traced) |
| C6 | **Med** | Build integrity / DX | `make build/test/bench` depend on `vendor-js` → every build hits jsDelivr and rewrites 111 *committed* files; `make clean` deletes committed sources; `bench-wazero.sh` still claims modules are "gitignored" | `Makefile:23-36,44`, `scripts/bench-wazero.sh:44` | CONFIRMED (traced) |
| C7 | **Med** | Test correctness | `pngRMSE` sums four squared channel diffs in `uint32`; the sum wraps for strongly differing pixels, understating RMSE up to ~3× — exactly the regressions the threshold exists to catch | `png_test.go:249-257` | CONFIRMED (empirical) |
| C8 | Low | Docs | README ×2 still claims the `structuredClone` polyfill drops `undefined` (fixed); `loader.go:19` references nonexistent `AllowHTTPLoader`; `WithRecodePNG` missing from README PNG-options table; `BlockPrivateNetworks` absent from README loader docs | `README.md:261,292`, `loader.go:19` | CONFIRMED (traced) |
| C9 | Low | Memory safety (guest) | `alloc_mem` result never checked for NULL in Go; a failed guest allocation (huge SVG/font) leads to `Memory().Write(0, …)` scribbling over guest low memory; `alloc(0)` is Rust-UB for empty input | `internal/resvg/renderer.go:142-147,172-176,202-207`, `resvg-wasm/src/lib.rs:21-24` | PLAUSIBLE |
| C10 | Low | Lifecycle | resvg `Renderer` has no dead-latch: after a WASM trap it stays "alive" returning low-level errors (quickjs got this treatment; resvg didn't); last PNG stays pinned in guest memory between renders | `internal/resvg/renderer.go:199-227` | CONFIRMED (traced) |
| C11 | Low | CLI affordance | `-timeout 0` cannot disable the timeout (library supports 0 = unlimited); negative durations silently ignored | `cmd/aster/main.go:97-99` | CONFIRMED (traced) |
| C12 | Low | Incoherence | `setInterval` polyfill fires exactly once (it *is* `setTimeout`); README's polyfill list omits `setInterval` entirely | `internal/runtime/runtime.go:233-238`, `README.md:260-264` | CONFIRMED (traced) |
| C13 | Low | Polyfill fidelity | `structuredClone` polyfill: cloning a `DataView` throws `TypeError` (`new DataView(dataView)`); functions/symbol-keyed props pass through where the spec throws `DataCloneError`; class prototypes are dropped | `internal/runtime/runtime.go:190` | PLAUSIBLE |
| C14 | Low | Build tooling | `vendor-js` import regex `([^@]+)@` cannot match scoped npm packages (`@scope/pkg`); a future scoped transitive dep would be silently skipped and only fail at `runtime.New` module load | `cmd/vendor-js/main.go:80-83` | PLAUSIBLE |
| C15 | Low | Latent bug | `ParseCSSFont` accepts `pt`/`em` size suffixes but treats them as `px` (no unit conversion); unreachable from Vega today (bridge always sends `px`) but the exported-in-package API lies | `internal/textmeasure/textmeasure.go:189-195` | CONFIRMED (traced) |
| C16 | Low | Dead code | `internal/textmeasure/fonts/dejavu/embed.go` embeds 8 DejaVu faces that nothing imports — tests read the same TTFs from disk via `os.ReadFile` | `internal/textmeasure/fonts/dejavu/embed.go`, `aster_test.go:382-396` | CONFIRMED (traced) |
| C17 | Low | Silent misconfig | `WithTimezone("Europe/Madrid")` is accepted silently and simply skips the UTC polyfill; no validation, no error, no documented behavior for the non-UTC case beyond "no effect" | `options.go:130-138`, `internal/runtime/runtime.go:264-290` | CONFIRMED (traced) |
| C18 | Low | DX | No CI configuration anywhere in the repo (no `.github/workflows`, no alternative), despite a 600+-spec regression suite that exists precisely to catch drift | repo root | CONFIRMED (traced) |
| C19 | Low | Doc gap | PNGs of specs with remote image marks render silently blank (resvg-WASM has no network); discoverable only from a test-skip comment | `png_test.go:287`, `README.md` (absent) | CONFIRMED (traced) |
| C20 | Low | Boundary fidelity | Loader payloads cross the JS bridge as strings (`std.loadFile` → UTF-8); binary responses would be mangled — currently unreachable (Vega loads text formats; images aren't fetched in SVG mode) but nothing guards it | `internal/quickjs/bridgefs.go:102-106`, `internal/quickjs/bootstrap.go:52-66` | PLAUSIBLE |

Counts: **1 High, 6 Medium, 13 Low.** 17 CONFIRMED, 3 PLAUSIBLE.

---

## 2. System map

**What it is.** A pure-Go, CGO-free renderer: the real Vega/Vega-Lite JS
runtime runs inside QuickJS-NG (WASI reactor, driven by `andsifr`, a wazero
fork), text metrics come from Go (`go-text/typesetting` HarfBuzz shaping), and
PNG rasterization is resvg (Rust → WASM). Both WASM binaries and all 111
vendored JS modules are committed, so `go get` + `go build` genuinely work
offline — the go-gettable story holds up.

**Real execution paths.**

- `aster.New(opts…)` → `newFontPlan` (single source of truth for fonts across
  both pipelines — `fonts.go:18-23`, a clean design) → `textmeasure.Measurer`
  (unless disabled) → `runtime.New`, which validates the version key against
  `versions.json` (`runtime.go:90-95`), installs polyfills, loads every
  vendored module in manifest order, then `bridge.js`. resvg is lazy
  (`sync.Once`) on first PNG call.
- `VegaLiteToSVG(spec)` → spec is JSON-encoded into a **string literal** via
  `jsStringLiteral` (`runtime.go:456-462` — `json.Marshal`, so `${…}`,
  backticks, quotes are inert; verified by `injection_test.go`) and passed as
  a *data argument* to `vegaLiteToSvg(specJSON, theme)` in an inline ES
  module. The old template-literal injection is fully retired.
- `vegaLiteToSvg` (bridge.js:123-126) = `vegaLiteToVega(spec)` **then**
  `vegaToSvg(vgSpec, theme)`. The theme is only consulted in the second step —
  the root of C1.
- JS→Go calls travel as reads of a synthetic WASI filesystem at `/aster`
  (`bridgefs.go`): `std.loadFile("/aster/<kind>/_<arg>…")`, long args chunked
  through a "stash". Responses are `"O"+payload` / `"E"+message`. Single-
  threaded by construction; the stash lifecycle (accumulate → consume on next
  non-stash open) is coherent, including the mid-upload-failure path.
- Timeout = watchdog timer that `CloseWithExitCode`s the module
  (`quickjs.go:310-319`); `evalModule` detects `r.rt.Closed()` and latches
  `crashed`, returning the clear `errRuntimeCrashed` sentinel on subsequent
  calls (`runtime.go:436-444`). This works — with the two gaps in C2/C4.
- `SVGToPNG` → validate scale (`aster.go:176-178`) → lazy resvg init with the
  fontPlan's fonts + generic-family mapping → alloc/write/render/read →
  optional `recodePNG` (a genuinely careful lossless recompressor).

**Key invariants and where they hold.**

- *Specs and themes are inert data.* **Holds** (jsStringLiteral both places;
  regression-tested).
- *Loader is the only egress; policy holds across redirects.* **Holds**:
  `checkURL` runs on the initial URL and every redirect hop, `Load` is
  self-defending independent of `Sanitize` ordering, and
  `BlockPrivateNetworks` exists with honest DNS-rebinding caveats in its
  docs. Residual gaps are resource-bounds (C3) and deadlines (C4), not policy.
- *One font truth for both pipelines.* **Holds** (`fontPlan`; regression-
  tested by `TestPNGSansSerifFamilyHonored` / `TestPNGMonospaceFamilyHonored`).
- *Themes affect rendering like they would in vl-convert.* **Violated** (C1).
- *A dead Converter says so.* **Half-holds**: timeout → latched (tested);
  explicit `Close()` → one panic-shaped error first (C2); resvg → never (C10).
- *Deterministic output.* UTC polyfill + `resetSVGDefIds()` per render +
  reproducible WASM builds (pinned toolchains, `--locked`, byte-identical
  rebuilds) + a test pinning `quickjs.Version` to the Dockerfile ARG. Solid.

---

## 3. Findings

### Correctness / affordance

**C1 — `WithTheme` silently ignored for VL-compiled config (High, CONFIRMED empirical).**
`bridge.js:123-126`:

```js
export async function vegaLiteToSvg(specJSON, theme) {
  const vgSpecJSON = vegaLiteToVega(specJSON);   // compile WITHOUT theme
  return await vegaToSvg(vgSpecJSON, theme);     // theme applied to vega.parse
}
```

`vegaLite.compile` bakes resolved config into its output: the compiled Vega
spec always carries an explicit `"background": "white"`, and view sizing
(`view.continuousWidth/Height`) is consumed entirely at compile time. An
explicit spec value beats `vega.parse` config, so those theme keys do nothing.

Empirically (VL 6.4, continuous scatter spec):
- `WithTheme({"background": "red"})` → output still `<rect … fill="white"/>`.
- `WithTheme({"view": {"continuousWidth": 400, "continuousHeight": 350}})` →
  chart stays 349×347.
- Control: `WithTheme({"axis": {"labelFontSize": 23}})` **does** apply
  (font-size 10px → 23px) — so the plumbing works; only compile-time keys die.

Impact: every published Vega theme (`vega-themes`: `dark`,
`fivethirtyeight`, `ggplot2`, …) sets `background`; a user applying one gets a
white-background, default-size chart with themed marks and no error. vl-convert
passes the config to the Vega-Lite compiler, so this also silently diverges
from the tool aster benchmarks itself against.

*Direction:* pass the theme into the compile step —
`vegaLite.compile(vlSpec, {config})` in `vegaLiteToVega`/`vegaLiteToSvg` (and
keep applying it at `vega.parse` for the pure-Vega path). Note
`VegaLiteToVega()` output would then also reflect the theme; decide and
document whether `compile` should honor it too.

**C2 — Use-after-Close: one lie, then a leak (Med, CONFIRMED empirical).**
`runtime.Close()` nils `r.rt` (`runtime.go:122-125`); `evalModule` only
checks `r.crashed`, so the first render after `Converter.Close()` nil-derefs,
is caught by the panic recovery, and surfaces as
`aster/runtime: WASM panic: runtime error: invalid memory address or nil
pointer dereference` — indistinguishable from a real engine crash. (The
*second* call correctly reports `errRuntimeCrashed`.) Meanwhile
`SVGToPNG` after Close **succeeds**: `pngOnce` hasn't fired, so Close skipped
the nil `pngRenderer`, and the post-Close call instantiates a brand-new resvg
wazero runtime that nothing will ever close. Verified: after `Close()`,
`SVGToPNG` returned a valid 155-byte PNG.

*Direction:* give `Converter`/`Runtime` an explicit closed state: `evalModule`
returns "converter is closed" when `r.rt == nil`, and `pngRendererInit`
refuses after Close (a `closed` bool checked in both, set in `Close`).

**C7 — `pngRMSE` overflows and understates exactly when it matters (Med, CONFIRMED empirical).**
`png_test.go:254`:

```go
sum += float64((ar-br)*(ar-br) + (ag-bg)*(ag-bg) + (ab2-bb2)*(ab2-bb2) + (aa-ba)*(aa-ba))
```

`RGBA()` returns `uint32` in [0, 65535]. Each squared diff individually fits
in 32 bits (two's complement makes `(ar-br)*(ar-br)` correct even when
`br > ar` — that part is fine), but the **sum of four** can exceed 2³² and
wraps. Verified: a black-vs-white opaque pixel contributes 4 294 574 083
instead of 12 884 508 675 — a 3× understatement. Perverse property: the more
different two renders are, the more the metric under-reports; a structurally
broken render (inverted colors, shifted layers) could slide under the
2000 threshold. Fix: `d := float64(ar) - float64(br); sum += d*d; …`.

### Boundary & resource safety

**C3 — Unbounded response body (Med, CONFIRMED traced).** `loader.go:111`
`io.ReadAll(resp.Body)` with no `MaxBytesReader`/limit. A hostile or broken
server (or an attacker-controlled URL in a spec, when HTTP loading is on)
can stream gigabytes; within the render timeout window on a fast link that's
process-OOM territory. `README.md:238` recommends `WithMemoryLimit` "if
running untrusted specs", but that caps the **JS heap**, not this Go-side
buffer. *Direction:* an `HTTPLoader.MaxResponseBytes` (sane non-zero default,
e.g. 64 MiB) enforced with `io.LimitReader`.

**C4 — Deadline coverage is asymmetric (Med, CONFIRMED traced).**
`bridgeConfig` (`runtime.go:135-146`) wraps `Load` in
`context.WithTimeout(cfg.Timeout)` but hands `Sanitize`
`context.Background()`. `HTTPLoader.Sanitize` with `BlockPrivateNetworks`
does live DNS (`loader.go:173-181` → `LookupIPAddr`). The eval watchdog
cannot preempt an in-flight host call (`quickjs.go:52-57`: "the deadline
takes effect at the next host-call boundary"), so one hung resolver blocks
`VegaLiteToSVG` indefinitely despite `WithTimeout`. Compounding it,
`FallbackLoader.Sanitize` throws away the ctx it receives
(`loader.go:322-323`: `ctx := context.Background()`) so even a
caller-supplied deadline dies at that boundary. *Direction:* thread the
timeout ctx into `Sanitize` exactly as for `Load`; delete the
`context.Background()` in `FallbackLoader.Sanitize`.

**C5 — Caller's redirect policy silently replaced (Med, CONFIRMED traced).**
`loader.go:93-99` shallow-copies the client and overwrites `CheckRedirect`.
A caller who configured `NewHTTPLoader(&http.Client{CheckRedirect: neverFollow})`
gets redirects followed anyway (up to 10), subject only to aster's policy. The
copy-don't-mutate instinct is right; the override should compose:
run `l.checkURL` first, then delegate to the base client's `CheckRedirect` if
non-nil.

**C9 — Guest allocation failures unchecked (Low, PLAUSIBLE).**
`lib.rs:21-24` returns whatever `alloc` gives — NULL on OOM — and every Go
call site (`renderer.go:142-147,172-176,202-207`) uses the pointer without a
zero check. wasm address 0 is writable memory, so an OOM-sized SVG turns into
a silent write over the guest's low memory rather than an error. Also
`Layout::from_size_align(0, 1)` + `alloc` is documented UB for zero-size
(empty SVG reaches it; empirically it currently fails cleanly downstream:
`SVGToPNG("")` → "SVG parse error … does not have a root node"). *Direction:*
`if ptr == 0 { return error }` in Go; skip the alloc entirely for zero-length
input.

**C20 — Binary payloads would be mangled crossing the bridge (Low, PLAUSIBLE).**
Loader responses return as `"O" + string(data)` read via `std.loadFile`,
which decodes UTF-8 (`bridgefs.go:102-106`). Vega's current formats (JSON,
CSV, TSV, TopoJSON) are text, and image marks in SVG mode embed hrefs rather
than fetching — so nothing breaks today. But the `Loader` interface advertises
`[]byte`, inviting arrow/binary loaders that would corrupt silently.
*Direction:* document text-only, or base64 the payload when it isn't valid
UTF-8.

### Incoherences & lifecycle

**C6 — Vendored modules: committed *and* rebuilt on every make (Med, CONFIRMED traced).**
Commit `b7df56f` committed all vendored JS "to make aster go-gettable", but
`Makefile:23-36` still has `build: vendor-js`, `test: vendor-js`,
`bench: vendor-js` — every `make test` needs network, re-downloads ~108
modules from jsDelivr, and rewrites tracked files (a CDN-side change lands as
an unexplained dirty tree, or worse, silently different test subjects).
`make clean` (`Makefile:44`) `rm -rf`s committed sources.
`scripts/bench-wazero.sh:44` still says "JS modules are vendored on demand and
gitignored". One artifact, three contradictory stories. *Direction:* drop the
`vendor-js` prerequisite from build/test/bench (keep the standalone target),
make `clean` not delete committed files, fix the script comment.

**C10 — resvg has no death latch (Low, CONFIRMED traced).** The quickjs side
got careful treatment (Closed()/crashed/sentinel); a resvg WASM trap mid-
`Render` leaves the `Renderer` nominally alive, every later call failing with
low-level wazero errors. Same medicine, smaller dose: latch on `Call` error
and return a "renderer is dead, create a new Converter" sentinel. Also
`RESULT_BUF` keeps the last PNG pinned in guest memory until the next render —
harmless for charts, worth a `clear()` after `readResult` if large renders
ever matter.

**C12 — `setInterval` runs once (Low, CONFIRMED traced).**
`runtime.go:233-238` aliases `setInterval` to `setTimeout`, i.e. a one-shot
microtask. For static rendering that's likely fine — but the long, honest
comment above `setTimeout` doesn't mention intervals, and README's polyfill
list omits `setInterval`/`clearInterval` entirely. Anything in the vendored
graph that polls via `setInterval` would silently run one iteration. State it
in both places (or drop the alias and let it be visibly undefined).

**C13 — structuredClone divergences (Low, PLAUSIBLE).** `runtime.go:190`
`if (ArrayBuffer.isView(v)) return new v.constructor(v)` — for a `DataView`
that constructor call throws `TypeError` (first arg must be a buffer).
Functions pass through by reference (spec: `DataCloneError`); prototypes of
class instances are flattened to plain objects; symbol-keyed props dropped.
None reachable from JSON-derived specs; all reachable from Vega internals
should upstream ever clone richer structures. A one-line `v instanceof
DataView` branch removes the sharpest edge.

**C16 — Dead DejaVu embed package (Low, CONFIRMED traced).** Nothing imports
`internal/textmeasure/fonts/dejavu`; the tests that need DejaVu read the TTFs
from that directory with `os.ReadFile` (`aster_test.go:384-393`). Either the
tests should import the package (dropping the fragile relative paths), or
`embed.go` should go. As-is it advertises a "bundled fallback" that isn't.

**C17 — `WithTimezone` accepts anything, does one thing (Low, CONFIRMED traced).**
Only `"UTC"` (or empty) installs the UTC polyfill; any other value skips it
with no error (`runtime.go:264-268`). In practice the WASM engine has no
tzdata so behavior is UTC-ish either way — meaning the option is a switch with
one position that looks like a dial. Godoc is honest; still, rejecting
unsupported values in `New` would convert a silent no-op into a contract.

### Documentation

**C8 — Doc drift & phantom API (Low, CONFIRMED traced).**
- `README.md:261` "`structuredClone` — partial (fails on some geo projection
  edge cases)" and `README.md:292` "The polyfill does not handle `undefined`
  values in objects, which affects a few geographic projection specs" — both
  describe the *previous* polyfill; the current one preserves `undefined` and
  those specs were removed from `knownFailures`.
- `loader.go:19` — "Use `AllowHTTPLoader` to permit HTTP(S) requests": no such
  identifier exists (it's `HTTPLoader`/`NewHTTPLoader`).
- README's PNG-options table lists only `WithScale`; `WithRecodePNG` exists
  and even has a CLI flag.
- README's loader section documents scheme/userinfo/allowlist enforcement but
  not the redirect re-validation or `BlockPrivateNetworks` — the two most
  security-relevant behaviors for anyone rendering untrusted specs.

**C19 — Remote images in PNG are silently blank (Low, CONFIRMED traced).**
resvg-WASM cannot fetch (`usvg` sees a bare href, no resolver, no network),
so a spec with `"mark": "image"` pointing at a URL renders SVG fine and PNG
with a hole. The only written trace is the `remote_images` test skip
(`png_test.go:287`). Belongs in README "Known limitations".

### CLI & DX

**C11 — Timeout floor (Low, CONFIRMED traced).** `cmd/aster/main.go:97-99`
applies `WithTimeout` only when `co.timeout > 0`, so `-timeout 0` (and any
negative value) silently falls back to the 30 s default. The library treats
`0` as unlimited; the CLI has no spelling for that. Long geo specs (the
README itself says 2-40 s; `geo_circle` ~41 s) can exceed 30 s, so "give me
no/one-hour timeout" is a real need: pass `-timeout 0` through, or document
that 0 means default.

**C14 — Scoped npm packages invisible to vendor-js (Low, PLAUSIBLE).**
`importPathRe = /npm/([^@]+)@([^/]+)/+esm` (`cmd/vendor-js/main.go:80`) can't
match `/npm/@scope/pkg@1.0.0/+esm` (name starts with `@`). Today's Vega graph
has no scoped deps; the day one appears, its import path is neither queued nor
rewritten, and the failure surfaces as an unresolvable module import when the
vendored bundle first loads. Cheap insurance: a post-rewrite scan that fails
the build if any `/npm/` string survives in emitted sources.

**C15 — CSS size units parsed, not converted (Low, CONFIRMED traced).**
`([\d.]+)(?:px|pt|em)?` (`textmeasure.go:193`) accepts `12pt` and measures it
as 12 **px** (pt = 1⅓px). Unreachable via bridge.js (always emits `px`), but
`ParseCSSFont` is the package's exported-looking seam and its docstring
advertises general CSS shorthand parsing. Either convert or reject non-px.

**C18 — No CI (Low, CONFIRMED traced).** The repo carries a 624-spec
regression corpus, RMSE-based PNG comparison, injection tests, and a
version-sync test — and nothing runs them on push. Given C6 (tests currently
need network via make; `go test ./...` alone does not), a minimal GitHub
Actions workflow running `go vet`, `golangci-lint`, `go test -short ./...`
would pay for itself the first time a vendored-module or font change lands.

---

## 4. Design tensions

**T1 — The theme boundary is drawn at the wrong stage.** Aster treats "theme"
as a Vega-runtime concern; Vega-Lite treats config as a compile input. Any key
the VL compiler consumes or bakes (background, sizing, and whatever future
compile-time config VL grows) silently vanishes (C1). The alternative — pass
config to `vegaLite.compile` and to `vega.parse` — matches vl-convert and
user expectations, at the cost that `VegaLiteToVega` output becomes
theme-dependent. That cost is real (aster's own SVG-comparison tests assume
theme-free compiles) but should be a decision, not an accident.

**T2 — Lifecycle by convention, and three different death models.** The
quickjs runtime latches death carefully (timeout → `Closed()` → sentinel);
`Converter.Close` half-latches (first call panics into a recover, PNG path
resurrects itself, C2); resvg never latches (C10). One `closed`/`dead` state
owned by `Converter` and consulted by every entry point would make all three
behave identically. Similarly, concurrency safety is enforced purely by a
README sentence; a cheap `atomic` "in-render" flag that panics with a clear
message would convert silent WASM memory corruption into a diagnosable misuse
error.

**T3 — `Sanitize` is three things.** It's a policy gate (HTTPLoader), a
rewriter (BaseURL resolution), and a routing probe (FallbackLoader calls every
child's `Sanitize` twice per fetch, discarding results the first time). That's
why ctx propagation slipped (C4) and why a side-effecting or expensive
`Sanitize` (DNS!) runs 2× per load under FallbackLoader. Splitting "can this
loader handle this URI" (cheap, pure) from "validate + rewrite" (may do I/O,
gets a ctx) would let FallbackLoader route without invoking the expensive
path, and make the deadline story uniform.

**T4 — Vendored artifacts are simultaneously source and build output (C6).**
Committed-and-regenerated works only if regeneration is rare, deliberate, and
verified (the resvg/quickjs Docker builds get this right: pinned, locked,
byte-reproducible, hash-checked by a test). The JS modules get the opposite:
regenerated on every build from a live CDN with no lockfile semantics beyond
"version pinned, bundler output assumed stable". Pick the resvg model:
regenerate only via explicit `make vendor-js`, and consider a manifest-hash
test so accidental regeneration is loud.

**T5 — The known-failures ledger is load-bearing but unversioned.** ~120
skips in `aster_test.go` encode real product decisions ("UTC-only", "mono
emoji metrics differ", "QuickJS formats Infinity differently") as test-file
comments. They're honest and specific — good — but they're also the *only*
place several user-visible limitations are recorded (C19), and nothing
distinguishes "expected-SVG artifact of the reference environment" from
"aster renders this wrong". A `docs/limitations.md` generated from or
cross-referenced with that table would turn tribal knowledge into contract.

---

## 5. Expectation gaps (expected X, found Y)

- **`WithTheme(vegaThemesDark)` renders a dark chart.** Found: white
  background, default size, dark-styled marks only; no error (C1).
- **A closed Converter fails closed.** Found: first SVG call reports a fake
  WASM panic; PNG calls succeed and leak a runtime (C2).
- **`WithTimeout(30s)` bounds a render at ~30 s.** Found: true for JS work and
  data loads, false for sanitize-time DNS, which is unbounded (C4).
- **`make test` = run the tests.** Found: also re-downloads 108 modules from
  a CDN and may dirty 111 tracked files; offline `make test` fails even though
  offline `go test ./...` succeeds (C6).
- **My custom `http.Client` semantics survive inside `HTTPLoader`.** Found:
  `CheckRedirect` is replaced wholesale (C5).
- **RMSE threshold 2000 catches gross PNG regressions.** Found: the metric
  saturates/wraps for gross differences and can under-report ~3× (C7).
- **README limitations reflect the code.** Found: two stale `structuredClone`
  claims; the actual limitation that replaced them (remote images blank in
  PNG) is undocumented (C8, C19).
- **`aster png -timeout 0` disables the timeout.** Found: means "default 30 s"
  (C11).
- **Where the audit expected rot, it found repair.** The previous draft's
  High/Med findings (spec injection, redirect SSRF, font-pipeline split,
  CLI gaps, version validation, timeout latching) are all genuinely fixed in
  the current tree, most with regression tests — see §7.

---

## 6. Open questions (not resolvable from code alone)

1. **Theme-at-compile semantics (C1):** should `VegaLiteToVega` also honor the
   theme (vl-convert-style), or only the render paths? This changes public
   output and the SVG comparison corpus.
2. **Threat model for specs:** trusted-internal or attacker-supplied? Sets the
   priority of C3 (body cap) and whether `BlockPrivateNetworks` should default
   on for `NewHTTPLoader`.
3. **Is `-timeout 0` = unlimited intended for the CLI (C11)?** The library
   supports it; the flag can't express it.
4. **Are the vendored JS modules meant to be reproducible?** jsDelivr `+esm`
   bundler output at a pinned version is assumed byte-stable; if that
   assumption is deliberate, a manifest-hash check would encode it (T4).
5. **Non-UTC timezone roadmap (C17):** if real tz support is planned (tzdata
   injection), keep `WithTimezone`; if not, consider failing fast on non-UTC.
6. **`setInterval` consumers (C12):** does anything in the vendored d3/vega
   graph schedule repeating timers whose single-shot collapse changes output?
   A grep of the vendored bundles would settle it.

---

## 7. Disposition of the earlier 2026-07-07 draft findings

All verified against the current tree; line references in the old draft no
longer match.

| Prior | Was | Now |
|-------|-----|-----|
| prev-C1 spec `${…}` injection | High | **Fixed** — `jsStringLiteral` (json.Marshal); regression-tested (`injection_test.go`) |
| prev-C2 redirect bypasses allowlist | High | **Fixed** — `checkURL` on every hop via `CheckRedirect`; tested. New residue: C5 (caller's CheckRedirect dropped) |
| prev-C3 theme spliced unescaped | Med-High | **Fixed** — `themeLiteral`; tested. New, deeper theme issue: C1 |
| prev-C4 PNG ignores default font family | Med | **Fixed** — `fontPlan` feeds both pipelines; tested |
| prev-C5 CLI missing png/scale/version/timeout/allow-domain | Med | **Fixed** — all present. Residue: C11 (`-timeout 0`) |
| prev-C6 version accepted unvalidated | Med | **Fixed** — validated in `runtime.New` with helpful error; `AvailableVersions` exported; tested |
| prev-C7 timed-out Converter looks alive | Med | **Fixed** — `Closed()` latch + `errRuntimeCrashed`; tested. Residue: C2 (explicit Close path) |
| prev-C8 no SSRF floor | Med | **Fixed** — `BlockPrivateNetworks` (opt-in, honestly documented); tested. Residue: README omission (C8) |
| prev-C9 "monotonic clock" README claim | Low | **Fixed** — README now says wall clock |
| prev-C10 memory limit truncation | Low | **Fixed** — clamped to 4 GiB, documented |
| prev-C11 no scale validation | Low | **Fixed** — Go-side check; tested |
| prev-C12 timer semantics/swallowed errors | Low | **Documented** in code comments as deliberate. Residue: C12 (`setInterval`, README) |
| prev-C13 silent dep version conflicts | Low | **Fixed** — WARNING logged on conflict |
| prev-C14 vendoring downloads had no timeout | Low | **Fixed** — 60 s `http.Client` in both tools |
| prev-C15 quickjs.Version hand-synced | Low | **Fixed** — `TestVersionMatchesDockerfile` |
| prev-C16 resvg `static mut`/`Arc::get_mut().unwrap()` | Low | **Fixed** — thread_local RefCell + graceful error |
| prev-C17 FallbackLoader shadowing footgun | Low | **Documented** in godoc ("Order matters…"). Double-sanitize remains (see T3) |
| prev-C18 settings.local.json committed | Low | **Fixed** — untracked, gitignored |
