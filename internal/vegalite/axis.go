package vegalite

import (
	"math"

	"github.com/mgilbir/aster/internal/jsval"
)

// Axes — vega-lite/src/compile/axis/*.ts.

var axisParts = []string{"domain", "grid", "labels", "ticks", "title"}

var axisPropertyType = map[string]string{
	"grid": "grid", "gridCap": "grid", "gridColor": "grid", "gridDash": "grid", "gridDashOffset": "grid",
	"gridOpacity": "grid", "gridScale": "grid", "gridWidth": "grid",
	"orient": "main", "bandPosition": "both", "aria": "main", "description": "main", "domain": "main",
	"domainCap": "main", "domainColor": "main", "domainDash": "main", "domainDashOffset": "main",
	"domainOpacity": "main", "domainWidth": "main", "format": "main", "formatType": "main",
	"labelAlign": "main", "labelAngle": "main", "labelBaseline": "main", "labelBound": "main",
	"labelColor": "main", "labelFlush": "main", "labelFlushOffset": "main", "labelFont": "main",
	"labelFontSize": "main", "labelFontStyle": "main", "labelFontWeight": "main", "labelLimit": "main",
	"labelLineHeight": "main", "labelOffset": "main", "labelOpacity": "main", "labelOverlap": "main",
	"labelPadding": "main", "labels": "main", "labelSeparation": "main", "maxExtent": "main",
	"minExtent": "main", "offset": "both", "position": "main", "tickCap": "main", "tickColor": "main",
	"tickDash": "main", "tickDashOffset": "main", "tickMinStep": "both", "tickOffset": "both",
	"tickOpacity": "main", "tickRound": "both", "ticks": "main", "tickSize": "main", "tickWidth": "both",
	"title": "main", "titleAlign": "main", "titleAnchor": "main", "titleAngle": "main",
	"titleBaseline": "main", "titleColor": "main", "titleFont": "main", "titleFontSize": "main",
	"titleFontStyle": "main", "titleFontWeight": "main", "titleLimit": "main", "titleLineHeight": "main",
	"titleOpacity": "main", "titlePadding": "main", "titleX": "main", "titleY": "main", "encode": "both",
	"scale": "both", "tickBand": "both", "tickCount": "both", "tickExtra": "both", "translate": "both",
	"values": "both", "zindex": "both",
}

// commonAxisProperties is COMMON_AXIS_PROPERTIES_INDEX's key order.
var commonAxisProperties = []string{
	"orient", "aria", "bandPosition", "description", "domain", "domainCap", "domainColor", "domainDash",
	"domainDashOffset", "domainOpacity", "domainWidth", "format", "formatType", "grid", "gridCap",
	"gridColor", "gridDash", "gridDashOffset", "gridOpacity", "gridWidth", "labelAlign", "labelAngle",
	"labelBaseline", "labelBound", "labelColor", "labelFlush", "labelFlushOffset", "labelFont",
	"labelFontSize", "labelFontStyle", "labelFontWeight", "labelLimit", "labelLineHeight", "labelOffset",
	"labelOpacity", "labelOverlap", "labelPadding", "labels", "labelSeparation", "maxExtent", "minExtent",
	"offset", "position", "tickBand", "tickCap", "tickColor", "tickCount", "tickDash", "tickDashOffset",
	"tickExtra", "tickMinStep", "tickOffset", "tickOpacity", "tickRound", "ticks", "tickSize", "tickWidth",
	"title", "titleAlign", "titleAnchor", "titleAngle", "titleBaseline", "titleColor", "titleFont",
	"titleFontSize", "titleFontStyle", "titleFontWeight", "titleLimit", "titleLineHeight", "titleOpacity",
	"titlePadding", "titleX", "titleY", "translate", "values", "zindex",
}

var axisProperties = strSet(append(append([]string{}, commonAxisProperties...), "style", "labelExpr", "encoding"))

// axisComponentProperties: disable, gridScale, scale, the common properties, labelExpr, encode.
var axisComponentProperties = append(append([]string{"disable", "gridScale", "scale"}, commonAxisProperties...), "labelExpr", "encode")

func isAxisProperty(p string) bool { return axisProperties[p] }

var conditionalAxisProp = map[string]struct {
	part, vgProp string
	isNull       bool
}{
	"labelAlign": {"labels", "align", false}, "labelBaseline": {"labels", "baseline", false},
	"labelColor": {"labels", "fill", false}, "labelFont": {"labels", "font", false},
	"labelFontSize": {"labels", "fontSize", false}, "labelFontStyle": {"labels", "fontStyle", false},
	"labelFontWeight": {"labels", "fontWeight", false}, "labelOpacity": {"labels", "opacity", false},
	"labelOffset": {"", "", true}, "labelPadding": {"", "", true},
	"gridColor": {"grid", "stroke", false}, "gridDash": {"grid", "strokeDash", false},
	"gridDashOffset": {"grid", "strokeDashOffset", false}, "gridOpacity": {"grid", "opacity", false},
	"gridWidth": {"grid", "strokeWidth", false},
	"tickColor": {"ticks", "stroke", false}, "tickDash": {"ticks", "strokeDash", false},
	"tickDashOffset": {"ticks", "strokeDashOffset", false}, "tickOpacity": {"ticks", "opacity", false},
	"tickSize": {"", "", true}, "tickWidth": {"ticks", "strokeWidth", false},
}

type axisComponent struct {
	*split
	mainExtracted bool
}

func newAxisComponent() *axisComponent { return &axisComponent{split: newSplit()} }

func (a *axisComponent) cloneAxis(cc *compileCtx) *axisComponent {
	return &axisComponent{split: a.split.clone(cc), mainExtracted: a.mainExtracted}
}

func isFalseOrNull(v Value) bool { return v.IsNull() || (v.IsBool() && !v.BoolValue()) }

func (a *axisComponent) hasAxisPart(part string) bool {
	switch part {
	case "axis":
		return true
	case "grid", "title":
		return a.get(part).IsTruthy()
	}
	return !isFalseOrNull(a.get(part))
}

func (a *axisComponent) hasOrientSignalRef(cc *compileCtx) bool {
	return isSignalRef(cc, a.explicit.Lookup("orient"))
}

func parseUnitAxes(u *unitModel) *omap[[]*axisComponent] {
	axes := newOmap[[]*axisComponent]()
	for _, channel := range positionScaleChannels {
		if sc, ok := u.comp.scales.get(channel); ok && sc != nil {
			axes.set(channel, []*axisComponent{parseAxis(channel, u)})
		}
	}
	return axes
}

var oppositeOrient = map[string]string{"bottom": "top", "top": "bottom", "left": "right", "right": "left"}

func parseLayerAxes(m *layerModel) {
	cc := m.b().ctx

	axes, resolve := m.comp.axes, m.comp.resolve
	axisCount := map[string]int{"top": 0, "bottom": 0, "right": 0, "left": 0}
	for _, child := range m.kids {
		cc.work(modelStep)
		child.parseAxesAndHeaders()
		for _, channel := range child.b().comp.axes.keyList() {
			v := parseGuideResolve(cc, m.comp.resolve, channel)
			resolve.write(resolveAxis, channel)
			resolve.axis[channel] = v
			if resolve.axis[channel] == "shared" {
				cur, _ := axes.get(channel)
				childAxes, _ := child.b().comp.axes.get(channel)
				mergedAxes, ok := mergeAxisComponents(cc, cur, childAxes)
				if !ok {
					resolve.axis[channel] = "independent"
					axes.del(channel)
				} else {
					axes.set(channel, mergedAxes)
				}
			}
		}
	}
	for _, channel := range positionScaleChannels {
		for _, child := range m.kids {
			cc.work(modelStep)
			childAxes, ok := child.b().comp.axes.get(channel)
			if !ok || childAxes == nil {
				continue
			}
			if resolve.axis[channel] == "independent" {
				cur, _ := axes.get(channel)
				axes.set(channel, append(append([]*axisComponent{}, cur...), childAxes...))
				for _, ac := range childAxes {
					cc.work(1)
					we := ac.getWithExplicit("orient")
					if isSignalRef(cc, we.value) {
						continue
					}
					// axisCount[orient], a plain object of the four orients:
					// the orient is read as a key (so ["top"] counts as
					// "top"), and any other key reads undefined or a member
					// of Object.prototype, whose ++ makes NaN, never > 0 (a
					// Go map's missing zero would count it: C88 of the
					// 2026-10-18 audit).
					orient := propKey(cc, we.value)
					count, isOrient := axisCount[orient]
					if isOrient && count > 0 && !we.explicit {
						opposite := oppositeOrient[orient]
						if count > axisCount[opposite] {
							ac.set("orient", jsval.Str(opposite), false)
						}
					}
					if isOrient {
						axisCount[orient]++
					}
				}
			}
			child.b().comp.axes.del(channel)
		}
		if resolve.axis[channel] == "independent" {
			if list, ok := axes.get(channel); ok && len(list) > 1 {
				for i, ac := range list {
					cc.work(1)
					if (cc.v5 || i > 0) && ac.get("grid").IsTruthy() && !ac.explicit.Lookup("grid").IsTruthy() {
						ac.implicit.Set("grid", jsval.False)
					}
				}
			}
		}
	}
}

func mergeAxisComponents(cc *compileCtx, merged, child []*axisComponent) ([]*axisComponent, bool) {
	if merged != nil {
		if len(merged) != len(child) {
			return nil, false
		}
		for i := range merged {
			cc.work(1)
			mg, ch := merged[i], child[i]
			if (mg != nil) != (ch != nil) {
				return nil, false
			} else if mg != nil && ch != nil {
				mo, co := mg.getWithExplicit("orient"), ch.getWithExplicit("orient")
				if mo.explicit && co.explicit && !strictEq(mo.value, co.value) {
					return nil, false
				}
				merged[i] = mergeAxisComponent(cc, mg, ch)
			}
		}
		return merged, true
	}
	out := make([]*axisComponent, len(child))
	for i, c := range child {
		cc.work(1)
		out[i] = c.cloneAxis(cc)
	}
	return out, true
}

func mergeAxisComponent(cc *compileCtx, merged, child *axisComponent) *axisComponent {
	for _, prop := range axisComponentProperties {
		prop := prop
		mv := merged.getWithExplicit(prop)
		v := mergeValuesWithExplicit(cc, &mv, child.getWithExplicit(prop), prop, "axis", func(cc *compileCtx, v1, v2 withExplicit, _, _ string) withExplicit {
			switch prop {
			case "title":
				return mergeTitleComponent(cc, v1, v2)
			case "gridScale":
				return withExplicit{v1.explicit, firstDefined(v1.value, v2.value)}
			}
			return defaultTieBreaker(cc, v1, v2, prop, "axis")
		})
		merged.setWithExplicit(prop, v)
	}
	return merged
}

func axisIsExplicit(cc *compileCtx, value Value, property string, axis Value, m *unitModel, channel string) bool {
	if property == "disable" {
		return !axis.IsUndefined()
	}
	if !axis.IsObj() {
		axis = mkv()
	}
	switch property {
	case "titleAngle", "labelAngle":
		la := axis.Get("labelAngle")
		var want Value
		if isSignalRef(cc, la) {
			want = la
		} else {
			want = normalizeAngle(la)
		}
		return strictEq(value, want)
	case "values":
		return axis.Get("values").IsTruthy()
	case "encode":
		return axis.Get("encoding").IsTruthy() || axis.Get("labelAngle").IsTruthy()
	case "title":
		if strictEq(value, getFieldDefTitle(m, channel)) {
			return true
		}
	}
	return strictEq(value, axis.Get(property))
}

func normalizeAngle(a Value) Value {
	if a.IsUndefined() {
		return undef
	}
	f := a.AsDouble()
	if !a.IsNum() {
		f = jsval.ToNumber(a)
	}
	return jsval.Num(math.Mod(math.Mod(f, 360)+360, 360))
}

var propsToAlwaysIncludeConfig = strSet([]string{"grid", "translate", "format", "formatType", "orient", "labelExpr", "tickCount", "position", "tickMinStep"})

type axisRuleParams struct {
	fod        Value
	axis       Value
	channel    string
	model      *unitModel
	scaleType  Value
	orient     Value
	labelAngle Value
	format     Value
	formatType Value
	mark       Value
	config     Value
}

func parseAxis(channel string, m *unitModel) *axisComponent {
	cc := m.b().ctx

	axis := m.axis(channel)
	axisComponent := newAxisComponent()
	fod := getFieldOrDatumDef(cc, m.encoding.Get(channel))
	mark, config := m.mark(), m.config
	axisChannel := "axisY"
	if channel == chX {
		axisChannel = "axisX"
	}
	orient := or(axis.Get("orient"), config.Get(axisChannel).Get("orient"), config.Get("axis").Get("orient"), jsval.Str(defaultAxisOrient(channel)))
	scaleType := m.scaleTypeOf(channel)
	axisConfigs := getAxisConfigs(cc, channel, scaleType, orient, m.config)
	var disable Value
	if !axis.IsUndefined() {
		disable = jsval.Bool(!axis.IsTruthy())
	} else {
		disable, _ = getAxisConfig(cc, "disable", config.Get("style"), axis.Get("style"), axisConfigs)
	}
	axisComponent.set("disable", disable, !axis.IsUndefined())
	if disable.IsTruthy() {
		return axisComponent
	}
	if axis.IsUndefined() || !axis.IsTruthy() {
		axis = mkv()
	}
	labelAngle := getLabelAngle(cc, fod, axis, channel, config.Get("style"), axisConfigs)
	formatType := guideFormatType(cc, axis.Get("formatType"), fod, scaleType)
	format := guideFormat(cc, fod, channelDefType(fod), axis.Get("format"), axis.Get("formatType"), config, true)
	rp := axisRuleParams{fod: fod, axis: axis, channel: channel, model: m, scaleType: scaleType, orient: orient, labelAngle: labelAngle,
		format: format, formatType: formatType, mark: mark, config: config}
	for _, property := range axisComponentProperties {
		var value Value
		if rule, ok := axisRules[property]; ok {
			value = rule(rp)
		} else if isAxisProperty(property) {
			value = axis.Get(property)
		}
		hasValue := !value.IsUndefined()
		explicit := axisIsExplicit(cc, value, property, axis, m, channel)
		if hasValue && explicit {
			axisComponent.set(property, value, explicit)
		} else {
			var configValue Value
			var configFrom string
			if isAxisProperty(property) && property != "values" {
				configValue, configFrom = getAxisConfig(cc, property, config.Get("style"), axis.Get("style"), axisConfigs)
			}
			hasConfigValue := !configValue.IsUndefined()
			if hasValue && !hasConfigValue {
				axisComponent.set(property, value, explicit)
			} else if configFrom != "vgAxisConfig" || (propsToAlwaysIncludeConfig[property] && hasConfigValue) || isConditionalAxisValue(configValue) || isSignalRef(cc, configValue) {
				axisComponent.set(property, configValue, false)
			}
		}
	}
	axisEncoding := coalesce(axis.Get("encoding"), mkv())
	axisEncode := jsval.NewObject(4)
	for _, part := range axisParts {
		if !axisComponent.hasAxisPart(part) {
			continue
		}
		axisEncodingPart := guideEncodeEntry(coalesce(axisEncoding.Get(part), mkv()), m)
		value := axisEncodingPart
		if part == "labels" {
			value = axisLabelsEncode(m, channel, axisEncodingPart)
		}
		if !value.IsUndefined() && !isEmptyObj(value) {
			axisEncode.Set(part, mkv("update", value))
		}
	}
	if axisEncode.Len() > 0 {
		axisComponent.set("encode", jsval.Obj(axisEncode), axis.Get("encoding").IsTruthy() || !axis.Get("labelAngle").IsUndefined())
	}
	return axisComponent
}

func defaultAxisOrient(channel string) string {
	if channel == chX {
		return "bottom"
	}
	return "left"
}

func guideEncodeEntry(encoding Value, m *unitModel) Value {
	cc := m.b().ctx

	out := jsval.NewObject(4)
	for _, channel := range keysOf(encoding) {
		cc.work(1)
		spreadV(out, wrapCondition(m.ctx, wrapConditionOpts{
			model: m, channelDef: encoding.Get(channel), vgChannel: channel,
			mainRefFn: func(def Value) Value { return signalOrValueRef(m.ctx, def.Get("value")) },
		}))
	}
	return jsval.Obj(out)
}

var axisRules = map[string]func(p axisRuleParams) Value{
	"scale":      func(p axisRuleParams) Value { return strOrUndef(p.model.scaleName(p.channel, false)) },
	"format":     func(p axisRuleParams) Value { return p.format },
	"formatType": func(p axisRuleParams) Value { return p.formatType },
	"grid": func(p axisRuleParams) Value {
		if g := p.axis.Get("grid"); !g.IsNullish() {
			return g
		}
		return jsval.Bool(defaultGrid(p.model.ctx, p.scaleType, p.fod))
	},
	"gridScale": func(p axisRuleParams) Value { return gridScaleFor(p.model, p.channel) },
	"labelAlign": func(p axisRuleParams) Value {
		if v := p.axis.Get("labelAlign"); v.IsTruthy() {
			return v
		}
		return defaultLabelAlign(p.model.ctx, p.labelAngle, p.orient, p.channel)
	},
	"labelAngle": func(p axisRuleParams) Value { return p.labelAngle },
	"labelBaseline": func(p axisRuleParams) Value {
		if v := p.axis.Get("labelBaseline"); v.IsTruthy() {
			return v
		}
		return defaultLabelBaseline(p.model.ctx, p.labelAngle, p.orient, p.channel, false)
	},
	"labelFlush": func(p axisRuleParams) Value {
		if v := p.axis.Get("labelFlush"); !v.IsNullish() {
			return v
		}
		return defaultLabelFlush(channelDefType(p.fod), p.channel)
	},
	"labelOverlap": func(p axisRuleParams) Value {
		if v := p.axis.Get("labelOverlap"); !v.IsNullish() {
			return v
		}
		sort := undef
		if isFieldDef(p.model.ctx, p.fod) {
			sort = p.fod.Get("sort")
		}
		return defaultLabelOverlapAxis(channelDefType(p.fod), p.scaleType, isFieldDef(p.model.ctx, p.fod) && p.fod.Get("timeUnit").IsTruthy(), sort)
	},
	"orient": func(p axisRuleParams) Value { return p.orient },
	"tickCount": func(p axisRuleParams) Value {
		if v := p.axis.Get("tickCount"); !v.IsNullish() {
			return v
		}
		var size Value
		switch p.channel {
		case chX:
			size = p.model.getSizeSignalRef("width")
		case chY:
			size = p.model.getSizeSignalRef("height")
		}
		return defaultTickCount(p.model.ctx, p.fod, p.scaleType, size, p.axis.Get("values"))
	},
	"tickMinStep": func(p axisRuleParams) Value {
		if v := p.axis.Get("tickMinStep"); !p.model.ctx.v5 && !v.IsNullish() {
			return v
		}
		return defaultTickMinStep(p.model.ctx, p.format, p.fod)
	},
	"title": func(p axisRuleParams) Value {
		if t := p.axis.Get("title"); !t.IsUndefined() {
			return t
		}
		if t := getFieldDefTitle(p.model, p.channel); !t.IsUndefined() {
			return t
		}
		fd := p.model.typedFieldDef(p.channel)
		channel2 := chY2
		if p.channel == chX {
			channel2 = chX2
		}
		fd2 := p.model.fieldDef(channel2)
		var f1, f2 []Value
		if fd.IsTruthy() {
			f1 = []Value{toFieldDefBase(fd)}
		}
		if isFieldDef(p.model.ctx, fd2) {
			f2 = []Value{toFieldDefBase(fd2)}
		}
		return jsval.Arr(mergeTitleFieldDefs(p.model.ctx, f1, f2))
	},
	"values": func(p axisRuleParams) Value { return guideValues(p.model.ctx, p.axis, p.fod) },
	"zindex": func(p axisRuleParams) Value {
		if z := p.axis.Get("zindex"); !z.IsNullish() {
			return z
		}
		return jsval.Int(defaultZindex(p.model.ctx, p.mark, p.fod))
	},
}

func guideValues(cc *compileCtx, guide Value, fod Value) Value {
	vals := guide.Get("values")
	if vals.IsArr() {
		return jsval.Arr(valueArray(cc, fod, vals.Items()))
	} else if isSignalRef(cc, vals) {
		return vals
	}
	return undef
}

func defaultGrid(cc *compileCtx, scaleType Value, fd Value) bool {
	return !hasDiscreteDomain(scaleType) && isFieldDef(cc, fd) && !isBinning(fd.Get("bin")) && !isBinned(fd.Get("bin"))
}

func gridScaleFor(m *unitModel, channel string) Value {
	gridChannel := chX
	if channel == chX {
		gridChannel = chY
	}
	if m.getScaleComponent(gridChannel) != nil {
		return strOrUndef(m.scaleName(gridChannel, false))
	}
	return undef
}

func getLabelAngle(cc *compileCtx, fod Value, axis Value, channel string, styleConfig Value, axisConfigs axisConfigSet) Value {
	labelAngle := axis.Get("labelAngle")
	if !labelAngle.IsUndefined() {
		if isSignalRef(cc, labelAngle) {
			return labelAngle
		}
		return normalizeAngle(labelAngle)
	}
	angle, _ := getAxisConfig(cc, "labelAngle", styleConfig, axis.Get("style"), axisConfigs)
	if !angle.IsUndefined() {
		return normalizeAngle(angle)
	}
	t := channelDefType(fod)
	if channel == chX && (t == "nominal" || t == "ordinal") && !(isFieldDef(cc, fod) && fod.Get("timeUnit").IsTruthy()) {
		return jsval.Int(270)
	}
	return undef
}

func normalizeAngleExpr(angle Value) string {
	return "(((" + signalOf(angle) + " % 360) + 360) % 360)"
}

func defaultLabelBaseline(cc *compileCtx, angle, orient Value, channel string, alwaysIncludeMiddle bool) Value {
	if angle.IsUndefined() {
		return undef
	}
	if channel == chX {
		if isSignalRef(cc, angle) {
			a := normalizeAngleExpr(angle)
			var orientIsTop string
			if isSignalRef(cc, orient) {
				orientIsTop = "(" + signalOf(orient) + ` === "top")`
			} else {
				orientIsTop = boolStr(orient.IsStr() && orient.StrValue() == "top")
			}
			return sig("(45 < " + a + " && " + a + " < 135) || (225 < " + a + " && " + a + " < 315) ? \"middle\" :" +
				"(" + a + " <= 45 || 315 <= " + a + ") === " + orientIsTop + " ? \"bottom\" : \"top\"")
		}
		ang := jsval.ToNumber(angle) // compared as JavaScript compares it
		if (45 < ang && ang < 135) || (225 < ang && ang < 315) {
			return jsval.Str("middle")
		}
		if isSignalRef(cc, orient) {
			op := "!=="
			if ang <= 45 || 315 <= ang {
				op = "==="
			}
			return sig(signalOf(orient) + " " + op + ` "top" ? "bottom" : "top"`)
		}
		isTop := orient.IsStr() && orient.StrValue() == "top"
		if (ang <= 45 || 315 <= ang) == isTop {
			return jsval.Str("bottom")
		}
		return jsval.Str("top")
	}
	if isSignalRef(cc, angle) {
		a := normalizeAngleExpr(angle)
		var orientIsLeft string
		if isSignalRef(cc, orient) {
			orientIsLeft = "(" + signalOf(orient) + ` === "left")`
		} else {
			orientIsLeft = boolStr(orient.IsStr() && orient.StrValue() == "left")
		}
		middle := "null"
		if alwaysIncludeMiddle {
			middle = `"middle"`
		}
		return sig(a + " <= 45 || 315 <= " + a + " || (135 <= " + a + " && " + a + " <= 225) ? " + middle + " : (45 <= " + a + " && " + a + " <= 135) === " + orientIsLeft + ` ? "top" : "bottom"`)
	}
	ang := jsval.ToNumber(angle) // compared as JavaScript compares it
	if ang <= 45 || 315 <= ang || (135 <= ang && ang <= 225) {
		if alwaysIncludeMiddle {
			return jsval.Str("middle")
		}
		return jsval.Null
	}
	if isSignalRef(cc, orient) {
		op := "!=="
		if 45 <= ang && ang <= 135 {
			op = "==="
		}
		return sig(signalOf(orient) + " " + op + ` "left" ? "top" : "bottom"`)
	}
	isLeft := orient.IsStr() && orient.StrValue() == "left"
	if (45 <= ang && ang <= 135) == isLeft {
		return jsval.Str("top")
	}
	return jsval.Str("bottom")
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func defaultLabelAlign(cc *compileCtx, angle, orient Value, channel string) Value {
	if angle.IsUndefined() {
		return undef
	}
	isX := channel == chX
	startAngle := 0.0
	mainOrient := "bottom"
	if !isX {
		startAngle = 90
		mainOrient = "left"
	}
	if isSignalRef(cc, angle) {
		a := normalizeAngleExpr(angle)
		var orientIsMain string
		if isSignalRef(cc, orient) {
			orientIsMain = "(" + signalOf(orient) + ` === "` + mainOrient + `")`
		} else {
			orientIsMain = boolStr(orient.IsStr() && orient.StrValue() == mainOrient)
		}
		var lhs string
		if startAngle != 0 {
			lhs = "(" + a + " + 90)"
		} else {
			lhs = a
		}
		res := "null"
		if !isX {
			res = `"center"`
		}
		sa := jsval.JSNumberString(startAngle)
		return sig("(" + lhs + " % 180 === 0) ? " + res + " :" +
			"(" + sa + " < " + a + " && " + a + " < " + jsval.JSNumberString(180+startAngle) + ") === " + orientIsMain + ` ? "left" : "right"`)
	}
	// (angle + startAngle) % 180 === 0: a string angle concatenates.
	ang := jsval.ToNumber(angle)
	if math.Mod(jsval.ToNumber(jsPlusNum(angle, startAngle)), 180) == 0 {
		if isX {
			return jsval.Null
		}
		return jsval.Str("center")
	}
	if isSignalRef(cc, orient) {
		op := "!=="
		if startAngle < ang && ang < 180+startAngle {
			op = "==="
		}
		return sig(signalOf(orient) + " " + op + ` "` + mainOrient + `" ? "left" : "right"`)
	}
	if (startAngle < ang && ang < 180+startAngle) == (orient.IsStr() && orient.StrValue() == mainOrient) {
		return jsval.Str("left")
	}
	return jsval.Str("right")
}

func defaultLabelFlush(typ, channel string) Value {
	if channel == chX && (typ == "quantitative" || typ == "temporal") {
		return jsval.True
	}
	return undef
}

func defaultLabelOverlapAxis(typ string, scaleType Value, hasTimeUnit bool, sort Value) Value {
	if (hasTimeUnit && !isObject(sort)) || (typ != "nominal" && typ != "ordinal") {
		if strIs(scaleType, "log") || strIs(scaleType, "symlog") {
			return jsval.Str("greedy")
		}
		return jsval.True
	}
	return undef
}

func defaultTickCount(cc *compileCtx, fod Value, scaleType Value, size Value, values Value) Value {
	if !values.IsTruthy() && !hasDiscreteDomain(scaleType) && !strIs(scaleType, "log") {
		if isFieldDef(cc, fod) {
			if isBinning(fod.Get("bin")) {
				return sig("ceil(" + signalOf(size) + "/10)")
			}
			if fod.Get("timeUnit").IsTruthy() {
				if u := normalizeTimeUnit(cc, fod.Get("timeUnit")).Get("unit"); u.IsStr() && contains([]string{"month", "hours", "day", "quarter"}, u.StrValue()) {
					return undef
				}
			}
		}
		return sig("ceil(" + signalOf(size) + "/40)")
	}
	return undef
}

func defaultTickMinStep(cc *compileCtx, format Value, fod Value) Value {
	if format.IsStr() && format.StrValue() == "d" {
		return jsval.Int(1)
	}
	if isFieldDef(cc, fod) {
		if tu := fod.Get("timeUnit"); tu.IsTruthy() {
			if s := durationExpr(cc, tu, nil); s != "" {
				return sig(s)
			}
		}
	}
	return undef
}

func getFieldDefTitle(m *unitModel, channel string) Value {
	channel2 := chY2
	if channel == chX {
		channel2 = chX2
	}
	fd, fd2 := m.fieldDef(channel), m.fieldDef(channel2)
	var t1, t2 Value
	if fd.IsTruthy() {
		t1 = fd.Get("title")
	}
	if fd2.IsTruthy() {
		t2 = fd2.Get("title")
	}
	switch {
	case t1.IsTruthy() && t2.IsTruthy():
		return mergeTitle(m.ctx, t1, t2)
	case t1.IsTruthy():
		return t1
	case t2.IsTruthy():
		return t2
	case !t1.IsUndefined():
		return t1
	case !t2.IsUndefined():
		return t2
	}
	return undef
}

func defaultZindex(cc *compileCtx, mark Value, fd Value) int {
	if strIs(mark, "rect") && isDiscreteDef(cc, fd) {
		return 1
	}
	return 0
}

// ---- axis config ----

type axisConfigSet struct {
	vlOnlyAxisConfig, vgAxisConfig, axisConfigStyle Value
}

// getAxisConfigFromConfigTypes charges cc a step per key it copies or
// unites: every axis of every view reads the axis configs again.
func getAxisConfigFromConfigTypes(cc *compileCtx, configTypes []string, config Value, channel string, orient Value) Value {
	out := jsval.NewObject(8)
	for _, ct := range configTypes {
		if ct == "axisOrient" {
			orient1, key1, key2 := "left", "axisLeft", "axisRight"
			if channel == chX {
				orient1, key1, key2 = "bottom", "axisBottom", "axisTop"
			}
			oc1, oc2 := coalesceObj(config.Get(key1)), coalesceObj(config.Get(key2))
			cc.work(int64(oc1.Len() + oc2.Len()))
			props := uniqueStrings(append(append([]string{}, keysOf(oc1)...), keysOf(oc2)...))
			for _, prop := range props {
				cc.work(1)
				out.Set(prop, mkv("signal", signalOf(orient)+` === "`+orient1+`" ? `+signalOrStringValue(cc, oc1.Get(prop)).AsString()+" : "+signalOrStringValue(cc, oc2.Get(prop)).AsString()))
			}
			continue
		}
		c := config.Get(ct)
		cc.work(1 + int64(c.Len()))
		spreadV(out, c)
	}
	return jsval.Obj(out)
}

func getAxisConfigs(cc *compileCtx, channel string, scaleType Value, orient Value, config Value) axisConfigSet {
	var typeBased []string
	switch {
	case strIs(scaleType, "band"):
		typeBased = []string{"axisDiscrete", "axisBand"}
	case strIs(scaleType, "point"):
		typeBased = []string{"axisDiscrete", "axisPoint"}
	case isQuantitativeScale(scaleType):
		typeBased = []string{"axisQuantitative"}
	case strIs(scaleType, "time") || strIs(scaleType, "utc"):
		typeBased = []string{"axisTemporal"}
	}
	axisChannel := "axisY"
	if channel == chX {
		axisChannel = "axisX"
	}
	axisOrient := "axisOrient"
	if !isSignalRef(cc, orient) {
		axisOrient = "axis" + titleCaseV(orient)
	}
	vlOnly := append([]string{}, typeBased...)
	for _, c := range typeBased {
		vlOnly = append(vlOnly, axisChannel+c[4:])
	}
	vgTypes := []string{"axis", axisOrient, axisChannel}
	return axisConfigSet{
		vlOnlyAxisConfig: getAxisConfigFromConfigTypes(cc, vlOnly, config, channel, orient),
		vgAxisConfig:     getAxisConfigFromConfigTypes(cc, vgTypes, config, channel, orient),
		axisConfigStyle:  getAxisConfigStyle(cc, append(append([]string{}, vgTypes...), vlOnly...), config),
	}
}

func getAxisConfigStyle(cc *compileCtx, types []string, config Value) Value {
	out := jsval.NewObject(4)
	for _, ct := range types {
		if style := config.Get(ct).Get("style"); style.IsTruthy() {
			for _, s := range arrayOf(style) {
				c := config.Get("style").Get(s.AsString())
				cc.work(1 + int64(c.Len()))
				spreadV(out, c)
			}
		}
	}
	return jsval.Obj(out)
}

// getAxisConfig finds a property in the style config, then vlOnlyAxisConfig,
// vgAxisConfig, axisConfigStyle; it returns the value and where it came from.
func getAxisConfig(cc *compileCtx, property string, styleConfigIndex Value, style Value, cfgs axisConfigSet) (Value, string) {
	if sc := getStyleConfig(cc, property, arrayOf(style), styleConfigIndex); !sc.IsUndefined() {
		return sc, "style"
	}
	for _, from := range []struct {
		name string
		v    Value
	}{{"vlOnlyAxisConfig", cfgs.vlOnlyAxisConfig}, {"vgAxisConfig", cfgs.vgAxisConfig}, {"axisConfigStyle", cfgs.axisConfigStyle}} {
		if v := from.v.Get(property); !v.IsUndefined() {
			return v, from.name
		}
	}
	return undef, ""
}

// ---- labels encode ----

func axisLabelsEncode(m *unitModel, channel string, specified Value) Value {
	cc := m.b().ctx

	encoding, config := m.encoding, m.config
	fod := getFieldOrDatumDef(cc, encoding.Get(channel))
	if !fod.IsTruthy() {
		fod = getFieldOrDatumDef(cc, encoding.Get(getSecondaryRangeChannel(channel)))
	}
	axis := coalesceObj(m.axis(channel))
	format, formatType := axis.Get("format"), axis.Get("formatType")
	withText := func(text Value) Value {
		o := mk("text", text)
		spreadV(o, specified)
		return jsval.Obj(o)
	}
	if isCustomFormatType(formatType) {
		return withText(formatCustomType(cc, fod, format, formatType, "", false, config, "datum.value"))
	} else if format.IsUndefined() && formatType.IsUndefined() && config.Get("customFormatTypes").IsTruthy() {
		if channelDefType(fod) == "quantitative" {
			if isPositionFieldOrDatumDef(cc, fod) && fod.Get("stack").IsStr() && fod.Get("stack").StrValue() == "normalize" && config.Get("normalizedNumberFormatType").IsTruthy() {
				return withText(formatCustomType(cc, fod, config.Get("normalizedNumberFormat"), config.Get("normalizedNumberFormatType"), "", false, config, "datum.value"))
			} else if config.Get("numberFormatType").IsTruthy() {
				return withText(formatCustomType(cc, fod, config.Get("numberFormat"), config.Get("numberFormatType"), "", false, config, "datum.value"))
			}
		}
		if channelDefType(fod) == "temporal" && config.Get("timeFormatType").IsTruthy() && isFieldDef(cc, fod) && !fod.Get("timeUnit").IsTruthy() {
			return withText(formatCustomType(cc, fod, config.Get("timeFormat"), config.Get("timeFormatType"), "", false, config, "datum.value"))
		}
	}
	return specified
}

// ---- assemble ----

func assembleAxisTitle(cc *compileCtx, title Value, config Value) Value {
	if !title.IsTruthy() {
		return undef
	}
	if title.IsArr() && !isText(title) {
		var parts []string
		for _, fd := range title.Items() {
			cc.work(1)
			parts = append(parts, joinItem(defaultTitle(cc, fd, config)))
		}
		return jsval.Str(joinCC(cc, parts, ", "))
	}
	return title
}

func setAxisEncode(axis *Object, part, vgProp string, vgRef Value) {
	enc := axis.Lookup("encode")
	if !enc.IsObj() {
		enc = mkv()
		axis.Set("encode", enc)
	}
	p := enc.Get(part)
	if !p.IsObj() {
		p = mkv()
		enc.ObjValue().Set(part, p)
	}
	u := p.Get("update")
	if !u.IsObj() {
		u = mkv()
		p.ObjValue().Set("update", u)
	}
	u.ObjValue().Set(vgProp, vgRef)
}

func assembleAxis(cc *compileCtx, a *axisComponent, kind string, config Value, header bool) Value {
	comb := a.combine()
	disable, orient, scale, labelExpr, title, zindex := comb.Lookup("disable"), comb.Lookup("orient"), comb.Lookup("scale"), comb.Lookup("labelExpr"), comb.Lookup("title"), comb.Lookup("zindex")
	axis := omap2(omit(jsval.Obj(comb), "disable", "orient", "scale", "labelExpr", "title", "zindex"))
	if disable.IsTruthy() {
		return undef
	}
	// Properties are dropped after the loop: deleting from a large object one key
	// at a time is quadratic. drop is by position: the loop deletes nothing
	// and only appends ("encode"), so the keys it visits keep their places.
	var drop []bool
	n := axis.Len()
	dropAt := func(i int) {
		if drop == nil {
			drop = make([]bool, n)
		}
		drop[i] = true
	}
	for i := 0; i < n; i++ {
		prop, propValue := axis.KeyAt(i), axis.ValueAt(i)
		propType := axisPropertyType[prop]
		if propType != "" && propType != kind && propType != "both" {
			dropAt(i)
		} else if isConditionalAxisValue(propValue) {
			condition := propValue.Get("condition")
			valueOrSignalRef := jsval.Obj(omit(propValue, "condition"))
			conditions := arrayOf(condition)
			if pi, ok := conditionalAxisProp[prop]; ok && !pi.isNull {
				var vgRef []Value
				for _, c := range conditions {
					cc.work(1)
					test := c.Get("test")
					o := mk("test", expression(cc, nil, test, nil))
					spreadV(o, jsval.Obj(omit(c, "test")))
					vgRef = append(vgRef, jsval.Obj(o))
				}
				vgRef = append(vgRef, valueOrSignalRef)
				setAxisEncode(axis, pi.part, pi.vgProp, jsval.Arr(vgRef))
				dropAt(i)
			} else if ok && pi.isNull {
				sb := newSbuf(cc)
				for _, c := range conditions {
					cc.work(1)
					sb.WriteString(expression(cc, nil, c.Get("test"), nil))
					sb.WriteString(" ? ")
					sb.WriteString(exprFromValueRefOrSignalRef(cc, jsval.Obj(omit(c, "test"))))
					sb.WriteString(" : ")
				}
				sb.WriteString(exprFromValueRefOrSignalRef(cc, valueOrSignalRef))
				axis.Set(prop, mkv("signal", sb.String()))
			}
		} else if isSignalRef(cc, propValue) {
			if pi, ok := conditionalAxisProp[prop]; ok && !pi.isNull {
				setAxisEncode(axis, pi.part, pi.vgProp, propValue)
				dropAt(i)
			}
		}
		if (prop == "labelAlign" || prop == "labelBaseline") && axis.ValueAt(i).IsNull() {
			dropAt(i)
		}
	}
	if drop != nil {
		axis = omitAt(axis, drop)
	}
	if kind == "grid" {
		if !axis.Lookup("grid").IsTruthy() {
			return undef
		}
		if enc := axis.Lookup("encode"); enc.IsTruthy() {
			ne := jsval.NewObject(1)
			if g := enc.Get("grid"); g.IsTruthy() {
				ne.Set("grid", g)
			}
			axis.Set("encode", jsval.Obj(ne))
			if ne.Len() == 0 {
				axis.Delete("encode")
			}
		}
		o := mk("scale", scale, "orient", orient)
		spreadV(o, jsval.Obj(axis))
		o.Set("domain", jsval.False)
		o.Set("labels", jsval.False)
		o.Set("aria", jsval.False)
		o.Set("maxExtent", jsval.Int(0))
		o.Set("minExtent", jsval.Int(0))
		o.Set("ticks", jsval.False)
		o.Set("zindex", firstDefined(zindex, jsval.Int(0)))
		return jsval.Obj(o)
	}
	if !header && a.mainExtracted {
		return undef
	}
	if !labelExpr.IsUndefined() {
		// The labelExpr as it is, or replaceAll(labelExpr, ...), which
		// calls labelExpr.replace.
		expr := labelExpr
		text := axis.Lookup("encode").Get("labels").Get("update").Get("text")
		if axis.Lookup("encode").Get("labels").Get("update").IsTruthy() && isSignalRef(cc, text) {
			if !labelExpr.IsStr() {
				throw("string.replace is not a function")
			}
			expr = jsval.Str(jsReplaceAll(cc, labelExpr.StrValue(), "datum.label", signalOf(text)))
		}
		setAxisEncode(axis, "labels", "text", mkv("signal", expr))
	}
	if axis.Lookup("labelAlign").IsNull() {
		axis.Delete("labelAlign")
	}
	if enc := axis.Lookup("encode"); enc.IsObj() {
		eo := enc.ObjValue()
		for _, part := range axisParts {
			if !a.hasAxisPart(part) {
				eo.Delete(part)
			}
		}
		if eo.Len() == 0 {
			axis.Delete("encode")
		}
	}
	titleString := assembleAxisTitle(cc, title, config)
	o := mk("scale", scale, "orient", orient, "grid", false)
	if titleString.IsTruthy() {
		o.Set("title", titleString)
	}
	spreadV(o, jsval.Obj(axis))
	if config.Get("aria").IsBool() && !config.Get("aria").BoolValue() {
		o.Set("aria", jsval.False)
	}
	o.Set("zindex", firstDefined(zindex, jsval.Int(0)))
	return jsval.Obj(o)
}

func omap2(o *Object) *Object { return o }

func assembleAxisSignals(m Model) []Value {
	cc := m.b().ctx
	var signals []Value
	axes := m.b().comp.axes
	for _, channel := range positionScaleChannels {
		list, ok := axes.get(channel)
		if !ok {
			continue
		}
		for _, axis := range list {
			cc.work(1)
			if !axis.get("disable").IsTruthy() && !axis.get("gridScale").IsTruthy() {
				sizeType := "width"
				if channel == chX {
					sizeType = "height"
				}
				update := signalOf(m.b().getSizeSignalRef(sizeType))
				if sizeType != update {
					signals = append(signals, mkv("name", sizeType, "update", update))
				}
			}
		}
	}
	return signals
}

func assembleAxes(cc *compileCtx, axisComponents *omap[[]*axisComponent], config Value) []Value {
	x, _ := axisComponents.get(chX)
	y, _ := axisComponents.get(chY)
	var out []Value
	add := func(list []*axisComponent, kind string) {
		for _, a := range list {
			cc.work(1)
			if v := assembleAxis(cc, a, kind, config, false); v.IsTruthy() {
				out = append(out, v)
			}
		}
	}
	add(x, "grid")
	add(y, "grid")
	add(x, "main")
	add(y, "main")
	return out
}

// joinItem is how Array.prototype.join renders one element: nullish is "".
func joinItem(v Value) string {
	if v.IsNullish() {
		return ""
	}
	return v.AsString()
}

// omitAt is o without the keys at the positions drop marks (keys past the
// end of drop are kept).
func omitAt(o *Object, drop []bool) *Object {
	out := jsval.NewObject(o.Len())
	for i := 0; i < o.Len(); i++ {
		if i >= len(drop) || !drop[i] {
			out.Set(o.KeyAt(i), o.ValueAt(i))
		}
	}
	return out
}
