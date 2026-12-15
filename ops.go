// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"math"
	"strconv"
	"strings"
)

// toBool converts a value to bool using PHP truthiness rules.
func toBool(v any) bool {
	if v == nil {
		return false
	}
	switch x := normalizeNumber(v).(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		return x != 0 && !math.IsNaN(x)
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
	case Countable:
		return x.Count() > 0
	default:
		// Non-nil objects are truthy in PHP.
		return true
	}
}

// toString converts a scalar value to string using PHP string coercion rules.
func toString(v any) (string, error) {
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

// parseNumericString parses a PHP numeric string (trimmed whitespace, optional
// sign, decimal/float/scientific). Returns (int64|float64, true) if numeric.
func parseNumericString(s string) (any, bool) {
	trimmed := strings.Trim(s, " \t\n\r\v\f")
	if trimmed == "" {
		return nil, false
	}
	// Reject Go-specific underscores, hex/inf/nan that PHP doesn't treat as numeric strings.
	if strings.ContainsRune(trimmed, '_') {
		return nil, false
	}
	if strings.EqualFold(trimmed, "inf") || strings.EqualFold(trimmed, "+inf") ||
		strings.EqualFold(trimmed, "-inf") || strings.EqualFold(trimmed, "nan") ||
		strings.EqualFold(trimmed, "+nan") || strings.EqualFold(trimmed, "-nan") ||
		strings.EqualFold(trimmed, "infinity") {
		return nil, false
	}
	// Must contain at least one digit.
	hasDigit := false
	for i := 0; i < len(trimmed); i++ {
		if isDigit(trimmed[i]) {
			hasDigit = true
			break
		}
	}
	if !hasDigit {
		return nil, false
	}
	isFloat := strings.ContainsAny(trimmed, ".eE")
	if !isFloat {
		if iv, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return iv, true
		}
	}
	fv, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			return fv, true
		}
		return nil, false
	}
	return fv, true
}

// toNumber converts a value to int64 or float64 for PHP arithmetic operators.
func toNumber(v any) (any, error) {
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
		if n, ok := parseNumericString(x); ok {
			return n, nil
		}
		return nil, newRuntimeError(ErrType, "unsupported operand type: non-numeric string %q", x)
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

// toInt64 converts a value to int64 for bitwise operators and modulo.
func toInt64(v any) (int64, error) {
	num, err := toNumber(v)
	if err != nil {
		return 0, err
	}
	switch x := num.(type) {
	case int64:
		return x, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, nil
		}
		return int64(x), nil
	default:
		return 0, newRuntimeError(ErrType, "cannot convert %T to integer", v)
	}
}

func evalUnary(st *evalState, op string, val any) (any, error) {
	switch op {
	case "!", "not":
		return !toBool(val), nil
	case "+":
		return toNumber(val)
	case "-":
		num, err := toNumber(val)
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
			if err := st.chargeMemory(len(s)); err != nil {
				return nil, err
			}
			out := make([]byte, len(s))
			for i := 0; i < len(s); i++ {
				out[i] = ^s[i]
			}
			return string(out), nil
		}
		iv, err := toInt64(val)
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
	ln, err := toNumber(left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(right)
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

func evalSub(left, right any) (any, error) {
	ln, err := toNumber(left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(right)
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

func evalMul(left, right any) (any, error) {
	ln, err := toNumber(left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(right)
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

func evalDiv(left, right any) (any, error) {
	ln, err := toNumber(left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(right)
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

func evalMod(left, right any) (any, error) {
	ln, err := toNumber(left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(right)
	if err != nil {
		return nil, err
	}
	if isZeroNum(rn) {
		return nil, newRuntimeError(ErrDivisionByZero, "Modulo by zero.")
	}
	li, err := toInt64(ln)
	if err != nil {
		return nil, err
	}
	ri, err := toInt64(rn)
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

func evalPow(left, right any) (any, error) {
	ln, err := toNumber(left)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(right)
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
			if err := st.chargeMemory(outLen); err != nil {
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

	li, err := toInt64(left)
	if err != nil {
		return nil, err
	}
	ri, err := toInt64(right)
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
	return ls + rs, nil
}

// evalRange reproduces PHP's range($start, $end) with step=1 and strict
// element count and memory bounds.
func evalRange(st *evalState, left, right any) ([]any, error) {
	l := normalizeNumber(left)
	r := normalizeNumber(right)

	// Single-byte string character ranges (non-numeric strings).
	ls, lok := l.(string)
	rs, rok := r.(string)
	if lok && rok {
		_, lNum := parseNumericString(ls)
		_, rNum := parseNumericString(rs)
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

	ln, err := toNumber(l)
	if err != nil {
		return nil, err
	}
	rn, err := toNumber(r)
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

// phpStrictEqual implements PHP's === operator.
func phpStrictEqual(st *evalState, a, b any) (bool, error) {
	if err := st.step(); err != nil {
		return false, err
	}
	a = normalizeNumber(a)
	b = normalizeNumber(b)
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
		return ok && x == y, nil
	case EnumCase:
		y, ok := b.(EnumCase)
		return ok && x == y, nil
	}

	if isArrayLikeValue(a) && isArrayLikeValue(b) {
		return arraysEqual(st, a, b, true)
	}
	// Objects: reference equality for *Object.
	if ox, ok := a.(*Object); ok {
		oy, ok2 := b.(*Object)
		return ok2 && ox == oy, nil
	}
	return false, nil
}

// phpLooseEqual implements PHP 8.x's == operator.
func phpLooseEqual(st *evalState, a, b any) (bool, error) {
	if err := st.step(); err != nil {
		return false, err
	}
	a = normalizeNumber(a)
	b = normalizeNumber(b)

	// Identical scalars fast path.
	if a == nil && b == nil {
		return true, nil
	}

	// Bool on either side compares as bool.
	if ab, ok := a.(bool); ok {
		return ab == toBool(b), nil
	}
	if bb, ok := b.(bool); ok {
		return toBool(a) == bb, nil
	}

	// Null on one side: null == "" / 0 / 0.0 / [] is true.
	if a == nil {
		return isNullEquivalent(b), nil
	}
	if b == nil {
		return isNullEquivalent(a), nil
	}

	// Both strings: PHP 8 compares numerically if BOTH are numeric strings, else bytewise.
	if as, aok := a.(string); aok {
		if bs, bok := b.(string); bok {
			if an, anOk := parseNumericString(as); anOk {
				if bn, bnOk := parseNumericString(bs); bnOk {
					return numbersEqual(an, bn), nil
				}
			}
			return as == bs, nil
		}
	}

	// Number vs number or number vs string (PHP 8: 0 == "foo" is FALSE, 0 == "0" is TRUE).
	if isNumericValue(a) && isNumericValue(b) {
		return numbersEqual(a, b), nil
	}
	if isNumericValue(a) {
		if bs, ok := b.(string); ok {
			if bn, ok := parseNumericString(bs); ok {
				return numbersEqual(a, bn), nil
			}
			return false, nil
		}
	}
	if isNumericValue(b) {
		if as, ok := a.(string); ok {
			if an, ok := parseNumericString(as); ok {
				return numbersEqual(an, b), nil
			}
			return false, nil
		}
	}

	// Arrays.
	if isArrayLikeValue(a) && isArrayLikeValue(b) {
		return arraysEqual(st, a, b, false)
	}

	// EnumCase.
	if ax, ok := a.(EnumCase); ok {
		bx, ok2 := b.(EnumCase)
		return ok2 && ax == bx, nil
	}
	if ox, ok := a.(*Object); ok {
		oy, ok2 := b.(*Object)
		return ok2 && ox == oy, nil
	}

	return false, nil
}

func isNullEquivalent(v any) bool {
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

// phpCompare implements PHP 8.x relational comparison (<, <=, >, >=).
// Returns (-1, 0, 1) and ok=false when NaN makes ordered comparison false.
func phpCompare(st *evalState, a, b any) (int, bool, error) {
	if err := st.step(); err != nil {
		return 0, false, err
	}
	a = normalizeNumber(a)
	b = normalizeNumber(b)

	// NaN is never <, <=, >, >= anything.
	if af, ok := a.(float64); ok && math.IsNaN(af) {
		return 0, false, nil
	}
	if bf, ok := b.(float64); ok && math.IsNaN(bf) {
		return 0, false, nil
	}

	// Bool or null comparison: convert both to bool (PHP rule when either is bool/null,
	// except null vs string/number where null acts like "" or 0).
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

	// Both numbers.
	if isNumericValue(a) && isNumericValue(b) {
		return compareNumbers(a, b), true, nil
	}

	// Both strings: numeric comparison if both are numeric strings, else bytewise.
	if as, aok := a.(string); aok {
		if bs, bok := b.(string); bok {
			if an, anOk := parseNumericString(as); anOk {
				if bn, bnOk := parseNumericString(bs); bnOk {
					return compareNumbers(an, bn), true, nil
				}
			}
			return strings.Compare(as, bs), true, nil
		}
	}

	// Number vs string (PHP 8: numeric string compares numerically; non-numeric string compares as string > number).
	if isNumericValue(a) {
		if bs, ok := b.(string); ok {
			if bn, ok := parseNumericString(bs); ok {
				return compareNumbers(a, bn), true, nil
			}
			as, _ := toString(a)
			return strings.Compare(as, bs), true, nil
		}
	}
	if isNumericValue(b) {
		if as, ok := a.(string); ok {
			if an, ok := parseNumericString(as); ok {
				return compareNumbers(an, b), true, nil
			}
			bs, _ := toString(b)
			return strings.Compare(as, bs), true, nil
		}
	}

	// Arrays: compare by length first, then elements.
	if isArrayLikeValue(a) && isArrayLikeValue(b) {
		la, ok1 := arrayToMap(a)
		lb, ok2 := arrayToMap(b)
		if ok1 && ok2 {
			if len(la) < len(lb) {
				return -1, true, nil
			}
			if len(la) > len(lb) {
				return 1, true, nil
			}
			for k, va := range la {
				vb, exists := lb[k]
				if !exists {
					return 0, false, nil
				}
				c, valid, err := phpCompare(st, va, vb)
				if err != nil {
					return 0, false, err
				}
				if !valid {
					return 0, false, nil
				}
				if c != 0 {
					return c, true, nil
				}
			}
			return 0, true, nil
		}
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

// arrayKey normalizes a key according to PHP array key rules:
// canonical decimal int strings ("0", "-5") -> int64, float -> int64, bool -> int64(0|1), nil -> "".
func normalizePHPArrayKey(k any) (any, error) {
	if k == nil {
		return "", nil
	}
	switch x := normalizeNumber(k).(type) {
	case int64:
		return x, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return int64(0), nil
		}
		return int64(x), nil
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
	if s == "" {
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

// arrayValues extracts values from an array-like container for `in`/`not in`.
func arrayValues(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out, true
	case []int:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = int64(e)
		}
		return out, true
	case []int64:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out, true
	case []float64:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out, true
	case []bool:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out, true
	case map[string]any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, e)
		}
		return out, true
	case map[int]any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, e)
		}
		return out, true
	case map[int64]any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, e)
		}
		return out, true
	case map[any]any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, e)
		}
		return out, true
	default:
		return nil, false
	}
}

func arrayToMap(v any) (map[any]any, bool) {
	switch x := v.(type) {
	case []any:
		m := make(map[any]any, len(x))
		for i, e := range x {
			m[int64(i)] = e
		}
		return m, true
	case []string:
		m := make(map[any]any, len(x))
		for i, e := range x {
			m[int64(i)] = e
		}
		return m, true
	case []int:
		m := make(map[any]any, len(x))
		for i, e := range x {
			m[int64(i)] = int64(e)
		}
		return m, true
	case []int64:
		m := make(map[any]any, len(x))
		for i, e := range x {
			m[int64(i)] = e
		}
		return m, true
	case []float64:
		m := make(map[any]any, len(x))
		for i, e := range x {
			m[int64(i)] = e
		}
		return m, true
	case []bool:
		m := make(map[any]any, len(x))
		for i, e := range x {
			m[int64(i)] = e
		}
		return m, true
	case map[string]any:
		m := make(map[any]any, len(x))
		for k, e := range x {
			nk, err := normalizePHPArrayKey(k)
			if err != nil {
				m[k] = e
			} else {
				m[nk] = e
			}
		}
		return m, true
	case map[int]any:
		m := make(map[any]any, len(x))
		for k, e := range x {
			m[int64(k)] = e
		}
		return m, true
	case map[int64]any:
		m := make(map[any]any, len(x))
		for k, e := range x {
			m[k] = e
		}
		return m, true
	case map[any]any:
		m := make(map[any]any, len(x))
		for k, e := range x {
			nk, err := normalizePHPArrayKey(k)
			if err != nil {
				m[k] = e
			} else {
				m[nk] = e
			}
		}
		return m, true
	default:
		return nil, false
	}
}

func arraysEqual(st *evalState, a, b any, strict bool) (bool, error) {
	ma, ok1 := arrayToMap(a)
	mb, ok2 := arrayToMap(b)
	if !ok1 || !ok2 {
		return false, nil
	}
	if len(ma) != len(mb) {
		return false, nil
	}
	for k, va := range ma {
		vb, exists := mb[k]
		if !exists {
			return false, nil
		}
		var eq bool
		var err error
		if strict {
			eq, err = phpStrictEqual(st, va, vb)
		} else {
			eq, err = phpLooseEqual(st, va, vb)
		}
		if err != nil {
			return false, err
		}
		if !eq {
			return false, nil
		}
	}
	return true, nil
}

func evalArrayUnion(st *evalState, left, right any) (any, error) {
	ml, ok1 := arrayToMap(left)
	mr, ok2 := arrayToMap(right)
	if !ok1 || !ok2 {
		return nil, newRuntimeError(ErrType, "array union requires array operands")
	}
	total := len(ml) + len(mr)
	if err := st.chargeMemory(total * 32); err != nil {
		return nil, err
	}
	out := make(map[any]any, total)
	for k, v := range ml {
		if err := st.step(); err != nil {
			return nil, err
		}
		out[k] = v
	}
	for k, v := range mr {
		if err := st.step(); err != nil {
			return nil, err
		}
		if _, exists := out[k]; !exists {
			out[k] = v
		}
	}
	return finalizePHPArray(out), nil
}

func finalizePHPArray(m map[any]any) any {
	if len(m) == 0 {
		return []any{}
	}
	isList := true
	allStrings := true
	for i := 0; i < len(m); i++ {
		if _, ok := m[int64(i)]; !ok {
			isList = false
			break
		}
	}
	if isList {
		list := make([]any, len(m))
		for i := range list {
			list[i] = m[int64(i)]
		}
		return list
	}
	for k := range m {
		if _, ok := k.(string); !ok {
			allStrings = false
			break
		}
	}
	if allStrings {
		sm := make(map[string]any, len(m))
		for k, v := range m {
			sm[k.(string)] = v
		}
		return sm
	}
	return m
}

func evalInArray(st *evalState, needle, haystack any) (bool, error) {
	vals, ok := arrayValues(haystack)
	if !ok {
		return false, newRuntimeError(ErrType, "in operator expects an array on the right-hand side, got %T", haystack)
	}
	for _, elem := range vals {
		eq, err := phpStrictEqual(st, needle, elem)
		if err != nil {
			return false, err
		}
		if eq {
			return true, nil
		}
	}
	return false, nil
}
