// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"context"
	"fmt"
	"math"
)

type evalStateKey struct{}

func withEvalState(ctx context.Context, st *evalState) context.Context {
	return context.WithValue(ctx, evalStateKey{}, st)
}

func evalStateFromContext(ctx context.Context) *evalState {
	if ctx == nil {
		return nil
	}
	st, _ := ctx.Value(evalStateKey{}).(*evalState)
	return st
}

type evalState struct {
	ctx        context.Context
	limits     Limits
	functions  map[string]FunctionFunc
	values     map[string]any
	regexCache *lruCache[string, *compiledRegex]
	steps      int
	memBytes   int
}

func (s *evalState) step() error {
	if s.ctx != nil {
		if err := s.ctx.Err(); err != nil {
			return err
		}
	}
	s.steps++
	if s.steps > s.limits.MaxSteps {
		return newRuntimeError(ErrLimitExceeded, "evaluation exceeded the maximum step limit of %d", s.limits.MaxSteps)
	}
	return nil
}

func (s *evalState) chargeMemory(n int) error {
	if n <= 0 {
		return nil
	}
	if n > s.limits.MaxMemoryBytes-s.memBytes {
		return newRuntimeError(ErrLimitExceeded, "evaluation exceeded the maximum memory budget of %d bytes", s.limits.MaxMemoryBytes)
	}
	s.memBytes += n
	return nil
}

func (s *evalState) eval(node Node) (any, error) {
	if err := s.step(); err != nil {
		return nil, err
	}

	switch n := node.(type) {
	case *ConstantNode:
		return n.Value, nil

	case *NameNode:
		val, ok := s.values[n.Name]
		if !ok {
			return nil, newRuntimeError(ErrRuntime, `Variable "%s" is not defined.`, n.Name)
		}
		return normalizeNumber(val), nil

	case *NullCoalescedNameNode:
		return nil, nil

	case *UnaryNode:
		v, err := s.eval(n.Node)
		if err != nil {
			return nil, err
		}
		return evalUnary(s, n.Operator, v)

	case *BinaryNode:
		return s.evalBinary(n)

	case *ConditionalNode:
		condVal, err := s.eval(n.Condition)
		if err != nil {
			return nil, err
		}
		if toBool(condVal) {
			if n.IsShortTernary {
				return condVal, nil
			}
			return s.eval(n.TrueExpr)
		}
		return s.eval(n.FalseExpr)

	case *NullCoalesceNode:
		leftVal, err := s.eval(n.Left)
		if err != nil {
			return nil, err
		}
		if leftVal != nil {
			return leftVal, nil
		}
		return s.eval(n.Right)

	case *ArrayNode:
		return s.evalArray(n)

	case *FunctionNode:
		return s.evalFunction(n)

	case *GetAttrNode:
		shortCircuited := false
		return s.evalGetAttrChain(n, &shortCircuited)

	default:
		return nil, newRuntimeError(ErrRuntime, "unsupported AST node type %T", node)
	}
}

func (s *evalState) evalBinary(n *BinaryNode) (any, error) {
	left, err := s.eval(n.Left)
	if err != nil {
		return nil, err
	}

	// Short-circuit logical operators before evaluating right.
	switch n.Operator {
	case "or", "||":
		if toBool(left) {
			return true, nil
		}
		right, err := s.eval(n.Right)
		if err != nil {
			return nil, err
		}
		return toBool(right), nil

	case "and", "&&":
		if !toBool(left) {
			return false, nil
		}
		right, err := s.eval(n.Right)
		if err != nil {
			return nil, err
		}
		return toBool(right), nil

	case "xor":
		right, err := s.eval(n.Right)
		if err != nil {
			return nil, err
		}
		return toBool(left) != toBool(right), nil
	}

	right, err := s.eval(n.Right)
	if err != nil {
		return nil, err
	}

	switch n.Operator {
	case "in":
		return evalInArray(s, left, right)
	case "not in":
		found, err := evalInArray(s, left, right)
		if err != nil {
			return nil, err
		}
		return !found, nil
	case "..":
		return evalRange(s, left, right)
	case "**":
		return evalPow(left, right)
	case "contains":
		ls, err := toString(left)
		if err != nil {
			return nil, err
		}
		rs, err := toString(right)
		if err != nil {
			return nil, err
		}
		return stringContains(ls, rs), nil
	case "starts with":
		ls, err := toString(left)
		if err != nil {
			return nil, err
		}
		rs, err := toString(right)
		if err != nil {
			return nil, err
		}
		return stringStartsWith(ls, rs), nil
	case "ends with":
		ls, err := toString(left)
		if err != nil {
			return nil, err
		}
		rs, err := toString(right)
		if err != nil {
			return nil, err
		}
		return stringEndsWith(ls, rs), nil
	case "matches":
		return s.evalMatches(left, right)
	case "|", "^", "&", "<<", ">>":
		return evalBitwise(s, n.Operator, left, right)
	case "==":
		return phpLooseEqual(s, left, right)
	case "!=":
		eq, err := phpLooseEqual(s, left, right)
		if err != nil {
			return false, err
		}
		return !eq, nil
	case "===":
		return phpStrictEqual(s, left, right)
	case "!==":
		eq, err := phpStrictEqual(s, left, right)
		if err != nil {
			return false, err
		}
		return !eq, nil
	case "<":
		c, valid, err := phpCompare(s, left, right)
		return valid && c < 0, err
	case "<=":
		c, valid, err := phpCompare(s, left, right)
		return valid && c <= 0, err
	case ">":
		c, valid, err := phpCompare(s, left, right)
		return valid && c > 0, err
	case ">=":
		c, valid, err := phpCompare(s, left, right)
		return valid && c >= 0, err
	case "+":
		return evalAdd(s, left, right)
	case "-":
		return evalSub(left, right)
	case "~":
		return evalConcat(s, left, right)
	case "*":
		return evalMul(left, right)
	case "/":
		return evalDiv(left, right)
	case "%":
		return evalMod(left, right)
	default:
		return nil, newRuntimeError(ErrRuntime, `BinaryNode does not support the "%s" operator.`, n.Operator)
	}
}

func stringContains(haystack, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	if len(needle) > len(haystack) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

func stringStartsWith(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func stringEndsWith(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

func (s *evalState) evalMatches(subjectVal, patternVal any) (int64, error) {
	pat, ok := patternVal.(string)
	if !ok {
		return 0, NewSyntaxError(`The regex passed to "matches" must be a string.`, 0, "", "", nil)
	}
	subj, err := toString(subjectVal)
	if err != nil {
		return 0, err
	}

	var compiled *compiledRegex
	if s.regexCache != nil {
		if cached, hit := s.regexCache.get(pat); hit {
			compiled = cached
		}
	}
	if compiled == nil {
		compiled, err = compilePCRERegex(pat, s.limits.MaxRegexLength)
		if err != nil {
			return 0, err
		}
		if s.regexCache != nil {
			s.regexCache.set(pat, compiled)
		}
	}

	return compiled.match(pat, subj, s.limits.MaxRegexInputBytes)
}

func (s *evalState) evalArray(n *ArrayNode) (any, error) {
	if len(n.Elements) == 0 {
		return []any{}, nil
	}
	if err := s.chargeMemory(len(n.Elements) * 32); err != nil {
		return nil, err
	}
	m := make(map[any]any, len(n.Elements))
	for _, el := range n.Elements {
		kVal, err := s.eval(el.Key)
		if err != nil {
			return nil, err
		}
		nk, err := normalizePHPArrayKey(kVal)
		if err != nil {
			return nil, err
		}
		vVal, err := s.eval(el.Value)
		if err != nil {
			return nil, err
		}
		m[nk] = vVal
	}
	return finalizePHPArray(m), nil
}

func (s *evalState) evalFunction(n *FunctionNode) (any, error) {
	fn, exists := s.functions[n.Name]
	if !exists || fn == nil {
		return nil, NewSyntaxError(fmt.Sprintf(`The function "%s" does not exist.`, n.Name), 0, "", "", nil)
	}
	var args []any
	if n.Arguments != nil && len(n.Arguments.Args) > 0 {
		args = make([]any, len(n.Arguments.Args))
		for i, argNode := range n.Arguments.Args {
			v, err := s.eval(argNode)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
	}
	res, err := fn(s.ctx, s.values, args)
	if err != nil {
		return nil, err
	}
	return normalizeNumber(res), nil
}

// evalGetAttrChain evaluates a chain of GetAttrNode accesses while sharing a
// local shortCircuited flag (never mutating AST nodes).
func (s *evalState) evalGetAttrChain(n *GetAttrNode, shortCircuited *bool) (any, error) {
	if err := s.step(); err != nil {
		return nil, err
	}

	var value any
	var err error
	if targetGA, ok := n.Target.(*GetAttrNode); ok {
		value, err = s.evalGetAttrChain(targetGA, shortCircuited)
	} else {
		value, err = s.eval(n.Target)
	}
	if err != nil {
		return nil, err
	}

	attrNullSafe := false
	if cn, ok := n.Attribute.(*ConstantNode); ok && cn.IsNullSafe {
		attrNullSafe = true
	}

	switch n.Type {
	case PropertyCall:
		if value == nil && (attrNullSafe || n.IsNullCoalesce) {
			*shortCircuited = true
			return nil, nil
		}
		if value == nil && *shortCircuited {
			return nil, nil
		}

		resolver, isObj := value.(PropertyResolver)
		if !isObj {
			if n.IsNullCoalesce && !isObjectValue(value) {
				// PHP: `$scalar->prop ?? 'default'` evaluates to 'default'.
				return nil, nil
			}
			if !isObjectValue(value) {
				return nil, newRuntimeError(ErrRuntime,
					`Unable to get property "%s" of non-object "%s".`,
					n.Attribute.Dump(), n.Target.Dump(),
				)
			}
			// Object implements MethodInvoker only (no PropertyResolver).
			if n.IsNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime,
				`Unable to get property "%s" of object "%s".`,
				n.Attribute.Dump(), objectTypeName(value),
			)
		}

		propName := ""
		if cn, ok := n.Attribute.(*ConstantNode); ok {
			propName, _ = cn.Value.(string)
		}
		propVal, found, err := resolver.ResolveProperty(propName)
		if err != nil {
			return nil, err
		}
		if !found {
			if n.IsNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime,
				`Unable to get property "%s" of object "%s".`,
				propName, objectTypeName(value),
			)
		}
		return normalizeNumber(propVal), nil

	case MethodCall:
		if value == nil && attrNullSafe {
			*shortCircuited = true
			return nil, nil
		}
		if value == nil && *shortCircuited {
			return nil, nil
		}
		if !isObjectValue(value) {
			return nil, newRuntimeError(ErrRuntime,
				`Unable to call method "%s" of non-object "%s".`,
				n.Attribute.Dump(), n.Target.Dump(),
			)
		}

		methodName := ""
		if cn, ok := n.Attribute.(*ConstantNode); ok {
			methodName, _ = cn.Value.(string)
		}
		invoker, ok := value.(MethodInvoker)
		if !ok {
			return nil, newRuntimeError(ErrRuntime,
				`Unable to call method "%s" of object "%s".`,
				methodName, objectTypeName(value),
			)
		}

		var args []any
		if n.Arguments != nil && len(n.Arguments.Args) > 0 {
			args = make([]any, len(n.Arguments.Args))
			for i, argNode := range n.Arguments.Args {
				v, err := s.eval(argNode)
				if err != nil {
					return nil, err
				}
				args[i] = v
			}
		}

		res, found, err := invoker.InvokeMethod(s.ctx, methodName, args)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, newRuntimeError(ErrRuntime,
				`Unable to call method "%s" of object "%s".`,
				methodName, objectTypeName(value),
			)
		}
		return normalizeNumber(res), nil

	case ArrayCall:
		if value == nil && (n.IsNullSafe || *shortCircuited) {
			*shortCircuited = true
			return nil, nil
		}

		// Match Symfony GetAttrNode.php line 231:
		// if (!is_array($value) && !$value instanceof ArrayAccess && (!$isNullCoalesce || is_object($value)))
		// Note: PHP also permits string offset access in coalesce/normal subscript.
		_, isStr := value.(string)
		if !isArrayLikeValue(value) && !isStr {
			if !n.IsNullCoalesce || isObjectValue(value) {
				return nil, newRuntimeError(ErrRuntime,
					`Unable to get an item of non-array "%s".`,
					n.Target.Dump(),
				)
			}
			// Scalar/null under null-coalesce: evaluate key first (matching Symfony's
			// testNullCoalescingDoesNotCoalesceArrayKeyExpression) then return nil.
			if _, err := s.eval(n.Attribute); err != nil {
				return nil, err
			}
			return nil, nil
		}

		keyVal, err := s.eval(n.Attribute)
		if err != nil {
			return nil, err
		}
		return evalSubscriptLookup(value, keyVal, n.IsNullCoalesce, n.Target.Dump())
	}

	return nil, newRuntimeError(ErrRuntime, "unsupported GetAttrNode access type %d", n.Type)
}

func evalSubscriptLookup(container, key any, isNullCoalesce bool, targetDump string) (any, error) {
	if aa, ok := container.(ArrayAccess); ok {
		if isNullCoalesce {
			if !aa.OffsetExists(key) {
				return nil, nil
			}
			v, err := aa.OffsetGet(key)
			if err != nil {
				return nil, err
			}
			return normalizeNumber(v), nil
		}
		v, err := aa.OffsetGet(key)
		if err != nil {
			return nil, err
		}
		return normalizeNumber(v), nil
	}

	if str, ok := container.(string); ok {
		// String offset access: integer index into bytes (matching PHP $str[$idx]).
		idx, err := toStringOffset(key)
		if err != nil {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Unable to get an item of non-array "%s".`, targetDump)
		}
		if idx < 0 {
			idx = int64(len(str)) + idx
		}
		if idx < 0 || idx >= int64(len(str)) {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Undefined string offset %d.`, idx)
		}
		return str[idx : idx+1], nil
	}

	nk, err := normalizePHPArrayKey(key)
	if err != nil {
		if isNullCoalesce {
			return nil, nil
		}
		return nil, err
	}

	switch c := container.(type) {
	case []any:
		return sliceLookup(len(c), func(i int) any { return c[i] }, nk, isNullCoalesce)
	case []string:
		return sliceLookup(len(c), func(i int) any { return c[i] }, nk, isNullCoalesce)
	case []int:
		return sliceLookup(len(c), func(i int) any { return int64(c[i]) }, nk, isNullCoalesce)
	case []int64:
		return sliceLookup(len(c), func(i int) any { return c[i] }, nk, isNullCoalesce)
	case []float64:
		return sliceLookup(len(c), func(i int) any { return c[i] }, nk, isNullCoalesce)
	case []bool:
		return sliceLookup(len(c), func(i int) any { return c[i] }, nk, isNullCoalesce)

	case map[string]any:
		sk, err := toString(key)
		if err != nil {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, err
		}
		v, exists := c[sk]
		if !exists {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Undefined array key "%s".`, sk)
		}
		return normalizeNumber(v), nil

	case map[int]any:
		ik, ok := nk.(int64)
		if !ok || ik < math.MinInt || ik > math.MaxInt {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Undefined array key "%v".`, nk)
		}
		v, exists := c[int(ik)]
		if !exists {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Undefined array key %d.`, ik)
		}
		return normalizeNumber(v), nil

	case map[int64]any:
		ik, ok := nk.(int64)
		if !ok {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Undefined array key "%v".`, nk)
		}
		v, exists := c[ik]
		if !exists {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Undefined array key %d.`, ik)
		}
		return normalizeNumber(v), nil

	case map[any]any:
		if v, exists := c[nk]; exists {
			return normalizeNumber(v), nil
		}
		if ik, ok := nk.(int64); ok && ik >= math.MinInt && ik <= math.MaxInt {
			if v, exists := c[int(ik)]; exists {
				return normalizeNumber(v), nil
			}
		}
		if v, exists := c[key]; exists {
			return normalizeNumber(v), nil
		}
		if isNullCoalesce {
			return nil, nil
		}
		return nil, newRuntimeError(ErrRuntime, `Undefined array key "%v".`, nk)
	}

	return nil, newRuntimeError(ErrRuntime, `Unable to get an item of non-array "%s".`, targetDump)
}

func sliceLookup(length int, get func(int) any, nk any, isNullCoalesce bool) (any, error) {
	ik, ok := nk.(int64)
	if !ok || ik < 0 || ik >= int64(length) {
		if isNullCoalesce {
			return nil, nil
		}
		return nil, newRuntimeError(ErrRuntime, `Undefined array key "%v".`, nk)
	}
	return normalizeNumber(get(int(ik))), nil
}

func toStringOffset(k any) (int64, error) {
	switch x := normalizeNumber(k).(type) {
	case int64:
		return x, nil
	case float64:
		return int64(x), nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case string:
		if iv, ok := parseCanonicalPHPIntKey(x); ok {
			return iv, nil
		}
		return 0, newRuntimeError(ErrType, "illegal string offset %q", x)
	default:
		return 0, newRuntimeError(ErrType, "illegal string offset type %T", k)
	}
}
