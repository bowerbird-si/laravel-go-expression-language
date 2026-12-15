// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"context"
	"fmt"
	"math"
	"strings"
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
	regexCache *regexCacheManager
	steps      int
	memBytes   int
}

func (s *evalState) step() error {
	return s.addSteps(1)
}

func (s *evalState) addSteps(n int) error {
	if s.ctx != nil {
		if err := s.ctx.Err(); err != nil {
			return err
		}
	}
	if n <= 0 {
		return nil
	}
	if n > s.limits.MaxSteps-s.steps {
		return newRuntimeError(ErrLimitExceeded, "evaluation exceeded the maximum step limit of %d", s.limits.MaxSteps)
	}
	s.steps += n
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
			return nil, newRuntimeError(ErrRuntime, `Variable "%s" is not defined.`, truncateDiagnostic(n.Name, 64))
		}
		return normalizeNumber(unwrapTypedNil(val)), nil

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
		if unwrapTypedNil(leftVal) != nil {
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
		return evalPow(s, left, right)
	case "contains":
		ls, err := toString(left)
		if err != nil {
			return nil, err
		}
		rs, err := toString(right)
		if err != nil {
			return nil, err
		}
		if err := s.addSteps(1 + (len(ls)+len(rs))/4096); err != nil {
			return nil, err
		}
		return strings.Contains(ls, rs), nil
	case "starts with":
		ls, err := toString(left)
		if err != nil {
			return nil, err
		}
		rs, err := toString(right)
		if err != nil {
			return nil, err
		}
		if err := s.addSteps(1 + len(rs)/4096); err != nil {
			return nil, err
		}
		return strings.HasPrefix(ls, rs), nil
	case "ends with":
		ls, err := toString(left)
		if err != nil {
			return nil, err
		}
		rs, err := toString(right)
		if err != nil {
			return nil, err
		}
		if err := s.addSteps(1 + len(rs)/4096); err != nil {
			return nil, err
		}
		return strings.HasSuffix(ls, rs), nil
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
		return evalSub(s, left, right)
	case "~":
		return evalConcat(s, left, right)
	case "*":
		return evalMul(s, left, right)
	case "/":
		return evalDiv(s, left, right)
	case "%":
		return evalMod(s, left, right)
	default:
		return nil, newRuntimeError(ErrRuntime, `BinaryNode does not support the "%s" operator.`, n.Operator)
	}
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
	// Check both pattern and subject bounds BEFORE cache lookup or compilation.
	if len(pat) > s.limits.MaxRegexLength {
		return 0, newSyntaxErrorWithCause(
			fmt.Sprintf(`Regexp length %d passed to "matches" exceeds maximum allowed length of %d bytes`, len(pat), s.limits.MaxRegexLength),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	if len(subj) > s.limits.MaxRegexInputBytes {
		return 0, newRuntimeError(ErrLimitExceeded,
			`Regexp "%s" passed to "matches" failed: subject length %d exceeds limit %d.`,
			truncateDiagnostic(pat, 64), len(subj), s.limits.MaxRegexInputBytes,
		)
	}

	compiled, err := s.regexCache.getOrCompile(pat, s.limits.MaxRegexLength)
	if err != nil {
		return 0, err
	}
	return compiled.match(s, pat, subj, s.limits.MaxRegexInputBytes)
}

func (s *evalState) evalArray(n *ArrayNode) (any, error) {
	if len(n.Elements) == 0 {
		return []any{}, nil
	}
	// Charge conservatively for both entry storage and map index overhead.
	if err := s.chargeMemory(len(n.Elements) * 64); err != nil {
		return nil, err
	}
	om := NewOrderedMap(len(n.Elements))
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
		om.Set(nk, vVal)
	}
	return finalizeOrderedMap(om), nil
}

func (s *evalState) evalFunction(n *FunctionNode) (any, error) {
	fn, exists := s.functions[n.Name]
	if !exists || fn == nil {
		return nil, NewSyntaxError(fmt.Sprintf(`The function "%s" does not exist.`, n.Name), 0, "", "", nil)
	}
	var args []any
	if n.Arguments != nil && len(n.Arguments.Args) > 0 {
		if err := s.chargeMemory(len(n.Arguments.Args) * 16); err != nil {
			return nil, err
		}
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
	return normalizeNumber(unwrapTypedNil(res)), nil
}

// evalGetAttrChain evaluates a chain of GetAttrNode accesses while sharing a
// local shortCircuited flag (never mutating AST nodes). Target diagnostics are
// computed lazily only when an error actually occurs.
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
	value = unwrapTypedNil(value)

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
				return nil, nil
			}
			if !isObjectValue(value) {
				return nil, newRuntimeError(ErrRuntime,
					`Unable to get property "%s" of non-object "%s".`,
					truncateDiagnostic(n.Attribute.Dump(), 64),
					truncateDiagnostic(n.Target.Dump(), 128),
				)
			}
			if n.IsNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime,
				`Unable to get property "%s" of object "%s".`,
				truncateDiagnostic(n.Attribute.Dump(), 64),
				objectTypeName(value),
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
				truncateDiagnostic(propName, 64),
				objectTypeName(value),
			)
		}
		return normalizeNumber(unwrapTypedNil(propVal)), nil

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
				truncateDiagnostic(n.Attribute.Dump(), 64),
				truncateDiagnostic(n.Target.Dump(), 128),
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
				truncateDiagnostic(methodName, 64),
				objectTypeName(value),
			)
		}

		var args []any
		if n.Arguments != nil && len(n.Arguments.Args) > 0 {
			if err := s.chargeMemory(len(n.Arguments.Args) * 16); err != nil {
				return nil, err
			}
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
				truncateDiagnostic(methodName, 64),
				objectTypeName(value),
			)
		}
		return normalizeNumber(unwrapTypedNil(res)), nil

	case ArrayCall:
		if value == nil && (n.IsNullSafe || *shortCircuited) {
			*shortCircuited = true
			return nil, nil
		}

		// Match Symfony GetAttrNode.php line 231:
		// PHP rejects string subscripting when isNullCoalesce is false, and permits
		// string offset lookup only under null-coalescing (e.g. `foo?.[0] ?? "default"`).
		_, isStr := value.(string)
		if !isArrayLikeValue(value) && !(isStr && n.IsNullCoalesce) {
			if !n.IsNullCoalesce || isObjectValue(value) {
				return nil, newRuntimeError(ErrRuntime,
					`Unable to get an item of non-array "%s".`,
					truncateDiagnostic(n.Target.Dump(), 128),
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
		return evalSubscriptLookup(value, keyVal, n.IsNullCoalesce, n.Target)
	}

	return nil, newRuntimeError(ErrRuntime, "unsupported GetAttrNode access type %d", n.Type)
}

func evalSubscriptLookup(container, key any, isNullCoalesce bool, targetNode Node) (any, error) {
	if om, ok := container.(*OrderedMap); ok {
		v, found := om.Get(key)
		if !found {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, "Undefined array key.")
		}
		return normalizeNumber(unwrapTypedNil(v)), nil
	}

	if aa, ok := container.(ArrayAccess); ok {
		if isNullCoalesce {
			if !aa.OffsetExists(key) {
				return nil, nil
			}
			v, err := aa.OffsetGet(key)
			if err != nil {
				return nil, err
			}
			return normalizeNumber(unwrapTypedNil(v)), nil
		}
		v, err := aa.OffsetGet(key)
		if err != nil {
			return nil, err
		}
		return normalizeNumber(unwrapTypedNil(v)), nil
	}

	if str, ok := container.(string); ok {
		idx, err := toStringOffset(key)
		if err != nil {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, `Unable to get an item of non-array "%s".`, truncateDiagnostic(targetNode.Dump(), 128))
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

	if n, get, ok := sliceElementAccess(container); ok {
		return sliceLookup(n, get, nk, isNullCoalesce)
	}

	switch c := container.(type) {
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
			return nil, newRuntimeError(ErrRuntime, "Undefined array key.")
		}
		return normalizeNumber(unwrapTypedNil(v)), nil

	case map[int]any:
		ik, ok := nk.(int64)
		if !ok || ik < math.MinInt || ik > math.MaxInt {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, "Undefined array key.")
		}
		v, exists := c[int(ik)]
		if !exists {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, "Undefined array key.")
		}
		return normalizeNumber(unwrapTypedNil(v)), nil

	case map[int64]any:
		ik, ok := nk.(int64)
		if !ok {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, "Undefined array key.")
		}
		v, exists := c[ik]
		if !exists {
			if isNullCoalesce {
				return nil, nil
			}
			return nil, newRuntimeError(ErrRuntime, "Undefined array key.")
		}
		return normalizeNumber(unwrapTypedNil(v)), nil

	case map[any]any:
		if v, exists := c[nk]; exists {
			return normalizeNumber(unwrapTypedNil(v)), nil
		}
		if ik, ok := nk.(int64); ok && ik >= math.MinInt && ik <= math.MaxInt {
			if v, exists := c[int(ik)]; exists {
				return normalizeNumber(unwrapTypedNil(v)), nil
			}
		}
		if v, exists := c[key]; exists {
			return normalizeNumber(unwrapTypedNil(v)), nil
		}
		if isNullCoalesce {
			return nil, nil
		}
		return nil, newRuntimeError(ErrRuntime, `Undefined array key "%s".`, truncateDiagnostic(fmt.Sprint(nk), 64))
	}

	return nil, newRuntimeError(ErrRuntime, `Unable to get an item of non-array "%s".`, truncateDiagnostic(targetNode.Dump(), 128))
}

func sliceLookup(length int, get func(int) any, nk any, isNullCoalesce bool) (any, error) {
	ik, ok := nk.(int64)
	if !ok || ik < 0 || ik >= int64(length) {
		if isNullCoalesce {
			return nil, nil
		}
		return nil, newRuntimeError(ErrRuntime, `Undefined array key "%s".`, truncateDiagnostic(fmt.Sprint(nk), 64))
	}
	return normalizeNumber(unwrapTypedNil(get(int(ik)))), nil
}

func toStringOffset(k any) (int64, error) {
	switch x := normalizeNumber(unwrapTypedNil(k)).(type) {
	case int64:
		return x, nil
	case float64:
		return floatToInt64(x), nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case string:
		if iv, ok := parseCanonicalPHPIntKey(x); ok {
			return iv, nil
		}
		return 0, newRuntimeError(ErrType, "illegal string offset")
	default:
		return 0, newRuntimeError(ErrType, "illegal string offset type %T", k)
	}
}
