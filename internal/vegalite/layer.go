package vegalite

import (
	"strconv"

	"github.com/mgilbir/aster/internal/jsval"
)

func buildModel(cc *compileCtx, spec Value, parent Model, parentGivenName string, unitSize *Object, config Value, depth int) Model {
	cc.check()
	if depth > maxDepth {
		exceeded(depthMsg)
	}
	switch {
	case isFacetSpec(cc, spec):
		return newFacetModel(cc, spec, parent, parentGivenName, config, depth)
	case isLayerSpec(cc, spec):
		return newLayerModel(cc, spec, parent, parentGivenName, unitSize, config, depth)
	case isUnitSpec(cc, spec):
		return newUnitModel(cc, spec, parent, parentGivenName, unitSize, config)
	case isAnyConcatSpec(cc, spec):
		return newConcatModel(cc, spec, parent, parentGivenName, config, depth)
	}
	throw("%s", msgInvalidSpec(cc, spec))
	return nil
}

// layerModel overlays child views sharing one coordinate system.
type layerModel struct {
	*modelBase
	kids []Model
}

func newLayerModel(cc *compileCtx, spec Value, parent Model, parentGivenName string, parentGivenSize *Object, config Value, depth int) *layerModel {
	if depth > maxDepth { // layers nest without going through buildModel
		exceeded(depthMsg)
	}
	l := &layerModel{}
	var resolve *resolveIndex
	if r := spec.Get("resolve"); r.IsObj() {
		resolve = resolveFromSpec(cc, r)
	}
	l.modelBase = newModelBase(cc, l, spec, "layer", parent, parentGivenName, config, resolve, spec.Get("view"))
	layoutSize := cloneObj(parentGivenSize)
	if v := spec.Get("width"); v.IsTruthy() {
		layoutSize.Set("width", v)
	}
	if v := spec.Get("height"); v.IsTruthy() {
		layoutSize.Set("height", v)
	}
	for i, layer := range spec.Get("layer").Items() {
		cc.work(1)
		cc.check()
		name := l.getName("layer_" + jsval.JSNumberString(float64(i)))
		switch {
		case isLayerSpec(cc, layer):
			l.kids = append(l.kids, newLayerModel(cc, layer, l, name, layoutSize, config, depth+1))
		case isUnitSpec(cc, layer):
			l.kids = append(l.kids, newUnitModel(cc, layer, l, name, layoutSize, config))
		default:
			throw("Invalid spec: %s", stringify(cc, layer))
		}
	}
	return l
}

func resolveFromSpec(cc *compileCtx, r Value) *resolveIndex {
	res := &resolveIndex{scale: map[string]string{}, axis: map[string]string{}, legend: map[string]string{}}
	// The model keeps {scale: {}, axis: {}, legend: {}, ...duplicate(resolve)}.
	// In 5.8 that copy is the clone package's, which makes a "__proto__"
	// member the copy's prototype, and resolve.scale[channel] then reads a
	// mode the copy inherits; the spread takes resolve's own members only.
	// 6.4's structuredClone keeps "__proto__" a key, as r has it.
	keys := keysOf
	member := func(key string) Value { return r.Get(key) }
	if cc.v5 {
		r = duplicate(cc, r)
		keys = forInKeys
		member = func(key string) Value {
			v, _ := r.ObjValue().Get(key)
			return v
		}
	}
	for kind, key := range []string{"scale", "axis", "legend"} {
		if o := r.Get(key); r.IsObj() && r.ObjValue().Has(key) && !o.IsUndefined() && !isObject(o) {
			res.prim[kind] = &o
		}
	}
	// An invalid mode equals neither "shared" nor "independent". A scale's
	// mode is defaulted with ??=, so only null and undefined are unset there;
	// a guide's is read with || 'shared', so any falsy one is.
	fill := func(dst map[string]string, v Value, nullishOnly bool) {
		for _, k := range keys(v) {
			s := v.Get(k)
			switch {
			case s.IsStr() && s.StrValue() != "":
				dst[k] = s.StrValue()
			case s.IsTruthy() || (nullishOnly && !s.IsNullish()):
				dst[k] = "\x00invalid"
			}
		}
	}
	fill(res.scale, member("scale"), true)
	fill(res.axis, member("axis"), false)
	fill(res.legend, member("legend"), false)
	return res
}

// forInKeys is the keys `for (k in v)` visits for an object: its own, then
// those of its prototype chain it does not shadow (an array prototype's
// indexes). Object.prototype's members are not enumerable.
func forInKeys(v Value) []string {
	if !v.IsObj() {
		return keysOf(v)
	}
	var out []string
	seen := map[string]bool{}
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	q := v
	for depth := 0; depth <= jsval.MaxValueDepth && q.IsObj(); depth++ {
		for _, k := range q.ObjValue().Keys() {
			add(k)
		}
		q = q.ObjValue().Prototype()
	}
	if q.IsArr() {
		for i := 0; i < q.Len(); i++ {
			add(strconv.Itoa(i))
		}
	}
	return out
}

func (l *layerModel) children() []Model { return l.kids }

func (l *layerModel) parseData() {
	cc := l.b().ctx
	l.comp.data = parseDataFor(l)
	for _, c := range l.kids {
		cc.work(modelStep)
		c.parseData()
	}
}

func (l *layerModel) parseLayoutSize() { parseLayerLayoutSize(l) }

func (l *layerModel) parseSelections() {
	cc := l.b().ctx
	l.comp.selection = newOmap[*selectionComponent]()
	for _, c := range l.kids {
		cc.work(modelStep)
		c.parseSelections()
		cs := c.b().comp.selection
		for _, k := range cs.keyList() {
			cc.work(1)
			v, _ := cs.get(k)
			l.comp.selection.set(k, v)
		}
	}
	warnMultiViewAnimation(cc, l.comp.selection)
}

// warnMultiViewAnimation is the error upstream logs (log.error, which does
// not throw) when a composite view holds a timer selection.
func warnMultiViewAnimation(cc *compileCtx, sels *omap[*selectionComponent]) {
	for _, k := range sels.keysView() {
		cc.work(1)
		if isTimerSelection(cc, sels.lookup(k)) {
			cc.warn(msgMultiViewAnimationUnsupported)
			return
		}
	}
}

func (l *layerModel) parseMarkGroup() {
	cc := l.b().ctx
	for _, c := range l.kids {
		cc.work(modelStep)
		c.parseMarkGroup()
	}
}

func (l *layerModel) parseAxesAndHeaders() { parseLayerAxes(l) }

func (l *layerModel) assembleSelectionTopLevelSignals(signals []Value) []Value {
	cc := l.b().ctx
	for _, c := range l.kids {
		cc.work(modelStep)
		signals = c.assembleSelectionTopLevelSignals(signals)
	}
	return signals
}

func (l *layerModel) assembleSignals() []Value {
	cc := l.b().ctx
	signals := assembleAxisSignals(l)
	for _, c := range l.kids {
		cc.work(modelStep)
		signals = append(signals, c.assembleSignals()...)
	}
	return signals
}

func (l *layerModel) assembleLayoutSignals() []Value {
	cc := l.b().ctx
	signals := assembleLayoutSignals(l)
	for _, c := range l.kids {
		cc.work(modelStep)
		signals = append(signals, c.assembleLayoutSignals()...)
	}
	return signals
}

func (l *layerModel) assembleSelectionData(acc *selDataAcc) {
	cc := l.b().ctx
	for _, c := range l.kids {
		cc.work(modelStep)
		c.assembleSelectionData(acc)
	}
}

func (l *layerModel) assembleGroupStyle() Value {
	cc := l.b().ctx
	// A Set of the styles as given (SameValueZero: an array is one style
	// by reference, never by its text).
	seen := map[jsval.InternKey]bool{}
	var styles []Value
	for _, c := range l.kids {
		cc.work(modelStep)
		for _, s := range arrayOf(c.assembleGroupStyle()) {
			cc.work(1)
			if k := s.MapKey(); !seen[k] {
				seen[k] = true
				styles = append(styles, s)
			}
		}
	}
	switch {
	case len(styles) > 1:
		return jsval.Arr(styles)
	case len(styles) == 1:
		return styles[0]
	}
	return undef
}

func (l *layerModel) assembleTitle() Value {
	cc := l.b().ctx
	if t := l.modelBase.assembleTitle(); t.IsTruthy() {
		return t
	}
	for _, c := range l.kids {
		cc.work(modelStep)
		if t := c.assembleTitle(); t.IsTruthy() {
			return t
		}
	}
	return undef
}

func (l *layerModel) assembleLayout() Value { return jsval.Null }

func (l *layerModel) assembleMarks() []Value {
	cc := l.b().ctx
	var marks []Value
	for _, c := range l.kids {
		cc.work(modelStep)
		marks = append(marks, c.assembleMarks()...)
	}
	return assembleLayerSelectionMarks(l, marks)
}

func (l *layerModel) assembleLegends() []Value {
	cc := l.b().ctx
	legends := assembleLegends(l)
	for _, c := range l.kids {
		cc.work(modelStep)
		legends = append(legends, c.assembleLegends()...)
	}
	return legends
}

// ---- concat ----

type concatModel struct {
	*modelBase
	kids []Model
}

func newConcatModel(cc *compileCtx, spec Value, parent Model, parentGivenName string, config Value, depth int) *concatModel {
	c := &concatModel{}
	var resolve *resolveIndex
	if r := spec.Get("resolve"); r.IsObj() {
		resolve = resolveFromSpec(cc, r)
	}
	c.modelBase = newModelBase(cc, c, spec, "concat", parent, parentGivenName, config, resolve, undef)
	if ax := spec.Get("resolve").Get("axis"); strIs(ax.Get("x"), "shared") || strIs(ax.Get("y"), "shared") {
		cc.warn(msgConcatCannotShareAxis)
	}
	var childSpecs Value
	switch {
	case isVConcatSpec(cc, spec):
		childSpecs = spec.Get("vconcat")
	case isHConcatSpec(cc, spec):
		childSpecs = spec.Get("hconcat")
	default:
		childSpecs = spec.Get("concat")
	}
	for i, child := range childSpecs.Items() {
		cc.work(1)
		cc.check()
		c.kids = append(c.kids, buildModel(cc, child, c, c.getName("concat_"+jsval.JSNumberString(float64(i))), nil, config, depth+1))
	}
	return c
}

func (c *concatModel) children() []Model { return c.kids }

func (c *concatModel) parseData() {
	cc := c.b().ctx
	c.comp.data = parseDataFor(c)
	for _, k := range c.kids {
		cc.work(modelStep)
		k.parseData()
	}
}

func (c *concatModel) parseSelections() {
	cc := c.b().ctx
	c.comp.selection = newOmap[*selectionComponent]()
	for _, k := range c.kids {
		cc.work(modelStep)
		k.parseSelections()
		cs := k.b().comp.selection
		for _, key := range cs.keyList() {
			cc.work(1)
			v, _ := cs.get(key)
			c.comp.selection.set(key, v)
		}
	}
	warnMultiViewAnimation(cc, c.comp.selection)
}

func (c *concatModel) parseMarkGroup() {
	cc := c.b().ctx
	for _, k := range c.kids {
		cc.work(modelStep)
		k.parseMarkGroup()
	}
}

func (c *concatModel) parseAxesAndHeaders() {
	cc := c.b().ctx
	for _, k := range c.kids {
		cc.work(modelStep)
		k.parseAxesAndHeaders()
	}
}

func (c *concatModel) parseLayoutSize() { parseConcatLayoutSize(c) }

func (c *concatModel) assembleSelectionTopLevelSignals(signals []Value) []Value {
	cc := c.b().ctx
	for _, k := range c.kids {
		cc.work(modelStep)
		signals = k.assembleSelectionTopLevelSignals(signals)
	}
	return signals
}

func (c *concatModel) assembleSignals() []Value {
	cc := c.b().ctx
	for _, k := range c.kids {
		cc.work(modelStep)
		k.assembleSignals()
	}
	return nil
}

func (c *concatModel) assembleLayoutSignals() []Value {
	cc := c.b().ctx
	signals := assembleLayoutSignals(c)
	for _, k := range c.kids {
		cc.work(modelStep)
		signals = append(signals, k.assembleLayoutSignals()...)
	}
	return signals
}

func (c *concatModel) assembleSelectionData(acc *selDataAcc) {
	cc := c.b().ctx
	for _, k := range c.kids {
		cc.work(modelStep)
		k.assembleSelectionData(acc)
	}
}

func (c *concatModel) assembleMarks() []Value {
	cc := c.b().ctx
	var out []Value
	for _, k := range c.kids {
		cc.work(modelStep)
		title := k.assembleTitle()
		style := k.assembleGroupStyle()
		encodeEntry := k.b().assembleGroupEncodeEntry(false)
		o := mk("type", "group", "name", k.b().getName("group"))
		if title.IsTruthy() {
			o.Set("title", title)
		}
		if style.IsTruthy() {
			o.Set("style", style)
		}
		if encodeEntry.IsTruthy() {
			o.Set("encode", mkv("update", encodeEntry))
		}
		spread(o, jsval.Obj(assembleGroup(k, nil)))
		out = append(out, jsval.Obj(o))
	}
	return out
}

func (c *concatModel) assembleGroupStyle() Value { return undef }

func (c *concatModel) assembleDefaultLayout() *Object {
	o := jsval.NewObject(3)
	if cols := c.layout.Lookup("columns"); !cols.IsNullish() {
		o.Set("columns", cols)
	}
	o.Set("bounds", jsval.Str("full"))
	o.Set("align", jsval.Str("each"))
	return o
}

func (c *concatModel) assembleTitle() Value     { return c.modelBase.assembleTitle() }
func (c *concatModel) assembleLegends() []Value { return c.modelBase.assembleLegends() }
func (c *concatModel) assembleLayout() Value    { return c.modelBase.assembleLayout() }
