package expressionlanguage_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

type mapCache struct {
	mu    sync.Mutex
	items map[string]*el.ParsedExpression
}

func newMapCache() *mapCache {
	return &mapCache{items: make(map[string]*el.ParsedExpression)}
}

func (c *mapCache) Get(key string) (*el.ParsedExpression, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.items[key]
	return v, ok
}

func (c *mapCache) Set(key string, expr *el.ParsedExpression) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[key] = expr
}

func TestExternalCachePolicyIsolation(t *testing.T) {
	t.Parallel()

	shared := newMapCache()

	permissive, err := el.New(
		el.WithCache(shared),
		el.WithFunction(el.NewFunction("secret_fn", func(_ context.Context, _ map[string]any, _ []any) (any, error) {
			return int64(42), nil
		})),
	)
	if err != nil {
		t.Fatalf("New permissive: %v", err)
	}

	// Populate the shared cache with a 25-byte expression and a custom function call.
	longExpr := "1 + 1 + 1 + 1 + 1 + 1 + 1"
	if _, err := permissive.Parse(longExpr, nil); err != nil {
		t.Fatalf("permissive Parse longExpr: %v", err)
	}
	if _, err := permissive.Parse("secret_fn()", nil); err != nil {
		t.Fatalf("permissive Parse secret_fn: %v", err)
	}

	// A stricter engine sharing the same external cache must NOT accept the
	// permissive engine's cached AST when limits or registered functions differ.
	strictLimits := el.DefaultLimits()
	strictLimits.MaxExpressionLength = 10
	strictEngine, err := el.New(
		el.WithCache(shared),
		el.WithLimits(strictLimits),
	)
	if err != nil {
		t.Fatalf("New strict: %v", err)
	}

	if _, err := strictEngine.Parse(longExpr, nil); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("strictEngine.Parse(longExpr) = %v, want ErrLimitExceeded", err)
	}

	noFnEngine, err := el.New(el.WithCache(shared))
	if err != nil {
		t.Fatalf("New noFnEngine: %v", err)
	}
	if _, err := noFnEngine.Parse("secret_fn()", nil); !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("noFnEngine.Parse(secret_fn()) = %v, want ErrSyntax", err)
	}
}

func TestCacheKeyCollisionResistance(t *testing.T) {
	t.Parallel()

	shared := newMapCache()
	warm, err := el.New(el.WithCache(shared))
	if err != nil {
		t.Fatalf("New warm: %v", err)
	}
	cold, err := el.New(el.WithoutCache())
	if err != nil {
		t.Fatalf("New cold: %v", err)
	}

	// Populate cache with a crafted name containing separators ("a|b") and alias ("c:d").
	if _, err := warm.ParseWithAliases("x", []string{"x", "a|b"}, nil, 0); err != nil {
		t.Fatalf("warm seed parse: %v", err)
	}

	// Now parse under names=["x", "a", "b"] (different name set) and check warm vs cold match.
	cases := []struct {
		expr    string
		names   []string
		aliases map[string]string
		flags   el.ParseFlags
	}{
		{"a", []string{"a", "b"}, nil, 0},
		{"a", []string{"a|b"}, nil, 0},
		{"x", []string{"x"}, map[string]string{"a": "b|c"}, 0},
		{"x", []string{"x", "a:b"}, map[string]string{"c": "d"}, 0},
		{"y", []string{"x"}, nil, el.IgnoreUnknownVariables},
		{"y", []string{"x"}, nil, 0},
	}

	for i, tc := range cases {
		_, warmErr := warm.ParseWithAliases(tc.expr, tc.names, tc.aliases, tc.flags)
		_, coldErr := cold.ParseWithAliases(tc.expr, tc.names, tc.aliases, tc.flags)
		if (warmErr == nil) != (coldErr == nil) {
			t.Errorf("case %d (%q): warmErr=%v != coldErr=%v", i, tc.expr, warmErr, coldErr)
		}
	}
}

func TestForeignAndManualASTValidation(t *testing.T) {
	t.Parallel()

	// 1. Foreign AST with unregistered function must be rejected on strict engine.
	withFn, err := el.New(el.WithFunction(el.NewFunction("only_here", func(_ context.Context, _ map[string]any, _ []any) (any, error) {
		return int64(1), nil
	})))
	if err != nil {
		t.Fatalf("New withFn: %v", err)
	}
	foreignParsed, err := withFn.Parse("only_here()", nil)
	if err != nil {
		t.Fatalf("Parse foreign: %v", err)
	}

	plain, err := el.New()
	if err != nil {
		t.Fatalf("New plain: %v", err)
	}
	if _, err := plain.EvaluateParsed(foreignParsed, nil); !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("EvaluateParsed(foreign unregistered fn) = %v, want ErrSyntax", err)
	}

	// 2. Manual cyclic AST must be rejected cleanly without stack overflow.
	cyc := &el.UnaryNode{Operator: "+"}
	cyc.Node = cyc
	cyclicParsed := el.NewParsedExpression("cycle", cyc)
	if _, err := plain.EvaluateParsed(cyclicParsed, nil); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("EvaluateParsed(cyclic AST) = %v, want ErrInvalidConfig", err)
	}

	// 3. Manual AST with nil child must be rejected cleanly.
	nilChild := el.NewParsedExpression("nilchild", &el.BinaryNode{Operator: "+", Left: &el.ConstantNode{Value: int64(1)}, Right: nil})
	if _, err := plain.EvaluateParsed(nilChild, nil); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("EvaluateParsed(nil child) = %v, want ErrInvalidConfig", err)
	}

	// 4. Manual AST exceeding MaxNestingDepth must be rejected.
	smallLimits := el.DefaultLimits()
	smallLimits.MaxNestingDepth = 4
	smallEngine, err := el.New(el.WithLimits(smallLimits))
	if err != nil {
		t.Fatalf("New smallEngine: %v", err)
	}
	var deep el.Node = &el.ConstantNode{Value: int64(1)}
	for i := 0; i < 10; i++ {
		deep = &el.UnaryNode{Operator: "+", Node: deep}
	}
	if _, err := smallEngine.EvaluateParsed(el.NewParsedExpression("deep", deep), nil); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("EvaluateParsed(deep manual AST) = %v, want ErrLimitExceeded", err)
	}
}

func TestParsedExpressionNodesIsolation(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	parsed, err := engine.Parse("1 + 2", nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// Mutate the returned AST copy; subsequent evaluations must be unaffected.
	root, ok := parsed.Nodes().(*el.BinaryNode)
	if !ok {
		t.Fatalf("Nodes() = %T, want *BinaryNode", parsed.Nodes())
	}
	root.Left.(*el.ConstantNode).Value = int64(999)

	got, err := engine.Evaluate("1 + 2", nil)
	if err != nil {
		t.Fatalf("Evaluate after mutation: %v", err)
	}
	if got != int64(3) {
		t.Fatalf("Evaluate after Nodes() mutation = %v, want 3", got)
	}

	// Mutating a node passed to NewParsedExpression after construction must not affect evaluation.
	orig := &el.ConstantNode{Value: int64(7)}
	manual := el.NewParsedExpression("7", orig)
	orig.Value = int64(1234)
	gotManual, err := engine.EvaluateParsed(manual, nil)
	if err != nil {
		t.Fatalf("EvaluateParsed manual: %v", err)
	}
	if gotManual != int64(7) {
		t.Fatalf("EvaluateParsed after caller mutation = %v, want 7", gotManual)
	}
}

func TestShortTernaryStringFormattingLinear(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// 35 nested short ternaries would produce 2^35 nodes if ConditionalNode.String()
	// traversed both Condition and TrueBranch when ShortTernary is true.
	expr := strings.Repeat("a ?: ", 35) + "1"
	parsed, err := engine.Parse(expr, []string{"a"})
	if err != nil {
		t.Fatalf("Parse nested short ternary: %v", err)
	}

	start := time.Now()
	s := parsed.Nodes().String()
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Fatalf("Nodes().String() took %v (expected linear time)", elapsed)
	}
	if len(s) == 0 || len(s) > 70*1024 {
		t.Fatalf("Nodes().String() length = %d, expected bounded non-empty string", len(s))
	}
}

func TestPCRERegexHardening(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// 1. Escaped '#' delimiter under /x must stay literal '#', NOT become a comment.
	got, err := engine.Evaluate(`s matches "#foo\\#bar#x"`, map[string]any{"s": "foo#bar"})
	if err != nil || got != int64(1) {
		t.Fatalf(`#foo\#bar#x on "foo#bar" = (%v, %v), want (1, nil)`, got, err)
	}
	got, err = engine.Evaluate(`s matches "#foo\\#bar#x"`, map[string]any{"s": "foo"})
	if err != nil || got != int64(0) {
		t.Fatalf(`#foo\#bar#x on "foo" = (%v, %v), want (0, nil)`, got, err)
	}

	// 2. Escaped '-' delimiter inside [...] must stay literal '-', NOT become a range a-z.
	got, err = engine.Evaluate(`s matches "-^[a\\-z]$-"`, map[string]any{"s": "-"})
	if err != nil || got != int64(1) {
		t.Fatalf(`-^[a\-z]$- on "-" = (%v, %v), want (1, nil)`, got, err)
	}
	got, err = engine.Evaluate(`s matches "-^[a\\-z]$-"`, map[string]any{"s": "m"})
	if err != nil || got != int64(0) {
		t.Fatalf(`-^[a\-z]$- on "m" = (%v, %v), want (0, nil)`, got, err)
	}

	// 3. Trailing-newline '$' parity: without /D, /^foo$/ matches "foo\n"; with /D, it does not.
	got, err = engine.Evaluate(`s matches "/^foo$/"`, map[string]any{"s": "foo\n"})
	if err != nil || got != int64(1) {
		t.Fatalf(`/^foo$/ on "foo\n" = (%v, %v), want (1, nil)`, got, err)
	}
	got, err = engine.Evaluate(`s matches "/^foo$/D"`, map[string]any{"s": "foo\n"})
	if err != nil || got != int64(0) {
		t.Fatalf(`/^foo$/D on "foo\n" = (%v, %v), want (0, nil)`, got, err)
	}
	// Non-terminal '$' without /m or /D fails closed with ErrRegexUnsupported.
	if _, err := engine.Evaluate(`"a\n" matches "/a$\\n/"`, nil); !errors.Is(err, el.ErrRegexUnsupported) {
		t.Fatalf(`/a$\n/ err = %v, want ErrRegexUnsupported`, err)
	}

	// 4. POSIX character class inside [...].
	got, err = engine.Evaluate(`s matches "/^[[:alpha:]]+$/"`, map[string]any{"s": "hello"})
	if err != nil || got != int64(1) {
		t.Fatalf(`POSIX class on "hello" = (%v, %v), want (1, nil)`, got, err)
	}
	got, err = engine.Evaluate(`s matches "/^[[:alpha:]]+$/"`, map[string]any{"s": "123"})
	if err != nil || got != int64(0) {
		t.Fatalf(`POSIX class on "123" = (%v, %v), want (0, nil)`, got, err)
	}

	// 5. Counted repetition expansion rejected by compiled syntax.Prog complexity cap
	// (and nested repeats exceeding RE2's own limit fail cleanly with ErrSyntax).
	_, err = engine.Evaluate(`"aaa" matches "/(?:a{100}){100}/"`, nil)
	if !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("nested repetition error = %v, want ErrSyntax", err)
	}
	_, err = engine.Evaluate(`"aaa" matches "/(?:a|b){1000}(?:c|d){1000}(?:e|f){1000}(?:g|h){1000}(?:i|j){1000}/"`, nil)
	if !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("expanded repetition (progCost) error = %v, want ErrLimitExceeded", err)
	}

	// 6. Dynamic regex error does not leak secret pattern contents.
	secretPat := "/[unclosed-TOPSECRET-VALUE"
	_, err = engine.Evaluate(`"a" matches pat`, map[string]any{"pat": secretPat})
	if err == nil || !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("invalid dynamic regex err = %v, want ErrSyntax", err)
	}
	if strings.Contains(err.Error(), "TOPSECRET-VALUE") {
		t.Fatalf("regex error leaked runtime pattern: %q", err.Error())
	}

	// 7. Concurrent single-flight compilation under -race.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := engine.Evaluate(`"abc123" matches "/^[a-z]+[0-9]+$/"`, nil)
			if err != nil || res != int64(1) {
				t.Errorf("concurrent matches = (%v, %v), want (1, nil)", res, err)
			}
		}()
	}
	wg.Wait()
}

func TestCollectionAndComparisonHardening(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// 1. Strict hash equality preserves insertion order (PHP ===), loose == ignores order.
	strictEq, err := engine.Evaluate(`{a: 1, b: 2} === {b: 2, a: 1}`, nil)
	if err != nil || strictEq != false {
		t.Fatalf(`{a:1,b:2} === {b:2,a:1} = (%v, %v), want (false, nil)`, strictEq, err)
	}
	looseEq, err := engine.Evaluate(`{a: 1, b: 2} == {b: 2, a: 1}`, nil)
	if err != nil || looseEq != true {
		t.Fatalf(`{a:1,b:2} == {b:2,a:1} = (%v, %v), want (true, nil)`, looseEq, err)
	}

	// 2. Deterministic min() on hash with equal loose values of different types.
	for i := 0; i < 50; i++ {
		got, err := engine.Evaluate(`min({a: 1, b: "1"})`, nil)
		if err != nil {
			t.Fatalf("min hash iter %d err: %v", i, err)
		}
		if got != int64(1) {
			t.Fatalf("min({a: 1, b: \"1\"}) iter %d = %#v (%T), want int64(1)", i, got, got)
		}
	}

	// 3. count(arr, mode) supports COUNT_NORMAL (0) and COUNT_RECURSIVE (1).
	cNorm, err := engine.Evaluate(`count([[1, 2], 3], 0)`, nil)
	if err != nil || cNorm != int64(2) {
		t.Fatalf("count normal = (%v, %v), want (2, nil)", cNorm, err)
	}
	cRec, err := engine.Evaluate(`count([[1, 2], 3], 1)`, nil)
	if err != nil || cRec != int64(4) {
		t.Fatalf("count recursive = (%v, %v), want (4, nil)", cRec, err)
	}
	cRecStr, err := engine.Evaluate(`count([[1, 2], 3], "1")`, nil)
	if err != nil || cRecStr != int64(4) {
		t.Fatalf(`count recursive "1" = (%v, %v), want (4, nil)`, cRecStr, err)
	}

	// 4. Deeply nested value comparison hits depth cap instead of recursing unboundedly.
	var deepA, deepB any = int64(1), int64(1)
	for i := 0; i < 100; i++ {
		deepA = []any{deepA}
		deepB = []any{deepB}
	}
	if _, err := engine.Evaluate(`a == b`, map[string]any{"a": deepA, "b": deepB}); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("deep nested == err = %v, want ErrLimitExceeded", err)
	}

	// 5. Large collection scan obeys small MaxSteps without pre-copying.
	lowSteps := el.DefaultLimits()
	lowSteps.MaxSteps = 50
	boundedEngine, err := el.New(el.WithLimits(lowSteps))
	if err != nil {
		t.Fatalf("New bounded: %v", err)
	}
	bigSlice := make([]int, 10000)
	if _, err := boundedEngine.Evaluate(`999 in items`, map[string]any{"items": bigSlice}); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("in bigSlice err = %v, want ErrLimitExceeded", err)
	}
	if _, err := boundedEngine.Evaluate(`min(items)`, map[string]any{"items": bigSlice}); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("min bigSlice err = %v, want ErrLimitExceeded", err)
	}

	// 6. EnumCase with non-comparable backing Value and typed-nil pointers never panic.
	badEnumA := el.EnumCase{Enum: "E", Name: "A", Backed: true, Value: []int{1}}
	badEnumB := el.EnumCase{Enum: "E", Name: "A", Backed: true, Value: []int{1}}
	if _, err := engine.Evaluate(`a === b`, map[string]any{"a": badEnumA, "b": badEnumB}); err != nil {
		t.Fatalf("EnumCase slice Value === err: %v", err)
	}
	var nilObj *el.Object
	var nilEnum *el.EnumCase
	var nilOM *el.OrderedMap
	res, err := engine.Evaluate(`o?.prop == null and e?.name == null and m?.["k"] == null`, map[string]any{
		"o": nilObj,
		"e": nilEnum,
		"m": nilOM,
	})
	if err != nil || res != true {
		t.Fatalf("typed-nil safe access = (%v, %v), want (true, nil)", res, err)
	}

	// 7. Non-coalesced string subscripting rejected (matching Symfony 8.2); coalesced allowed.
	if _, err := engine.Evaluate(`s[0]`, map[string]any{"s": "foo"}); !errors.Is(err, el.ErrRuntime) {
		t.Fatalf(`"foo"[0] err = %v, want ErrRuntime`, err)
	}
	gotChar, err := engine.Evaluate(`s[0] ?? "x"`, map[string]any{"s": "foo"})
	if err != nil || gotChar != "f" {
		t.Fatalf(`"foo"[0] ?? "x" = (%v, %v), want ("f", nil)`, gotChar, err)
	}

	// 8. Go hex floats and leading-numeric strings rejected with ErrType; NaN is truthy.
	if _, err := engine.Evaluate(`"0x1p2" + 1`, nil); !errors.Is(err, el.ErrType) {
		t.Fatalf(`"0x1p2" + 1 err = %v, want ErrType`, err)
	}
	if _, err := engine.Evaluate(`"12px" + 1`, nil); !errors.Is(err, el.ErrType) {
		t.Fatalf(`"12px" + 1 err = %v, want ErrType`, err)
	}
	nanBool, err := engine.Evaluate(`not (not x)`, map[string]any{"x": math.NaN()})
	if err != nil || nanBool != true {
		t.Fatalf("toBool(NaN) = (%v, %v), want (true, nil)", nanBool, err)
	}

	// 9. Core runtime errors do not disclose secret runtime values.
	_, err = engine.Evaluate(`s + 1`, map[string]any{"s": "SECRET_TOKEN_123"})
	if !errors.Is(err, el.ErrType) || strings.Contains(err.Error(), "SECRET_TOKEN_123") {
		t.Fatalf("non-numeric error leaked runtime value or wrong kind: %v", err)
	}
	_, err = engine.Evaluate(`m[k]`, map[string]any{"m": map[string]any{"a": 1}, "k": "SECRET_KEY_456"})
	if !errors.Is(err, el.ErrRuntime) || strings.Contains(err.Error(), "SECRET_KEY_456") {
		t.Fatalf("missing key error leaked runtime value or wrong kind: %v", err)
	}
}

type failingProvider struct{}

func (failingProvider) Functions() []el.Function {
	return []el.Function{
		el.NewFunction("first_ok", func(_ context.Context, _ map[string]any, _ []any) (any, error) {
			return int64(1), nil
		}),
		el.NewFunction("", func(_ context.Context, _ map[string]any, _ []any) (any, error) {
			return int64(2), nil
		}),
	}
}

func TestPreParseBudgetsAtomicProviderAndDirectParser(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// 1. Atomic RegisterProvider: partial functions must not remain installed on error.
	if err := engine.RegisterProvider(failingProvider{}); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("RegisterProvider(failingProvider) = %v, want ErrInvalidConfig", err)
	}
	if _, err := engine.Parse("first_ok()", nil); !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("Parse(first_ok()) after failed provider = %v, want ErrSyntax", err)
	}

	// 2. Oversized values map fails pre-parse budget.
	hugeVars := make(map[string]any, 5000)
	for i := 0; i < 5000; i++ {
		hugeVars["v"+strings.Repeat("x", 1)+string(rune('a'+i%26))+string(rune('0'+(i/26)%10))+string(rune('0'+(i/260)%10))+string(rune('0'+(i/2600)%10))] = i
	}
	if _, err := engine.Evaluate("1", hugeVars); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("Evaluate with >4096 vars err = %v, want ErrLimitExceeded", err)
	}

	// 3. Direct Parser.Parse on nil/empty TokenStream returns typed ErrSyntax without panic.
	parser := el.NewParser(nil)
	if _, err := parser.Parse(nil, nil, 0); !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("parser.Parse(nil) = %v, want ErrSyntax", err)
	}
	if _, err := parser.Parse(&el.TokenStream{}, nil, 0); !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("parser.Parse(empty) = %v, want ErrSyntax", err)
	}

	// 4. ConstantFunctionProvider rejects control chars, duplicate canonical keys, bad backed enum, and \\ prefix.
	if _, err := el.NewConstantFunctionProvider(map[string]any{"BAD\nKEY": 1}, []string{"*"}); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("control char constant = %v, want ErrInvalidConfig", err)
	}
	if _, err := el.NewConstantFunctionProvider(map[string]any{"FOO": 1, `\FOO`: 2}, []string{"*"}); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("duplicate canonical constant = %v, want ErrInvalidConfig", err)
	}
	if _, err := el.NewConstantFunctionProvider(map[string]any{"E::A": el.EnumCase{Enum: "E", Name: "A", Backed: true, Value: []int{1}}}, []string{"E::*"}); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("invalid backed enum value = %v, want ErrInvalidConfig", err)
	}
	prov, err := el.NewConstantFunctionProvider(map[string]any{"FOO": 1}, []string{"*"})
	if err != nil {
		t.Fatalf("NewConstantFunctionProvider: %v", err)
	}
	if _, err := el.NewConstantFunctionProvider(map[string]any{`Foo\\Bar`: 1}, []string{"*"}); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("empty namespace segment constant = %v, want ErrInvalidConfig", err)
	}
	if _, err := el.NewConstantFunctionProvider(map[string]any{"FOO": 1}, []string{`Foo\\Bar`}); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("empty namespace segment pattern = %v, want ErrInvalidConfig", err)
	}
	if prov.IsAllowed(`\\FOO`) || prov.IsAllowed(`Foo\\Bar`) {
		t.Fatal(`IsAllowed with double backslash = true, want false`)
	}
	if _, err := prov.GetConstant("SECRET_CONST"); !errors.Is(err, el.ErrRuntime) || strings.Contains(err.Error(), "SECRET_CONST") {
		t.Fatalf("GetConstant denied leaked name or wrong kind: %v", err)
	}

	// 5. Direct Parser.Parse/Lint enforces variable declaration budget.
	tooManyNames := make([]string, 4100)
	for i := range tooManyNames {
		tooManyNames[i] = "n" + strings.Repeat("a", 1) + string(rune('a'+i%26)) + string(rune('0'+(i/26)%10)) + string(rune('0'+(i/260)%10)) + string(rune('0'+(i/2600)%10))
	}
	lexer := el.NewLexer()
	stream, err := lexer.Tokenize("1")
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	if _, err := parser.Parse(stream, tooManyNames, 0); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("direct parser.Parse with >4096 names = %v, want ErrLimitExceeded", err)
	}
}

func TestRecheckRegressions(t *testing.T) {
	t.Parallel()

	// 1. External cache policy mismatch that reaches cache lookup (MaxNestingDepth differs, length passes).
	shared := newMapCache()
	permissive, err := el.New(el.WithCache(shared))
	if err != nil {
		t.Fatalf("New permissive: %v", err)
	}
	nested := "((((((1))))))"
	if _, err := permissive.Parse(nested, nil); err != nil {
		t.Fatalf("permissive Parse nested: %v", err)
	}
	shallowLimits := el.DefaultLimits()
	shallowLimits.MaxNestingDepth = 3
	shallowEngine, err := el.New(el.WithCache(shared), el.WithLimits(shallowLimits))
	if err != nil {
		t.Fatalf("New shallow: %v", err)
	}
	if _, err := shallowEngine.Parse(nested, nil); !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("shallowEngine.Parse(nested) with warm shared cache = %v, want ErrLimitExceeded", err)
	}

	// 2. Typed-nil manual nodes & mutable ConstantNode.Value rejected cleanly without panic.
	var typedNilBin *el.BinaryNode
	pTypedNil := el.NewParsedExpression("nil", typedNilBin)
	if _, err := permissive.EvaluateParsed(pTypedNil, nil); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("EvaluateParsed(typed-nil root) = %v, want ErrInvalidConfig", err)
	}
	var typedNilConst *el.ConstantNode
	pTypedNilChild := el.NewParsedExpression("nilchild", &el.UnaryNode{Operator: "+", Node: typedNilConst})
	if _, err := permissive.EvaluateParsed(pTypedNilChild, nil); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("EvaluateParsed(typed-nil child) = %v, want ErrInvalidConfig", err)
	}
	pMutableConst := el.NewParsedExpression("mut", &el.ConstantNode{Value: []int{1, 2, 3}})
	if _, err := permissive.EvaluateParsed(pMutableConst, nil); !errors.Is(err, el.ErrInvalidConfig) {
		t.Fatalf("EvaluateParsed(mutable ConstantNode) = %v, want ErrInvalidConfig", err)
	}

	// 3. AST String() formatter strictly caps output at <= 64 KiB.
	bigStrExpr := `"` + strings.Repeat("A", 40000) + `" ~ "` + strings.Repeat("B", 40000) + `"`
	bigLimits := el.DefaultLimits()
	bigLimits.MaxExpressionLength = 100000
	bigEngine, err := el.New(el.WithLimits(bigLimits))
	if err != nil {
		t.Fatalf("New bigEngine: %v", err)
	}
	bigParsed, err := bigEngine.Parse(bigStrExpr, nil)
	if err != nil {
		t.Fatalf("Parse bigStrExpr: %v", err)
	}
	if n := len(bigParsed.Nodes().String()); n > 64*1024 {
		t.Fatalf("Nodes().String() len = %d, exceeds strict 64 KiB cap", n)
	}

	// 4. Runtime error redaction on oversized regex subject, map[any]any miss, and slice miss.
	smallRegexLimits := el.DefaultLimits()
	smallRegexLimits.MaxRegexInputBytes = 8
	smallRegexEngine, err := el.New(el.WithLimits(smallRegexLimits))
	if err != nil {
		t.Fatalf("New smallRegexEngine: %v", err)
	}
	_, err = smallRegexEngine.Evaluate(`subj matches pat`, map[string]any{
		"subj": "0123456789",
		"pat":  "/SECRET_REGEX_TOKEN/",
	})
	if !errors.Is(err, el.ErrLimitExceeded) || strings.Contains(err.Error(), "SECRET_REGEX_TOKEN") {
		t.Fatalf("oversized regex subject error leaked pattern or wrong kind: %v", err)
	}
	_, err = permissive.Evaluate(`m[k]`, map[string]any{
		"m": map[any]any{"a": 1},
		"k": "SECRET_ANY_MAP_KEY",
	})
	if !errors.Is(err, el.ErrRuntime) || strings.Contains(err.Error(), "SECRET_ANY_MAP_KEY") {
		t.Fatalf("map[any]any miss leaked key or wrong kind: %v", err)
	}
	_, err = permissive.Evaluate(`s[k]`, map[string]any{
		"s": []int{10, 20},
		"k": "SECRET_SLICE_KEY",
	})
	if !errors.Is(err, el.ErrRuntime) || strings.Contains(err.Error(), "SECRET_SLICE_KEY") {
		t.Fatalf("slice miss leaked key or wrong kind: %v", err)
	}

	// 5. PCRE /x quantifier whitespace and inline (?m) with default '$' fail closed.
	if _, err := permissive.Evaluate(`"a{12}" matches "/^a{1 2}$/xD"`, nil); !errors.Is(err, el.ErrRegexUnsupported) {
		t.Fatalf(`/^a{1 2}$/xD err = %v, want ErrRegexUnsupported`, err)
	}
	if _, err := permissive.Evaluate(`"foo\nbar" matches "/(?m)^foo$/"`, nil); !errors.Is(err, el.ErrRegexUnsupported) {
		t.Fatalf(`/(?m)^foo$/ err = %v, want ErrRegexUnsupported`, err)
	}

	// 6. Symmetric mixed OrderedMap / native map strict equality and map[any]any key handling.
	om := el.NewOrderedMap(2)
	om.Set("b", int64(2))
	om.Set("a", int64(1))
	native := map[string]any{"a": int64(1), "b": int64(2)}
	lr, err := permissive.Evaluate(`om === native`, map[string]any{"om": om, "native": native})
	if err != nil {
		t.Fatalf("om === native err: %v", err)
	}
	rl, err := permissive.Evaluate(`native === om`, map[string]any{"om": om, "native": native})
	if err != nil {
		t.Fatalf("native === om err: %v", err)
	}
	if lr != rl {
		t.Fatalf("asymmetric strict equality: om===native is %v, native===om is %v", lr, rl)
	}

	// map[any]any with int32 key matches slice in both operand orders; duplicate normalized keys fail on either side.
	anyInt32 := map[any]any{int32(0): "hello"}
	eq1, err := permissive.Evaluate(`m == ["hello"]`, map[string]any{"m": anyInt32})
	if err != nil || eq1 != true {
		t.Fatalf(`map[any]any{int32(0):"hello"} == ["hello"] = (%v, %v), want (true, nil)`, eq1, err)
	}
	eq2, err := permissive.Evaluate(`["hello"] == m`, map[string]any{"m": anyInt32})
	if err != nil || eq2 != true {
		t.Fatalf(`["hello"] == map[any]any{int32(0):"hello"} = (%v, %v), want (true, nil)`, eq2, err)
	}
	dupAny := map[any]any{int32(1): "x", true: "y"}
	if _, err := permissive.Evaluate(`["a", "b"] == m`, map[string]any{"m": dupAny}); !errors.Is(err, el.ErrRuntime) {
		t.Fatalf("duplicate normalized key on RHS map[any]any err = %v, want ErrRuntime", err)
	}
}
