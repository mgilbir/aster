package vegalite

import (
	"math"
	"strconv"
	"strings"

	"github.com/mgilbir/aster/internal/jsval"
)

// Normalization: vega-lite/src/normalize/*. A specification is rewritten into
// unit, layer, facet and concat specs only: composite marks expand into
// layers, row/column encodings into facets, repeats into concats, and the
// legacy `selection` property into params.

type selectionState struct {
	selections []Value
}

// normParams is upstream's NormalizerParams. It is passed by pointer and
// copied (shallowly) wherever upstream spreads it.
type normParams struct {
	cc               *compileCtx
	config           Value
	parentEncoding   Value
	parentProjection Value
	repeater         Value
	repeaterPrefix   string
	// path is the names of the specs above, as given (concat spreads an
	// array name; an unnamed unit adds undefined).
	path []Value

	emptySelections     map[string]bool
	selectionPredicates map[string][]*Object
	sel                 *selectionState
	depth               int
}

func (p *normParams) clone() *normParams {
	c := *p
	return &c
}

func (p *normParams) deeper() *normParams {
	p.checkDeeper()
	c := *p
	c.depth++
	return &c
}

// checkDeeper charges the step of mapping a view one level below p and
// refuses it past maxDepth, without making the deeper parameters.
func (p *normParams) checkDeeper() {
	// Every view the normalizer maps goes one level deeper: the step charged
	// for it bounds the normalization of a spec with many views.
	p.cc.work(modelStep)
	if p.depth+1 > maxDepth {
		exceeded(depthMsg)
	}
}

// mapperImpl is the virtual interface of upstream's SpecMapper.
type mapperImpl interface {
	mapTop(spec Value, p *normParams) Value
	mapFacet(spec Value, p *normParams) Value
	mapRepeat(spec Value, p *normParams) Value
	mapHConcat(spec Value, p *normParams) Value
	mapVConcat(spec Value, p *normParams) Value
	mapConcat(spec Value, p *normParams) Value
	mapLayerOrUnit(spec Value, p *normParams) Value
	mapLayer(spec Value, p *normParams) Value
	mapUnit(spec Value, p *normParams) Value
}

// baseMapper holds SpecMapper's default behaviour; self dispatches virtually.
type baseMapper struct{ self mapperImpl }

func (b *baseMapper) mapTop(spec Value, p *normParams) Value {
	p = p.deeper()
	switch {
	case isFacetSpec(p.cc, spec):
		return b.self.mapFacet(spec, p)
	case isRepeatSpec(p.cc, spec):
		return b.self.mapRepeat(spec, p)
	case isHConcatSpec(p.cc, spec):
		return b.self.mapHConcat(spec, p)
	case isVConcatSpec(p.cc, spec):
		return b.self.mapVConcat(spec, p)
	case isConcatSpec(p.cc, spec):
		return b.self.mapConcat(spec, p)
	}
	return b.self.mapLayerOrUnit(spec, p)
}

func (b *baseMapper) mapLayerOrUnit(spec Value, p *normParams) Value {
	switch {
	case isLayerSpec(p.cc, spec):
		return b.self.mapLayer(spec, p)
	case isUnitSpec(p.cc, spec):
		return b.self.mapUnit(spec, p)
	}
	throw("%s", msgInvalidSpec(p.cc, spec))
	return undef
}

func (b *baseMapper) mapLayer(spec Value, p *normParams) Value {
	o := cloneObj(spec.ObjValue())
	o.Set("layer", mapList(p.cc, spec.Get("layer"), "spec.layer", func(s Value) Value { return b.self.mapLayerOrUnit(s, p.deeper()) }))
	return jsval.Obj(o)
}

func (b *baseMapper) mapHConcat(spec Value, p *normParams) Value {
	o := cloneObj(spec.ObjValue())
	o.Set("hconcat", mapList(p.cc, spec.Get("hconcat"), "spec.hconcat", func(s Value) Value { return b.self.mapTop(s, p) }))
	return jsval.Obj(o)
}

func (b *baseMapper) mapVConcat(spec Value, p *normParams) Value {
	o := cloneObj(spec.ObjValue())
	o.Set("vconcat", mapList(p.cc, spec.Get("vconcat"), "spec.vconcat", func(s Value) Value { return b.self.mapTop(s, p) }))
	return jsval.Obj(o)
}

func (b *baseMapper) mapConcat(spec Value, p *normParams) Value {
	rest := omit(spec, "concat")
	rest.Set("concat", mapList(p.cc, spec.Get("concat"), "concat", func(s Value) Value { return b.self.mapTop(s, p) }))
	return jsval.Obj(rest)
}

func (b *baseMapper) mapFacet(spec Value, p *normParams) Value {
	o := cloneObj(spec.ObjValue())
	o.Set("spec", b.self.mapTop(spec.Get("spec"), p))
	return jsval.Obj(o)
}

func (b *baseMapper) mapRepeat(spec Value, p *normParams) Value {
	o := cloneObj(spec.ObjValue())
	o.Set("spec", b.self.mapTop(spec.Get("spec"), p))
	return jsval.Obj(o)
}

// ---- entry point ----

// normalize returns the normalized spec (with an autosize object when it is not Vega's default).
func normalize(cc *compileCtx, spec Value, config Value) Value {
	// Repeat, layer repeat and their nesting multiply views: four nested
	// repeats of 30 fields are 810,000 views from a 1 KB specification (C15).
	// The views the specification describes are counted before any is built,
	// against one budget for the whole compilation.
	if n, limit := countViews(cc, spec, cc.configBytes), cc.maxViews; n > float64(limit) {
		exceeded("specification would create views weighing %s (limit %d views; a view weighs one, plus one per selection it receives and per %d bytes of specification and config it compiles)",
			jsval.JSNumberString(math.Ceil(n)), limit, viewWeightBytes)
	}
	p := &normParams{cc: cc, config: config, sel: &selectionState{}}
	compat := newSelectionCompatNormalizer()
	core := newCoreNormalizer(cc)
	top := newTopLevelSelectionsNormalizer()
	s := compat.mapTop(spec, p)
	s = core.mapTop(s, p)
	s = top.mapTop(s, p)
	autosize := normalizeAutoSize(cc, s, mkv("width", spec.Get("width"), "height", spec.Get("height"), "autosize", spec.Get("autosize")), config)
	o := cloneObj(s.ObjValue())
	if autosize.IsTruthy() {
		o.Set("autosize", autosize)
	}
	return jsval.Obj(o)
}

func normalizeAutoSizeValue(v Value) Value {
	if v.IsStr() {
		return mkv("type", v)
	}
	return coalesce(v, mkv())
}

func normalizeAutoSize(cc *compileCtx, spec Value, sizeInfo Value, config Value) Value {
	width, height := sizeInfo.Get("width"), sizeInfo.Get("height")
	isFitCompatible := isUnitSpec(cc, spec) || isLayerSpec(cc, spec)
	autosizeDefault := jsval.NewObject(2)
	// width == 'container' (loose: an array prints as its items joined).
	isContainer := func(v Value) bool { return looseEq(v, "container") }
	if !isFitCompatible {
		// A container width/height is discarded for specs that cannot fit.
		if isContainer(width) {
			cc.warn(msgContainerSizeNonSingle("width"))
			width = undef
		}
		if isContainer(height) {
			cc.warn(msgContainerSizeNonSingle("height"))
			height = undef
		}
	} else {
		switch {
		case isContainer(width) && isContainer(height):
			autosizeDefault.Set("type", jsval.Str("fit"))
			autosizeDefault.Set("contains", jsval.Str("padding"))
		case isContainer(width):
			autosizeDefault.Set("type", jsval.Str("fit-x"))
			autosizeDefault.Set("contains", jsval.Str("padding"))
		case isContainer(height):
			autosizeDefault.Set("type", jsval.Str("fit-y"))
			autosizeDefault.Set("contains", jsval.Str("padding"))
		}
	}
	autosize := mk("type", "pad")
	spread(autosize, jsval.Obj(autosizeDefault))
	if config.IsTruthy() {
		spread(autosize, normalizeAutoSizeValue(config.Get("autosize")))
	}
	spread(autosize, normalizeAutoSizeValue(spec.Get("autosize")))
	typeIs := func(t string) bool { return autosize.Lookup("type").IsStr() && autosize.Lookup("type").StrValue() == t }
	if typeIs("fit") && !isFitCompatible {
		cc.warn(msgFitNonSingle)
		autosize.Set("type", jsval.Str("pad"))
	}
	// autosize.type == 'fit' (loose, as upstream writes it here).
	typeLoose := func(t string) bool { return looseEq(autosize.Lookup("type"), t) }
	if isContainer(width) && !(typeLoose("fit") || typeLoose("fit-x")) {
		cc.warn(msgContainerSizeNotCompatibleWithAutosize("width"))
	}
	if isContainer(height) && !(typeLoose("fit") || typeLoose("fit-y")) {
		cc.warn(msgContainerSizeNotCompatibleWithAutosize("height"))
	}
	if deepEqual(cc, jsval.Obj(autosize), mkv("type", "pad")) {
		return undef
	}
	return jsval.Obj(autosize)
}

// ---- selection compatibility (legacy `selection` -> params) ----

type selectionCompatNormalizer struct{ baseMapper }

func newSelectionCompatNormalizer() *selectionCompatNormalizer {
	n := &selectionCompatNormalizer{}
	n.self = n
	return n
}

func (n *selectionCompatNormalizer) mapTop(spec Value, p *normParams) Value {
	if p.emptySelections == nil {
		p.emptySelections = map[string]bool{}
	}
	if p.selectionPredicates == nil {
		p.selectionPredicates = map[string][]*Object{}
	}
	spec = normalizeTransforms(spec, p)
	return n.baseMapper.mapTop(spec, p)
}

func (n *selectionCompatNormalizer) mapLayerOrUnit(spec Value, p *normParams) Value {
	cc := p.cc
	spec = normalizeTransforms(spec, p)
	if enc := spec.Get("encoding"); enc.IsTruthy() {
		// entries(spec.encoding): a string's entries are its characters.
		// encoding[channel] = ...: an assignment, so a channel named
		// "__proto__" sets the new object's prototype and is no key of it.
		out := jsval.NewObject(enc.Len())
		if enc.IsStr() {
			for i, u := range utf16Len(enc.StrValue()) {
				cc.work(1)
				out.Set(strconv.Itoa(i), normalizeChannelDefCompat(jsval.Str(string(rune(u))), p))
			}
		}
		for _, ch := range keysOf(enc) {
			cc.work(1)
			jsAssign(cc.realm(), out, ch, normalizeChannelDefCompat(jsIndexOrGet(enc, ch), p))
		}
		o := cloneObj(spec.ObjValue())
		o.Set("encoding", jsval.Obj(out))
		spec = jsval.Obj(o)
	}
	return n.baseMapper.mapLayerOrUnit(spec, p)
}

func (n *selectionCompatNormalizer) mapUnit(spec Value, p *normParams) Value {
	cc := p.cc
	selection := spec.Get("selection")
	if !selection.IsTruthy() {
		return spec
	}
	rest := omit(spec, "selection")
	var params []Value
	// entries(selection), then const {init: value, bind, empty, ...select} =
	// selDef: a string's entries are its characters.
	readSel := propReader(selection)
	for _, name := range jsKeysCC(cc, selection) {
		cc.work(1)
		selDef := readSel.get(name)
		if selDef.IsNullish() {
			throw("Cannot destructure property 'init' of 'selDef' as it is %s.", nullishName(selDef))
		}
		value, bind, empty := jsProp(selDef, "init"), jsProp(selDef, "bind"), jsProp(selDef, "empty")
		sel := omit(selDef, "init", "bind", "empty")
		if t := sel.Lookup("type"); t.IsStr() {
			switch t.StrValue() {
			case "single":
				sel.Set("type", jsval.Str("point"))
				sel.Set("toggle", jsval.False)
			case "multi":
				sel.Set("type", jsval.Str("point"))
			}
		}
		emptyOK := !(empty.IsStr() && empty.StrValue() == "none")
		p.emptySelections[name] = emptyOK
		for _, pred := range p.selectionPredicates[name] {
			cc.work(1)
			pred.Set("empty", jsval.Bool(emptyOK))
		}
		params = append(params, mkv("name", name, "value", value, "select", jsval.Obj(sel), "bind", bind))
	}
	rest.Set("params", jsval.Arr(params))
	return jsval.Obj(rest)
}

func normalizeTransforms(spec Value, p *normParams) Value {
	if spec.IsNullish() {
		// const {transform: tx, ...rest} = spec
		throw("Cannot destructure property 'transform' of 'spec' as it is %s.", nullishName(spec))
	}
	tx := spec.Get("transform")
	if !tx.IsTruthy() {
		return spec
	}
	rest := omit(spec, "transform")
	rest.Set("transform", mapList(p.cc, tx, "tx", func(t Value) Value {
		if p.cc.v5 {
			jsIn(t, "filter") // 5.8's isFilter
		}
		switch {
		case hasProperty(t, "filter"):
			return mkv("filter", normalizePredicateCompat(t, p))
		case hasProperty(t, "bin") && isObject(t.Get("bin")):
			o := cloneObj(t.ObjValue())
			o.Set("bin", normalizeBinExtent(t.Get("bin")))
			return jsval.Obj(o)
		case hasProperty(t, "lookup"):
			from := t.Get("from")
			if param := from.Get("selection"); param.IsTruthy() {
				o := cloneObj(t.ObjValue())
				newFrom := mk("param", param)
				spread(newFrom, jsval.Obj(omit(from, "selection")))
				o.Set("from", jsval.Obj(newFrom))
				return jsval.Obj(o)
			}
		}
		return t
	}))
	return jsval.Obj(rest)
}

func normalizeChannelDefCompat(obj Value, p *normParams) Value {
	cc := p.cc

	if cc.v5 && obj.IsTruthy() {
		jsIn(obj, "scale") // 5.8's isScaleFieldDef: a TypeError on a primitive
	}
	// const enc = duplicate(obj), whatever obj is: an array of channel
	// definitions (a tooltip list) is copied too, and 5.8's copy leaves out
	// the keys Object.prototype holds (skipsInClone58).
	enc := duplicate(cc, obj)
	if !enc.IsObj() {
		return enc
	}
	eo := enc.ObjValue()
	if isFieldDef(cc, enc) && isObject(enc.Get("bin")) {
		eo.Set("bin", normalizeBinExtent(enc.Get("bin")))
	}
	if isScaleFieldDef(enc) && enc.Get("scale").Get("domain").Get("selection").IsTruthy() {
		domain := enc.Get("scale").Get("domain")
		param := domain.Get("selection")
		rest := omit(domain, "selection")
		d := cloneObj(rest)
		if param.IsTruthy() {
			d.Set("param", param)
		}
		enc.Get("scale").ObjValue().Set("domain", jsval.Obj(d))
	}
	if isConditionalDef(cc, enc) {
		cond := enc.Get("condition")
		if cond.IsArr() {
			eo.Set("condition", mapVals(cc, cond, func(c Value) Value {
				cc.work(1)
				if c.IsNullish() {
					throw("Cannot destructure property 'selection' of 'c' as it is %s.", nullishName(c))
				}
				if c.Get("param").IsTruthy() {
					return c
				}
				o := omit(c, "selection", "param", "test")
				o.Set("test", normalizePredicateCompat(c, p))
				return jsval.Obj(o)
			}))
		} else {
			nc := normalizeChannelDefCompat(cond, p)
			if nc.IsNullish() {
				throw("Cannot destructure property 'selection' of 'normalizeChannelDef(...)' as it is %s.", nullishName(nc))
			}
			if nc.Get("param").IsTruthy() {
				eo.Set("condition", cond)
			} else {
				o := omit(nc, "selection", "param", "test")
				o.Set("test", normalizePredicateCompat(cond, p))
				eo.Set("condition", jsval.Obj(o))
			}
		}
	}
	return enc
}

func normalizeBinExtent(bin Value) Value {
	ext := bin.Get("extent")
	if ext.Get("selection").IsTruthy() {
		param := ext.Get("selection")
		e := omit(ext, "selection")
		e.Set("param", param)
		o := cloneObj(bin.ObjValue())
		o.Set("extent", jsval.Obj(e))
		return jsval.Obj(o)
	}
	return bin
}

func normalizePredicateCompat(op Value, p *normParams) Value {
	normSel := func(o Value) Value {
		return normalizeLogicalComposition(p.cc, o, func(param Value) Value {
			name := propKey(p.cc, param)
			// selectionPredicates is a plain object: for a name every
			// object inherits, selectionPredicates[param] ??= [] keeps the
			// inherited member, and its push is no function (C81 of the
			// 2026-10-18 audit).
			if isInheritedKey(name) {
				throw("normParams.selectionPredicates[param].push is not a function")
			}
			empty, ok := p.emptySelections[name]
			if !ok {
				empty = true
			}
			pred := mk("param", param, "empty", empty)
			p.selectionPredicates[name] = append(p.selectionPredicates[name], pred)
			return jsval.Obj(pred)
		}, 0)
	}
	if op.Get("selection").IsTruthy() {
		return normSel(op.Get("selection"))
	}
	src := op.Get("test")
	if !src.IsTruthy() {
		src = op.Get("filter")
	}
	return normalizeLogicalComposition(p.cc, src, func(o Value) Value {
		if o.IsNullish() {
			// a condition with neither selection nor test
			throw("Cannot read properties of %s (reading 'selection')", o.AsString())
		}
		if o.Get("selection").IsTruthy() {
			return normSel(o.Get("selection"))
		}
		return o
	}, 0)
}

// ---- top-level selections ----

type topLevelSelectionsNormalizer struct{ baseMapper }

func newTopLevelSelectionsNormalizer() *topLevelSelectionsNormalizer {
	n := &topLevelSelectionsNormalizer{}
	n.self = n
	return n
}

func addSpecNameToParams(spec Value, p *normParams) *normParams {
	if spec.Get("name").IsTruthy() {
		c := p.clone()
		c.path = concatValue(p.path, spec.Get("name"))
		return c
	}
	return p
}

func (n *topLevelSelectionsNormalizer) mapTop(spec Value, p *normParams) Value {
	cc := p.cc
	if params := spec.Get("params"); params.IsTruthy() && !isUnitSpec(cc, spec) {
		var rest []Value
		for _, param := range iterate(params, "spec.params") {
			cc.work(1)
			if isSelectionParameter(param) {
				p.sel.selections = append(p.sel.selections, param)
			} else {
				rest = append(rest, param)
			}
		}
		spec.ObjValue().Set("params", jsval.Arr(rest))
	}
	return n.baseMapper.mapTop(spec, p)
}

func (n *topLevelSelectionsNormalizer) mapUnit(spec Value, p *normParams) Value {
	cc := p.cc
	selections := p.sel.selections
	if len(selections) == 0 {
		return spec
	}
	// (normParams.path ?? []).concat(spec.name): the names as given,
	// compared with includes and indexOf (strictly), so a view "undefined"
	// does not match an unnamed unit, nor [1] a unit named "1" (C79 of the
	// 2026-10-18 audit).
	specName := spec.Get("name")
	path := concatValue(p.path, specName)
	var params []Value
	for _, sel := range selections {
		cc.work(1)
		// !selection.views || !selection.views.length, then for…of: a
		// string of views is its characters, each a view name.
		views := sel.Get("views")
		if !views.IsTruthy() || !jsProp(views, "length").IsTruthy() {
			params = append(params, sel)
			continue
		}
		for _, view := range iterate(views, "selection.views") {
			cc.work(1)
			switch {
			case view.IsStr():
				if strictEq(view, specName) || valueIncludes(cc, path, view) {
					params = append(params, sel)
				}
			case view.IsArr():
				prev := -1
				ok := true
				for i, v := range view.Items() {
					cc.work(1)
					idx := valueIndexOf(cc, path, v)
					if idx == -1 || (i > 0 && idx <= prev) {
						ok = false
						break
					}
					prev = idx
				}
				if ok {
					params = append(params, sel)
				}
			}
		}
	}
	if len(params) > 0 {
		spec.ObjValue().Set("params", jsval.Arr(params))
	}
	return spec
}

// concatValue is list.concat(v): an array's elements, else v itself.
func concatValue(list []Value, v Value) []Value {
	out := append([]Value(nil), list...)
	if v.IsArr() {
		return append(out, v.Items()...)
	}
	return append(out, v)
}

// valueIndexOf is list.indexOf(v): the first element === v.
func valueIndexOf(cc *compileCtx, list []Value, v Value) int {
	for i, x := range list {
		cc.work(1)
		if strictEq(x, v) {
			return i
		}
	}
	return -1
}

// valueIncludes is list.includes(v) (SameValueZero: NaN matches NaN).
func valueIncludes(cc *compileCtx, list []Value, v Value) bool {
	for _, x := range list {
		cc.work(1)
		if x.MapKey() == v.MapKey() {
			return true
		}
	}
	return false
}

func (n *topLevelSelectionsNormalizer) mapFacet(spec Value, p *normParams) Value {
	return n.baseMapper.mapFacet(spec, addSpecNameToParams(spec, p))
}
func (n *topLevelSelectionsNormalizer) mapRepeat(spec Value, p *normParams) Value {
	return n.baseMapper.mapRepeat(spec, addSpecNameToParams(spec, p))
}
func (n *topLevelSelectionsNormalizer) mapHConcat(spec Value, p *normParams) Value {
	return n.baseMapper.mapHConcat(spec, addSpecNameToParams(spec, p))
}
func (n *topLevelSelectionsNormalizer) mapVConcat(spec Value, p *normParams) Value {
	return n.baseMapper.mapVConcat(spec, addSpecNameToParams(spec, p))
}
func (n *topLevelSelectionsNormalizer) mapLayer(spec Value, p *normParams) Value {
	return n.baseMapper.mapLayer(spec, addSpecNameToParams(spec, p))
}

// ---- core normalizer ----

type nonFacetUnitNormalizer interface {
	hasMatchingType(spec Value, p *normParams) bool
	run(spec Value, p *normParams, normalize func(Value, *normParams) Value) Value
}

type coreNormalizer struct {
	baseMapper
	unitNormalizers []nonFacetUnitNormalizer
}

func newCoreNormalizer(cc *compileCtx) *coreNormalizer {
	n := &coreNormalizer{}
	n.self = n
	n.unitNormalizers = []nonFacetUnitNormalizer{
		compositeNormalizer{"boxplot", normalizeBoxPlot},
		compositeNormalizer{"errorbar", normalizeErrorBar},
		compositeNormalizer{"errorband", normalizeErrorBand},
		pathOverlayNormalizer{},
		ruleForRangedLineNormalizer{},
	}
	return n
}

func (n *coreNormalizer) mapTop(spec Value, p *normParams) Value {
	cc := p.cc

	if isUnitSpec(cc, spec) {
		enc := spec.Get("encoding")
		if channelHasField(cc, enc, chRow) || channelHasField(cc, enc, chColumn) || channelHasField(cc, enc, chFacet) {
			return n.mapFacetedUnit(spec, p.deeper())
		}
	}
	return n.baseMapper.mapTop(spec, p)
}

func joinNonEmpty(parts ...string) string {
	var out []string
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "_")
}

func (n *coreNormalizer) mapUnit(spec Value, p *normParams) Value {
	cc := p.cc

	encoding := replaceRepeaterInEncoding(cc, spec.Get("encoding"), p.repeater)
	swre := cloneObj(spec.ObjValue())
	if spec.Get("name").IsTruthy() {
		swre.Set("name", jsval.Str(joinNonEmpty(p.repeaterPrefix, spec.Get("name").AsString())))
	}
	if encoding.IsTruthy() {
		swre.Set("encoding", encoding)
	}
	sv := jsval.Obj(swre)
	if p.parentEncoding.IsTruthy() || p.parentProjection.IsTruthy() {
		return n.mapUnitWithParentEncodingOrProjection(sv, p)
	}
	for _, un := range n.unitNormalizers {
		if un.hasMatchingType(sv, p) {
			return un.run(sv, p, func(s Value, pp *normParams) Value { return n.mapLayerOrUnit(s, pp) })
		}
	}
	return sv
}

func (n *coreNormalizer) mapRepeat(spec Value, p *normParams) Value {
	if isLayerRepeatSpec(p.cc, spec) {
		return n.mapLayerRepeat(spec, p)
	}
	return n.mapNonLayerRepeat(spec, p)
}

func (n *coreNormalizer) mapLayerRepeat(spec Value, p *normParams) Value {
	repeat, childSpec := spec.Get("repeat"), spec.Get("spec")
	rest := omit(spec, "repeat", "spec")
	row, column, layer := repeat.Get("row"), repeat.Get("column"), repeat.Get("layer")
	repeater := p.repeater
	if !repeater.IsTruthy() {
		repeater = mkv()
	}
	if row.IsTruthy() || column.IsTruthy() {
		newRepeat := jsval.NewObject(2)
		if row.IsTruthy() {
			newRepeat.Set("row", row)
		}
		if column.IsTruthy() {
			newRepeat.Set("column", column)
		}
		ns := cloneObj(spec.ObjValue())
		ns.Set("repeat", jsval.Obj(newRepeat))
		ns.Set("spec", mkv("repeat", mkv("layer", layer), "spec", childSpec))
		return n.mapRepeat(jsval.Obj(ns), p)
	}
	items := listOf(layer, "layer", "map")
	out := make([]Value, len(items))
	for i, layerValue := range items {
		childRepeater := cloneObj(repeater.ObjValue())
		childRepeater.Set("layer", layerValue)
		prefix := ""
		if childSpec.Get("name").IsTruthy() {
			prefix = childSpec.Get("name").AsString() + "_"
		}
		childName := prefix + p.repeaterPrefix + "child__layer_" + varNameOf(layerValue)
		cp := p.deeper()
		cp.repeater = jsval.Obj(childRepeater)
		cp.repeaterPrefix = childName
		child := n.mapLayerOrUnit(childSpec, cp)
		child.ObjValue().Set("name", jsval.Str(childName))
		out[i] = child
	}
	ro := cloneObj(rest)
	ro.Set("layer", jsval.Arr(out))
	return jsval.Obj(ro)
}

func (n *coreNormalizer) mapNonLayerRepeat(spec Value, p *normParams) Value {
	repeat, childSpec, data := spec.Get("repeat"), spec.Get("spec"), spec.Get("data")
	remaining := omit(spec, "repeat", "spec", "data")
	if !repeat.IsArr() && spec.Get("columns").IsTruthy() {
		spec = jsval.Obj(omit(spec, "columns"))
		p.cc.warn(msgColumnsNotSupportByRowCol("repeat"))
		remaining = omit(spec, "repeat", "spec", "data")
	}
	repeater := p.repeater
	if !repeater.IsTruthy() {
		repeater = mkv()
	}
	// row/column/repeat value lists: the specified list, or a single (possibly undefined) inherited value.
	single := func(v Value) []Value { return []Value{v} }
	var rows, cols, repeatValues []Value
	// for (const rowValue of row): a string's characters, and anything
	// else that is not an array is not iterable.
	// (!isArray(repeat) && repeat.row): a TypeError of a null repeat.
	if !repeat.IsArr() && jsGet(repeat, "row").IsTruthy() {
		rows = iterate(repeat.Get("row"), "row")
	} else {
		rows = single(repeater.Get("row"))
	}
	if !repeat.IsArr() && jsGet(repeat, "column").IsTruthy() {
		cols = iterate(repeat.Get("column"), "column")
	} else {
		cols = single(repeater.Get("column"))
	}
	if repeat.IsArr() && repeat.IsTruthy() {
		repeatValues = repeat.Items()
	} else {
		repeatValues = single(repeater.Get("repeat"))
	}
	var concat []Value
	for _, repeatValue := range repeatValues {
		for _, rowValue := range rows {
			for _, columnValue := range cols {
				childRepeater := mk("repeat", repeatValue, "row", rowValue, "column", columnValue, "layer", repeater.Get("layer"))
				pre := ""
				if childSpec.Get("name").IsTruthy() {
					pre = childSpec.Get("name").AsString() + "_"
				}
				var suffix string
				if repeat.IsArr() {
					suffix = varNameOf(repeatValue)
				} else {
					var row, column string
					if repeat.Get("row").IsTruthy() {
						row = "row_" + varNameOf(rowValue)
					}
					if repeat.Get("column").IsTruthy() {
						column = "column_" + varNameOf(columnValue)
					}
					suffix = row + column
				}
				childName := pre + p.repeaterPrefix + "child__" + suffix
				cp := p.deeper()
				cp.repeater = jsval.Obj(childRepeater)
				cp.repeaterPrefix = childName
				child := n.mapTop(childSpec, cp)
				child.ObjValue().Set("name", jsval.Str(childName))
				concat = append(concat, jsval.Obj(omit(child, "data")))
			}
		}
	}
	var columns Value
	switch {
	case repeat.IsArr():
		columns = spec.Get("columns")
	case repeat.Get("column").IsTruthy():
		// repeat.column.length: a string's length is in UTF-16 units.
		if c := repeat.Get("column"); c.IsStr() {
			columns = jsval.Int(utf16Count(p.cc, c.StrValue()))
		} else {
			columns = jsval.Int(c.Len())
		}
	default:
		columns = jsval.Int(1)
	}
	out := jsval.NewObject(8)
	if childSpec.Get("data").IsNullish() {
		out.Set("data", data)
	} else {
		out.Set("data", childSpec.Get("data"))
	}
	out.Set("align", jsval.Str("all"))
	spread(out, jsval.Obj(remaining))
	out.Set("columns", columns)
	out.Set("concat", jsval.Arr(concat))
	return jsval.Obj(out)
}

func (n *coreNormalizer) mapFacet(spec Value, p *normParams) Value {
	facet := spec.Get("facet")
	if isFacetMapping(p.cc, facet) && spec.Get("columns").IsTruthy() {
		spec = jsval.Obj(omit(spec, "columns"))
		p.cc.warn(msgColumnsNotSupportByRowCol("facet"))
	}
	return n.baseMapper.mapFacet(spec, p)
}

func (n *coreNormalizer) mapUnitWithParentEncodingOrProjection(spec Value, p *normParams) Value {
	cc := p.cc

	encoding, projection := spec.Get("encoding"), spec.Get("projection")
	mergedProjection := mergeProjection(p.cc, p.parentProjection, projection)
	mergedEncoding := mergeEncoding(cc, p.parentEncoding, replaceRepeaterInEncoding(cc, encoding, p.repeater), false)
	o := cloneObj(spec.ObjValue())
	if mergedProjection.IsTruthy() {
		o.Set("projection", mergedProjection)
	}
	if mergedEncoding.IsTruthy() {
		o.Set("encoding", mergedEncoding)
	}
	return n.mapUnit(jsval.Obj(o), &normParams{
		cc: p.cc, config: p.config, emptySelections: p.emptySelections, selectionPredicates: p.selectionPredicates,
		sel: p.sel, path: p.path, depth: p.depth,
	})
}

func (n *coreNormalizer) mapFacetedUnit(spec Value, p *normParams) Value {
	cc := p.cc

	enc := spec.Get("encoding")
	row, column, facet := enc.Get("row"), enc.Get("column"), enc.Get("facet")
	encoding := omit(enc, "row", "column", "facet")
	mark, width, projection, height, view, params := spec.Get("mark"), spec.Get("width"), spec.Get("projection"), spec.Get("height"), spec.Get("view"), spec.Get("params")
	outerSpec := omit(spec, "mark", "width", "projection", "height", "view", "params", "encoding")
	facetMapping, layout := n.getFacetMappingAndLayout(row, column, facet, p)
	newEncoding := replaceRepeaterInEncoding(cc, jsval.Obj(encoding), p.repeater)
	inner := jsval.NewObject(8)
	if width.IsTruthy() {
		inner.Set("width", width)
	}
	if height.IsTruthy() {
		inner.Set("height", height)
	}
	if view.IsTruthy() {
		inner.Set("view", view)
	}
	if projection.IsTruthy() {
		inner.Set("projection", projection)
	}
	inner.Set("mark", mark)
	inner.Set("encoding", newEncoding)
	if params.IsTruthy() {
		inner.Set("params", params)
	}
	outer := cloneObj(outerSpec)
	spread(outer, jsval.Obj(layout))
	outer.Set("facet", facetMapping)
	outer.Set("spec", jsval.Obj(inner))
	return n.mapFacet(jsval.Obj(outer), p)
}

func (n *coreNormalizer) getFacetMappingAndLayout(row, column, facet Value, p *normParams) (Value, *Object) {
	cc := p.cc

	if row.IsTruthy() || column.IsTruthy() {
		if facet.IsTruthy() {
			var chs []string
			if row.IsTruthy() {
				chs = append(chs, chRow)
			}
			if column.IsTruthy() {
				chs = append(chs, chColumn)
			}
			p.cc.warn(msgFacetChannelDropped(chs))
		}
		facetMapping := jsval.NewObject(2)
		layout := jsval.NewObject(3)
		for _, ch := range []string{chRow, chColumn} {
			var def Value
			if ch == chRow {
				def = row
			} else {
				def = column
			}
			if def.IsTruthy() {
				facetMapping.Set(ch, jsval.Obj(omit(def, "align", "center", "spacing", "columns")))
				for _, prop := range []string{"align", "center", "spacing"} {
					if v := def.Get(prop); !v.IsUndefined() {
						l := layout.Lookup(prop)
						if !l.IsObj() {
							l = mkv()
							layout.Set(prop, l)
						}
						l.ObjValue().Set(ch, v)
					}
				}
			}
		}
		return jsval.Obj(facetMapping), layout
	}
	facetMapping := omit(facet, "align", "center", "spacing", "columns")
	layout := jsval.NewObject(4)
	for _, k := range []string{"align", "center", "spacing", "columns"} {
		if v := facet.Get(k); v.IsTruthy() {
			layout.Set(k, v)
		}
	}
	return replaceRepeaterInFacet(cc, jsval.Obj(facetMapping), p.repeater), layout
}

func (n *coreNormalizer) mapLayer(spec Value, p *normParams) Value {
	cc := p.cc

	encoding, projection := spec.Get("encoding"), spec.Get("projection")
	rest := omit(spec, "encoding", "projection")
	cp := p.clone()
	cp.parentEncoding = mergeEncoding(cc, p.parentEncoding, encoding, true)
	cp.parentProjection = mergeProjection(p.cc, p.parentProjection, projection)
	// The layer is a view one level below p: its step is charged and its
	// depth checked here (an empty layer at the limit is refused too); its
	// children are each mapped one level deeper still, by baseMapper.mapLayer
	// (C149: audit 2026-10-18; the result was discarded, which read as if
	// it deepened cp).
	cp.checkDeeper()
	if spec.Get("name").IsTruthy() {
		rest.Set("name", jsval.Str(joinNonEmpty(cp.repeaterPrefix, spec.Get("name").AsString())))
	}
	return n.baseMapper.mapLayer(jsval.Obj(rest), cp)
}

// mergeEncoding merges a layer's shared encoding into a child's encoding.
func mergeEncoding(cc *compileCtx, parentEncoding, encoding Value, layer bool) Value {
	// encoding = {} is the default of an undefined encoding only.
	if encoding.IsUndefined() {
		encoding = mkv()
	}
	var merged *Object
	if parentEncoding.IsTruthy() {
		merged = jsval.NewObject(8)
		seen := map[string]bool{}
		var channels []string
		for _, k := range append(append([]string(nil), jsKeysCC(cc, parentEncoding)...), jsKeysCC(cc, encoding)...) {
			cc.work(1)
			if !seen[k] {
				seen[k] = true
				channels = append(channels, k)
			}
		}
		readEnc, readParent := propReader(encoding), propReader(parentEncoding)
		for _, channel := range channels {
			cc.work(1)
			channelDef := readEnc.get(channel)
			parentChannelDef := readParent.get(channel)
			switch {
			case isFieldOrDatumDef(cc, channelDef):
				merged.Set(channel, jsval.Obj(merged2(parentChannelDef, channelDef)))
			case hasConditionalFieldOrDatumDef(cc, channelDef):
				o := cloneObj(channelDef.ObjValue())
				o.Set("condition", jsval.Obj(merged2(parentChannelDef, channelDef.Get("condition"))))
				merged.Set(channel, jsval.Obj(o))
			case channelDef.IsTruthy() || channelDef.IsNull():
				merged.Set(channel, channelDef)
			case layer || isValueDef(cc, parentChannelDef) || isSignalRef(cc, parentChannelDef) || isFieldOrDatumDef(cc, parentChannelDef) || parentChannelDef.IsArr():
				merged.Set(channel, parentChannelDef)
			}
		}
	} else {
		// merged = encoding; !merged || isEmpty(merged) ? undefined : merged
		if !encoding.IsTruthy() || len(jsKeys(encoding)) == 0 {
			return undef
		}
		return encoding
	}
	if merged.Len() == 0 {
		return undef
	}
	return jsval.Obj(merged)
}

func merged2(a, b Value) *Object { return spread(spread(jsval.NewObject(4), a), b) }

func mergeProjection(cc *compileCtx, parent, projection Value) Value {
	if parent.IsTruthy() && projection.IsTruthy() {
		cc.warn(msgProjectionOverridden(cc, parent, projection))
	}
	if projection.IsNullish() {
		return parent
	}
	return projection
}

// ---- path overlay ----

type pathOverlayNormalizer struct{}

func dropLineAndPoint(markDef Value) Value {
	mark := omit(markDef, "point", "line")
	if mark.Len() > 1 {
		return jsval.Obj(mark)
	}
	return mark.Lookup("type")
}

func dropLineAndPointFromConfig(config Value) Value {
	for _, m := range []string{"line", "area", "rule", "trail"} {
		if config.Get(m).IsTruthy() {
			c := cloneObj(config.ObjValue())
			c.Set(m, jsval.Obj(omit(config.Get(m), "point", "line")))
			config = jsval.Obj(c)
		}
	}
	return config
}

// getPointOverlay returns the overlay marks props; ok is false for null/undefined.
func getPointOverlay(markDef, markConfig, encoding Value) (Value, bool) {
	point := markDef.Get("point")
	switch {
	case point.IsStr() && point.StrValue() == "transparent":
		return mkv("opacity", 0), true
	case point.IsTruthy():
		if isObject(point) {
			return point, true
		}
		return mkv(), true
	case !point.IsUndefined():
		return undef, false
	}
	if !markConfig.Get("point").IsTruthy() {
		// `markConfig.point || encoding.shape` reads encoding.shape.
		switch {
		case encoding.IsUndefined():
			throw("Cannot read properties of undefined (reading 'shape')")
		case encoding.IsNull():
			throw("Cannot read properties of null (reading 'shape')")
		}
	}
	if markConfig.Get("point").IsTruthy() || encoding.Get("shape").IsTruthy() {
		if isObject(markConfig.Get("point")) {
			return markConfig.Get("point"), true
		}
		return mkv(), true
	}
	return undef, false
}

func getLineOverlay(markDef, markConfig Value) (Value, bool) {
	line := markDef.Get("line")
	switch {
	case line.IsTruthy():
		if line.IsBool() {
			return mkv(), true
		}
		return line, true
	case !line.IsUndefined():
		return undef, false
	}
	if l := markConfig.Get("line"); l.IsTruthy() {
		if l.IsBool() {
			return mkv(), true
		}
		return l, true
	}
	return undef, false
}

func markDefOf(cc *compileCtx, mark Value) Value {
	if isMarkDef(cc, mark) {
		return mark
	}
	return mkv("type", mark)
}

// isMarkDef is hasProperty(mark, 'type') in 6.4; 5.8 reads mark['type'],
// so a type of "", 0 or null is no mark definition, and a null mark fails
// the read.
func isMarkDef(cc *compileCtx, mark Value) bool {
	if cc != nil && cc.v5 {
		return jsProp(mark, "type").IsTruthy()
	}
	return hasProperty(mark, "type")
}

// getMarkType is isMarkDef(m) ? m.type : m, as given.
func getMarkType(cc *compileCtx, m Value) Value {
	if isMarkDef(cc, m) {
		return m.Get("type")
	}
	return m
}

func (pathOverlayNormalizer) hasMatchingType(spec Value, p *normParams) bool {
	config := p.config
	if !isUnitSpec(p.cc, spec) {
		return false
	}
	markDef := markDefOf(p.cc, spec.Get("mark"))
	typ, _ := markDef.Get("type").Strict() // switch (markDef.type)
	switch typ {
	case "line", "rule", "trail":
		_, ok := getPointOverlay(markDef, config.Get(typ), spec.Get("encoding"))
		return ok && true && overlayTruthy(markDef, config, spec.Get("encoding"), typ, false)
	case "area":
		return overlayTruthy(markDef, config, spec.Get("encoding"), typ, true)
	}
	return false
}

// overlayTruthy: !!getPointOverlay(...) [|| !!getLineOverlay(...)]. An empty
// object is truthy in JavaScript.
func overlayTruthy(markDef, config, encoding Value, typ string, withLine bool) bool {
	if v, ok := getPointOverlay(markDef, config.Get(typ), encoding); ok && v.IsTruthy() {
		return true
	}
	if withLine {
		if v, ok := getLineOverlay(markDef, config.Get(typ)); ok && v.IsTruthy() {
			return true
		}
	}
	return false
}

func (pathOverlayNormalizer) run(spec Value, p *normParams, normalize func(Value, *normParams) Value) Value {
	cc := p.cc

	config := p.config
	params, projection, mark, name, e := spec.Get("params"), spec.Get("projection"), spec.Get("mark"), spec.Get("name"), spec.Get("encoding")
	outerSpec := omit(spec, "params", "projection", "mark", "name", "encoding")
	encoding := normalizeEncoding(cc, e, config)
	markDef := markDefOf(cc, mark)
	// Run only for a string type (hasMatchingType's switch is strict).
	pointOverlay, hasPoint := getPointOverlay(markDef, config.Get(propKey(cc, markDef.Get("type"))), encoding)
	lineOverlay, hasLine := undef, false
	if strIs(markDef.Get("type"), "area") {
		lineOverlay, hasLine = getLineOverlay(markDef, config.Get("area"))
	}
	first := jsval.NewObject(4)
	first.Set("name", name)
	if params.IsTruthy() {
		first.Set("params", params)
	}
	m := jsval.NewObject(4)
	areaOpacity := getMarkPropOrConfigSimple(cc, "opacity", markDef, config).IsNullish() && getMarkPropOrConfigSimple(cc, "fillOpacity", markDef, config).IsNullish()
	if cc.v5 {
		// 5.8 looks at the mark definition only, not at the config.
		areaOpacity = markDef.Get("opacity").IsUndefined() && markDef.Get("fillOpacity").IsUndefined()
	}
	if strIs(markDef.Get("type"), "area") && areaOpacity {
		m.Set("opacity", jsval.Num(0.7))
	}
	spread(m, markDef)
	first.Set("mark", dropLineAndPoint(jsval.Obj(m)))
	first.Set("encoding", jsval.Obj(omit(encoding, "shape")))
	layer := []Value{jsval.Obj(first)}

	stackMarkDef := markDef
	if !cc.v5 {
		stackMarkDef = initMarkdef(cc, markDef, encoding, config)
	}
	stackProps := stackOf(cc, stackMarkDef, encoding)
	overlayEncoding := encoding
	if stackProps != nil {
		oe := cloneObj(encoding.ObjValue())
		def := spread(jsval.NewObject(4), encoding.Get(stackProps.fieldChannel))
		if stackProps.offset != "" {
			def.Set("stack", jsval.Str(stackProps.offset))
		}
		oe.Set(stackProps.fieldChannel, jsval.Obj(def))
		overlayEncoding = jsval.Obj(oe)
	}
	overlayEncoding = jsval.Obj(omit(overlayEncoding, "y2", "x2"))
	if hasLine && lineOverlay.IsTruthy() {
		o := jsval.NewObject(3)
		if projection.IsTruthy() {
			o.Set("projection", projection)
		}
		mm := mk("type", "line")
		spread(mm, jsval.Obj(pick(markDef, "clip", "interpolate", "tension", "tooltip")))
		spread(mm, lineOverlay)
		o.Set("mark", jsval.Obj(mm))
		o.Set("encoding", overlayEncoding)
		layer = append(layer, jsval.Obj(o))
	}
	if hasPoint && pointOverlay.IsTruthy() {
		o := jsval.NewObject(3)
		if projection.IsTruthy() {
			o.Set("projection", projection)
		}
		mm := mk("type", "point", "opacity", 1, "filled", true)
		spread(mm, jsval.Obj(pick(markDef, "clip", "tooltip")))
		spread(mm, pointOverlay)
		o.Set("mark", jsval.Obj(mm))
		o.Set("encoding", overlayEncoding)
		layer = append(layer, jsval.Obj(o))
	}
	outer := cloneObj(outerSpec)
	outer.Set("layer", jsval.Arr(layer))
	np := p.clone()
	np.config = dropLineAndPointFromConfig(config)
	return normalize(jsval.Obj(outer), np)
}

// ---- rule for ranged line ----

type ruleForRangedLineNormalizer struct{}

func (ruleForRangedLineNormalizer) hasMatchingType(spec Value, p *normParams) bool {
	cc := p.cc

	if !isUnitSpec(cc, spec) {
		return false
	}
	mark, encoding := spec.Get("mark"), spec.Get("encoding")
	if strIs(mark, "line") || (isMarkDef(cc, mark) && strIs(mark.Get("type"), "line")) {
		for _, channel := range secondaryRangeChannels {
			// encoding[mainChannel]: a line without an encoding object
			// (null, or none) fails here.
			mainDef := jsProp(encoding, getMainRangeChannel(channel))
			if encoding.Get(channel).IsTruthy() {
				if (isFieldDef(cc, mainDef) && !isBinned(mainDef.Get("bin"))) || isDatumDefOf(cc, mainDef) {
					return true
				}
			}
		}
	}
	return false
}

func (ruleForRangedLineNormalizer) run(spec Value, p *normParams, normalize func(Value, *normParams) Value) Value {
	mark, encoding := spec.Get("mark"), spec.Get("encoding")
	p.cc.warn(msgLineWithRange(encoding.Get("x2").IsTruthy(), encoding.Get("y2").IsTruthy()))
	o := cloneObj(spec.ObjValue())
	if isObject(mark) {
		o.Set("mark", jsval.Obj(spread(cloneObj(mark.ObjValue()), mkv("type", "rule"))))
	} else {
		o.Set("mark", jsval.Str("rule"))
	}
	return normalize(jsval.Obj(o), p)
}

// ---- repeater ----

func replaceRepeaterInFacet(cc *compileCtx, facet, repeater Value) Value {
	if !repeater.IsTruthy() {
		return facet
	}
	if isFacetMapping(cc, facet) {
		return replaceRepeaterInMapping(cc, facet, repeater)
	}
	return replaceRepeaterInFieldDef(cc, facet, repeater)
}

func replaceRepeaterInEncoding(cc *compileCtx, encoding, repeater Value) Value {
	if !repeater.IsTruthy() {
		return encoding
	}
	return replaceRepeaterInMapping(cc, encoding, repeater)
}

// replaceRepeatInProp substitutes {repeat: 'x'} in o[prop]. ok=false means the
// referenced repeat value does not exist (upstream returns undefined).
func replaceRepeatInProp(cc *compileCtx, prop string, o, repeater Value) (Value, bool) {
	val := o.Get(prop)
	repeatRef := isRepeatRef(val)
	if cc.v5 {
		// 5.8's isRepeatRef: field && !isString(field) && 'repeat' in field,
		// a TypeError on another truthy primitive, and true for a repeat
		// the field inherits from a prototype the clone gave it.
		repeatRef = val.IsTruthy() && !val.IsStr() && jsIn(val, "repeat")
	}
	if repeatRef {
		key := val.Get("repeat").AsString()
		if repeater.IsObj() && repeater.ObjValue().Has(key) {
			c := cloneObj(o.ObjValue())
			c.Set(prop, repeater.Get(key))
			return jsval.Obj(c), true
		}
		if repr, ok := inheritedPropertyText(key); ok && prop == "field" && repeater.IsObj() {
			// `field.repeat in repeater` is true for what every object
			// inherits, and the field becomes that function or object, which
			// the field name machinery reads as its text.
			c := cloneObj(o.ObjValue())
			c.Set(prop, jsval.Str(repr))
			return jsval.Obj(c), true
		}
		if inh, ok := inheritedValue(key); ok && repeater.IsObj() {
			// The datum becomes what the name inherits: Object.prototype
			// for "__proto__", else the member function.
			c := cloneObj(o.ObjValue())
			c.Set(prop, inh)
			return jsval.Obj(c), true
		}
		cc.warn(msgNoSuchRepeatedValue(val.Get("repeat")))
		return undef, false
	}
	return o, true
}

// inheritedPropertyText is the string form of the property of Object.prototype
// called key: a native function prints as `function name() { [native code] }`
// (constructor is Object), __proto__ is the prototype object itself.
func inheritedPropertyText(key string) (string, bool) {
	switch key {
	case "constructor":
		return "function Object() { [native code] }", true
	case "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable", "toString", "valueOf", "toLocaleString",
		"__defineGetter__", "__defineSetter__", "__lookupGetter__", "__lookupSetter__":
		return "function " + key + "() { [native code] }", true
	case "__proto__":
		return "[object Object]", true
	}
	return "", false
}

func replaceRepeaterInFieldDef(cc *compileCtx, fd, repeater Value) Value {
	fd2, ok := replaceRepeatInProp(cc, "field", fd, repeater)
	if !ok {
		return undef
	}
	fd = fd2
	if isSortableFieldDef(fd) && isSortField(cc, fd.Get("sort")) {
		if sort, ok := replaceRepeatInProp(cc, "field", fd.Get("sort"), repeater); ok && sort.IsTruthy() {
			c := cloneObj(fd.ObjValue())
			c.Set("sort", sort)
			fd = jsval.Obj(c)
		}
	}
	return fd
}

func replaceRepeaterInFieldOrDatumDef(cc *compileCtx, def, repeater Value) Value {
	if isFieldDef(cc, def) {
		return replaceRepeaterInFieldDef(cc, def, repeater)
	}
	dd, ok := replaceRepeatInProp(cc, "datum", def, repeater)
	if !ok {
		// datumDef !== def && !datumDef.type, of undefined.
		throw("Cannot read properties of undefined (reading 'type')")
	}
	if dd.ObjValue() != def.ObjValue() && !dd.Get("type").IsTruthy() {
		dd.ObjValue().Set("type", jsval.Str("nominal"))
	}
	return dd
}

func replaceRepeaterInChannelDef(cc *compileCtx, cd, repeater Value) Value {
	if isFieldOrDatumDef(cc, cd) {
		if fd := replaceRepeaterInFieldOrDatumDef(cc, cd, repeater); fd.IsTruthy() {
			return fd
		} else if isConditionalDef(cc, cd) {
			return mkv("condition", cd.Get("condition"))
		}
		return undef
	}
	if hasConditionalFieldOrDatumDef(cc, cd) {
		if fd := replaceRepeaterInFieldOrDatumDef(cc, cd.Get("condition"), repeater); fd.IsTruthy() {
			c := cloneObj(cd.ObjValue())
			c.Set("condition", fd)
			return jsval.Obj(c)
		}
		return jsval.Obj(omit(cd, "condition"))
	}
	return cd
}

func replaceRepeaterInMapping(cc *compileCtx, mapping, repeater Value) Value {
	out := jsval.NewObject(mapping.Len())
	for _, channel := range keysOf(mapping) {
		cc.work(1)
		if !hasProperty(mapping, channel) {
			continue
		}
		cd := mapping.Get(channel)
		if cd.IsArr() {
			var items []Value
			for _, x := range cd.Items() {
				cc.work(1)
				if r := replaceRepeaterInChannelDef(cc, x, repeater); r.IsTruthy() {
					items = append(items, r)
				}
			}
			out.Set(channel, jsval.Arr(items))
		} else if r := replaceRepeaterInChannelDef(cc, cd, repeater); !r.IsUndefined() {
			out.Set(channel, r)
		}
	}
	return jsval.Obj(out)
}

// countViews weighs the views the normalization makes of spec, before any
// is built (C15): one per view it maps, a repeat's spec once per
// combination of its row, column, layer and repeat values. Composite marks
// and path overlays add a few layers per unit on top, a small constant
// factor. The count saturates (it is a float), and a spec nested past
// maxDepth counts as one view: the normalizer rejects it.
//
// What a unit view compiles is not the same for every view: each copies
// the selections its composite parents declare (every one is pushed into
// every unit, C10: audit 2026-10-18), and compiles the text it inherits as
// well as its own: the config (and theme) every view reads, a layer's
// shared encoding, a repeated spec once per repetition. Expressions made of
// those copy them, so a unit weighs one, plus one per selection it receives,
// plus one per viewWeightBytes of specification it compiles; inline data
// (data and datasets) is passed through, not compiled, and does not count.
func countViews(cc *compileCtx, spec Value, config float64) float64 {
	sel, selBytes := countSelections(cc, spec, 0)
	perUnit := sel + (config+selBytes)/viewWeightBytes
	return countViewsAt(cc, spec, 0, perUnit)
}

// viewCopies is how many times a view's output copies, at most and in
// all, the text it compiles (a config's number format is written into the
// label expressions of every axis, the tooltip and the description), and
// viewWeightBytes the bytes of that text that weigh one view.
const (
	viewCopies      = 8
	viewWeightBytes = ViewBytes / viewCopies
)

// ViewBytes is the memory a view's weight stands for: a plain unit view's
// compiled Vega retains about 24 KiB and its compilation allocates ten
// times that as it goes. The memory limit admits ViewBytes of it a view.
const ViewBytes = 32768

// countViewsAt weighs the views of spec at depth, each unit view also
// weighing perUnit for what it inherits.
func countViewsAt(cc *compileCtx, spec Value, depth int, perUnit float64) float64 {
	cc.work(1)
	if !spec.IsObj() || depth > maxDepth {
		return 1
	}
	sum := func(list Value, perUnit float64) float64 {
		n := 1.0
		for _, s := range list.Items() {
			n += countViewsAt(cc, s, depth+1, perUnit)
		}
		return n
	}
	// lenOr is the length of a truthy list, else 1 (an inherited value).
	lenOr := func(v Value) float64 {
		if v.IsStr() && v.IsTruthy() {
			return float64(len(v.StrValue())) // its characters, at most its bytes
		}
		if v.IsTruthy() {
			return float64(v.Len())
		}
		return 1
	}
	switch {
	case isFacetSpec(nil, spec):
		return 1 + countViewsAt(cc, spec.Get("spec"), depth+1, perUnit)
	case isRepeatSpec(nil, spec):
		repeat := spec.Get("repeat")
		child := countViewsAt(cc, spec.Get("spec"), depth+1, perUnit)
		if repeat.IsArr() {
			return 1 + float64(float64(repeat.Len())*child)
		}
		n := lenOr(repeat.Get("row")) * lenOr(repeat.Get("column"))
		if isLayerRepeatSpec(cc, spec) {
			n *= 1 + float64(repeat.Get("layer").Len())
		}
		return 1 + float64(n*child)
	case isHConcatSpec(nil, spec):
		return sum(spec.Get("hconcat"), perUnit)
	case isVConcatSpec(nil, spec):
		return sum(spec.Get("vconcat"), perUnit)
	case isConcatSpec(nil, spec):
		return sum(spec.Get("concat"), perUnit)
	case isLayerSpec(nil, spec):
		// Every child inherits the layer's encoding and projection.
		shared := specBytes(cc, spec.Get("encoding"), 0) + specBytes(cc, spec.Get("projection"), 0)
		return sum(spec.Get("layer"), perUnit+shared/viewWeightBytes)
	}
	own := 0.0
	o := spec.ObjValue()
	for i := 0; i < o.Len(); i++ {
		if k := o.KeyAt(i); k != "data" && k != "datasets" {
			own += float64(len(k)) + specBytes(cc, o.ValueAt(i), 0)
		}
	}
	return 1 + perUnit + own/viewWeightBytes
}

// specBytesDepth bounds specBytes's recursion: past the 256 levels JSON may
// nest, and the 1,024 values may at run time.
const specBytesDepth = 1024

// countSelections counts the selection parameters of the composite views
// of spec, which the normalizer pushes into the units below them, and their
// bytes.
func countSelections(cc *compileCtx, spec Value, depth int) (n, bytes float64) {
	cc.work(1)
	if !spec.IsObj() || depth > maxDepth || isUnitSpec(nil, spec) {
		return 0, 0
	}
	if params := spec.Get("params"); params.IsArr() {
		for _, p := range params.Items() {
			if isSelectionParameter(p) {
				n++
				bytes += specBytes(cc, p, 0)
			}
		}
	}
	for _, k := range []string{"spec", "layer", "hconcat", "vconcat", "concat"} {
		c := spec.Get(k)
		if c.IsArr() {
			for _, x := range c.Items() {
				dn, db := countSelections(cc, x, depth+1)
				n, bytes = n+dn, bytes+db
			}
		} else if c.IsObj() {
			dn, db := countSelections(cc, c, depth+1)
			n, bytes = n+dn, bytes+db
		}
	}
	return n, bytes
}

// specBytes is about the size of v as JSON: its strings and keys by their
// bytes, every other value a few. A value nested past specBytesDepth counts
// as one of a few bytes (the parse bounds nesting far below that).
func specBytes(cc *compileCtx, v Value, depth int) float64 {
	cc.work(1)
	switch {
	case v.IsUndefined():
		return 0
	case v.IsStr():
		cc.work(int64(len(v.StrValue())) >> 10)
		return float64(len(v.StrValue())) + 2
	case depth > specBytesDepth:
		return 8
	case v.IsArr():
		n := 2.0
		for _, x := range v.Items() {
			n += 1 + specBytes(cc, x, depth+1)
		}
		return n
	case v.IsObj():
		o := v.ObjValue()
		n := 2.0
		for i := 0; i < o.Len(); i++ {
			n += float64(len(o.KeyAt(i))) + 4 + specBytes(cc, o.ValueAt(i), depth+1)
		}
		return n
	}
	return 8
}
