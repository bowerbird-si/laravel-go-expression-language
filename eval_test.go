package expressionlanguage_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

func TestEvaluateOperators(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	cases := []struct {
		expr   string
		values map[string]any
		want   any
	}{
		// Logical
		{"true or false", nil, true},
		{"true || false", nil, true},
		{"false or false", nil, false},
		{"true xor true", nil, false},
		{"true xor false", nil, true},
		{"true and false", nil, false},
		{"true && true", nil, true},
		{"not true", nil, false},
		{"!false", nil, true},

		// Bitwise
		{"2 & 4", nil, int64(0)},
		{"2 | 4", nil, int64(6)},
		{"2 ^ 4", nil, int64(6)},
		{"2 << 4", nil, int64(32)},
		{"32 >> 4", nil, int64(2)},
		{"~0", nil, int64(-1)},

		// Comparisons
		{"1 < 2", nil, true},
		{"1 <= 1", nil, true},
		{"1 > 2", nil, false},
		{"1 >= 1", nil, true},
		{"true === true", nil, true},
		{"true !== true", nil, false},
		{"1 === 1.0", nil, false},
		{"1 == 1.0", nil, true},
		{`0 == "foo"`, nil, false},
		{`0 == "0"`, nil, true},
		{`0 == ""`, nil, false},
		{`null == ""`, nil, true},
		{`null == 0`, nil, true},
		{`null == false`, nil, true},
		{`"10" == "1e1"`, nil, true},

		// Arithmetic
		{"1 + 2", nil, int64(3)},
		{"1 - 2", nil, int64(-1)},
		{"2 * 3", nil, int64(6)},
		{"2 / 2", nil, int64(1)},
		{"5 / 2", nil, float64(2.5)},
		{"5 % 2", nil, int64(1)},
		{"5 ** 2", nil, int64(25)},
		{"2 ** 3 ** 2", nil, int64(512)},
		{"-3", nil, int64(-3)},
		{`+"42"`, nil, int64(42)},

		// String ops
		{`"a" ~ "b"`, nil, "ab"},
		{`"abc" starts with "a"`, nil, true},
		{`"abc" starts with "b"`, nil, false},
		{`"abc" ends with "c"`, nil, true},
		{`"abc" ends with "b"`, nil, false},
		{`"abc" contains "b"`, nil, true},
		{`"abc" contains "z"`, nil, false},

		// Membership & strictness
		{`"a" in ["a", "b"]`, nil, true},
		{`"c" in ["a", "b"]`, nil, false},
		{`"c" not in ["a", "b"]`, nil, true},
		{`1 in ["1", true]`, nil, false},
		{`"true" in ["1", true]`, nil, false},

		// Ranges
		{"1..3", nil, []any{int64(1), int64(2), int64(3)}},
		{"3..1", nil, []any{int64(3), int64(2), int64(1)}},
		{`"a".."c"`, nil, []any{"a", "b", "c"}},

		// Matches (int 1 or 0)
		{`"abc" matches "/^[a-z]+$/"`, nil, int64(1)},
		{`"" matches "/^[a-z]+$/"`, nil, int64(0)},
		{`null matches "/^[a-z]+$/"`, nil, int64(0)},

		// Built-in functions
		{"min(1, 2, 3)", nil, int64(1)},
		{"max(1, 2, 3)", nil, int64(3)},
		{"min([5, 2, 9])", nil, int64(2)},
		{"max([5, 2, 9])", nil, int64(9)},
		{"count([1, 2, 3])", nil, int64(3)},
		{"count([])", nil, int64(0)},

		// Ternary
		{"true ? 1 : 2", nil, int64(1)},
		{"false ? 1 : 2", nil, int64(2)},
		{"false ? 1", nil, nil},
		{"true ? 1", nil, int64(1)},
		{`"" ?: "fallback"`, nil, "fallback"},
		{`"ok" ?: "fallback"`, nil, "ok"},

		// Unknown name with ?? inside arithmetic
		{"1 + bar ?? 2", nil, int64(1)},
	}

	for _, tc := range cases {
		t.Run(tc.expr, func(t *testing.T) {
			t.Parallel()
			got, err := engine.Evaluate(tc.expr, tc.values)
			if err != nil {
				t.Fatalf("Evaluate(%q) error: %v", tc.expr, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Evaluate(%q) = %#v (%T), want %#v (%T)", tc.expr, got, got, tc.want, tc.want)
			}
		})
	}
}

func TestShortCircuitAndShortTernary(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	boom := el.NewObject("Boom").WithMethod("fail", func(context.Context, []any) (any, error) {
		return nil, errors.New("should not have been called")
	})

	for _, expr := range []string{
		"false and obj.fail()",
		"false && obj.fail()",
		"true or obj.fail()",
		"true || obj.fail()",
	} {
		if _, err := engine.Evaluate(expr, map[string]any{"obj": boom}); err != nil {
			t.Errorf("short-circuit failed for %q: %v", expr, err)
		}
	}

	var calls int64
	counter := el.NewObject("Counter").WithMethod("next", func(context.Context, []any) (any, error) {
		calls++
		return calls, nil
	})
	res, err := engine.Evaluate("((counter.next() ?: 0) ?: 0) ?: 0", map[string]any{"counter": counter})
	if err != nil {
		t.Fatalf("short ternary error: %v", err)
	}
	if res != int64(1) || calls != 1 {
		t.Errorf("got res=%v calls=%d, want res=1 calls=1", res, calls)
	}
}

func TestNullSafeAndNullCoalescing(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	objWithNilMethod := el.NewObject("Foo").WithMethod("bar", func(context.Context, []any) (any, error) {
		return nil, nil
	})

	nullSafeOK := []struct {
		expr string
		foo  any
	}{
		{"foo?.bar", nil},
		{"foo?.bar()", nil},
		{"foo.bar?.baz", el.NewObject("Foo").WithProperty("bar", nil)},
		{"foo.bar?.baz()", el.NewObject("Foo").WithProperty("bar", nil)},
		{`foo["bar"]?.baz`, map[string]any{"bar": nil}},
		{`foo["bar"]?.baz()`, map[string]any{"bar": nil}},
		{"foo.bar()?.baz", objWithNilMethod},
		{"foo.bar()?.baz()", objWithNilMethod},
		{"foo?.[0]", nil},
		{"foo?.[0].bar", nil},
		{"foo?.bar.baz", nil},
		{`foo?.bar["baz"]`, nil},
		{`foo?.bar["baz"]["qux"].quux()`, nil},
		{"foo?.bar().baz", nil},
		{`foo?.bar()["baz"]["qux"].quux()`, nil},
	}

	for _, tc := range nullSafeOK {
		t.Run("nullsafe_ok/"+tc.expr, func(t *testing.T) {
			t.Parallel()
			got, err := engine.Evaluate(tc.expr, map[string]any{"foo": tc.foo})
			if err != nil {
				t.Fatalf("Evaluate(%q) unexpected err: %v", tc.expr, err)
			}
			if got != nil {
				t.Errorf("Evaluate(%q) = %#v, want nil", tc.expr, got)
			}
		})
	}

	nullSafeFail := []struct {
		expr    string
		foo     any
		wantMsg string
	}{
		{"foo?.bar.baz", el.NewObject("Foo").WithProperty("bar", nil), `Unable to get property "baz" of non-object "foo?.bar".`},
		{`foo?.bar["baz"]`, el.NewObject("Foo").WithProperty("bar", nil), `Unable to get an item of non-array "foo?.bar".`},
		{`foo?.bar["baz"].qux.quux`, el.NewObject("Foo").WithProperty("bar", map[string]any{"baz": nil}), `Unable to get property "qux" of non-object "foo?.bar["baz"]".`},
		{"foo?.[0].bar", []any{nil}, `Unable to get property "bar" of non-object "foo?.[0]".`},
	}

	for _, tc := range nullSafeFail {
		t.Run("nullsafe_fail/"+tc.expr, func(t *testing.T) {
			t.Parallel()
			parsed, err := engine.Parse(tc.expr, []string{"foo"})
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.expr, err)
			}
			// First evaluate with nil (short-circuits cleanly).
			if got, err := engine.EvaluateParsed(parsed, map[string]any{"foo": nil}); err != nil || got != nil {
				t.Fatalf("first eval with nil: got=%v err=%v", got, err)
			}
			// Reusing the same ParsedExpression must still fail for non-nil foo!
			_, err = engine.EvaluateParsed(parsed, map[string]any{"foo": tc.foo})
			if !errors.Is(err, el.ErrRuntime) || err.Error() != tc.wantMsg {
				t.Errorf("second eval err = %v, want %q", err, tc.wantMsg)
			}
		})
	}

	strictAA := &strictArrayAccess{}
	coalesceOK := []struct {
		expr string
		foo  any
	}{
		{`bar ?? "default"`, nil},
		{`foo.bar ?? "default"`, nil},
		{`foo.bar.baz ?? "default"`, nil},
		{`foo.bar[0] ?? "default"`, nil},
		{`foo?.bar.baz() ?? "default"`, nil},
		{`foo.bar.baz ?? "default"`, el.NewObject("Foo").WithProperty("bar", nil)},
		{`foo.bar ?? foo.baz ?? "default"`, nil},
		{`foo[0] ?? "default"`, []any{}},
		{`foo["bar"] ?? "default"`, map[string]any{"bar": nil}},
		{`foo["baz"] ?? "default"`, map[string]any{"bar": nil}},
		{`foo["bar"]["baz"] ?? "default"`, map[string]any{"bar": nil}},
		{`foo["bar"].baz ?? "default"`, map[string]any{"bar": nil}},
		{`foo.bar().baz ?? "default"`, objWithNilMethod},
		{`foo.bar ?? "default"`, "foo"},
		{`foo.bar ?? "default"`, int64(123)},
		{`foo["bar"] ?? "default"`, "foo"},
		{`foo[0] ?? "default"`, int64(123)},
		{`foo?.["bar"] ?? "default"`, nil},
		{`foo?.["bar"] ?? "default"`, []any{}},
		{`foo?.["bar"] ?? "default"`, strictAA},
		{`foo?.["bar"]?.["baz"] ?? "default"`, map[string]any{"bar": nil}},
		{`foo?.["bar"].baz() ?? "default"`, nil},
		{`foo.bar?.["baz"] ?? "default"`, el.NewObject("Empty")},
	}

	for _, tc := range coalesceOK {
		t.Run("coalesce_ok/"+tc.expr, func(t *testing.T) {
			t.Parallel()
			got, err := engine.Evaluate(tc.expr, map[string]any{"foo": tc.foo})
			if err != nil {
				t.Fatalf("Evaluate(%q) err: %v", tc.expr, err)
			}
			if got != "default" {
				t.Errorf("Evaluate(%q) = %#v, want %q", tc.expr, got, "default")
			}
		})
	}

	// Preserves falsy non-null values and string offset.
	preserves := []struct {
		expr string
		foo  any
		want any
	}{
		{`foo?.["bar"] ?? "default"`, map[string]any{"bar": false}, false},
		{`foo?.["bar"] ?? "default"`, map[string]any{"bar": int64(0)}, int64(0)},
		{`foo?.["bar"] ?? "default"`, map[string]any{"bar": ""}, ""},
		{`foo?.[0] ?? "default"`, "foo", "f"},
	}
	for _, tc := range preserves {
		got, err := engine.Evaluate(tc.expr, map[string]any{"foo": tc.foo})
		if err != nil || got != tc.want {
			t.Errorf("Evaluate(%q) = (%#v, %v), want (%#v, nil)", tc.expr, got, err, tc.want)
		}
	}

	// Null coalescing does NOT silence object-without-ArrayAccess or method calls on non-object or key errors.
	coalesceFail := []struct {
		expr    string
		values  map[string]any
		wantMsg string
	}{
		{`foo["bar"] ?? "default"`, map[string]any{"foo": el.NewObject("Std")}, `Unable to get an item of non-array "foo".`},
		{`foo?.["bar"] ?? "default"`, map[string]any{"foo": el.NewObject("Std")}, `Unable to get an item of non-array "foo".`},
		{`foo?.["bar"].baz() ?? "default"`, map[string]any{"foo": map[string]any{"bar": nil}}, `Unable to call method "baz" of non-object "foo?.["bar"]".`},
		{`foo.bar.baz() ?? "default"`, map[string]any{"foo": nil}, `Unable to get property "bar" of non-object "foo".`},
		{`foo[bar.baz] ?? "default"`, map[string]any{"foo": map[string]any{"a": 1}, "bar": nil}, `Unable to get property "baz" of non-object "bar".`},
	}
	for _, tc := range coalesceFail {
		_, err := engine.Evaluate(tc.expr, tc.values)
		if !errors.Is(err, el.ErrRuntime) || err.Error() != tc.wantMsg {
			t.Errorf("Evaluate(%q) err = %v, want %q", tc.expr, err, tc.wantMsg)
		}
	}
}

type strictArrayAccess struct{}

func (*strictArrayAccess) OffsetExists(any) bool      { return false }
func (*strictArrayAccess) OffsetGet(any) (any, error) { return nil, errors.New("missing key") }

func TestDivisionAndModuloByZero(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	if _, err := engine.Evaluate("1 / 0", nil); !errors.Is(err, el.ErrDivisionByZero) {
		t.Errorf("1/0 err = %v, want ErrDivisionByZero", err)
	}
	if _, err := engine.Evaluate("1 % 0", nil); !errors.Is(err, el.ErrDivisionByZero) {
		t.Errorf("1%%0 err = %v, want ErrDivisionByZero", err)
	}
}

func TestCustomFunctionsProvidersAndLock(t *testing.T) {
	t.Parallel()

	provider := el.ProviderFunc(func() []el.Function {
		return []el.Function{
			el.NewFunction("upper", func(_ context.Context, _ map[string]any, args []any) (any, error) {
				if len(args) != 1 {
					return nil, errors.New("expected 1 arg")
				}
				s, _ := args[0].(string)
				return strings.ToUpper(s), nil
			}),
		}
	})

	engine, err := el.New(el.WithProvider(provider))
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	if err := engine.Register("double", func(_ context.Context, _ map[string]any, args []any) (any, error) {
		return args[0].(int64) * 2, nil
	}); err != nil {
		t.Fatalf("Register(): %v", err)
	}

	got, err := engine.Evaluate(`upper("ok") ~ ":" ~ double(21)`, nil)
	if err != nil {
		t.Fatalf("Evaluate(): %v", err)
	}
	if got != "OK:42" {
		t.Errorf("got %#v, want %q", got, "OK:42")
	}

	// Registering after evaluation must return ErrLocked.
	if err := engine.Register("late", func(context.Context, map[string]any, []any) (any, error) { return nil, nil }); !errors.Is(err, el.ErrLocked) {
		t.Errorf("late Register err = %v, want ErrLocked", err)
	}
	if err := engine.RegisterProvider(provider); !errors.Is(err, el.ErrLocked) {
		t.Errorf("late RegisterProvider err = %v, want ErrLocked", err)
	}
}

type recordingCache struct {
	mu   sync.Mutex
	data map[string]*el.ParsedExpression
	gets []string
	sets []string
}

func (c *recordingCache) Get(key string) (*el.ParsedExpression, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gets = append(c.gets, key)
	v, ok := c.data[key]
	return v, ok
}

func (c *recordingCache) Set(key string, expr *el.ParsedExpression) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sets = append(c.sets, key)
	c.data[key] = expr
}

func TestCachingAndLRUAndFlagsIsolation(t *testing.T) {
	t.Parallel()

	rc := &recordingCache{data: make(map[string]*el.ParsedExpression)}
	engine, err := el.New(el.WithCache(rc))
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	// Cache key must match Symfony's rawurlencode('1 + 1//') => '1%20%2B%201%2F%2F'.
	p1, err := engine.Parse("1 + 1", nil)
	if err != nil {
		t.Fatalf("Parse 1: %v", err)
	}
	p2, err := engine.Parse("1 + 1", nil)
	if err != nil {
		t.Fatalf("Parse 2: %v", err)
	}
	if p1 != p2 {
		t.Fatalf("expected same cached *ParsedExpression pointer")
	}
	if len(rc.gets) != 1 || rc.gets[0] != "1%20%2B%201%2F%2F" {
		t.Errorf("unexpected external cache gets: %v", rc.gets)
	}

	// Names order must not produce duplicate cache entries.
	rc2 := &recordingCache{data: make(map[string]*el.ParsedExpression)}
	e2, err := el.New(el.WithCache(rc2))
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	if _, err := e2.Parse("a + b", []string{"b", "a"}); err != nil {
		t.Fatalf("Parse b,a: %v", err)
	}
	if _, err := e2.Parse("a + b", []string{"a", "b"}); err != nil {
		t.Fatalf("Parse a,b: %v", err)
	}
	if len(rc2.gets) != 1 {
		t.Errorf("expected 1 external cache lookup for reordered names, got %d", len(rc2.gets))
	}

	// Parse with IgnoreUnknownVariables must NOT pollute default strict Parse.
	if _, err := e2.ParseWithFlags("x + 1", nil, el.IgnoreUnknownVariables); err != nil {
		t.Fatalf("ParseWithFlags: %v", err)
	}
	if _, err := e2.Parse("x + 1", nil); !errors.Is(err, el.ErrSyntax) {
		t.Errorf("expected ErrSyntax for strict parse after IgnoreUnknownVariables, got %v", err)
	}

	// LRU eviction: capacity 4, touch "0" so "1" is evicted when "4" arrives.
	rc3 := &recordingCache{data: make(map[string]*el.ParsedExpression)}
	limits := el.DefaultLimits()
	limits.MaxCacheEntries = 4
	e3, err := el.New(el.WithLimits(limits), el.WithCache(rc3))
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	for i := range 4 {
		if _, err := e3.Parse(strconv.Itoa(i), nil); err != nil {
			t.Fatalf("Parse(%d): %v", i, err)
		}
	}
	_, _ = e3.Parse("0", nil) // promote 0 to MRU
	_, _ = e3.Parse("4", nil) // evicts 1
	rc3.gets = nil
	_, _ = e3.Parse("0", nil)
	_, _ = e3.Parse("4", nil)
	if len(rc3.gets) != 0 {
		t.Errorf("expected 0 external gets for 0 and 4, got %v", rc3.gets)
	}
	_, _ = e3.Parse("1", nil)
	if len(rc3.gets) != 1 {
		t.Errorf("expected evicted key 1 to hit external cache, got %v", rc3.gets)
	}
}

func TestConcurrentEvaluationSafety(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	parsed, err := engine.Parse(`foo?.bar.baz ?? fallback`, []string{"foo", "fallback"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	var wg sync.WaitGroup
	var errCount atomic.Int64
	for i := range 32 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 50 {
				var foo any
				want := "fb"
				if (id+j)%2 == 0 {
					foo = el.NewObject("Foo").WithProperty("bar", el.NewObject("Bar").WithProperty("baz", "ok"))
					want = "ok"
				}
				got, err := engine.EvaluateParsed(parsed, map[string]any{"foo": foo, "fallback": "fb"})
				if err != nil || got != want {
					errCount.Add(1)
				}
			}
		}(i)
	}
	wg.Wait()
	if errCount.Load() != 0 {
		t.Fatalf("concurrent evaluation had %d mismatches/errors", errCount.Load())
	}
}
