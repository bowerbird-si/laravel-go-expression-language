// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// maxValueComparisonDepth caps recursive comparisons on nested caller-provided
// slices/maps so cyclic or deeply nested values cannot overflow the stack.
const maxValueComparisonDepth = 64

// maxNumericStringScanBytes caps the length of a string examined for PHP
// numeric-string parsing before rejecting it as non-numeric.
const maxNumericStringScanBytes = 1024

// toBool converts a value to bool using PHP truthiness rules.
func toBool(v any) bool {
	v = unwrapTypedNil(v)
	if v == nil {
		return false
	}
	switch x := normalizeNumber(v).(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		// In PHP, (bool) NAN is true; only 0.0 / -0.0 is false.
		return x != 0
	case string:
		return x != "" && x != "0"
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case []int:
		return len(x) > 0
	case []int64:
		return len(x) > 0
	case []float64:
		return len(x) > 0
	case []bool:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	case map[int]any:
		return len(x) > 0
	case map[int64]any:
		return len(x) > 0
	case map[any]any:
		return len(x) > 0
	case *OrderedMap:
		return x.Len() > 0
	case Countable:
		return x.Count() > 0
	default:
		// Non-nil objects are truthy in PHP.
		return true
	}
}

// toString converts a scalar value to string using PHP string coercion rules.
func toString(v any) (string, error) {
	v = unwrapTypedNil(v)
	if v == nil {
		return "", nil
	}
	switch x := normalizeNumber(v).(type) {
	case string:
		return x, nil
	case bool:
		if x {
			return "1", nil
		}
		return "", nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case float64:
		return formatPHPFloat(x), nil
	default:
		return "", newRuntimeError(ErrType, "cannot convert value of type %T to string", v)
	}
}

func formatPHPFloat(f float64) string {
	if math.IsNaN(f) {
		return "NAN"
	}
	if math.IsInf(f, 1) {
		return "INF"
	}
	if math.IsInf(f, -1) {
		return "-INF"
	}
	if f == 0 {
		return "0"
	}
	return strconv.FormatFloat(f, 'G', 14, 64)
}

// parseNumericString validates and parses a strict PHP 8 decimal/scientific
// numeric string (rejecting Go hex floats like "0x1p2" and underscores).
func parseNumericString(st *evalState, s string) (any, bool, error) {
	if st != nil {
		if err := st.addSteps(1 + len(s)/4096); err != nil {
			return nil, false, err
		}
	}
	if len(s) > maxNumericStringScanBytes {
		// Trim check only if bounded; huge strings cannot be valid decimal literals.
		trimmed := strings.Trim(s, " \t\n\r\v\f")
		if len(trimmed) > maxNumericStringScanBytes {
			return nil, false, nil
		}
		s = trimmed
	} else {
		s = strings.Trim(s, " \t\n\r\v\f")
	}
	if !isPHPDecimalGrammar(s) {
		return nil, false, nil
	}
	isFloat := strings.ContainsAny(s, ".eE")
	if !isFloat {
		if iv, err := strconv.ParseInt(s, 10, 64); err == nil {
			return iv, true, nil
		}
	}
	fv, err := strconv.ParseFloat(s, 64)
	if err != nil {
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			return fv, true, nil
		}
		return nil, false, nil
	}
	return fv, true, nil
}

// isPHPDecimalGrammar reports whether s matches:
// ^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$
func isPHPDecimalGrammar(s string) bool {
	n := len(s)
	if n == 0 {
		return false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
		if i >= n {
			return false
		}
	}
	intDigits := 0
	for i < n && isDigit(s[i]) {
		intDigits++
		i++
	}
	fracDigits := 0
	if i < n && s[i] == '.' {
		i++
		for i < n && isDigit(s[i]) {
			fracDigits++
			i++
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return false
	}
	if i < n && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < n && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < n && isDigit(s[i]) {
			expDigits++
			i++
		}
		if expDigits == 0 {
			return false
		}
	}
	return i == n
}

// toNumber converts a value to int64 or float64 for PHP arithmetic operators.
func toNumber(st *evalState, v any) (any, error) {
	v = unwrapTypedNil(v)
	if v == nil {
		return int64(0), nil
	}
	switch x := normalizeNumber(v).(type) {
	case int64:
		return x, nil
	case float64:
		return x, nil
	case bool:
		if x {
			return int64(1), nil
		}
		return int64(0), nil
	case string:
		n, ok, err := parseNumericString(st, x)
		if err != nil {
			return nil, err
		}
		if ok {
			return n, nil
		}
		return nil, newRuntimeError(ErrType, "unsupported operand type: non-numeric string")
	default:
		return nil, newRuntimeError(ErrType, "unsupported operand type %T for arithmetic operation", v)
	}
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	default:
		return 0
	}
}

// floatToInt64 converts a float64 to int64 deterministically without undefined
// overflow behavior for NaN, Inf, or out-of-range finite floats.
func floatToInt64(f float64) int64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	const maxInt64Float = 9223372036854775808.0 // 2^63
	if f >= maxInt64Float {
		return math.MaxInt64
	}
	if f < -maxInt64Float {
		return math.MinInt64
	}
	return int64(f)
}

// toInt64 converts a value to int64 for bitwise operators and modulo.
func toInt64(st *evalState, v any) (int64, error) {
	num, err := toNumber(st, v)
	if err != nil {
		return 0, err
	}
	switch x := num.(type) {
	case int64:
		return x, nil
	case float64:
		return floatToInt64(x), nil
	default:
		return 0, newRuntimeError(ErrType, "cannot convert %T to integer", v)
	}
}

func evalUnary(st *evalState, op string, val any) (any, error) {
	switch op {
	case "!", "not":
		return !toBool(val), nil
	case "+":
		return toNumber(st, val)
	case "-":
		num, err := toNumber(st, val)
		if err != nil {
			return nil, err
		}
		switch x := num.(type) {
		case int64:
			if x == math.MinInt64 {
				return -float64(x), nil
			}
			return -x, nil
		case float64:
			return -x, nil
		}
	case "~":
		if s, ok := val.(string); ok {
			if len(s) > st.limits.MaxStringLength {
				return nil, newRuntimeError(ErrLimitExceeded, "string length %d exceeds limit %d", len(s), st.limits.MaxStringLength)
			}
			// Reserve for both the working byte buffer and final immutable string copy.
			if err := st.chargeMemory(len(s) * 2); err != nil {
				return nil, err
			}
			if err := st.addSteps(1 + len(s)/4096); err != nil {
				return nil, err
			}
			out := make([]byte, len(s))
			for i := 0; i < len(s); i++ {
				out[i] = ^s[i]
			}
			return string(out), nil
		}
		iv, err := toInt64(st, val)
		if err != nil {
			return nil, err
		}
		return ^iv, nil
	}
	return nil, newRuntimeError(ErrRuntime, "unsupported unary operator %q", op)
}

func evalAdd(st *evalState, left, right any) (any, error) {
	// PHP array union: $a + $b
	if isArrayLikeValue(left) && isArrayLikeValue(right) {
		return evalArrayUnion(st, left, right)
	}
	ln, err := toNumber(st, left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(st, right)
	if err != nil {
		return nil, err
	}
	li, lok := ln.(int64)
	ri, rok := rn.(int64)
	if lok && rok {
		if (ri > 0 && li > math.MaxInt64-ri) || (ri < 0 && li < math.MinInt64-ri) {
			return float64(li) + float64(ri), nil
		}
		return li + ri, nil
	}
	return asFloat(ln) + asFloat(rn), nil
}

func evalSub(st *evalState, left, right any) (any, error) {
	ln, err := toNumber(st, left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(st, right)
	if err != nil {
		return nil, err
	}
	li, lok := ln.(int64)
	ri, rok := rn.(int64)
	if lok && rok {
		if (ri < 0 && li > math.MaxInt64+ri) || (ri > 0 && li < math.MinInt64+ri) {
			return float64(li) - float64(ri), nil
		}
		return li - ri, nil
	}
	return asFloat(ln) - asFloat(rn), nil
}

func evalMul(st *evalState, left, right any) (any, error) {
	ln, err := toNumber(st, left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(st, right)
	if err != nil {
		return nil, err
	}
	li, lok := ln.(int64)
	ri, rok := rn.(int64)
	if lok && rok {
		if prod, ok := mulInt64Exact(li, ri); ok {
			return prod, nil
		}
		return float64(li) * float64(ri), nil
	}
	return asFloat(ln) * asFloat(rn), nil
}

func mulInt64Exact(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if a == -1 && b == math.MinInt64 {
		return 0, false
	}
	if b == -1 && a == math.MinInt64 {
		return 0, false
	}
	p := a * b
	if p/a != b {
		return 0, false
	}
	return p, true
}

func evalDiv(st *evalState, left, right any) (any, error) {
	ln, err := toNumber(st, left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(st, right)
	if err != nil {
		return nil, err
	}
	if isZeroNum(rn) {
		return nil, newRuntimeError(ErrDivisionByZero, "Division by zero.")
	}
	li, lok := ln.(int64)
	ri, rok := rn.(int64)
	if lok && rok {
		if li == math.MinInt64 && ri == -1 {
			return float64(li) / float64(ri), nil
		}
		if li%ri == 0 {
			return li / ri, nil
		}
		return float64(li) / float64(ri), nil
	}
	return asFloat(ln) / asFloat(rn), nil
}

func evalMod(st *evalState, left, right any) (any, error) {
	ln, err := toNumber(st, left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(st, right)
	if err != nil {
		return nil, err
	}
	if isZeroNum(rn) {
		return nil, newRuntimeError(ErrDivisionByZero, "Modulo by zero.")
	}
	li, err := toInt64(st, ln)
	if err != nil {
		return nil, err
	}
	ri, err := toInt64(st, rn)
	if err != nil {
		return nil, err
	}
	if ri == 0 {
		return nil, newRuntimeError(ErrDivisionByZero, "Modulo by zero.")
	}
	if li == math.MinInt64 && ri == -1 {
		return int64(0), nil
	}
	return li % ri, nil
}

func evalPow(st *evalState, left, right any) (any, error) {
	ln, err := toNumber(st, left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(st, right)
	if err != nil {
		return nil, err
	}
	li, lok := ln.(int64)
	ri, rok := rn.(int64)
	if lok && rok && ri >= 0 {
		if res, ok := powInt64Exact(li, ri); ok {
			return res, nil
		}
	}
	return math.Pow(asFloat(ln), asFloat(rn)), nil
}

func powInt64Exact(base, exp int64) (int64, bool) {
	if exp == 0 {
		return 1, true
	}
	if base == 0 {
		return 0, true
	}
	if base == 1 {
		return 1, true
	}
	if base == -1 {
		if exp%2 == 0 {
			return 1, true
		}
		return -1, true
	}
	result := int64(1)
	cur := base
	e := exp
	for e > 0 {
		if e&1 == 1 {
			var ok bool
			result, ok = mulInt64Exact(result, cur)
			if !ok {
				return 0, false
			}
		}
		e >>= 1
		if e > 0 {
			var ok bool
			cur, ok = mulInt64Exact(cur, cur)
			if !ok {
				return 0, false
			}
		}
	}
	return result, true
}

func isZeroNum(v any) bool {
	switch x := v.(type) {
	case int64:
		return x == 0
	case float64:
		return x == 0
	default:
		return false
	}
}

func evalBitwise(st *evalState, op string, left, right any) (any, error) {
	if op == "&" || op == "|" || op == "^" {
		ls, lok := left.(string)
		rs, rok := right.(string)
		if lok && rok {
			var outLen int
			if op == "|" {
				outLen = max(len(ls), len(rs))
			} else {
				outLen = min(len(ls), len(rs))
			}
			if outLen > st.limits.MaxStringLength {
				return nil, newRuntimeError(ErrLimitExceeded, "string length %d exceeds limit %d", outLen, st.limits.MaxStringLength)
			}
			if err := st.chargeMemory(outLen * 2); err != nil {
				return nil, err
			}
			if err := st.addSteps(1 + outLen/4096); err != nil {
				return nil, err
			}
			out := make([]byte, outLen)
			for i := 0; i < outLen; i++ {
				var lb, rb byte
				if i < len(ls) {
					lb = ls[i]
				}
				if i < len(rs) {
					rb = rs[i]
				}
				switch op {
				case "&":
					out[i] = lb & rb
				case "|":
					out[i] = lb | rb
				case "^":
					out[i] = lb ^ rb
				}
			}
			return string(out), nil
		}
	}

	li, err := toInt64(st, left)
	if err != nil {
		return nil, err
	}
	ri, err := toInt64(st, right)
	if err != nil {
		return nil, err
	}
	switch op {
	case "&":
		return li & ri, nil
	case "|":
		return li | ri, nil
	case "^":
		return li ^ ri, nil
	case "<<":
		if ri < 0 {
			return nil, newRuntimeError(ErrRuntime, "Bit shift by negative number.")
		}
		if ri >= 64 {
			return int64(0), nil
		}
		return li << uint(ri), nil
	case ">>":
		if ri < 0 {
			return nil, newRuntimeError(ErrRuntime, "Bit shift by negative number.")
		}
		if ri >= 64 {
			if li < 0 {
				return int64(-1), nil
			}
			return int64(0), nil
		}
		return li >> uint(ri), nil
	}
	return nil, newRuntimeError(ErrRuntime, "unsupported bitwise operator %q", op)
}

func evalConcat(st *evalState, left, right any) (any, error) {
	ls, err := toString(left)
	if err != nil {
		return nil, err
	}
	rs, err := toString(right)
	if err != nil {
		return nil, err
	}
	if len(ls) > st.limits.MaxStringLength || len(rs) > st.limits.MaxStringLength-len(ls) {
		return nil, newRuntimeError(ErrLimitExceeded, "concatenated string length exceeds limit of %d bytes", st.limits.MaxStringLength)
	}
	total := len(ls) + len(rs)
	if err := st.chargeMemory(total); err != nil {
		return nil, err
	}
	if err := st.addSteps(1 + total/4096); err != nil {
		return nil, err
	}
	return ls + rs, nil
}

// evalRange reproduces PHP's range($start, $end) with step=1 and strict
// element count and memory bounds.
func evalRange(st *evalState, left, right any) ([]any, error) {
	l := normalizeNumber(unwrapTypedNil(left))
	r := normalizeNumber(unwrapTypedNil(right))

	// Single-byte string character ranges (non-numeric strings).
	ls, lok := l.(string)
	rs, rok := r.(string)
	if lok && rok {
		_, lNum, err := parseNumericString(st, ls)
		if err != nil {
			return nil, err
		}
		_, rNum, err := parseNumericString(st, rs)
		if err != nil {
			return nil, err
		}
		if !lNum && !rNum {
			if len(ls) == 0 || len(rs) == 0 {
				return nil, newRuntimeError(ErrRuntime, "range() arguments must not be empty strings")
			}
			a := int(ls[0])
			b := int(rs[0])
			dir := 1
			count := b - a + 1
			if a > b {
				dir = -1
				count = a - b + 1
			}
			if count > st.limits.MaxRangeLength {
				return nil, newRuntimeError(ErrLimitExceeded, "range length %d exceeds limit %d", count, st.limits.MaxRangeLength)
			}
			if err := st.chargeMemory(count * 32); err != nil {
				return nil, err
			}
			out := make([]any, 0, count)
			for i := 0; i < count; i++ {
				if err := st.step(); err != nil {
					return nil, err
				}
				out = append(out, string([]byte{byte(a + i*dir)}))
			}
			return out, nil
		}
	}

	ln, err := toNumber(st, l)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(st, r)
	if err != nil {
		return nil, err
	}

	li, liOk := ln.(int64)
	ri, riOk := rn.(int64)
	if liOk && riOk {
		var span uint64
		dir := int64(1)
		if li <= ri {
			span = uint64(ri - li)
		} else {
			dir = -1
			span = uint64(li - ri)
		}
		if span >= uint64(st.limits.MaxRangeLength) {
			return nil, newRuntimeError(ErrLimitExceeded, "range length exceeds limit %d", st.limits.MaxRangeLength)
		}
		count := int(span) + 1
		if err := st.chargeMemory(count * 24); err != nil {
			return nil, err
		}
		out := make([]any, 0, count)
		for i := 0; i < count; i++ {
			if err := st.step(); err != nil {
				return nil, err
			}
			out = append(out, li+int64(i)*dir)
		}
		return out, nil
	}

	lf := asFloat(ln)
	rf := asFloat(rn)
	if math.IsNaN(lf) || math.IsNaN(rf) || math.IsInf(lf, 0) || math.IsInf(rf, 0) {
		return nil, newRuntimeError(ErrRuntime, "range() requires finite bounds")
	}
	diff := math.Abs(rf - lf)
	if diff >= float64(st.limits.MaxRangeLength) {
		return nil, newRuntimeError(ErrLimitExceeded, "range length exceeds limit %d", st.limits.MaxRangeLength)
	}
	count := int(math.Floor(diff)) + 1
	if count > st.limits.MaxRangeLength {
		return nil, newRuntimeError(ErrLimitExceeded, "range length %d exceeds limit %d", count, st.limits.MaxRangeLength)
	}
	if err := st.chargeMemory(count * 24); err != nil {
		return nil, err
	}
	dir := 1.0
	if lf > rf {
		dir = -1.0
	}
	out := make([]any, 0, count)
	for i := 0; i < count; i++ {
		if err := st.step(); err != nil {
			return nil, err
		}
		out = append(out, lf+float64(i)*dir)
	}
	return out, nil
}

// phpStrictEqual implements PHP's === operator with bounded recursion depth.
func phpStrictEqual(st *evalState, a, b any) (bool, error) {
	return phpStrictEqualDepth(st, a, b, 0)
}

func phpStrictEqualDepth(st *evalState, a, b any, depth int) (bool, error) {
	if depth > maxValueComparisonDepth {
		return false, newRuntimeError(ErrLimitExceeded, "value comparison depth exceeds limit %d", maxValueComparisonDepth)
	}
	if err := st.step(); err != nil {
		return false, err
	}
	a = normalizeNumber(unwrapTypedNil(a))
	b = normalizeNumber(unwrapTypedNil(b))
	if a == nil || b == nil {
		return a == nil && b == nil, nil
	}
	switch x := a.(type) {
	case bool:
		y, ok := b.(bool)
		return ok && x == y, nil
	case int64:
		y, ok := b.(int64)
		return ok && x == y, nil
	case float64:
		y, ok := b.(float64)
		return ok && x == y, nil
	case string:
		y, ok := b.(string)
		if !ok {
			return false, nil
		}
		if err := st.addSteps(min(len(x), len(y)) / 4096); err != nil {
			return false, err
		}
		return x == y, nil
	case EnumCase:
		y, ok := b.(EnumCase)
		return ok && enumCasesEqual(x, y), nil
	}

	if isArrayLikeValue(a) && isArrayLikeValue(b) {
		return arraysEqualDepth(st, a, b, true, depth+1)
	}
	if ox, ok := a.(*Object); ok {
		oy, ok2 := b.(*Object)
		return ok2 && ox == oy, nil
	}
	return false, nil
}

// phpLooseEqual implements PHP 8.x's == operator with bounded recursion depth.
func phpLooseEqual(st *evalState, a, b any) (bool, error) {
	return phpLooseEqualDepth(st, a, b, 0)
}

func phpLooseEqualDepth(st *evalState, a, b any, depth int) (bool, error) {
	if depth > maxValueComparisonDepth {
		return false, newRuntimeError(ErrLimitExceeded, "value comparison depth exceeds limit %d", maxValueComparisonDepth)
	}
	if err := st.step(); err != nil {
		return false, err
	}
	a = normalizeNumber(unwrapTypedNil(a))
	b = normalizeNumber(unwrapTypedNil(b))

	if a == nil && b == nil {
		return true, nil
	}

	if ab, ok := a.(bool); ok {
		return ab == toBool(b), nil
	}
	if bb, ok := b.(bool); ok {
		return toBool(a) == bb, nil
	}

	if a == nil {
		return isNullEquivalent(b), nil
	}
	if b == nil {
		return isNullEquivalent(a), nil
	}

	if as, aok := a.(string); aok {
		if bs, bok := b.(string); bok {
			an, anOk, err := parseNumericString(st, as)
			if err != nil {
				return false, err
			}
			if anOk {
				bn, bnOk, err := parseNumericString(st, bs)
				if err != nil {
					return false, err
				}
				if bnOk {
					return numbersEqual(an, bn), nil
				}
			}
			if err := st.addSteps(min(len(as), len(bs)) / 4096); err != nil {
				return false, err
			}
			return as == bs, nil
		}
	}

	if isNumericValue(a) && isNumericValue(b) {
		return numbersEqual(a, b), nil
	}
	if isNumericValue(a) {
		if bs, ok := b.(string); ok {
			bn, ok, err := parseNumericString(st, bs)
			if err != nil {
				return false, err
			}
			if ok {
				return numbersEqual(a, bn), nil
			}
			return false, nil
		}
	}
	if isNumericValue(b) {
		if as, ok := a.(string); ok {
			an, ok, err := parseNumericString(st, as)
			if err != nil {
				return false, err
			}
			if ok {
				return numbersEqual(an, b), nil
			}
			return false, nil
		}
	}

	if isArrayLikeValue(a) && isArrayLikeValue(b) {
		return arraysEqualDepth(st, a, b, false, depth+1)
	}

	if ax, ok := a.(EnumCase); ok {
		bx, ok2 := b.(EnumCase)
		return ok2 && enumCasesEqual(ax, bx), nil
	}
	if ox, ok := a.(*Object); ok {
		oy, ok2 := b.(*Object)
		return ok2 && ox == oy, nil
	}

	return false, nil
}

func isNullEquivalent(v any) bool {
	v = unwrapTypedNil(v)
	switch x := normalizeNumber(v).(type) {
	case nil:
		return true
	case bool:
		return !x
	case int64:
		return x == 0
	case float64:
		return x == 0
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	case []int:
		return len(x) == 0
	case []int64:
		return len(x) == 0
	case []float64:
		return len(x) == 0
	case []bool:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	case map[int]any:
		return len(x) == 0
	case map[int64]any:
		return len(x) == 0
	case map[any]any:
		return len(x) == 0
	case *OrderedMap:
		return x.Len() == 0
	default:
		return false
	}
}

func isNumericValue(v any) bool {
	switch v.(type) {
	case int64, float64:
		return true
	default:
		return false
	}
}

func numbersEqual(a, b any) bool {
	ai, aok := a.(int64)
	bi, bok := b.(int64)
	if aok && bok {
		return ai == bi
	}
	return asFloat(a) == asFloat(b)
}

func compareNumbers(a, b any) int {
	ai, aok := a.(int64)
	bi, bok := b.(int64)
	if aok && bok {
		switch {
		case ai < bi:
			return -1
		case ai > bi:
			return 1
		default:
			return 0
		}
	}
	af := asFloat(a)
	bf := asFloat(b)
	switch {
	case af < bf:
		return -1
	case af > bf:
		return 1
	default:
		return 0
	}
}

// phpCompare implements PHP 8.x relational comparison (<, <=, >, >=) with
// bounded recursion depth and deterministic collection ordering.
func phpCompare(st *evalState, a, b any) (int, bool, error) {
	return phpCompareDepth(st, a, b, 0)
}

func phpCompareDepth(st *evalState, a, b any, depth int) (int, bool, error) {
	if depth > maxValueComparisonDepth {
		return 0, false, newRuntimeError(ErrLimitExceeded, "value comparison depth exceeds limit %d", maxValueComparisonDepth)
	}
	if err := st.step(); err != nil {
		return 0, false, err
	}
	a = normalizeNumber(unwrapTypedNil(a))
	b = normalizeNumber(unwrapTypedNil(b))

	if af, ok := a.(float64); ok && math.IsNaN(af) {
		return 0, false, nil
	}
	if bf, ok := b.(float64); ok && math.IsNaN(bf) {
		return 0, false, nil
	}

	if a == nil && b == nil {
		return 0, true, nil
	}
	if ab, ok := a.(bool); ok {
		return compareBools(ab, toBool(b)), true, nil
	}
	if bb, ok := b.(bool); ok {
		return compareBools(toBool(a), bb), true, nil
	}
	if a == nil {
		return compareBools(false, toBool(b)), true, nil
	}
	if b == nil {
		return compareBools(toBool(a), false), true, nil
	}

	if isNumericValue(a) && isNumericValue(b) {
		return compareNumbers(a, b), true, nil
	}

	if as, aok := a.(string); aok {
		if bs, bok := b.(string); bok {
			an, anOk, err := parseNumericString(st, as)
			if err != nil {
				return 0, false, err
			}
			if anOk {
				bn, bnOk, err := parseNumericString(st, bs)
				if err != nil {
					return 0, false, err
				}
				if bnOk {
					return compareNumbers(an, bn), true, nil
				}
			}
			if err := st.addSteps(min(len(as), len(bs)) / 4096); err != nil {
				return 0, false, err
			}
			return strings.Compare(as, bs), true, nil
		}
	}

	if isNumericValue(a) {
		if bs, ok := b.(string); ok {
			bn, ok, err := parseNumericString(st, bs)
			if err != nil {
				return 0, false, err
			}
			if ok {
				return compareNumbers(a, bn), true, nil
			}
			as, _ := toString(a)
			return strings.Compare(as, bs), true, nil
		}
	}
	if isNumericValue(b) {
		if as, ok := a.(string); ok {
			an, ok, err := parseNumericString(st, as)
			if err != nil {
				return 0, false, err
			}
			if ok {
				return compareNumbers(an, b), true, nil
			}
			bs, _ := toString(b)
			return strings.Compare(as, bs), true, nil
		}
	}

	if isArrayLikeValue(a) && isArrayLikeValue(b) {
		return compareArraysDepth(st, a, b, depth+1)
	}

	return 0, false, nil
}

func compareBools(a, b bool) int {
	if a == b {
		return 0
	}
	if !a && b {
		return -1
	}
	return 1
}

// normalizePHPArrayKey normalizes a key according to PHP array key rules:
// canonical decimal int strings ("0", "-5") -> int64, float -> int64, bool -> int64(0|1), nil -> "".
func normalizePHPArrayKey(k any) (any, error) {
	k = unwrapTypedNil(k)
	if k == nil {
		return "", nil
	}
	switch x := normalizeNumber(k).(type) {
	case int64:
		return x, nil
	case float64:
		return floatToInt64(x), nil
	case bool:
		if x {
			return int64(1), nil
		}
		return int64(0), nil
	case string:
		if iv, ok := parseCanonicalPHPIntKey(x); ok {
			return iv, nil
		}
		return x, nil
	default:
		return nil, newRuntimeError(ErrType, "illegal array key type %T", k)
	}
}

// parseCanonicalPHPIntKey parses canonical decimal integer strings that PHP
// converts to integer array keys ("0", "42", "-7"), rejecting "+1", "01", " 1".
func parseCanonicalPHPIntKey(s string) (int64, bool) {
	if s == "" || len(s) > 20 {
		return 0, false
	}
	if s == "0" {
		return 0, true
	}
	start := 0
	if s[0] == '-' {
		start = 1
		if len(s) == 1 {
			return 0, false
		}
	}
	if s[start] == '0' {
		return 0, false
	}
	for i := start; i < len(s); i++ {
		if !isDigit(s[i]) {
			return 0, false
		}
	}
	iv, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return iv, true
}

// arrayLen returns the element count of any built-in slice, map, or *OrderedMap.
func arrayLen(v any) (int, bool) {
	switch x := unwrapTypedNil(v).(type) {
	case []any:
		return len(x), true
	case []string:
		return len(x), true
	case []int:
		return len(x), true
	case []int64:
		return len(x), true
	case []float64:
		return len(x), true
	case []bool:
		return len(x), true
	case map[string]any:
		return len(x), true
	case map[int]any:
		return len(x), true
	case map[int64]any:
		return len(x), true
	case map[any]any:
		return len(x), true
	case *OrderedMap:
		return x.Len(), true
	default:
		return 0, false
	}
}

// sliceElementAccess returns length and direct index accessor when v is a list slice.
func sliceElementAccess(v any) (int, func(int) any, bool) {
	switch x := unwrapTypedNil(v).(type) {
	case []any:
		return len(x), func(i int) any { return x[i] }, true
	case []string:
		return len(x), func(i int) any { return x[i] }, true
	case []int:
		return len(x), func(i int) any { return int64(x[i]) }, true
	case []int64:
		return len(x), func(i int) any { return x[i] }, true
	case []float64:
		return len(x), func(i int) any { return x[i] }, true
	case []bool:
		return len(x), func(i int) any { return x[i] }, true
	default:
		return 0, nil, false
	}
}

// iterateArrayEntries iterates all (normalizedKey, value) entries of any
// built-in array/map/*OrderedMap in deterministic order, charging st.step()
// per element and avoiding uncharged full copies for slices and *OrderedMap.
// For unordered Go maps, keys are sorted deterministically after checking the
// step and memory budget.
func iterateArrayEntries(st *evalState, v any, fn func(key, val any) (stop bool, err error)) (bool, error) {
	if n, get, ok := sliceElementAccess(v); ok {
		for i := 0; i < n; i++ {
			if err := st.step(); err != nil {
				return true, err
			}
			stop, err := fn(int64(i), get(i))
			if err != nil || stop {
				return true, err
			}
		}
		return true, nil
	}

	switch x := unwrapTypedNil(v).(type) {
	case *OrderedMap:
		for _, ent := range x.entries {
			if err := st.step(); err != nil {
				return true, err
			}
			stop, err := fn(ent.Key, ent.Value)
			if err != nil || stop {
				return true, err
			}
		}
		return true, nil

	case map[string]any:
		if err := st.addSteps(len(x)); err != nil {
			return true, err
		}
		// Charge for both the sorted keys slice and the duplicate-key map.
		if err := st.chargeMemory(len(x) * 80); err != nil {
			return true, err
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			if err := st.addSteps(len(k) / 64); err != nil {
				return true, err
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		seen := make(map[any]struct{}, len(x))
		for _, k := range keys {
			nk, err := normalizePHPArrayKey(k)
			if err != nil {
				return true, err
			}
			if _, dup := seen[nk]; dup {
				return true, newRuntimeError(ErrRuntime, "ambiguous normalized map keys")
			}
			seen[nk] = struct{}{}
			stop, err := fn(nk, x[k])
			if err != nil || stop {
				return true, err
			}
		}
		return true, nil

	case map[int]any:
		if err := st.addSteps(len(x)); err != nil {
			return true, err
		}
		if err := st.chargeMemory(len(x) * 8); err != nil {
			return true, err
		}
		keys := make([]int, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		for _, k := range keys {
			stop, err := fn(int64(k), x[k])
			if err != nil || stop {
				return true, err
			}
		}
		return true, nil

	case map[int64]any:
		if err := st.addSteps(len(x)); err != nil {
			return true, err
		}
		if err := st.chargeMemory(len(x) * 8); err != nil {
			return true, err
		}
		keys := make([]int64, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		for _, k := range keys {
			stop, err := fn(k, x[k])
			if err != nil || stop {
				return true, err
			}
		}
		return true, nil

	case map[any]any:
		if err := st.addSteps(len(x)); err != nil {
			return true, err
		}
		// Charge for both the entries slice and the duplicate-key map.
		if err := st.chargeMemory(len(x) * 96); err != nil {
			return true, err
		}
		entries := make([]MapEntry, 0, len(x))
		seen := make(map[any]struct{}, len(x))
		for k, val := range x {
			if ks, ok := k.(string); ok {
				if err := st.addSteps(len(ks) / 64); err != nil {
					return true, err
				}
			}
			nk, err := normalizePHPArrayKey(k)
			if err != nil {
				return true, err
			}
			if _, dup := seen[nk]; dup {
				return true, newRuntimeError(ErrRuntime, "ambiguous normalized map keys")
			}
			seen[nk] = struct{}{}
			entries = append(entries, MapEntry{Key: nk, Value: val})
		}
		sort.Slice(entries, func(i, j int) bool {
			return compareNormalizedKeys(entries[i].Key, entries[j].Key) < 0
		})
		for _, ent := range entries {
			stop, err := fn(ent.Key, ent.Value)
			if err != nil || stop {
				return true, err
			}
		}
		return true, nil

	default:
		return false, nil
	}
}

func compareNormalizedKeys(a, b any) int {
	ai, aInt := a.(int64)
	bi, bInt := b.(int64)
	if aInt && bInt {
		if ai < bi {
			return -1
		}
		if ai > bi {
			return 1
		}
		return 0
	}
	if aInt != bInt {
		if aInt {
			return -1
		}
		return 1
	}
	as, _ := a.(string)
	bs, _ := b.(string)
	return strings.Compare(as, bs)
}

func arraysEqualDepth(st *evalState, a, b any, strict bool, depth int) (bool, error) {
	la, ok1 := arrayLen(a)
	lb, ok2 := arrayLen(b)
	if !ok1 || !ok2 {
		return false, nil
	}
	if la != lb {
		return false, nil
	}
	if la == 0 {
		return true, nil
	}

	// Fast direct path for two list slices (zero map allocation).
	if na, getA, isSliceA := sliceElementAccess(a); isSliceA {
		if _, getB, isSliceB := sliceElementAccess(b); isSliceB {
			for i := 0; i < na; i++ {
				var eq bool
				var err error
				if strict {
					eq, err = phpStrictEqualDepth(st, getA(i), getB(i), depth)
				} else {
					eq, err = phpLooseEqualDepth(st, getA(i), getB(i), depth)
				}
				if err != nil || !eq {
					return false, err
				}
			}
			return true, nil
		}
	}

	// Fast path for two *OrderedMap values (zero temporary allocation).
	omA, isOMA := unwrapTypedNil(a).(*OrderedMap)
	omB, isOMB := unwrapTypedNil(b).(*OrderedMap)
	if isOMA && isOMB {
		if strict {
			for i := range omA.entries {
				if err := st.step(); err != nil {
					return false, err
				}
				if omA.entries[i].Key != omB.entries[i].Key {
					return false, nil
				}
				eq, err := phpStrictEqualDepth(st, omA.entries[i].Value, omB.entries[i].Value, depth)
				if err != nil || !eq {
					return false, err
				}
			}
			return true, nil
		}
		for _, ent := range omA.entries {
			if err := st.step(); err != nil {
				return false, err
			}
			idx, ok := omB.index[ent.Key]
			if !ok {
				return false, nil
			}
			eq, err := phpLooseEqualDepth(st, ent.Value, omB.entries[idx].Value, depth)
			if err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	}

	// Symmetric canonical comparison for mixed slices / *OrderedMap / native Go
	// maps. Both operands go through iterateArrayEntries so duplicate normalized
	// keys, supported key types (e.g. int32/bool in map[any]any), step/memory
	// budgets, and strict ordering apply identically regardless of operand order.
	collectEntries := func(v any, n int) ([]MapEntry, error) {
		if err := st.chargeMemory(n * 32); err != nil {
			return nil, err
		}
		out := make([]MapEntry, 0, n)
		_, err := iterateArrayEntries(st, v, func(k, val any) (bool, error) {
			out = append(out, MapEntry{Key: k, Value: val})
			return false, nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}

	entriesA, err := collectEntries(a, la)
	if err != nil {
		return false, err
	}
	entriesB, err := collectEntries(b, lb)
	if err != nil {
		return false, err
	}

	if strict {
		for i := range entriesA {
			if entriesA[i].Key != entriesB[i].Key {
				return false, nil
			}
			eq, err := phpStrictEqualDepth(st, entriesA[i].Value, entriesB[i].Value, depth)
			if err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	}

	if err := st.chargeMemory(len(entriesB) * 64); err != nil {
		return false, err
	}
	mapB := make(map[any]any, len(entriesB))
	for _, ent := range entriesB {
		mapB[ent.Key] = ent.Value
	}
	for _, ent := range entriesA {
		vb, exists := mapB[ent.Key]
		if !exists {
			return false, nil
		}
		eq, err := phpLooseEqualDepth(st, ent.Value, vb, depth)
		if err != nil || !eq {
			return false, err
		}
	}
	return true, nil
}

func compareArraysDepth(st *evalState, a, b any, depth int) (int, bool, error) {
	la, ok1 := arrayLen(a)
	lb, ok2 := arrayLen(b)
	if !ok1 || !ok2 {
		return 0, false, nil
	}
	if la < lb {
		return -1, true, nil
	}
	if la > lb {
		return 1, true, nil
	}
	if la == 0 {
		return 0, true, nil
	}

	// Fast direct index path for two slices.
	if na, getA, isSliceA := sliceElementAccess(a); isSliceA {
		if _, getB, isSliceB := sliceElementAccess(b); isSliceB {
			for i := 0; i < na; i++ {
				c, valid, err := phpCompareDepth(st, getA(i), getB(i), depth)
				if err != nil || !valid {
					return 0, false, err
				}
				if c != 0 {
					return c, true, nil
				}
			}
			return 0, true, nil
		}
	}

	// Fast path for two *OrderedMap values.
	omA, isOMA := unwrapTypedNil(a).(*OrderedMap)
	omB, isOMB := unwrapTypedNil(b).(*OrderedMap)
	if isOMA && isOMB {
		for _, ent := range omA.entries {
			if err := st.step(); err != nil {
				return 0, false, err
			}
			idx, ok := omB.index[ent.Key]
			if !ok {
				return 0, false, nil
			}
			c, valid, err := phpCompareDepth(st, ent.Value, omB.entries[idx].Value, depth)
			if err != nil || !valid {
				return 0, false, err
			}
			if c != 0 {
				return c, true, nil
			}
		}
		return 0, true, nil
	}

	// Canonicalize b via iterateArrayEntries so duplicate normalized keys and
	// all normalized key types (e.g. int32/bool in map[any]any) are checked.
	if err := st.chargeMemory(lb * 64); err != nil {
		return 0, false, err
	}
	mapB := make(map[any]any, lb)
	_, err := iterateArrayEntries(st, b, func(k, vb any) (bool, error) {
		mapB[k] = vb
		return false, nil
	})
	if err != nil {
		return 0, false, err
	}

	// Deterministic entry-order comparison.
	cmpResult := 0
	validResult := true
	_, err = iterateArrayEntries(st, a, func(k, va any) (bool, error) {
		vb, exists := mapB[k]
		if !exists {
			validResult = false
			return true, nil
		}
		c, valid, err := phpCompareDepth(st, va, vb, depth)
		if err != nil {
			return true, err
		}
		if !valid {
			validResult = false
			return true, nil
		}
		if c != 0 {
			cmpResult = c
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return 0, false, err
	}
	return cmpResult, validResult, nil
}

func evalArrayUnion(st *evalState, left, right any) (any, error) {
	la, ok1 := arrayLen(left)
	lb, ok2 := arrayLen(right)
	if !ok1 || !ok2 {
		return nil, newRuntimeError(ErrType, "array union requires array operands")
	}
	if la > st.limits.MaxMemoryBytes/64 || lb > st.limits.MaxMemoryBytes/64-la {
		return nil, newRuntimeError(ErrLimitExceeded, "array union exceeds maximum memory budget")
	}
	total := la + lb
	if err := st.chargeMemory(total * 64); err != nil {
		return nil, err
	}

	om := NewOrderedMap(total)
	if _, err := iterateArrayEntries(st, left, func(k, v any) (bool, error) {
		om.Set(k, v)
		return false, nil
	}); err != nil {
		return nil, err
	}
	if _, err := iterateArrayEntries(st, right, func(k, v any) (bool, error) {
		if _, exists := om.index[k]; !exists {
			om.Set(k, v)
		}
		return false, nil
	}); err != nil {
		return nil, err
	}
	return finalizeOrderedMap(om), nil
}

// finalizeOrderedMap returns []any when om is empty or has sequential integer
// keys 0..n-1 in order; otherwise returns om directly without allocating a
// second map container.
func finalizeOrderedMap(om *OrderedMap) any {
	if om == nil || len(om.entries) == 0 {
		return []any{}
	}
	isList := true
	for i, ent := range om.entries {
		ik, ok := ent.Key.(int64)
		if !ok || ik != int64(i) {
			isList = false
			break
		}
	}
	if isList {
		list := make([]any, len(om.entries))
		for i, ent := range om.entries {
			list[i] = ent.Value
		}
		return list
	}
	return om
}

// evalInArray implements strict in_array($needle, $haystack, true) by iterating
// the native container directly without copying it into a temporary slice.
func evalInArray(st *evalState, needle, haystack any) (bool, error) {
	if n, get, ok := sliceElementAccess(haystack); ok {
		for i := 0; i < n; i++ {
			eq, err := phpStrictEqual(st, needle, get(i))
			if err != nil {
				return false, err
			}
			if eq {
				return true, nil
			}
		}
		return false, nil
	}

	switch x := unwrapTypedNil(haystack).(type) {
	case *OrderedMap:
		for _, ent := range x.entries {
			eq, err := phpStrictEqual(st, needle, ent.Value)
			if err != nil {
				return false, err
			}
			if eq {
				return true, nil
			}
		}
		return false, nil
	case map[string]any:
		for _, elem := range x {
			eq, err := phpStrictEqual(st, needle, elem)
			if err != nil {
				return false, err
			}
			if eq {
				return true, nil
			}
		}
		return false, nil
	case map[int]any:
		for _, elem := range x {
			eq, err := phpStrictEqual(st, needle, elem)
			if err != nil {
				return false, err
			}
			if eq {
				return true, nil
			}
		}
		return false, nil
	case map[int64]any:
		for _, elem := range x {
			eq, err := phpStrictEqual(st, needle, elem)
			if err != nil {
				return false, err
			}
			if eq {
				return true, nil
			}
		}
		return false, nil
	case map[any]any:
		for _, elem := range x {
			eq, err := phpStrictEqual(st, needle, elem)
			if err != nil {
				return false, err
			}
			if eq {
				return true, nil
			}
		}
		return false, nil
	default:
		return false, newRuntimeError(ErrType, "in operator expects an array on the right-hand side, got %T", haystack)
	}
}
