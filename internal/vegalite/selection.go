package vegalite

import (
	"strconv"
	"strings"
	"time"

	"github.com/mgilbir/aster/internal/format"
	"github.com/mgilbir/aster/internal/jsval"
)

// Selection parameters — vega-lite/src/compile/selection/*.ts. A selection
// component keeps the parsed parameter properties in props (its keys mirror
// upstream's selection component object) plus typed projection data.

const (
	storeSuffix        = "_store"
	tupleSuffix        = "_tuple"
	modifySuffix       = "_modify"
	tupleFields        = "_tuple_fields"
	brushSuffix        = "_brush"
	scaleTrigger       = "_scale_trigger"
	geoInitTick        = "geo_interval_init_tick"
	initSuffix         = "_init"
	centerSuffix       = "_center"
	toggleSuffix       = "_toggle"
	vlSelectionResolve = "vlSelectionResolve"
	curr               = "_curr"
)

type selProjItem struct {
	field      string
	channel    string
	typ        string
	index      int
	dataSignal string
	visSignal  string
	hasVisual  bool
	geoChannel string
	hasLegend  bool
	isChannel  bool // built from an encoding channel (field, channel, type order)
	// fieldV is the field as the spec gave it when it is not a string (a
	// projected field of null): assembling reads it as an access path.
	fieldV Value
	// channelV and geoChannelV are the channel and the geo channel as
	// upstream holds them: the encoding's name as the specification gave it
	// (["y"] reads the y encoding as a key, and is no 'y' to ===), and the
	// position a latitude or longitude maps to (undefined for none). channel
	// and geoChannel are their texts, the keys they are read as.
	channelV, geoChannelV Value
}

// fieldPath is replacePathInField(p.field).
// legendBound is proj.hasLegend: the projection's own flag, else what
// Object.prototype holds under that name, which a legend over a field named
// "__proto__" writes there (see jsRealm) for every projection to inherit.
func (p *selProjItem) legendBound(cc *compileCtx) bool {
	if p.hasLegend {
		return true
	}
	if cc == nil || cc.jsr == nil {
		return false
	}
	v, ok := cc.jsr.protoProp("hasLegend")
	return ok && jsRefTruthy(jsRef{found: true, val: v})
}

// fieldValue is the projection's field as upstream holds it.
func (p *selProjItem) fieldValue() Value {
	if !p.fieldV.IsUndefined() {
		return p.fieldV
	}
	return jsval.Str(p.field)
}

func (p *selProjItem) fieldPath() string {
	if !p.fieldV.IsUndefined() {
		return replacePathInFieldV(p.fieldV)
	}
	return replacePathInField(p.field)
}

func (p *selProjItem) assembled() Value {
	o := jsval.NewObject(4)
	if p.isChannel {
		o.Set("field", jsval.Str(p.fieldPath()))
		o.Set("channel", p.channelV)
		o.Set("type", jsval.Str(p.typ))
		if !p.geoChannelV.IsUndefined() {
			o.Set("geoChannel", p.geoChannelV)
		}
	} else {
		o.Set("type", jsval.Str(p.typ))
		o.Set("field", jsval.Str(p.fieldPath()))
	}
	return jsval.Obj(o)
}

type selProjection struct {
	items          []*selProjItem
	hasChannel     *omap[*selProjItem]
	hasField       *omap[*selProjItem] // a plain object (see jsRealm)
	hasSelectionID bool
	timeUnit       *timeUnitNode
}

type selectionComponent struct {
	cc           *compileCtx
	name         string
	typ          string // the type compared with ===: "" for one that is not a string
	typKey       string // the type read as a key (model.config.selection[type])
	props        *Object
	project      *selProjection
	materialized *outputNode
	scalesBound  []*selProjItem
}

func (s *selectionComponent) events() Value { return s.props.Lookup("events") }

// globalResolve is selCmpt.resolve === 'global' (strictly: ["global"] is
// not).
func (s *selectionComponent) globalResolve() bool { return strIs(s.props.Lookup("resolve"), "global") }

func isLegendBinding(bind Value) bool {
	return (bind.IsStr() && bind.StrValue() == "legend") || (bind.IsObj() && bind.Get("legend").IsTruthy())
}
func isLegendStreamBinding(bind Value) bool { return isLegendBinding(bind) && isObject(bind) }

func isTimerSelection(cc *compileCtx, s *selectionComponent) bool {
	if cc.v5 {
		return false // timer (animation) selections are a 6.x feature
	}
	// events.find((e) => 'type' in e && e.type === 'timer')
	for _, e := range s.events().Items() {
		cc.work(1)
		if jsIn(e, "type") && strIs(jsProp(e, "type"), "timer") {
			return true
		}
	}
	return false
}

func disableDirectManipulation(s *selectionComponent, selDef Value) {
	sel := selDef.Get("select")
	if sel.IsStr() || !sel.Get("on").IsTruthy() {
		s.props.Delete("events")
	}
	if sel.IsStr() || !sel.Get("clear").IsTruthy() {
		s.props.Delete("clear")
	}
	if sel.IsStr() || !sel.Get("toggle").IsTruthy() {
		s.props.Delete("toggle")
	}
}

func getFacetModelOf(m Model) *facetModel {
	p := m.b().parent
	for p != nil {
		if f, ok := p.(*facetModel); ok {
			return f
		}
		p = p.b().parent
	}
	return nil
}

func unitName(m Model, escape bool) string {
	name := m.b().name
	if escape {
		name = stringValue(m.b().ctx, m.b().nameV) // stringValue(m.b().ctx, model.name), as given
	}
	if f := getFacetModelOf(m); f != nil {
		for _, channel := range facetChannels {
			if fd := f.facet.Lookup(channel); fd.IsTruthy() {
				name += " + '__facet_" + channel + "_' + (facet[" + stringValue(m.b().ctx, jsval.Str(f.vgField(channel, fieldRefOption{}))) + "])"
			}
		}
	}
	return name
}

func requiresSelectionID(m Model) bool {
	cc := m.b().ctx
	sel := m.b().comp.selection
	if sel == nil {
		return false
	}
	for _, k := range sel.keyList() {
		cc.work(1)
		if sel.m[k].project.hasSelectionID {
			return true
		}
	}
	return false
}

// ---- parsing ----

func parseUnitSelection(m *unitModel, selDefs []Value) *omap[*selectionComponent] {
	cc := m.b().ctx

	selCmpts := newOmap[*selectionComponent]()
	selectionConfig := m.config.Get("selection")
	if len(selDefs) == 0 {
		return selCmpts
	}
	nTimer := 0
	for _, def := range selDefs {
		cc.work(modelStep)
		name := varNameOf(def.Get("name"))
		selDef := def.Get("select")
		// The type as given: selectionConfig[type] reads it as a key, the
		// compilers compare it with === (so ["point"] is no point
		// selection), and the component holds it as it is.
		typV := selDef
		if !selDef.IsStr() {
			typV = selDef.Get("type")
		}
		typ, _ := typV.Strict()
		var defaults *Object
		if isObject(selDef) {
			defaults = duplicate(cc, selDef).ObjValue()
		} else {
			defaults = mk("type", typV)
		}
		cfg := selectionConfig.Get(propKey(cc, typV))
		// defaults[key] is a property read: under 5.8 the clone may have
		// given defaults a prototype ("__proto__" in the selection), which
		// answers too.
		dval := jsval.Obj(defaults)
		for _, key := range keysOf(cfg) {
			cc.work(1)
			if key == "fields" || key == "encodings" {
				continue
			}
			if key == "mark" {
				defaults.Set("mark", jsval.Obj(merged(cfg.Get("mark"), dval.Get("mark"))))
			}
			dv := dval.Get(key)
			if dv.IsUndefined() || (dv.IsBool() && dv.BoolValue()) {
				defaults.Set(key, duplicate(cc, coalesce(cfg.Get(key), dv)))
			}
		}
		props := cloneObj(defaults)
		props.Set("name", jsval.Str(name))
		props.Set("type", typV)
		props.Set("init", def.Get("value"))
		props.Set("bind", def.Get("bind"))
		if on := dval.Get("on"); on.IsStr() {
			props.Set("events", jsval.Arr(parseSelector(cc, on.StrValue(), "scope")))
		} else {
			props.Set("events", jsval.Arr(arrayOf(duplicate(cc, on))))
		}
		sc := &selectionComponent{cc: cc, name: name, typ: typ, typKey: propKey(cc, typV), props: props, project: &selProjection{
			hasChannel: newOmap[*selProjItem](), hasField: newLookupOmap[*selProjItem](),
		}}
		selCmpts.assign(name, sc) // selCmpts[name] = …: a plain object (see jsRealm)
		if isTimerSelection(cc, sc) {
			nTimer++
			if nTimer > 1 {
				selCmpts.del(name)
				continue
			}
		}
		defClone := duplicate(cc, def)
		for _, c := range selectionCompilers {
			if c.defined(sc) && c.parse != nil {
				c.parse(m, sc, defClone)
			}
		}
	}
	if nTimer > 1 && !cc.v5 {
		cc.warn(msgMultipleTimerAnimationSelection)
	}
	return selCmpts
}

func parseSelectionPredicate(m Model, pred Value, dfnode dfNode, datum string) string {
	var vname string
	if pred.IsStr() {
		vname = varName(pred.StrValue())
	} else {
		vname = varNameOf(pred.Get("param"))
	}
	store := stringValue(m.b().ctx, jsval.Str(vname+storeSuffix))
	var sel *selectionComponent
	if m != nil {
		var junk bool
		if sel, junk = m.b().trySelectionComponent(vname); junk {
			// Object.prototype's value has no `project`.
			throw("Cannot read properties of undefined (reading 'timeUnit')")
		}
	}
	if sel == nil {
		return "!!" + vname
	}
	if sel.project.timeUnit != nil {
		child := dfnode
		if child == nil {
			child = m.b().comp.data.raw
		}
		tunode := sel.project.timeUnit.clone().(*timeUnitNode)
		tunode.cc = sel.project.timeUnit.cc
		if child.base().par != nil {
			tunode.insertAsParentOf(child)
		} else {
			child.base().setParent(tunode)
		}
	}
	fn := "vlSelectionTest("
	if sel.project.hasSelectionID {
		fn = "vlSelectionIdTest("
	}
	resolve := ")"
	if !sel.globalResolve() {
		resolve = ", " + stringValue(m.b().ctx, sel.props.Lookup("resolve")) + ")"
	}
	test := fn + store + ", " + datum + resolve
	length := "length(data(" + store + "))"
	if pred.Get("empty").IsBool() && !pred.Get("empty").BoolValue() {
		return length + " && " + test
	}
	return "!" + length + " || " + test
}

func parseSelectionExtent(m Model, param Value, extent Value) string {
	cc := m.b().ctx
	vname := varNameOf(param)
	encoding := extent.Get("encoding")
	field := extent.Get("field")
	sel, junk := m.b().trySelectionComponent(vname)
	if junk {
		if !field.IsTruthy() {
			throw("Cannot read properties of undefined (reading 'items')")
		}
		// the function's name, or none for Object.prototype itself
		fname := "undefined"
		if vname != "__proto__" {
			fname = vname
			if vname == "constructor" {
				fname = "Object"
			}
		}
		return fname + "[" + stringValue(cc, jsval.Str(replacePathInField(field.AsString()))) + "]"
	}
	if sel == nil {
		return vname
	}
	// selCmpt.project.items[0].field
	firstField := func() Value {
		if len(sel.project.items) == 0 {
			throw("Cannot read properties of undefined (reading 'field')")
		}
		return jsval.Str(sel.project.items[0].field)
	}
	if !encoding.IsTruthy() && !field.IsTruthy() {
		field = firstField()
		if len(sel.project.items) > 1 {
			cc.warn(msgSelectionAsScaleDomainWithoutField(cc, field.StrValue()))
		}
	} else if encoding.IsTruthy() && !field.IsTruthy() {
		var encs []*selProjItem
		for _, p := range sel.project.items {
			cc.work(1)
			if strIs(encoding, p.channel) { // p.channel === encoding
				encs = append(encs, p)
			}
		}
		if len(encs) != 1 {
			field = firstField()
			cc.warn(msgSelectionAsScaleDomainWrongEncodings(cc, len(encs), encoding, extent.Get("param"), field.StrValue()))
		} else {
			field = jsval.Str(encs[0].field)
		}
	}
	return sel.name + "[" + stringValue(cc, jsval.Str(replacePathInField(field.AsString()))) + "]"
}

func materializeSelections(m *unitModel, main *outputNode) {
	cc := m.ctx
	if m.comp.selection == nil {
		return
	}
	for _, name := range m.comp.selection.keyList() {
		cc.work(1)
		sel := m.comp.selection.m[name]
		lookupName := m.getName("lookup_" + name)
		fn := newFilterNode(main, m, mkv("param", name))
		out := newOutputNode(fn, lookupName, dsLookup, m.comp.data.outputNodeRefCounts)
		m.comp.data.outputNodes[lookupName] = out
		sel.materialized = out
	}
}

// ---- compilers ----

type selectionCompiler struct {
	defined         func(s *selectionComponent) bool
	parse           func(m *unitModel, s *selectionComponent, selDef Value)
	signals         func(m *unitModel, s *selectionComponent, signals []Value) []Value
	topLevelSignals func(m Model, s *selectionComponent, signals []Value) []Value
	modifyExpr      func(m *unitModel, s *selectionComponent, expr string) string
	marks           func(m *unitModel, s *selectionComponent, marks []Value) []Value
}

var selectionCompilers []selectionCompiler

func init() {
	selectionCompilers = []selectionCompiler{
		pointCompiler, intervalCompiler, projectCompiler, toggleCompiler, inputsCompiler,
		scalesCompiler, legendsCompiler, clearCompiler, translateCompiler, zoomCompiler, nearestCompiler,
	}
}

// signal helpers

// signalIndex maps signal names to their first position in one signals slice.
// Selection compilers look signals up by name once per selection; scanning the
// list each time made a spec with many params quadratic. The index follows a
// slice that only grows by appending in place and is rebuilt when a different
// slice arrives.
type signalIndex struct {
	base *Value
	n    int
	idx  map[string]int
}

func (c *compileCtx) signalPos(signals []Value, name string) int {
	if len(signals) == 0 {
		return -1
	}
	si := &c.sigIdx
	if si.base != &signals[0] || si.n > len(signals) || si.idx == nil {
		si.base, si.n, si.idx = &signals[0], 0, make(map[string]int, len(signals))
	}
	for ; si.n < len(signals); si.n++ {
		c.work(1)
		if n := signals[si.n].Get("name"); n.IsStr() {
			if _, ok := si.idx[n.StrValue()]; !ok {
				si.idx[n.StrValue()] = si.n
			}
		}
	}
	if i, ok := si.idx[name]; ok {
		if n := signals[i].Get("name"); n.IsStr() && n.StrValue() == name {
			return i
		}
		si.base = nil // stale: rescan next time
		for j, s := range signals {
			c.work(1)
			if n := s.Get("name"); n.IsStr() && n.StrValue() == name {
				return j
			}
		}
	}
	return -1
}

func findSignal(cc *compileCtx, signals []Value, name string) *Object {
	if i := cc.signalPos(signals, name); i >= 0 {
		return signals[i].ObjValue()
	}
	return nil
}

func findSignalIndex(cc *compileCtx, signals []Value, name string) int {
	return cc.signalPos(signals, name)
}

// pushOn appends an event handler to a signal's `on` array.
//
// Upstream pushes onto `signal.on` of a signal found by name; when no such
// signal exists (a pan or zoom whose projected channel has no signal, as for
// the geographic latitude channel) that is a TypeError, an error here too.
func pushOn(sg *Object, handler Value) {
	if sg == nil {
		throw("Cannot read properties of undefined (reading 'on')")
	}
	on := sg.Lookup("on")
	items := append(append([]Value{}, on.Items()...), handler)
	sg.Set("on", jsval.Arr(items))
}

func cleanupEmptyOnArray(cc *compileCtx, signals []Value) []Value {
	for _, s := range signals {
		cc.work(1)
		if o := s.ObjValue(); o != nil {
			if on := o.Lookup("on"); on.IsArr() && on.Len() == 0 {
				o.Delete("on")
			}
		}
	}
	return signals
}

func assembleInitExpr(cc *compileCtx, init Value, wrap func(string) string) string {
	s, _ := assembleInitExprOK(cc, init, wrap)
	return s
}

// assembleInitExprOK is assembleInit(init) as an expression, and false
// when it is undefined: stringify(undefined) is undefined, which the
// identity wrap keeps (an array's join writes it as nothing) and another
// wrap interpolates as "undefined".
func assembleInitExprOK(cc *compileCtx, init Value, wrap func(string) string) (string, bool) {
	if init.IsArr() {
		parts := make([]string, init.Len())
		for i, v := range init.Items() {
			cc.work(1)
			parts[i] = assembleInitExpr(cc, v, wrap)
		}
		return "[" + joinCC(cc, parts, ", ") + "]", true
	} else if isDateTime(cc, init) {
		return applyWrap(wrap, dateTimeToExpr(cc, init)), true
	}
	b := newSbuf(cc)
	if !stringifyTo(cc, &b, init) {
		if wrap == nil {
			return "", false
		}
		return wrap("undefined"), true
	}
	return applyWrap(wrap, b.String()), true
}

func applyWrap(wrap func(string) string, s string) string {
	if wrap == nil {
		return s
	}
	return wrap(s)
}

func assembleInitValue(cc *compileCtx, init Value, loc *time.Location) Value {
	if init.IsArr() {
		items := make([]Value, init.Len())
		for i, v := range init.Items() {
			cc.work(1)
			items[i] = assembleInitValue(cc, v, loc)
		}
		return jsval.Arr(items)
	} else if isDateTime(cc, init) {
		return jsval.Num(dateTimeToTimestamp(cc, init, loc))
	}
	return init
}

// idWrap is the identity wrap (assembleInit's default).
var idWrap func(string) string

// dateTimeToTimestamp is upstream's: +new Date(...parts), or Date.UTC, with
// the parts as JavaScript reads them (format's DatetimeArgs and UTCArgs:
// ToNumber, a non-finite part makes NaN, two-digit years are 19xx, and a time
// out of range is NaN). The parts are spec values, so they are never
// converted to Go integers, whose conversion of a huge or non-finite float is
// implementation-defined.
func dateTimeToTimestamp(cc *compileCtx, d Value, local *time.Location) float64 {
	parts := dateTimeParts(cc, d, true)
	args := make([]float64, len(parts))
	for i, p := range parts {
		args[i] = jsval.ToNumber(p) // Date.UTC(...parts)
	}
	if d.Get("utc").IsTruthy() {
		return format.UTCArgs(args...)
	}
	return format.Local(local).DatetimeArgs(args...)
}

func assembleUnitSelectionSignals(m *unitModel, signals []Value) []Value {
	if m.comp.selection == nil {
		return cleanupEmptyOnArray(m.ctx, signals)
	}
	// Compilers append to signals in place; work on a private copy.
	cc := m.ctx
	signals = append(make([]Value, 0, len(signals)+8*m.comp.selection.len()), signals...)
	for _, name := range m.comp.selection.keyList() {
		cc.work(modelStep)
		sel := m.comp.selection.m[name]
		var resolveExpr string
		if sel.globalResolve() {
			resolveExpr = "true"
		} else {
			resolveExpr = "{unit: " + unitName(m, true) + "}"
		}
		modifyExpr := sel.name + tupleSuffix + ", " + resolveExpr
		for _, c := range selectionCompilers {
			if !c.defined(sel) {
				continue
			}
			if c.signals != nil {
				signals = c.signals(m, sel, signals)
			}
			if c.modifyExpr != nil {
				modifyExpr = c.modifyExpr(m, sel, modifyExpr)
			}
		}
		signals = append(signals, mkv(
			"name", sel.name+modifySuffix,
			"on", arr(mkv("events", mkv("signal", sel.name+tupleSuffix), "update", "modify("+stringValue(cc, jsval.Str(sel.name+storeSuffix))+", "+modifyExpr+")")),
		))
	}
	return cleanupEmptyOnArray(cc, signals)
}

func assembleFacetSignals(m *facetModel, signals []Value) []Value {
	cc := m.b().ctx

	if m.comp.selection != nil && m.comp.selection.len() > 0 {
		name := stringValue(cc, jsval.Str(m.getName("cell")))
		sg := mkv("name", "facet", "value", mkv(), "on", arr(mkv(
			"events", jsval.Arr(parseSelector(cc, mouseMoveEvent(cc), "scope")),
			"update", "isTuple(facet) ? facet : group("+name+").datum")))
		signals = append([]Value{sg}, signals...)
	}
	return cleanupEmptyOnArray(cc, signals)
}

func assembleTopLevelSignals(m Model, signals []Value) []Value {
	cc := m.b().ctx

	sel := m.b().comp.selection
	hasSelections := false
	// The list grows in place, as upstream's array does: copying it per
	// unit would also make the signal index (signalPos) start over for
	// every unit, quadratic in the units (X13).
	if sel != nil {
		for _, name := range sel.keyList() {
			cc.work(modelStep)
			s := sel.m[name]
			store := stringValue(cc, jsval.Str(s.name+storeSuffix))
			if findSignal(cc, signals, s.name) == nil {
				resolveV := s.props.Lookup("resolve")
				if s.globalResolve() {
					resolveV = jsval.Str("union")
				}
				isPoint := ")"
				if s.typ == "point" {
					isPoint = ", true, true)"
				}
				signals = append(signals, mkv("name", s.name, "update", vlSelectionResolve+"("+store+", "+stringValue(cc, resolveV)+isPoint))
			}
			hasSelections = true
			for _, c := range selectionCompilers {
				if c.defined(s) && c.topLevelSignals != nil {
					signals = c.topLevelSignals(m, s, signals)
				}
			}
		}
	}
	if hasSelections {
		if findSignal(cc, signals, "unit") == nil {
			signals = append([]Value{mkv("name", "unit", "value", mkv(), "on", arr(mkv("events", mouseMoveEvent(cc), "update", "isTuple(group()) ? group() : unit")))}, signals...)
		}
	}
	return cleanupEmptyOnArray(cc, signals)
}

// selDataAcc is the data list that assembleSelectionData threads through
// every unit of the view tree. Upstream passes an array: each unit (6.x)
// returns its selection stores, then the array it was given, then its
// animation data, a new array per unit; 5.8 appends its stores to a copy.
// Copying the array and searching it per unit is quadratic in the units
// (X13), so the list is kept in blocks: the stores of each unit in front (a
// later unit's before an earlier one's), the data given at the start, then
// what was appended. first holds the first entry of each name in the list,
// which is what upstream's find returns.
type selDataAcc struct {
	cc    *compileCtx
	front [][]Value // per unit, in the order prepended
	mid   []Value
	back  []Value
	// first is the first entry of each name, built on the first lookup
	// (index), so a chart without selections, which never looks, never
	// builds it; from then on each entry added keeps it current. Its keys
	// are the names the list holds.
	indexed bool
	first   map[string]Value
}

func newSelDataAcc(cc *compileCtx, data []Value) *selDataAcc {
	return &selDataAcc{cc: cc, mid: data}
}

// index builds first from the whole list, once.
func (a *selDataAcc) index() {
	if a.indexed {
		return
	}
	a.indexed = true
	a.first = map[string]Value{}
	for _, d := range a.list() {
		a.cc.work(1)
		a.noteBack(d)
	}
}

// hasName says whether an entry of the list is named n.
func (a *selDataAcc) hasName(n string) bool {
	a.index()
	_, ok := a.first[n]
	return ok
}

// firstNamed is the first entry of the list named n (upstream's find).
func (a *selDataAcc) firstNamed(n string) Value {
	a.index()
	return a.first[n]
}

func (a *selDataAcc) empty() bool { return len(a.front) == 0 && len(a.mid) == 0 && len(a.back) == 0 }

// noteBack records d, now the last entry of the list.
func (a *selDataAcc) noteBack(d Value) {
	if !a.indexed {
		return
	}
	if n := d.Get("name"); n.IsStr() {
		if _, ok := a.first[n.StrValue()]; !ok {
			a.first[n.StrValue()] = d
		}
	}
}

// prepend puts block before every entry of the list.
func (a *selDataAcc) prepend(block []Value) {
	if len(block) == 0 {
		return
	}
	a.front = append(a.front, block)
	if !a.indexed {
		return
	}
	for i := len(block) - 1; i >= 0; i-- {
		a.cc.work(1)
		if n := block[i].Get("name"); n.IsStr() {
			a.first[n.StrValue()] = block[i]
		}
	}
}

func (a *selDataAcc) appendAll(block []Value) {
	for _, d := range block {
		a.cc.work(1)
		a.back = append(a.back, d)
		a.noteBack(d)
	}
}

// list is the whole list, in upstream's order.
func (a *selDataAcc) list() []Value {
	n := len(a.mid) + len(a.back)
	for _, b := range a.front {
		n += len(b)
	}
	out := make([]Value, 0, n)
	for i := len(a.front) - 1; i >= 0; i-- {
		out = append(out, a.front[i]...)
	}
	out = append(out, a.mid...)
	return append(out, a.back...)
}

func assembleUnitSelectionData(m *unitModel, acc *selDataAcc) {
	cc := m.b().ctx

	var selectionData, animationData []Value
	// Store names added by this unit; upstream checks them together with
	// the data it was given.
	added := map[string]bool{}
	hadData := !acc.empty()
	unit := unitName(m, false)
	if m.comp.selection != nil {
		for _, name := range m.comp.selection.keyList() {
			cc.work(1)
			sel := m.comp.selection.m[name]
			store := mk("name", sel.name+storeSuffix)
			if sel.project.hasSelectionID {
				store.Set("transform", arr(mkv("type", "collect", "sort", mkv("field", selectionID))))
			}
			if init := sel.props.Lookup("init"); init.IsTruthy() {
				var fields []Value
				for _, p := range sel.project.items {
					cc.work(1)
					fields = append(fields, p.assembled())
				}
				var vals []Value
				for _, i := range init.Items() {
					cc.work(1)
					if sel.project.hasSelectionID {
						vals = append(vals, mkv("unit", unit, selectionID, assembleInitValue(cc, i, m.ctx.loc).Index(0)))
					} else {
						vals = append(vals, mkv("unit", unit, "fields", jsval.Arr(fields), "values", assembleInitValue(cc, i, m.ctx.loc)))
					}
				}
				store.Set("values", jsval.Arr(vals))
			}
			if storeName := sel.name + storeSuffix; !acc.hasName(storeName) && !added[storeName] {
				selectionData = append(selectionData, jsval.Obj(store))
				added[storeName] = true
			}
			if isTimerSelection(cc, sel) && hadData {
				sourceName := m.lookupDataSource(m.getDataName(dsMain)).AsString()
				// data.find((d) => d.name === sourceName), then
				// sourceData.transform.find(...) unguarded: a source with no
				// transforms (or none found) is upstream's TypeError (C84 of
				// the 2026-10-18 audit).
				sourceData := acc.firstNamed(sourceName)
				if !sourceData.IsObj() {
					throw("Cannot read properties of undefined (reading 'transform')")
				}
				transforms := sourceData.Get("transform")
				if transforms.IsUndefined() {
					throw("Cannot read properties of undefined (reading 'find')")
				}
				{
					var filterT Value
					var rest []Value
					for _, t := range transforms.Items() {
						cc.work(1)
						if !filterT.IsObj() && strIs(t.Get("type"), "filter") && strings.Contains(t.Get("expr").AsString(), "vlSelectionTest") {
							filterT = t
						} else {
							rest = append(rest, t)
						}
					}
					if filterT.IsObj() {
						sourceData.ObjValue().Set("transform", jsval.Arr(rest))
						animationData = append(animationData, mkv("name", sourceData.Get("name").AsString()+curr, "source", sourceData.Get("name"), "transform", arr(filterT)))
					}
				}
			}
		}
	}
	if cc.v5 {
		// 5.8 appends the stores to the data it was given.
		acc.appendAll(selectionData)
		return
	}
	acc.prepend(selectionData)
	acc.appendAll(animationData)
}

func assembleUnitSelectionMarks(m *unitModel, marks []Value) []Value {
	cc := m.ctx
	if m.comp.selection == nil {
		return marks
	}
	for _, name := range m.comp.selection.keyList() {
		cc.work(modelStep)
		sel := m.comp.selection.m[name]
		for _, c := range selectionCompilers {
			if c.defined(sel) && c.marks != nil {
				marks = c.marks(m, sel, marks)
			}
		}
	}
	return marks
}

func assembleLayerSelectionMarks(m *layerModel, marks []Value) []Value {
	cc := m.b().ctx
	for _, child := range m.kids {
		cc.work(modelStep)
		if u := asUnit(child); u != nil {
			marks = assembleUnitSelectionMarks(u, marks)
		}
	}
	return marks
}

func assembleSelectionScaleDomain(m Model, extent Value, sc *scaleComponent, domain Value) Value {
	parsedExtent := parseSelectionExtent(m, extent.Get("param"), extent)
	if hasContinuousDomain(sc.get("type")) && domain.IsArr() && jsGreater(domain.Index(0), domain.Index(1)) {
		return sig("isValid(" + parsedExtent + ") && reverse(" + parsedExtent + ")")
	}
	return sig(parsedExtent)
}

// ---- interactive legend parse ----

func parseInteractiveLegend(m *unitModel, channel string, legendCmpt *legendComponent) {
	cc := m.ctx
	field := m.fieldDef(channel).Get("field")
	if m.comp.selection == nil {
		return
	}
	for _, name := range m.comp.selection.keyList() {
		cc.work(1)
		sel := m.comp.selection.m[name]
		// selCmpt.project.hasField[field] ?? selCmpt.project.hasChannel[channel]:
		// a field named after an inherited member finds a built-in.
		proj, own, ref := sel.project.hasField.read(cc.realm(), field.AsString())
		found := own && proj != nil
		if !own {
			if ref.host != nil || (ref.found && !isNullishAny(ref.val, true)) {
				found = ref.host != nil || jsRefTruthy(ref)
			} else {
				proj, _ = sel.project.hasChannel.get(channel)
				found = proj != nil
			}
		}
		if found && legendsCompiler.defined(sel) {
			cur := legendCmpt.get("selections")
			items := append([]Value{}, cur.Items()...)
			items = append(items, jsval.Str(sel.name))
			legendCmpt.set("selections", jsval.Arr(items), false)
			if proj != nil {
				proj.hasLegend = true
			} else {
				cc.realm().write(ref, "hasLegend", jsval.True)
			}
		}
	}
}

// ---- projection ("project" compiler) ----

// signalNamer names the signals of a selection's projected fields as
// upstream's project compiler does: varName(`${name}_${suffix}`), or with
// `_1`, `_2`, ... appended until the name is free.
//
// Upstream restarts the counter at 1 for every field, which is quadratic
// when many fields share a name (every name of non-word characters is
// underscores, C16). The candidates of a field depend only on its base name
// varName(`${name}_${suffix}`): varName maps each character on its own and
// `_1` is word characters, so varName(`${b}_${k}`) is varName(b) + `_${k}`.
// Names only become taken, never free again, so the counters a base has
// already tried stay taken and the next field of that base resumes after
// them, picking the name upstream picks.
type signalNamer struct {
	taken *sset
	tried map[string]int // per base name, the counters already found taken
}

func newSignalNamer() *signalNamer { return &signalNamer{taken: newSset(), tried: map[string]int{}} }

func (n *signalNamer) next(cc *compileCtx, name, suffix string) string {
	base := varName(name + "_" + suffix)
	candidate := func(k int) string {
		if k == 0 {
			return base
		}
		return varName(name + "_" + suffix + "_" + jsval.JSNumberString(float64(k)))
	}
	k := n.tried[base]
	sg := candidate(k)
	for n.taken.has(sg) {
		cc.work(1)
		k++
		sg = candidate(k)
	}
	n.tried[base] = k + 1
	n.taken.add(sg)
	return sg
}

var projectCompiler = selectionCompiler{
	defined: func(*selectionComponent) bool { return true },
	parse: func(m *unitModel, sel *selectionComponent, selDef Value) {
		cc := m.ctx
		name := sel.name
		proj := sel.project
		parsed := newLookupOmap[*selProjItem]() // a plain object (see jsRealm)
		timeUnits := newOmap[*Object]()
		names := newSignalNamer()
		signalName := func(p *selProjItem, rangeK string) string {
			suffix := p.field
			if rangeK == "visual" {
				suffix = p.channel
			}
			return names.next(cc, name, suffix)
		}
		typ := sel.typ
		// model.config.selection[type]: an invalid type reads undefined,
		// or a member of Object.prototype ("constructor", "__proto__").
		cfg := undef
		if sc := m.config.Get("selection"); sc.IsObj() {
			cfg = sc.ObjValue().Prop(sel.typKey)
			if cfg.IsUndefined() && sel.typKey == "__proto__" {
				cfg = mkv() // Object.prototype: no keys of its own
			}
		}
		var init Value
		if !selDef.Get("value").IsUndefined() {
			init = jsval.Arr(arrayOf(selDef.Get("value")))
		}
		// fields and encodings as upstream reads them: a falsy value is
		// unspecified, an empty array is not.
		fieldsV, encodingsV := undef, undef
		if s := selDef.Get("select"); isObject(s) {
			fieldsV, encodingsV = s.Get("fields"), s.Get("encodings")
		}
		// cfgEncodings is cfg.encodings: a TypeError when the selection's
		// type has no config (an invalid type).
		cfgEncodings := func() Value {
			if cfg.IsNullish() {
				throw("Cannot read properties of %s (reading 'encodings')", nullishName(cfg))
			}
			return cfg.Get("encodings")
		}
		if !fieldsV.IsTruthy() && !encodingsV.IsTruthy() && init.IsTruthy() {
			// The arrays pushed to are copied once, then grown here.
			var encList, fieldList []Value
			encOwned, fieldOwned := false, false
			for _, initVal := range init.Items() {
				cc.work(1)
				if !isObject(initVal) {
					continue
				}
				for _, key := range keysOf(initVal) {
					cc.work(1)
					switch {
					case isSingleDefUnitChannel(m.ctx, key):
						// (encodings || (encodings = [])).push(key)
						if !encOwned {
							encList = nil
							if encodingsV.IsTruthy() {
								encList = append(encList, listOf(encodingsV, "(encodings || (encodings = []))", "push")...)
							}
							encOwned = true
						}
						encList = append(encList, jsval.Str(key))
						encodingsV = jsval.True // set below
					case typ == "interval":
						cc.warn(msgIntervalInitializedWithPos)
						encodingsV, encOwned = cfgEncodings(), false
					default:
						// (fields ??= []).push(key)
						if !fieldOwned {
							if !fieldsV.IsNullish() {
								fieldList = append(fieldList, listOf(fieldsV, "(fields ??= [])", "push")...)
							}
							fieldOwned = true
						}
						fieldList = append(fieldList, jsval.Str(key))
						fieldsV = jsval.True // set below
					}
				}
			}
			if encOwned {
				encodingsV = jsval.Arr(encList)
			}
			if fieldOwned {
				fieldsV = jsval.Arr(fieldList)
			}
		}
		if !fieldsV.IsTruthy() && !encodingsV.IsTruthy() {
			encodingsV = cfgEncodings()
			if jsIn(cfg, "fields") {
				fieldsV = cfg.Get("fields")
			}
		}
		// for (const channel of encodings ?? []), and the same of fields.
		var fields, encodings []Value
		if !encodingsV.IsNullish() {
			encodings = iterate(encodingsV, "(encodings ?? [])")
		}
		if !fieldsV.IsNullish() {
			fields = iterate(fieldsV, "(fields ?? [])")
		}
		for _, ch := range encodings {
			cc.work(1)
			// The channel as a key (model.fieldDef(channel), the channel
			// tables, the signal's name); getPositionChannelFromLatLong
			// switches on it strictly.
			channel := propKey(cc, ch)
			fd := m.fieldDef(channel)
			if fd.IsTruthy() {
				field := fd.Get("field")
				if agg := fd.Get("aggregate"); agg.IsTruthy() {
					cc.warn(msgCannotProjectAggregate(channel, agg))
					continue
				} else if !field.IsTruthy() {
					cc.warn(msgCannotProjectOnChannelWithoutField(channel))
					continue
				}
				// The field as a key (parsed[field]); compared with
				// SELECTION_ID strictly, and kept as given for the
				// projection's literals.
				fieldV, f := field, propKey(cc, field)
				if fd.Get("timeUnit").IsTruthy() && !isBinnedTimeUnit(m.ctx, fd.Get("timeUnit")) {
					f = m.vgField(channel, fieldRefOption{})
					fieldV = jsval.Str(f)
					component := mk("timeUnit", fd.Get("timeUnit"), "as", f, "field", fd.Get("field"))
					timeUnits.set(hashOf(m.ctx, jsval.Obj(component)), component)
				}
				if !parsed.truthy(cc.realm(), f) {
					tplType := "E"
					if typ == "interval" && isScaleChannel(m.ctx, channel) && m.getScaleComponent(channel) == nil {
						throw("Cannot read properties of undefined (reading 'get')") // model.getScaleComponent(channel).get
					}
					if typ == "interval" && isScaleChannel(m.ctx, channel) && hasContinuousDomain(m.scaleTypeOf(channel)) {
						tplType = "R"
					} else if fd.Get("bin").IsTruthy() {
						tplType = "R-RE"
					}
					p := &selProjItem{field: f, channel: channel, channelV: ch, typ: tplType, index: len(proj.items), isChannel: true}
					if !fieldV.IsStr() {
						p.fieldV = fieldV
					}
					p.dataSignal = signalName(p, "data")
					p.visSignal = signalName(p, "visual")
					p.hasVisual = true
					proj.items = append(proj.items, p)
					parsed.assign(f, p)
					proj.hasField.assign(f, p)
					proj.hasSelectionID = proj.hasSelectionID || strIs(fieldV, selectionID)
					if isGeoPositionChannel(channel) {
						p.geoChannel, p.geoChannelV = channel, ch
						strict, _ := ch.Strict()
						p.channel = getPositionChannelFromLatLong(strict)
						p.channelV = strOrUndef(p.channel)
						if p.channel == "" {
							p.channel = undefinedKey // hasChannel[undefined]
						}
						proj.hasChannel.set(p.channel, p)
					} else {
						proj.hasChannel.set(channel, p)
					}
				}
			} else {
				cc.warn(msgCannotProjectOnChannelWithoutField(channel))
			}
		}
		for _, fv := range fields {
			cc.work(1)
			field := fv.AsString()
			if proj.hasField.truthy(cc.realm(), field) {
				continue
			}
			p := &selProjItem{typ: "E", field: field, index: len(proj.items)}
			if !fv.IsStr() {
				p.fieldV = fv // JSON has no undefined, so the zero value still means "use field"
			}
			p.dataSignal = signalName(p, "data")
			proj.items = append(proj.items, p)
			proj.hasField.assign(field, p)
			proj.hasSelectionID = proj.hasSelectionID || strIs(fv, selectionID)
		}
		if init.IsTruthy() {
			var out []Value
			for _, v := range init.Items() {
				cc.work(1)
				var row []Value
				for _, p := range proj.items {
					cc.work(1)
					if isObject(v) {
						// v[p.geoChannel || p.channel], else v[p.field]
						k := propKey(cc, p.channelV)
						if p.geoChannelV.IsTruthy() {
							k = p.geoChannel
						}
						if x := v.Get(k); !x.IsUndefined() {
							row = append(row, x)
						} else {
							row = append(row, v.Get(p.field))
						}
					} else {
						row = append(row, v)
					}
				}
				out = append(out, jsval.Arr(row))
			}
			sel.props.Set("init", jsval.Arr(out))
		}
		if timeUnits.len() > 0 {
			proj.timeUnit = newTimeUnitNode(nil, timeUnits)
		}
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		cc := m.ctx
		name := sel.name + tupleFields
		if findSignal(sel.cc, signals, name) != nil || sel.project.hasSelectionID {
			return signals
		}
		items := make([]Value, len(sel.project.items))
		for i, p := range sel.project.items {
			cc.work(1)
			items[i] = p.assembled()
		}
		return append(signals, mkv("name", name, "value", jsval.Arr(items)))
	},
}

// ---- point ----

const (
	animValue      = "anim_value"
	animClock      = "anim_clock"
	easedAnimClock = "eased_anim_clock"
	minExtent      = "min_extent"
	maxRangeExtent = "max_range_extent"
	lastTick       = "last_tick_at"
	isPlaying      = "is_playing"
)

var throttleMs = (1.0 / 60.0) * 1000

func animationSignals(selectionName, scaleName string) []Value {
	return []Value{
		mkv("name", easedAnimClock, "update", animClock),
		mkv("name", selectionName+"_domain", "init", "domain('"+jsName(scaleName)+"')"),
		mkv("name", minExtent, "init", "extent("+selectionName+"_domain)[0]"),
		mkv("name", maxRangeExtent, "init", "extent(range('"+jsName(scaleName)+"'))[1]"),
		mkv("name", animValue, "update", "invert('"+jsName(scaleName)+"', "+easedAnimClock+")"),
	}
}

var pointCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool { return s.typ == "point" },
	topLevelSignals: func(m Model, sel *selectionComponent, signals []Value) []Value {
		if isTimerSelection(sel.cc, sel) {
			signals = append(signals,
				mkv("name", animClock, "init", "0", "on", arr(mkv(
					"events", mkv("type", "timer", "throttle", throttleMs),
					"update", isPlaying+" ? ("+animClock+" + (now() - "+lastTick+") > "+maxRangeExtent+" ? 0 : "+animClock+" + (now() - "+lastTick+")) : "+animClock))),
				mkv("name", lastTick, "init", "now()", "on", arr(mkv("events", arr(mkv("signal", animClock), mkv("signal", isPlaying)), "update", "now()"))),
				mkv("name", isPlaying, "init", "true"),
			)
		}
		return signals
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		cc := m.ctx
		name := sel.name
		fieldsSg := name + tupleFields
		project := sel.project
		datum := "(item().isVoronoi ? datum.datum : datum)"
		brushes := pointBrushTests(m)
		test := "datum && item().mark.marktype !== 'group' && indexof(item().mark.role, 'legend') < 0"
		if len(brushes) > 0 {
			test += " && " + joinCC(cc, brushes, " && ")
		}
		update := "unit: " + unitName(m, true) + ", "
		switch {
		case project.hasSelectionID:
			update += selectionID + ": " + datum + "[" + stringValue(cc, jsval.Str(selectionID)) + "]"
		case isTimerSelection(sel.cc, sel):
			update += "fields: " + fieldsSg + ", values: [" + animValue + " ? " + animValue + " : " + minExtent + "]"
		default:
			var vals []string
			for _, p := range project.items {
				cc.work(1)
				fd := m.fieldDef(p.channel)
				if fd.Get("bin").IsTruthy() {
					vals = append(vals, "["+datum+"["+stringValue(cc, jsval.Str(m.vgField(p.channel, fieldRefOption{})))+"], "+
						datum+"["+stringValue(cc, jsval.Str(m.vgField(p.channel, fieldRefOption{binSuffix: "end"})))+"]]")
				} else {
					vals = append(vals, datum+"["+stringValue(cc, p.fieldValue())+"]")
				}
			}
			update += "fields: " + fieldsSg + ", values: [" + joinCC(cc, vals, ", ") + "]"
		}
		if isTimerSelection(sel.cc, sel) {
			out := append(signals, animationSignals(sel.name, m.scaleName(chTime, false))...)
			return append(out, mkv("name", name+tupleSuffix, "on", arr(mkv(
				"events", arr(mkv("signal", easedAnimClock), mkv("signal", animValue)),
				"update", "{"+update+"}", "force", true))))
		}
		events := sel.events()
		var on Value
		if events.IsTruthy() {
			on = arr(mkv("events", events, "update", test+" ? {"+update+"} : null", "force", true))
		} else {
			on = jsval.Arr(nil)
		}
		return append(signals, mkv("name", name+tupleSuffix, "on", on))
	},
}

// pointBrushTests is the list upstream's point signals build from the
// unit's interval selections, so that a click on a brush is not a point
// selection. Upstream rebuilds it for every point selection, a scan of all
// the unit's selections each time (quadratic in a spec's params); it depends
// only on the unit's selections, which no longer change once assembly
// starts, so it is built once per unit and reused (ADR 0011).
func pointBrushTests(m *unitModel) []string {
	cc := m.ctx
	n := m.comp.selection.len()
	if m.brushTests != nil && m.brushN == n {
		return m.brushTests
	}
	brushes := []string{}
	for _, k := range m.comp.selection.keysView() {
		cc.work(1)
		if c := m.comp.selection.m[k]; c.typ == "interval" {
			brushes = append(brushes, "indexof(item().mark.name, '"+c.name+brushSuffix+"') < 0")
		}
	}
	m.brushTests, m.brushN = brushes, n
	return brushes
}

// ---- interval ----

var intervalCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool { return s.typ == "interval" },
	parse: func(m *unitModel, sel *selectionComponent, selDef Value) {
		cc := m.ctx
		if m.hasProjection() {
			def := jsval.NewObject(4)
			if s := selDef.Get("select"); isObject(s) {
				spread(def, s)
			}
			def.Set("fields", arr(selectionID))
			if !def.Lookup("encodings").IsTruthy() {
				if v := selDef.Get("value"); v.IsTruthy() {
					def.Set("encodings", strsVal(jsKeys(v)))
				} else {
					def.Set("encodings", arr(chLongitude, chLatitude))
				}
			}
			o := mk("type", "interval")
			spread(o, jsval.Obj(def))
			selDef.ObjValue().Set("select", jsval.Obj(o))
		}
		if sel.props.Lookup("translate").IsTruthy() && !scalesCompiler.defined(sel) {
			filterExpr := "!event.item || event.item.mark.name !== " + stringValue(cc, jsval.Str(sel.name+brushSuffix))
			for _, evt := range sel.events().Items() {
				cc.work(1)
				between := jsProp(evt, "between")
				if !between.IsTruthy() {
					cc.warn(tmpl(evt) + " is not an ordered event stream for interval selections.")
					continue
				}
				// const filters = array((evt.between[0].filter ??= []));
				// filters.push(...): a filter that is not an array is
				// wrapped in a new array, so the push does not reach it.
				first := jsProp(between, "0")
				f0 := jsProp(first, "filter")
				if f0.IsNullish() {
					f0 = jsval.Arr(nil)
					jsSetProp(first, "filter", f0)
				}
				filters := arrayOf(f0)
				found := false
				for _, f := range filters {
					cc.work(1)
					if f.IsStr() && f.StrValue() == filterExpr {
						found = true
					}
				}
				if !found && f0.IsArr() {
					jsSetProp(first, "filter", jsval.Arr(append(append([]Value{}, filters...), jsval.Str(filterExpr))))
				}
			}
		}
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		name := sel.name
		tupleSg := name + tupleSuffix
		var channels []*selProjItem
		for _, k := range sel.project.hasChannel.keysView() {
			p := sel.project.hasChannel.m[k]
			if strIs(p.channelV, chX) || strIs(p.channelV, chY) { // p.channel === X || p.channel === Y
				channels = append(channels, p)
			}
		}
		var init Value
		if iv := sel.props.Lookup("init"); iv.IsTruthy() {
			init = iv.Index(0)
		} else {
			init = jsval.Null
		}
		initFor := func(p *selProjItem) Value {
			if init.IsArr() {
				return init.Index(p.index)
			}
			return undef
		}
		for _, p := range channels {
			signals = append(signals, intervalChannelSignals(m, sel, p, initFor(p))...)
		}
		if !m.hasProjection() {
			if !scalesCompiler.defined(sel) {
				triggerSg := name + scaleTrigger
				var scaleTriggers []string
				for _, p := range channels {
					scaleName := stringValue(m.ctx, strOrUndef(m.scaleName(p.channel, false)))
					scaleType := m.scaleTypeOf(p.channel)
					toNum := ""
					if hasContinuousDomain(scaleType) {
						toNum = "+"
					}
					dn, vn := p.dataSignal, p.visSignal
					scaleTriggers = append(scaleTriggers, "(!isArray("+dn+") || ("+toNum+"invert("+scaleName+", "+vn+")[0] === "+toNum+dn+"[0] && "+
						toNum+"invert("+scaleName+", "+vn+")[1] === "+toNum+dn+"[1]))")
				}
				if len(scaleTriggers) > 0 {
					var evs []Value
					for _, p := range channels {
						evs = append(evs, mkv("scale", m.scaleName(p.channel, false)))
					}
					signals = append(signals, mkv("name", triggerSg, "value", mkv(), "on", arr(mkv(
						"events", jsval.Arr(evs), "update", joinCC(m.ctx, scaleTriggers, " && ")+" ? "+triggerSg+" : {}"))))
				}
			}
			var dataSignals []string
			for _, p := range channels {
				dataSignals = append(dataSignals, p.dataSignal)
			}
			update := "unit: " + unitName(m, true) + ", fields: " + name + tupleFields + ", values"
			o := mk("name", tupleSg)
			if init.IsTruthy() {
				o.Set("init", jsval.Str("{"+update+": "+assembleInitExpr(m.ctx, init, idWrap)+"}"))
			}
			if len(dataSignals) > 0 {
				o.Set("on", arr(mkv(
					"events", arr(mkv("signal", joinCC(m.ctx, dataSignals, " || "))),
					"update", joinCC(m.ctx, dataSignals, " && ")+" ? {"+update+": ["+joinCC(m.ctx, dataSignals, ",")+"]} : null")))
			}
			return append(signals, jsval.Obj(o))
		}
		projection := stringValue(m.ctx, jsval.Str(m.projectionName(false)))
		centerSg := m.projectionName(false) + centerSuffix
		x, _ := sel.project.hasChannel.get("x")
		y, _ := sel.project.hasChannel.get("y")
		xvname, yvname := "", ""
		if x != nil {
			xvname = x.visSignal
		}
		if y != nil {
			yvname = y.visSignal
		}
		sizeSg := func(layout string) string { return signalOf(m.getSizeSignalRef(layout)) }
		xs, ys := "0", "0"
		if xvname != "" {
			xs = xvname + "[0]"
		}
		if yvname != "" {
			ys = yvname + "[0]"
		}
		xe, ye := sizeSg("width"), sizeSg("height")
		if xvname != "" {
			xe = xvname + "[1]"
		}
		if yvname != "" {
			ye = yvname + "[1]"
		}
		bbox := "[[" + xs + ", " + ys + "],[" + xe + ", " + ye + "]]"
		hasInit := init.IsTruthy()
		if hasInit {
			var xinit, yinit Value
			if x != nil {
				xinit = init.Index(x.index)
			} else {
				xinit = jsval.Str(centerSg + "[0]")
			}
			if y != nil {
				yinit = init.Index(y.index)
			} else {
				yinit = jsval.Str(centerSg + "[1]")
			}
			// `${xinit[0]}`: a string's character, a TypeError of null.
			part := func(a Value, isCh bool, k int) string {
				if isCh {
					return jsProp(a, strconv.Itoa(k)).AsString()
				}
				return a.AsString()
			}
			signals = append([]Value{mkv("name", name+initSuffix, "init",
				"[scale("+projection+", ["+part(xinit, x != nil, 0)+", "+part(yinit, y != nil, 0)+"]), "+
					"scale("+projection+", ["+part(xinit, x != nil, 1)+", "+part(yinit, y != nil, 1)+"])]")}, signals...)
			if x == nil || y == nil {
				if findSignal(sel.cc, signals, centerSg) == nil {
					signals = append([]Value{mkv("name", centerSg, "update", "invert("+projection+", ["+sizeSg("width")+"/2, "+sizeSg("height")+"/2])")}, signals...)
				}
			}
		}
		intersect := "intersect(" + bbox + ", {markname: " + stringValue(m.ctx, jsval.Str(m.getName("marks"))) + "}, unit.mark)"
		base := "{unit: " + unitName(m, true) + "}"
		update := "vlSelectionTuples(" + intersect + ", " + base + ")"
		var visualSignals []string
		for _, p := range channels {
			visualSignals = append(visualSignals, p.visSignal)
		}
		var evs []Value
		if len(visualSignals) > 0 {
			evs = append(evs, mkv("signal", joinCC(m.ctx, visualSignals, " || ")))
		}
		if hasInit {
			evs = append(evs, mkv("signal", geoInitTick))
		}
		return append(signals, mkv("name", tupleSg, "on", arr(mkv("events", jsval.Arr(evs), "update", update))))
	},
	topLevelSignals: func(m Model, sel *selectionComponent, signals []Value) []Value {
		if u := asUnit(m); u != nil && u.hasProjection() && sel.props.Lookup("init").IsTruthy() {
			if findSignal(sel.cc, signals, geoInitTick) == nil {
				signals = append([]Value{mkv("name", geoInitTick, "value", jsval.Null, "on", arr(mkv(
					"events", "timer{1}", "update", geoInitTick+" === null ? {} : "+geoInitTick)))}, signals...)
			}
		}
		return signals
	},
	marks: func(m *unitModel, sel *selectionComponent, marks []Value) []Value {
		cc := m.ctx
		name := sel.name
		x, _ := sel.project.hasChannel.get("x")
		y, _ := sel.project.hasChannel.get("y")
		xvname, yvname := "", ""
		if x != nil {
			xvname = x.visSignal
		}
		if y != nil {
			yvname = y.visSignal
		}
		store := "data(" + stringValue(cc, jsval.Str(sel.name+storeSuffix)) + ")"
		if scalesCompiler.defined(sel) || (x == nil && y == nil) {
			return marks
		}
		updateX, updateY, updateX2, updateY2 := mkv("value", 0), mkv("value", 0), mkv("field", mkv("group", "width")), mkv("field", mkv("group", "height"))
		if x != nil {
			updateX, updateX2 = mkv("signal", xvname+"[0]"), mkv("signal", xvname+"[1]")
		}
		if y != nil {
			updateY, updateY2 = mkv("signal", yvname+"[0]"), mkv("signal", yvname+"[1]")
		}
		update := mk("x", updateX, "y", updateY, "x2", updateX2, "y2", updateY2)
		if sel.globalResolve() {
			for _, k := range append([]string(nil), update.Keys()...) {
				cc.work(1)
				t := mk("test", store+".length && "+store+"[0].unit === "+unitName(m, true))
				spread(t, update.Lookup(k))
				update.Set(k, arr(jsval.Obj(t), mkv("value", 0)))
			}
		}
		selMark := sel.props.Lookup("mark")
		fill, fillOpacity, cursor := selMark.Get("fill"), selMark.Get("fillOpacity"), selMark.Get("cursor")
		stroke := omit(selMark, "fill", "fillOpacity", "cursor")
		vgStroke := jsval.NewObject(4)
		for _, k := range stroke.Keys() {
			cc.work(1)
			var tests []string
			if x != nil {
				tests = append(tests, xvname+"[0] !== "+xvname+"[1]")
			}
			if y != nil {
				tests = append(tests, yvname+"[0] !== "+yvname+"[1]")
			}
			// def[k] = [...]: a key "__proto__" sets def's prototype, which
			// the spread into the update leaves behind.
			jsAssign(cc.realm(), vgStroke, k, arr(mkv("test", joinCC(cc, tests, " && "), "value", stroke.Lookup(k)), mkv("value", jsval.Null)))
		}
		var vgCursor Value
		switch {
		case !cursor.IsNullish():
			vgCursor = cursor
		case !m.ctx.v5 && sel.props.Lookup("translate").IsTruthy():
			vgCursor = jsval.Str("move")
		default:
			vgCursor = jsval.Null
		}
		enter2 := jsval.NewObject(2)
		if vgCursor.IsTruthy() {
			enter2.Set("cursor", mkv("value", vgCursor))
		}
		enter2.Set("fill", mkv("value", "transparent"))
		upd2 := cloneObj(update)
		spread(upd2, jsval.Obj(vgStroke))
		out := []Value{mkv("name", name+brushSuffix+"_bg", "type", "rect", "clip", true,
			"encode", mkv("enter", mkv("fill", mkv("value", fill), "fillOpacity", mkv("value", fillOpacity)), "update", jsval.Obj(update)))}
		out = append(out, marks...)
		out = append(out, mkv("name", name+brushSuffix, "type", "rect", "clip", true,
			"encode", mkv("enter", jsval.Obj(enter2), "update", jsval.Obj(upd2))))
		return out
	},
}

func intervalChannelSignals(m *unitModel, sel *selectionComponent, proj *selProjItem, init Value) []Value {
	cc := m.ctx
	scaledInterval := !m.hasProjection()
	channel := proj.channel
	vname := proj.visSignal
	var scaleName string
	if scaledInterval {
		scaleName = stringValue(cc, strOrUndef(m.scaleName(channel, false)))
	} else {
		scaleName = stringValue(cc, jsval.Str(m.projectionName(false)))
	}
	scaled := func(s string) string { return "scale(" + scaleName + ", " + s + ")" }
	sizeType := "height"
	if channel == chX {
		sizeType = "width"
	}
	size := signalOf(m.getSizeSignalRef(sizeType))
	coord := channel + "(unit)"
	var von []Value
	for _, evt := range sel.events().Items() {
		cc.work(1)
		von = append(von,
			mkv("events", jsProp(jsProp(evt, "between"), "0"), "update", "["+coord+", "+coord+"]"),
			mkv("events", evt, "update", "["+vname+"[0], clamp("+coord+", 0, "+size+")]"),
		)
	}
	if scaledInterval {
		dname := proj.dataSignal
		hasScales := scalesCompiler.defined(sel)
		scale := m.getScaleComponent(channel)
		scaleType := undef
		if scale != nil {
			scaleType = scale.get("type")
		}
		var vinit *Object
		if init.IsTruthy() {
			vinit = mk("init", assembleInitExpr(m.ctx, init, scaled))
		} else {
			vinit = mk("value", jsval.Arr(nil))
		}
		var upd string
		if hasContinuousDomain(scaleType) {
			upd = "[" + scaled(dname+"[0]") + ", " + scaled(dname+"[1]") + "]"
		} else {
			upd = "[0, 0]"
		}
		von = append(von, mkv("events", mkv("signal", sel.name+scaleTrigger), "update", upd))
		if hasScales {
			return []Value{mkv("name", dname, "on", jsval.Arr(nil))}
		}
		s1 := mk("name", vname)
		spread(s1, jsval.Obj(vinit))
		s1.Set("on", jsval.Arr(von))
		s2 := mk("name", dname)
		if init.IsTruthy() {
			s2.Set("init", jsval.Str(assembleInitExpr(m.ctx, init, idWrap)))
		}
		s2.Set("on", arr(mkv("events", mkv("signal", vname), "update", vname+"[0] === "+vname+"[1] ? null : invert("+scaleName+", "+vname+")")))
		return []Value{jsval.Obj(s1), jsval.Obj(s2)}
	}
	initIdx := 1
	if channel == chX {
		initIdx = 0
	}
	initSg := sel.name + initSuffix
	s := mk("name", vname)
	if init.IsTruthy() {
		idx := jsval.JSNumberString(float64(initIdx))
		s.Set("init", jsval.Str("["+initSg+"[0]["+idx+"], "+initSg+"[1]["+idx+"]]"))
	} else {
		s.Set("value", jsval.Arr(nil))
	}
	s.Set("on", jsval.Arr(von))
	return []Value{jsval.Obj(s)}
}

// ---- toggle ----

var toggleCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool {
		return s.typ == "point" && !isTimerSelection(s.cc, s) && s.props.Lookup("toggle").IsTruthy()
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		return append(signals, mkv("name", sel.name+toggleSuffix, "value", false,
			"on", arr(mkv("events", sel.events(), "update", sel.props.Lookup("toggle")))))
	},
	modifyExpr: func(m *unitModel, sel *selectionComponent, _ string) string {
		tpl := sel.name + tupleSuffix
		signal := sel.name + toggleSuffix
		var mid string
		if sel.globalResolve() {
			mid = signal + " ? null : true, "
		} else {
			mid = signal + " ? null : {unit: " + unitName(m, true) + "}, "
		}
		return signal + " ? null : " + tpl + ", " + mid + signal + " ? " + tpl + " : null"
	},
}

// ---- input bindings ----

var inputsCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool {
		bind := s.props.Lookup("bind")
		return s.typ == "point" && s.globalResolve() && bind.IsTruthy() && !(bind.IsStr() && bind.StrValue() == "scales") && !isLegendBinding(bind)
	},
	parse: func(m *unitModel, sel *selectionComponent, selDef Value) { disableDirectManipulation(sel, selDef) },
	topLevelSignals: func(m Model, sel *selectionComponent, signals []Value) []Value {
		cc := m.b().ctx
		name := sel.name
		bind := sel.props.Lookup("bind")
		var init Value
		if iv := sel.props.Lookup("init"); iv.IsTruthy() {
			init = iv.Index(0)
		}
		datum := "datum"
		if nearestCompiler.defined(sel) {
			datum = "(item().isVoronoi ? datum.datum : datum)"
		}
		for i, p := range sel.project.items {
			cc.work(1)
			sgname := varName(name + "_" + p.field)
			if findSignal(sel.cc, signals, sgname) == nil {
				o := mk("name", sgname)
				if init.IsTruthy() {
					if e, ok := assembleInitExprOK(m.b().ctx, init.Index(i), idWrap); ok {
						o.Set("init", jsval.Str(e))
					} else {
						o.Set("init", undef) // JSON leaves it out
					}
				} else {
					o.Set("value", jsval.Null)
				}
				if ev := sel.events(); ev.IsTruthy() {
					o.Set("on", arr(mkv("events", ev, "update", "datum && item().mark.marktype !== 'group' ? "+datum+"["+stringValue(cc, p.fieldValue())+"] : null")))
				} else {
					o.Set("on", jsval.Arr(nil))
				}
				b := coalesce(bind.Get(p.field), bind.Get(propKey(cc, p.channelV)), bind)
				o.Set("bind", b)
				signals = append([]Value{jsval.Obj(o)}, signals...)
			}
		}
		return signals
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		cc := m.ctx
		name := sel.name
		signal := findSignal(sel.cc, signals, name+tupleSuffix)
		fields := name + tupleFields
		var values []string
		for _, p := range sel.project.items {
			cc.work(1)
			values = append(values, varName(name+"_"+p.field))
		}
		var valid []string
		for _, v := range values {
			cc.work(1)
			valid = append(valid, v+" !== null")
		}
		if len(values) > 0 && signal != nil {
			signal.Set("update", jsval.Str(joinCC(cc, valid, " && ")+" ? {fields: "+fields+", values: ["+joinCC(cc, values, ", ")+"]} : null"))
		}
		if signal != nil {
			signal.Delete("value")
			signal.Delete("on")
		}
		return signals
	},
}

// ---- scale bindings ----

func isTopLevelLayer(m Model) bool {
	cc := m.b().ctx

	p := m.b().parent
	if cc.v5 {
		// 5.8 writes `!parent.parent ?? isTopLevelLayer(parent.parent)`, which
		// never recurses: only a layer at the very top counts.
		return p != nil && isLayerModel(p) && p.b().parent == nil
	}
	return p != nil && isLayerModel(p) && (p.b().parent == nil || isTopLevelLayer(p.b().parent))
}

func selDomain(m *unitModel, channel string) string {
	return "domain(" + stringValue(m.ctx, strOrUndef(m.scaleName(channel, false))) + ")"
}

var scalesCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool {
		bind := s.props.Lookup("bind")
		return s.typ == "interval" && s.globalResolve() && bind.IsStr() && bind.StrValue() == "scales"
	},
	parse: func(m *unitModel, sel *selectionComponent, _ Value) {
		cc := m.ctx
		sel.scalesBound = nil
		for _, proj := range sel.project.items {
			cc.work(1)
			channel := proj.channel
			if !isScaleChannel(m.ctx, channel) {
				continue
			}
			scale := m.getScaleComponent(channel)
			scaleType := undef
			if scale != nil {
				scaleType = scale.get("type")
			}
			if !cc.v5 && looseEq(scaleType, "sequential") { // scaleType == 'sequential'
				cc.warn(msgSequentialScaleDeprecated)
			}
			if scale == nil || !hasContinuousDomain(scaleType) {
				cc.warn(msgScaleBindingsContinuous)
				continue
			}
			scale.set("selectionExtent", mkv("param", sel.name, "field", proj.field), true)
			sel.scalesBound = append(sel.scalesBound, proj)
		}
	},
	topLevelSignals: func(m Model, sel *selectionComponent, signals []Value) []Value {
		var bound []*selProjItem
		for _, proj := range sel.scalesBound {
			if findSignal(sel.cc, signals, proj.dataSignal) == nil {
				bound = append(bound, proj)
			}
		}
		if m.b().parent == nil || isTopLevelLayer(m) || len(bound) == 0 {
			return signals
		}
		namedSg := findSignal(sel.cc, signals, sel.name)
		update := namedSg.Lookup("update").AsString()
		if strings.Contains(update, vlSelectionResolve) {
			var parts []string
			for _, proj := range bound {
				parts = append(parts, stringValue(sel.cc, jsval.Str(replacePathInField(proj.field)))+": "+proj.dataSignal)
			}
			namedSg.Set("update", jsval.Str("{"+joinCC(sel.cc, parts, ", ")+"}"))
		} else {
			for _, proj := range bound {
				mapping := stringValue(sel.cc, jsval.Str(replacePathInField(proj.field))) + ": " + proj.dataSignal
				if !strings.Contains(update, mapping) {
					update = update[:len(update)-1] + ", " + mapping + "}"
				}
			}
			namedSg.Set("update", jsval.Str(update))
		}
		for _, proj := range bound {
			signals = append(signals, mkv("name", proj.dataSignal))
		}
		return signals
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		if m.parent != nil && !isTopLevelLayer(m) {
			for _, proj := range sel.scalesBound {
				signal := findSignal(sel.cc, signals, proj.dataSignal)
				if signal == nil {
					// `signals.find(...)` is undefined: upstream's assignment
					// to its `push` property is a TypeError.
					throw("Cannot set properties of undefined (setting 'push')")
				}
				signal.Set("push", jsval.Str("outer"))
				signal.Delete("value")
				signal.Delete("update")
			}
		}
		return signals
	},
}

// ---- legend bindings ----

var legendsCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool {
		bind := s.props.Lookup("bind")
		spec := s.globalResolve() && bind.IsTruthy() && isLegendBinding(bind)
		projLen := len(s.project.items) == 1 && s.project.items[0].field != selectionID
		if spec && !projLen {
			// Upstream warns here, in the predicate, each time it is asked.
			s.cc.warn(msgLegendBindingsMustHaveProj)
		}
		return spec && projLen
	},
	parse: func(m *unitModel, sel *selectionComponent, selDef Value) {
		cc := m.ctx
		selDef2 := duplicate(m.ctx, selDef)
		if s := selDef2.Get("select"); s.IsStr() {
			selDef2.ObjValue().Set("select", mkv("type", s, "toggle", sel.props.Lookup("toggle")))
		} else {
			o := cloneObj(s.ObjValue())
			o.Set("toggle", sel.props.Lookup("toggle"))
			selDef2.ObjValue().Set("select", jsval.Obj(o))
		}
		disableDirectManipulation(sel, selDef2)
		if s := selDef.Get("select"); isObject(s) && (s.Get("on").IsTruthy() || s.Get("clear").IsTruthy()) {
			legendFilter := `event.item && indexof(event.item.mark.role, "legend") < 0`
			for _, evt := range sel.events().Items() {
				cc.work(1)
				// evt.filter = array(evt.filter ?? []), then a push.
				f0 := jsProp(evt, "filter")
				if f0.IsNullish() {
					f0 = jsval.Arr(nil)
				}
				filters := append([]Value{}, arrayOf(f0)...)
				jsSetProp(evt, "filter", jsval.Arr(filters))
				found := false
				for _, f := range filters {
					cc.work(1)
					if f.IsStr() && f.StrValue() == legendFilter {
						found = true
					}
				}
				if !found {
					filters = append(filters, jsval.Str(legendFilter))
				}
				jsSetProp(evt, "filter", jsval.Arr(filters))
			}
		}
		evt := jsval.Str("click")
		if isLegendStreamBinding(sel.props.Lookup("bind")) {
			evt = sel.props.Lookup("bind").Get("legend")
		}
		var stream Value
		if evt.IsStr() {
			stream = jsval.Arr(parseSelector(m.ctx, evt.StrValue(), "view"))
		} else {
			stream = jsval.Arr(arrayOf(evt))
		}
		sel.props.Set("bind", mkv("legend", mkv("merge", stream)))
	},
	topLevelSignals: func(m Model, sel *selectionComponent, signals []Value) []Value {
		cc := m.b().ctx
		selName := sel.name
		var stream Value
		if isLegendStreamBinding(sel.props.Lookup("bind")) {
			stream = sel.props.Lookup("bind").Get("legend")
		}
		markName := func(name string) func(Value) Value {
			return func(s Value) Value {
				// ds.markname = name
				ds := duplicate(m.b().ctx, s)
				jsSetProp(ds, "markname", jsval.Str(name))
				return ds
			}
		}
		for _, proj := range sel.project.items {
			cc.work(1)
			if !proj.legendBound(cc) {
				continue
			}
			prefix := varNameOf(proj.fieldValue()) + "_legend" // varName(proj.field): the field as given; a TypeError but for a string
			sgName := selName + "_" + prefix
			if findSignal(sel.cc, signals, sgName) == nil {
				var events []Value
				for _, suffix := range []string{"_symbols", "_labels", "_entries"} {
					for _, s := range stream.Get("merge").Items() {
						cc.work(1)
						events = append(events, markName(prefix+suffix)(s))
					}
				}
				o := mk("name", sgName)
				if !sel.props.Lookup("init").IsTruthy() {
					o.Set("value", jsval.Null)
				}
				o.Set("on", arr(
					mkv("events", jsval.Arr(events), "update", legendSelectionUpdate(m.b().ctx), "force", true),
					mkv("events", stream.Get("merge"), "update", "!event.item || !datum ? null : "+sgName, "force", true),
				))
				signals = append([]Value{jsval.Obj(o)}, signals...)
			}
		}
		return signals
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		cc := m.ctx
		name := sel.name
		tuple := findSignal(sel.cc, signals, name+tupleSuffix)
		fields := name + tupleFields
		var values, valid []string
		for _, p := range sel.project.items {
			cc.work(1)
			if p.legendBound(cc) {
				values = append(values, varName(name+"_"+varNameOf(p.fieldValue())+"_legend"))
			}
		}
		for _, v := range values {
			cc.work(1)
			valid = append(valid, v+" !== null")
		}
		update := joinCC(cc, valid, " && ") + " ? {fields: " + fields + ", values: [" + joinCC(cc, values, ", ") + "]} : null"
		if sel.events().IsTruthy() && len(values) > 0 {
			var evs []Value
			for _, v := range values {
				cc.work(1)
				evs = append(evs, mkv("signal", v))
			}
			pushOn(tuple, mkv("events", jsval.Arr(evs), "update", update))
		} else if len(values) > 0 {
			if tuple == nil { // signals.find(...) found no tuple signal
				throw("Cannot set properties of undefined (setting 'update')")
			}
			tuple.Set("update", jsval.Str(update))
			tuple.Delete("value")
			tuple.Delete("on")
		}
		toggle := findSignal(sel.cc, signals, name+toggleSuffix)
		var events Value
		if isLegendStreamBinding(sel.props.Lookup("bind")) {
			events = sel.props.Lookup("bind").Get("legend")
		}
		if toggle != nil {
			on := toggle.Lookup("on")
			first := on.Index(0)
			if !sel.events().IsTruthy() {
				o := cloneObj(first.ObjValue())
				o.Set("events", events)
				items := append([]Value{jsval.Obj(o)}, on.Items()[1:]...)
				toggle.Set("on", jsval.Arr(items))
			} else {
				o := cloneObj(first.ObjValue())
				o.Set("events", events)
				pushOn(toggle, jsval.Obj(o))
			}
		}
		return signals
	},
}

// ---- clear ----

var clearCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool {
		c := s.props.Lookup("clear")
		return !c.IsUndefined() && !(c.IsBool() && !c.BoolValue()) && !isTimerSelection(s.cc, s)
	},
	parse: func(m *unitModel, sel *selectionComponent, _ Value) {
		if c := sel.props.Lookup("clear"); c.IsTruthy() {
			if c.IsStr() {
				sel.props.Set("clear", jsval.Arr(parseSelector(m.ctx, c.StrValue(), "view")))
			}
		}
	},
	topLevelSignals: func(m Model, sel *selectionComponent, signals []Value) []Value {
		cc := m.b().ctx
		if inputsCompiler.defined(sel) {
			for _, p := range sel.project.items {
				cc.work(1)
				idx := findSignalIndex(sel.cc, signals, varName(sel.name+"_"+p.field))
				if idx != -1 {
					pushOn(signals[idx].ObjValue(), mkv("events", sel.props.Lookup("clear"), "update", "null"))
				}
			}
		}
		return signals
	},
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		cc := m.ctx
		addClear := func(idx int, update string) {
			if idx != -1 && signals[idx].Get("on").IsTruthy() {
				pushOn(signals[idx].ObjValue(), mkv("events", sel.props.Lookup("clear"), "update", update))
			}
		}
		if sel.typ == "interval" {
			for _, p := range sel.project.items {
				cc.work(1)
				vIdx := findSignalIndex(sel.cc, signals, p.visSignal)
				addClear(vIdx, "[0, 0]")
				if vIdx == -1 {
					addClear(findSignalIndex(sel.cc, signals, p.dataSignal), "null")
				}
			}
		} else {
			tIdx := findSignalIndex(sel.cc, signals, sel.name+tupleSuffix)
			addClear(tIdx, "null")
			if toggleCompiler.defined(sel) {
				tIdx = findSignalIndex(sel.cc, signals, sel.name+toggleSuffix)
				addClear(tIdx, "false")
			}
		}
		return signals
	},
}

// ---- translate / zoom ----

const (
	translateAnchor = "_translate_anchor"
	translateDelta  = "_translate_delta"
	zoomAnchor      = "_zoom_anchor"
	zoomDelta       = "_zoom_delta"
)

func panFnFor(boundScales bool, scale *scaleComponent, prefix string) (fn, arg string) {
	scaleType := ""
	if scale != nil {
		scaleType, _ = scale.get("type").Strict() // scaleType === 'log', ...
	}
	fn = prefix + "Linear"
	if boundScales && scale != nil {
		switch scaleType {
		case "log":
			fn = prefix + "Log"
		case "symlog":
			fn = prefix + "Symlog"
		case "pow":
			fn = prefix + "Pow"
		}
	}
	if boundScales {
		switch scaleType {
		case "pow":
			arg = ", " + coalesce(scale.get("exponent"), jsval.Int(1)).AsString()
		case "symlog":
			arg = ", " + coalesce(scale.get("constant"), jsval.Int(1)).AsString()
		}
	}
	return
}

var translateCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool { return s.typ == "interval" && s.props.Lookup("translate").IsTruthy() },
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		cc := m.ctx
		name := sel.name
		boundScales := scalesCompiler.defined(sel)
		anchor := name + translateAnchor
		x, _ := sel.project.hasChannel.get("x")
		y, _ := sel.project.hasChannel.get("y")
		events := parseSelectorOf(cc, sel.props.Lookup("translate"), "scope")
		if !boundScales {
			// e.between[0].markname = ...: a selector without a between
			// is upstream's TypeError.
			for _, e := range events {
				cc.work(1)
				jsSetProp(jsProp(jsProp(e, "between"), "0"), "markname", jsval.Str(name+brushSuffix))
			}
		}
		var between []Value
		for _, e := range events {
			cc.work(1)
			between = append(between, jsProp(jsProp(e, "between"), "0"))
		}
		upd := "{x: x(unit), y: y(unit)"
		if x != nil {
			if boundScales {
				upd += ", extent_x: " + selDomain(m, chX)
			} else {
				upd += ", extent_x: slice(" + x.visSignal + ")"
			}
		}
		if y != nil {
			if boundScales {
				upd += ", extent_y: " + selDomain(m, chY)
			} else {
				upd += ", extent_y: slice(" + y.visSignal + ")"
			}
		}
		upd += "}"
		signals = append(signals,
			mkv("name", anchor, "value", mkv(), "on", arr(mkv("events", jsval.Arr(between), "update", upd))),
			mkv("name", name+translateDelta, "value", mkv(), "on", arr(mkv("events", jsval.Arr(events), "update", "{x: "+anchor+".x - x(unit), y: "+anchor+".y - y(unit)}"))),
		)
		if x != nil {
			translateOnDelta(m, sel, x, "width", signals)
		}
		if y != nil {
			translateOnDelta(m, sel, y, "height", signals)
		}
		return signals
	},
}

func translateOnDelta(m *unitModel, sel *selectionComponent, proj *selProjItem, size string, signals []Value) {
	name := sel.name
	anchor := name + translateAnchor
	delta := name + translateDelta
	channel := proj.channel
	boundScales := scalesCompiler.defined(sel)
	target := proj.visSignal
	if boundScales {
		target = proj.dataSignal
	}
	signal := findSignal(sel.cc, signals, target)
	sizeSg := signalOf(m.getSizeSignalRef(size))
	scaleCmpt := m.getScaleComponent(channel)
	reversed := undef
	if scaleCmpt != nil {
		reversed = scaleCmpt.get("reverse")
	}
	sign := ""
	if boundScales {
		if channel == chX {
			if !reversed.IsTruthy() {
				sign = "-"
			}
		} else if reversed.IsTruthy() {
			sign = "-"
		}
	}
	extent := anchor + ".extent_" + channel
	var denom string
	if boundScales {
		denom = sizeSg
	} else {
		denom = "span(" + extent + ")"
	}
	offset := sign + delta + "." + channel + " / " + denom
	panFn, arg := panFnFor(boundScales, scaleCmpt, "pan")
	update := panFn + "(" + extent + ", " + offset + arg + ")"
	up := update
	if !boundScales {
		up = "clampRange(" + update + ", 0, " + sizeSg + ")"
	}
	pushOn(signal, mkv("events", mkv("signal", delta), "update", up))
}

var zoomCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool { return s.typ == "interval" && s.props.Lookup("zoom").IsTruthy() },
	signals: func(m *unitModel, sel *selectionComponent, signals []Value) []Value {
		cc := m.ctx
		name := sel.name
		boundScales := scalesCompiler.defined(sel)
		delta := name + zoomDelta
		x, _ := sel.project.hasChannel.get("x")
		y, _ := sel.project.hasChannel.get("y")
		sx, sy := "", ""
		if n := m.scaleName(chX, false); n != "" {
			sx = stringValue(cc, jsval.Str(n))
		}
		if n := m.scaleName(chY, false); n != "" {
			sy = stringValue(cc, jsval.Str(n))
		}
		events := parseSelectorOf(m.ctx, sel.props.Lookup("zoom"), "scope")
		if !boundScales {
			for _, e := range events {
				cc.work(1)
				e.ObjValue().Set("markname", jsval.Str(name+brushSuffix))
			}
		}
		var update string
		if !boundScales {
			update = "{x: x(unit), y: y(unit)}"
		} else {
			var parts []string
			if sx != "" {
				parts = append(parts, "x: invert("+sx+", x(unit))")
			}
			if sy != "" {
				parts = append(parts, "y: invert("+sy+", y(unit))")
			}
			update = "{" + joinCC(cc, parts, ", ") + "}"
		}
		signals = append(signals,
			mkv("name", name+zoomAnchor, "on", arr(mkv("events", jsval.Arr(events), "update", update))),
			mkv("name", delta, "on", arr(mkv("events", jsval.Arr(events), "force", true, "update", "pow(1.001, event.deltaY * pow(16, event.deltaMode))"))),
		)
		if x != nil {
			zoomOnDelta(m, sel, x, "width", signals)
		}
		if y != nil {
			zoomOnDelta(m, sel, y, "height", signals)
		}
		return signals
	},
}

func zoomOnDelta(m *unitModel, sel *selectionComponent, proj *selProjItem, size string, signals []Value) {
	name := sel.name
	channel := proj.channel
	boundScales := scalesCompiler.defined(sel)
	target := proj.visSignal
	if boundScales {
		target = proj.dataSignal
	}
	signal := findSignal(sel.cc, signals, target)
	sizeSg := signalOf(m.getSizeSignalRef(size))
	scaleCmpt := m.getScaleComponent(channel)
	var base string
	if boundScales {
		base = selDomain(m, channel)
	} else {
		base = signal.Lookup("name").AsString()
	}
	delta := name + zoomDelta
	anchor := name + zoomAnchor + "." + channel
	zoomFn, arg := panFnFor(boundScales, scaleCmpt, "zoom")
	update := zoomFn + "(" + base + ", " + anchor + ", " + delta + arg + ")"
	up := update
	if !boundScales {
		up = "clampRange(" + update + ", 0, " + sizeSg + ")"
	}
	pushOn(signal, mkv("events", mkv("signal", delta), "update", up))
}

// ---- nearest ----

var nearestCompiler = selectionCompiler{
	defined: func(s *selectionComponent) bool { return s.typ == "point" && s.props.Lookup("nearest").IsTruthy() },
	parse: func(m *unitModel, sel *selectionComponent, _ Value) {
		cc := m.ctx
		for _, s := range sel.events().Items() {
			cc.work(1)
			jsSetProp(s, "markname", jsval.Str(m.getName("voronoi")))
		}
	},
	marks: func(m *unitModel, sel *selectionComponent, marks []Value) []Value {
		cc := m.ctx
		x, _ := sel.project.hasChannel.get("x")
		y, _ := sel.project.hasChannel.get("y")
		if isPathMark(m.mark()) {
			cc.warn(msgNearestNotSupportForContinuous(m.mark().StrValue())) // a string: isPathMark is strict
			return marks
		}
		upd := mk("fill", mkv("value", "transparent"), "strokeWidth", mkv("value", 0.35), "stroke", mkv("value", "transparent"), "isVoronoi", mkv("value", true))
		spreadV(upd, tooltipEncode(m, true))
		xe, ye := "0", "0"
		if x != nil || y == nil {
			xe = "datum.datum.x || 0"
		}
		if y != nil || x == nil {
			ye = "datum.datum.y || 0"
		}
		cellDef := mkv(
			"name", m.getName("voronoi"), "type", "path", "interactive", true,
			"from", mkv("data", m.getName("marks")),
			"encode", mkv("update", jsval.Obj(upd)),
			"transform", arr(mkv("type", "voronoi", "x", mkv("expr", xe), "y", mkv("expr", ye), "size", arr(m.getSizeSignalRef("width"), m.getSizeSignalRef("height")))),
		)
		if !m.ctx.v5 {
			// 6.x hides the voronoi cells from assistive technology.
			o := mk("name", m.getName("voronoi"), "type", "path", "interactive", true, "aria", false)
			spread(o, jsval.Obj(omit(cellDef, "name", "type", "interactive")))
			cellDef = jsval.Obj(o)
		}
		index := 0
		exists := false
		firstMarkName := ""
		if len(m.comp.mark) > 0 {
			firstMarkName = m.comp.mark[0].Get("name").AsString()
		}
		for i, mk_ := range marks {
			cc.work(1)
			n := mk_.Get("name").AsString()
			if n == firstMarkName {
				index = i
			} else if strings.Contains(n, "voronoi") {
				exists = true
			}
		}
		if !exists {
			out := append([]Value{}, marks[:index+1]...)
			out = append(out, cellDef)
			out = append(out, marks[index+1:]...)
			return out
		}
		return marks
	},
}
