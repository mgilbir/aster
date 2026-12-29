package vegalite

import (
	"github.com/mgilbir/aster/internal/jsval"
)

// Label and tooltip formatting expressions — vega-lite/src/compile/format.ts.

func customFormatExpr(cc *compileCtx, formatType, field string, format Value) string {
	f := ""
	if format.IsTruthy() {
		f = ", " + stringify(cc, format)
	}
	return cc.cat(formatType, "(", field, f, ")")
}

type formatSignalOpts struct {
	fieldOrDatumDef Value
	format          Value
	formatType      Value
	expr            string
	normalizeStack  bool
	config          Value
}

func formatSignalRef(cc *compileCtx, o formatSignalOpts) Value {
	fod, format, formatType, expr, config := o.fieldOrDatumDef, o.format, o.formatType, o.expr, o.config
	if isCustomFormatType(formatType) {
		// Upstream passes no normalizeStack here (C85 of the 2026-10-18
		// audit): a custom format of a normalized stack formats the field.
		return formatCustomType(cc, fod, format, formatType, expr, false, config, "")
	}
	field := fieldToFormat(cc, fod, expr, o.normalizeStack)
	typ := channelDefType(fod)
	if format.IsUndefined() && formatType.IsUndefined() && config.Get("customFormatTypes").IsTruthy() {
		if typ == "quantitative" {
			if o.normalizeStack && config.Get("normalizedNumberFormatType").IsTruthy() {
				return formatCustomType(cc, fod, config.Get("normalizedNumberFormat"), config.Get("normalizedNumberFormatType"), expr, false, config, "")
			}
			if config.Get("numberFormatType").IsTruthy() {
				return formatCustomType(cc, fod, config.Get("numberFormat"), config.Get("numberFormatType"), expr, false, config, "")
			}
		}
		if typ == "temporal" && config.Get("timeFormatType").IsTruthy() && isFieldDef(cc, fod) && fod.Get("timeUnit").IsUndefined() {
			return formatCustomType(cc, fod, config.Get("timeFormat"), config.Get("timeFormatType"), expr, false, config, "")
		}
	}
	if isFieldOrDatumDefForTimeFormat(cc, fod) {
		unit, utc := "", false
		if isFieldDef(cc, fod) {
			tu := normalizeTimeUnit(cc, fod.Get("timeUnit"))
			unit = tu.Get("unit").StrValue() // a string: normalizeTimeUnit throws otherwise
			utc = tu.Get("utc").IsTruthy()
		}
		isUTCScale := utc || (isScaleFieldDef(fod) && strIs(fod.Get("scale").Get("type"), "utc"))
		if cc.v5 {
			// 5.8 ignores utc time units here.
			isUTCScale = isScaleFieldDef(fod) && strIs(fod.Get("scale").Get("type"), "utc")
		}
		s := timeFormatExpression(cc, field, unit, format, config.Get("timeFormatType"), config.Get("timeFormat"), isUTCScale)
		if s != "" {
			return sig(s)
		}
		return undef
	}
	format = numberFormat(typ, format, config, o.normalizeStack)
	if isFieldDef(cc, fod) && isBinning(fod.Get("bin")) {
		endField := vgField(cc, fod, fieldRefOption{expr: expr, binSuffix: "end"})
		return sig(binFormatExpression(cc, field, endField, format, formatType, config))
	} else if format.IsTruthy() || channelDefType(fod) == "quantitative" {
		return sig(formatExpr(cc, field, format))
	}
	return sig("isValid(" + field + ") ? " + field + ` : ""+` + field)
}

func fieldToFormat(cc *compileCtx, fod Value, expr string, normalizeStack bool) string {
	if isFieldDef(cc, fod) {
		if normalizeStack {
			return vgField(cc, fod, fieldRefOption{expr: expr, suffix: "end"}) + "-" + vgField(cc, fod, fieldRefOption{expr: expr, suffix: "start"})
		}
		return vgField(cc, fod, fieldRefOption{expr: expr})
	}
	return datumDefToExpr(cc, fod)
}

func formatCustomType(cc *compileCtx, fod, format, formatType Value, expr string, normalizeStack bool, config Value, field string) Value {
	if field == "" {
		field = fieldToFormat(cc, fod, expr, normalizeStack)
	}
	if field != "datum.value" && isFieldDef(cc, fod) && isBinning(fod.Get("bin")) {
		endField := vgField(cc, fod, fieldRefOption{expr: expr, binSuffix: "end"})
		return sig(binFormatExpression(cc, field, endField, format, formatType, config))
	}
	return sig(customFormatExpr(cc, formatType.AsString(), field, format))
}

// guideFormat returns the format of an axis/legend; undefined when a custom
// format type takes over.
func guideFormat(cc *compileCtx, fod Value, typ string, format, formatType Value, config Value, omitTimeFormatConfig bool) Value {
	if formatType.IsStr() && isCustomFormatType(formatType) {
		return undef
	} else if format.IsUndefined() && formatType.IsUndefined() && config.Get("customFormatTypes").IsTruthy() {
		if channelDefType(fod) == "quantitative" {
			if config.Get("normalizedNumberFormatType").IsTruthy() && isPositionFieldOrDatumDef(cc, fod) && strIs(fod.Get("stack"), "normalize") {
				return undef
			}
			if config.Get("numberFormatType").IsTruthy() {
				return undef
			}
		}
	}
	if isPositionFieldOrDatumDef(cc, fod) && fod.Get("stack").IsStr() && fod.Get("stack").StrValue() == "normalize" && config.Get("normalizedNumberFormat").IsTruthy() {
		return numberFormat("quantitative", undef, config, true)
	}
	if isFieldOrDatumDefForTimeFormat(cc, fod) {
		// normalizeTimeUnit(...)?.unit: undefined, or a string (it throws
		// otherwise), which may be "" ({unit: ""}), and is no undefined.
		tu := undef
		if isFieldDef(cc, fod) {
			tu = normalizeTimeUnit(cc, fod.Get("timeUnit")).Get("unit")
		}
		if tu.IsUndefined() && config.Get("customFormatTypes").IsTruthy() && config.Get("timeFormatType").IsTruthy() {
			return undef
		}
		return timeFormat(format, tu.StrValue(), config, omitTimeFormatConfig)
	}
	return numberFormat(typ, format, config, false)
}

func guideFormatType(cc *compileCtx, formatType Value, fod Value, scaleType Value) Value {
	if formatType.IsTruthy() && (isSignalRef(cc, formatType) || (formatType.IsStr() && (formatType.StrValue() == "number" || formatType.StrValue() == "time"))) {
		return formatType
	}
	if isFieldOrDatumDefForTimeFormat(cc, fod) && !strIs(scaleType, "time") && !strIs(scaleType, "utc") {
		if isFieldDef(cc, fod) && normalizeTimeUnit(cc, fod.Get("timeUnit")).Get("utc").IsTruthy() {
			return jsval.Str("utc")
		}
		return jsval.Str("time")
	}
	return undef
}

func numberFormat(typ string, specified Value, config Value, normalizeStack bool) Value {
	if specified.IsStr() {
		return specified
	}
	if typ == "quantitative" {
		if normalizeStack {
			return config.Get("normalizedNumberFormat")
		}
		return config.Get("numberFormat")
	}
	return undef
}

func timeFormat(specified Value, timeUnit string, config Value, omitTimeFormatConfig bool) Value {
	if specified.IsTruthy() {
		return specified
	}
	if timeUnit != "" {
		return sig(timeUnitSpecifierExpression(timeUnit))
	}
	if omitTimeFormatConfig {
		return undef
	}
	return config.Get("timeFormat")
}

func formatExpr(cc *compileCtx, field string, format Value) string {
	f := ""
	if format.IsTruthy() {
		f = format.AsString()
	}
	return cc.cat("format(", field, ", \"", f, "\")")
}

func binNumberFormatExpr(cc *compileCtx, field string, format, formatType Value, config Value) string {
	if isCustomFormatType(formatType) {
		return customFormatExpr(cc, formatType.AsString(), field, format)
	}
	f := undef
	if format.IsStr() {
		f = format
	}
	return formatExpr(cc, field, coalesce(f, config.Get("numberFormat")))
}

func binFormatExpression(cc *compileCtx, startField, endField string, format, formatType Value, config Value) string {
	if format.IsUndefined() && formatType.IsUndefined() && config.Get("customFormatTypes").IsTruthy() && config.Get("numberFormatType").IsTruthy() {
		return binFormatExpression(cc, startField, endField, config.Get("numberFormat"), config.Get("numberFormatType"), config)
	}
	start := binNumberFormatExpr(cc, startField, format, formatType, config)
	end := binNumberFormatExpr(cc, endField, format, formatType, config)
	return fieldValidPredicate(startField, false) + ` ? "null" : ` + start + ` + "` + binRangeDelimiter + `" + ` + end
}

func timeFormatExpression(cc *compileCtx, field, timeUnit string, format, formatType, rawTimeFormat Value, isUTCScale bool) string {
	if timeUnit == "" || format.IsTruthy() {
		if timeUnit == "" && formatType.IsTruthy() {
			if cc.v5 {
				return cc.cat(formatType.AsString(), "(", field, ", '", format.AsString(), "')")
			}
			return cc.cat(formatType.AsString(), "(", field, ", ", stringifyJSCC(cc, format), ")")
		}
		if !format.IsStr() {
			format = rawTimeFormat
		}
		fn := "time"
		if isUTCScale {
			fn = "utc"
		}
		if cc.v5 {
			return cc.cat(fn, "Format(", field, ", '", format.AsString(), "')")
		}
		return cc.cat(fn, "Format(", field, ", ", stringifyJSCC(cc, format), ")")
	}
	return formatExpression(timeUnit, field, isUTCScale)
}
