package expressionlanguage_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

type fixtureManifest struct {
	FormatVersion int            `json:"format_version"`
	TotalCases    int            `json:"total_cases"`
	Files         map[string]int `json:"files"`
}

type fixtureGroup struct {
	Schema int           `json:"schema"`
	Group  string        `json:"group"`
	Cases  []fixtureCase `json:"cases"`
}

type fixtureCase struct {
	ID  string          `json:"id"`
	In  json.RawMessage `json:"in"`
	Out json.RawMessage `json:"out"`
}

type fixtureInput struct {
	Fn                       string                     `json:"fn"`
	Expression               string                     `json:"expression"`
	Names                    json.RawMessage            `json:"names"`
	Flags                    []string                   `json:"flags"`
	Values                   map[string]json.RawMessage `json:"values"`
	UseCustomProvider        bool                       `json:"use_custom_provider"`
	AllowedConstants         *[]string                  `json:"allowed_constants"`
	ReuseParsedWithNullFirst bool                       `json:"reuse_parsed_with_null_first"`
	After                    string                     `json:"after"`
	Method                   string                     `json:"method"`
	Calls                    []fixtureCacheCall         `json:"calls"`
	FillCount                int                        `json:"fill_count"`
	TouchBeforeEvict         []json.RawMessage          `json:"touch_before_evict"`
	EvictTrigger             json.RawMessage            `json:"evict_trigger"`
	Probe                    []json.RawMessage          `json:"probe"`
}

type fixtureCacheCall struct {
	Expression string          `json:"expression"`
	Names      json.RawMessage `json:"names"`
	Flags      []string        `json:"flags"`
}

type fixtureOutput struct {
	OK             bool                `json:"ok"`
	ErrorKind      string              `json:"error_kind"`
	Message        string              `json:"message"`
	Tokens         []fixtureToken      `json:"tokens"`
	Dump           string              `json:"dump"`
	Value          json.RawMessage     `json:"value"`
	CacheGetKeys   []string            `json:"cache_get_keys"`
	ProbePoolCalls map[string][]string `json:"probe_pool_calls"`
}

type fixtureToken struct {
	Type   string          `json:"type"`
	Value  json.RawMessage `json:"value"`
	Cursor int             `json:"cursor"`
}

type taggedValue struct {
	T       string          `json:"t"`
	V       json.RawMessage `json:"v"`
	Props   json.RawMessage `json:"props"`
	Methods json.RawMessage `json:"methods"`
	Class   string          `json:"class"`
	Name    string          `json:"name"`
	Value   json.RawMessage `json:"value"`
}

func decodeObjectMap(t *testing.T, id string, raw json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "[]" {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("[%s] decode map %s: %v", id, string(raw), err)
	}
	return m
}

func TestConformanceManifestAndAllPHPFixtures(t *testing.T) {
	t.Parallel()

	dir := filepath.Join("testdata", "conformance")
	rawManifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var manifest fixtureManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		t.Fatalf("unmarshal manifest.json: %v", err)
	}
	if manifest.TotalCases == 0 {
		t.Fatal("manifest reports 0 cases")
	}

	totalRun := 0
	for filename, expectedCount := range manifest.Files {
		raw, err := os.ReadFile(filepath.Join(dir, filename))
		if err != nil {
			t.Fatalf("read %s: %v", filename, err)
		}
		var grp fixtureGroup
		if err := json.Unmarshal(raw, &grp); err != nil {
			t.Fatalf("unmarshal %s: %v", filename, err)
		}
		if len(grp.Cases) != expectedCount {
			t.Fatalf("%s has %d cases, manifest says %d", filename, len(grp.Cases), expectedCount)
		}
		totalRun += len(grp.Cases)

		for _, fc := range grp.Cases {
			fc := fc
			t.Run(grp.Group+"/"+fc.ID, func(t *testing.T) {
				t.Parallel()
				runConformanceCase(t, fc)
			})
		}
	}

	if totalRun != manifest.TotalCases {
		t.Fatalf("ran %d cases, manifest total_cases = %d", totalRun, manifest.TotalCases)
	}
}

func runConformanceCase(t *testing.T, fc fixtureCase) {
	t.Helper()

	var in fixtureInput
	if err := json.Unmarshal(fc.In, &in); err != nil {
		t.Fatalf("[%s] unmarshal in: %v", fc.ID, err)
	}
	var out fixtureOutput
	if err := json.Unmarshal(fc.Out, &out); err != nil {
		t.Fatalf("[%s] unmarshal out: %v", fc.ID, err)
	}

	switch in.Fn {
	case "tokenize":
		runTokenizeCase(t, fc.ID, in, out)
	case "parse_dump":
		runParseDumpCase(t, fc.ID, in, out)
	case "lint":
		runLintCase(t, fc.ID, in, out)
	case "evaluate":
		runEvaluateCase(t, fc.ID, in, out)
	case "constant_provider_init":
		runConstantProviderInitCase(t, fc.ID, in, out)
	case "register_after_use":
		runRegisterAfterUseCase(t, fc.ID, in, out)
	case "cache_key":
		runCacheKeyCase(t, fc.ID, in, out)
	case "cache_lru":
		runCacheLRUCase(t, fc.ID, in, out)
	default:
		t.Fatalf("[%s] unknown fixture fn %q", fc.ID, in.Fn)
	}
}

func runTokenizeCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	lexer := el.NewLexer()
	stream, err := lexer.Tokenize(in.Expression)
	if !out.OK {
		assertErrorKind(t, id, err, out.ErrorKind, out.Message)
		return
	}
	if err != nil {
		t.Fatalf("[%s] Tokenize(%q) unexpected error: %v", id, in.Expression, err)
	}
	got := stream.Tokens()
	if len(got) != len(out.Tokens) {
		t.Fatalf("[%s] token count = %d, want %d\ngot: %v", id, len(got), len(out.Tokens), got)
	}
	for i, wantTok := range out.Tokens {
		if string(got[i].Type) != wantTok.Type {
			t.Errorf("[%s] token[%d].Type = %q, want %q", id, i, got[i].Type, wantTok.Type)
		}
		if got[i].Cursor != wantTok.Cursor {
			t.Errorf("[%s] token[%d].Cursor = %d, want %d", id, i, got[i].Cursor, wantTok.Cursor)
		}
		wantVal := decodeTaggedOutput(t, id, wantTok.Value)
		if !valuesEqualStrict(got[i].Value, wantVal) {
			t.Errorf("[%s] token[%d].Value = %#v (%T), want %#v (%T)", id, i, got[i].Value, got[i].Value, wantVal, wantVal)
		}
	}
}

func runParseDumpCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	engine, err := buildConformanceEngine(in)
	if err != nil {
		if !out.OK {
			assertErrorKind(t, id, err, out.ErrorKind, out.Message)
			return
		}
		t.Fatalf("[%s] buildConformanceEngine: %v", id, err)
	}
	names, aliases := decodeNames(t, id, in.Names)
	flags := decodeFlags(t, id, in.Flags)
	parsed, err := engine.ParseWithAliases(in.Expression, names, aliases, flags)
	if !out.OK {
		assertErrorKind(t, id, err, out.ErrorKind, out.Message)
		return
	}
	if err != nil {
		t.Fatalf("[%s] Parse(%q) unexpected error: %v", id, in.Expression, err)
	}
	if got := parsed.Dump(); got != out.Dump {
		t.Errorf("[%s] Dump() = %q, want %q", id, got, out.Dump)
	}
}

func runLintCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	engine, err := buildConformanceEngine(in)
	if err != nil {
		if !out.OK {
			assertErrorKind(t, id, err, out.ErrorKind, out.Message)
			return
		}
		t.Fatalf("[%s] buildConformanceEngine: %v", id, err)
	}
	names, _ := decodeNames(t, id, in.Names)
	flags := decodeFlags(t, id, in.Flags)
	err = engine.LintWithFlags(in.Expression, names, flags)
	if !out.OK {
		assertErrorKind(t, id, err, out.ErrorKind, out.Message)
		return
	}
	if err != nil {
		t.Fatalf("[%s] Lint(%q) unexpected error: %v", id, in.Expression, err)
	}
}

func runEvaluateCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	engine, err := buildConformanceEngine(in)
	if err != nil {
		if !out.OK {
			assertErrorKind(t, id, err, out.ErrorKind, out.Message)
			return
		}
		t.Fatalf("[%s] buildConformanceEngine: %v", id, err)
	}

	values := make(map[string]any, len(in.Values))
	names := make([]string, 0, len(in.Values))
	for k, raw := range in.Values {
		values[k] = decodeTaggedInput(t, id, raw)
		names = append(names, k)
	}

	var result any
	if in.ReuseParsedWithNullFirst {
		parsed, parseErr := engine.Parse(in.Expression, names)
		if parseErr != nil {
			err = parseErr
		} else {
			nullVals := make(map[string]any, len(names))
			for _, n := range names {
				nullVals[n] = nil
			}
			_, _ = engine.EvaluateParsed(parsed, nullVals)
			result, err = engine.EvaluateParsed(parsed, values)
		}
	} else {
		result, err = engine.Evaluate(in.Expression, values)
	}

	if !out.OK {
		assertErrorKind(t, id, err, out.ErrorKind, out.Message)
		return
	}
	if err != nil {
		t.Fatalf("[%s] Evaluate(%q) unexpected error: %v", id, in.Expression, err)
	}
	want := decodeTaggedOutput(t, id, out.Value)
	if !valuesEqualStrict(result, want) {
		t.Errorf("[%s] Evaluate(%q) = %#v (%T), want %#v (%T)", id, in.Expression, result, result, want, want)
	}
}

func runConstantProviderInitCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	var patterns []string
	if in.AllowedConstants != nil {
		patterns = *in.AllowedConstants
	}
	_, err := el.NewConstantFunctionProvider(fixtureConstantTable(), patterns)
	if !out.OK {
		assertErrorKind(t, id, err, out.ErrorKind, out.Message)
		return
	}
	if err != nil {
		t.Fatalf("[%s] NewConstantFunctionProvider unexpected err: %v", id, err)
	}
}

func runRegisterAfterUseCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	engine, err := el.New()
	if err != nil {
		t.Fatalf("[%s] New: %v", id, err)
	}
	switch in.After {
	case "parse":
		if _, err := engine.Parse("1 + 1", nil); err != nil {
			t.Fatalf("[%s] Parse: %v", id, err)
		}
	case "evaluate":
		if _, err := engine.Evaluate("1 + 1", nil); err != nil {
			t.Fatalf("[%s] Evaluate: %v", id, err)
		}
	default:
		t.Fatalf("[%s] unknown after %q", id, in.After)
	}

	noop := func(context.Context, map[string]any, []any) (any, error) { return int64(1), nil }
	switch in.Method {
	case "register":
		err = engine.Register("fn", noop)
	case "addFunction":
		err = engine.AddFunction(el.NewFunction("fn", noop))
	case "registerProvider":
		err = engine.RegisterProvider(customFixtureProvider())
	default:
		t.Fatalf("[%s] unknown method %q", id, in.Method)
	}

	if !out.OK {
		assertErrorKind(t, id, err, out.ErrorKind, out.Message)
		return
	}
	if err != nil {
		t.Fatalf("[%s] unexpected err: %v", id, err)
	}
}

type tracePoolCache struct {
	mu    sync.Mutex
	store map[string]*el.ParsedExpression
	gets  []string
	calls []string
}

func (c *tracePoolCache) Get(key string) (*el.ParsedExpression, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gets = append(c.gets, key)
	c.calls = append(c.calls, "getItem")
	v, ok := c.store[key]
	return v, ok
}

func (c *tracePoolCache) Set(key string, expr *el.ParsedExpression) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "save")
	c.store[key] = expr
}

func runCacheKeyCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	pool := &tracePoolCache{store: make(map[string]*el.ParsedExpression)}
	engine, err := el.New(el.WithCache(pool))
	if err != nil {
		t.Fatalf("[%s] New: %v", id, err)
	}
	for _, call := range in.Calls {
		names, aliases := decodeNames(t, id, call.Names)
		flags := decodeFlags(t, id, call.Flags)
		if _, err := engine.ParseWithAliases(call.Expression, names, aliases, flags); err != nil {
			t.Fatalf("[%s] Parse(%q): %v", id, call.Expression, err)
		}
	}
	if !reflect.DeepEqual(pool.gets, out.CacheGetKeys) {
		t.Errorf("[%s] cache_get_keys = %#v, want %#v", id, pool.gets, out.CacheGetKeys)
	}
}

func runCacheLRUCase(t *testing.T, id string, in fixtureInput, out fixtureOutput) {
	pool := &tracePoolCache{store: make(map[string]*el.ParsedExpression)}
	engine, err := el.New(el.WithCache(pool))
	if err != nil {
		t.Fatalf("[%s] New: %v", id, err)
	}
	for i := 0; i < in.FillCount; i++ {
		if _, err := engine.Parse(strconv.Itoa(i), nil); err != nil {
			t.Fatalf("[%s] fill %d: %v", id, i, err)
		}
	}
	for _, raw := range in.TouchBeforeEvict {
		expr := jsonScalarToString(raw)
		if _, err := engine.Parse(expr, nil); err != nil {
			t.Fatalf("[%s] touch %q: %v", id, expr, err)
		}
	}
	trig := jsonScalarToString(in.EvictTrigger)
	if _, err := engine.Parse(trig, nil); err != nil {
		t.Fatalf("[%s] evict trigger %q: %v", id, trig, err)
	}

	gotProbes := make(map[string][]string, len(in.Probe))
	for _, raw := range in.Probe {
		expr := jsonScalarToString(raw)
		pool.calls = nil
		if _, err := engine.Parse(expr, nil); err != nil {
			t.Fatalf("[%s] probe %q: %v", id, expr, err)
		}
		if len(pool.calls) == 0 {
			gotProbes[expr] = []string{}
		} else {
			gotProbes[expr] = append([]string(nil), pool.calls...)
		}
	}

	if !reflect.DeepEqual(gotProbes, out.ProbePoolCalls) {
		t.Errorf("[%s] probe_pool_calls = %#v, want %#v", id, gotProbes, out.ProbePoolCalls)
	}
}

func jsonScalarToString(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return strconv.FormatInt(n, 10)
	}
	return strings.TrimSpace(string(raw))
}

func fixtureConstantTable() map[string]any {
	return map[string]any{
		"PHP_VERSION":                  "8.5.12",
		"PHP_EOL":                      "\n",
		"E_ALL":                        int64(30719),
		"FixtureConstants::ROLE_ADMIN": "admin",
		"FixtureConstants::ROLE_USER":  "user",
		"FixtureConstants::SECRET":     "secret",
		"FixtureUnitEnum::Alpha":       el.NewUnitEnumCase("FixtureUnitEnum", "Alpha"),
		"FixtureUnitEnum::Beta":        el.NewUnitEnumCase("FixtureUnitEnum", "Beta"),
		"FixtureBackedEnum::Active":    el.NewBackedEnumCase("FixtureBackedEnum", "Active", "active"),
		"FixtureBackedEnum::Disabled":  el.NewBackedEnumCase("FixtureBackedEnum", "Disabled", "disabled"),
	}
}

func customFixtureProvider() el.Provider {
	return el.ProviderFunc(func() []el.Function {
		return []el.Function{
			el.NewFunction("identity", func(_ context.Context, _ map[string]any, args []any) (any, error) {
				if len(args) != 1 {
					return nil, errors.New("identity expects 1 arg")
				}
				return args[0], nil
			}),
			el.NewFunction("upper", func(_ context.Context, _ map[string]any, args []any) (any, error) {
				if len(args) != 1 {
					return nil, errors.New("upper expects 1 arg")
				}
				s, _ := args[0].(string)
				return strings.ToUpper(s), nil
			}),
			el.NewFunction("add_with_ctx", func(_ context.Context, values map[string]any, args []any) (any, error) {
				if len(args) != 1 {
					return nil, errors.New("add_with_ctx expects 1 arg")
				}
				a, _ := args[0].(int64)
				var offset int64
				if v, ok := values["offset"]; ok {
					offset, _ = v.(int64)
				}
				return a + offset, nil
			}),
			el.NewFunction("join_args", func(_ context.Context, _ map[string]any, args []any) (any, error) {
				parts := make([]string, len(args))
				for i, a := range args {
					parts[i], _ = a.(string)
				}
				return strings.Join(parts, "-"), nil
			}),
		}
	})
}

func buildConformanceEngine(in fixtureInput) (*el.ExpressionLanguage, error) {
	var opts []el.Option
	if in.UseCustomProvider {
		opts = append(opts, el.WithProvider(customFixtureProvider()))
	}
	if in.AllowedConstants != nil {
		cp, err := el.NewConstantFunctionProvider(fixtureConstantTable(), *in.AllowedConstants)
		if err != nil {
			return nil, err
		}
		opts = append(opts, el.WithProvider(cp))
	}
	return el.New(opts...)
}

func decodeFlags(t *testing.T, id string, names []string) el.ParseFlags {
	t.Helper()
	var f el.ParseFlags
	for _, name := range names {
		switch name {
		case "IGNORE_UNKNOWN_VARIABLES":
			f |= el.IgnoreUnknownVariables
		case "IGNORE_UNKNOWN_FUNCTIONS":
			f |= el.IgnoreUnknownFunctions
		default:
			t.Fatalf("[%s] unknown flag %q", id, name)
		}
	}
	return f
}

func decodeNames(t *testing.T, id string, raw json.RawMessage) ([]string, map[string]string) {
	t.Helper()
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	var obj map[string]string
	if err := json.Unmarshal(raw, &obj); err == nil {
		// In PHP, ['B' => 'b', '0' => 'a'] maps compiled/alias target -> expression name,
		// while numeric keys ('0', '1') are plain unaliased variable names.
		var names []string
		aliases := make(map[string]string)
		for k, exprName := range obj {
			if _, err := strconv.Atoi(k); err == nil {
				names = append(names, exprName)
			} else {
				aliases[exprName] = k
			}
		}
		return names, aliases
	}
	t.Fatalf("[%s] unsupported names JSON: %s", id, string(raw))
	return nil, nil
}

type fixtureObject struct {
	props   map[string]any
	methods map[string]fixtureMethodSpec
	counter int64
}

type fixtureMethodSpec struct {
	kind       string // "counter", "fail", "dispatch", "const"
	constVal   any
	cases      []fixtureDispatchCase
	hasDefault bool
	defaultVal any
}

type fixtureDispatchCase struct {
	args []any
	ret  any
}

func (o *fixtureObject) ResolveProperty(name string) (any, bool, error) {
	if v, ok := o.props[name]; ok {
		return v, true, nil
	}
	// FixtureObject::__get returns null for unknown properties.
	return nil, true, nil
}

func (o *fixtureObject) InvokeMethod(_ context.Context, name string, args []any) (any, bool, error) {
	spec, ok := o.methods[name]
	if !ok {
		return nil, false, nil
	}
	switch spec.kind {
	case "counter":
		o.counter++
		return o.counter, true, nil
	case "fail":
		return nil, true, errors.New("Short-circuit violated: fail() was called.")
	case "dispatch":
		for _, c := range spec.cases {
			if len(c.args) == len(args) {
				matched := true
				for i := range args {
					if !valuesEqualStrict(args[i], c.args[i]) {
						matched = false
						break
					}
				}
				if matched {
					return c.ret, true, nil
				}
			}
		}
		if spec.hasDefault {
			return spec.defaultVal, true, nil
		}
		return nil, true, fmt.Errorf("unexpected arguments for method %q", name)
	default:
		return spec.constVal, true, nil
	}
}

func decodeTaggedInput(t *testing.T, id string, raw json.RawMessage) any {
	t.Helper()
	var tv taggedValue
	if err := json.Unmarshal(raw, &tv); err != nil {
		t.Fatalf("[%s] decode input %s: %v", id, string(raw), err)
	}
	switch tv.T {
	case "null":
		return nil
	case "bool":
		var b bool
		_ = json.Unmarshal(tv.V, &b)
		return b
	case "int":
		var n int64
		_ = json.Unmarshal(tv.V, &n)
		return n
	case "float":
		return decodeFloatValue(tv.V)
	case "string":
		var s string
		_ = json.Unmarshal(tv.V, &s)
		return s
	case "list":
		var items []json.RawMessage
		_ = json.Unmarshal(tv.V, &items)
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = decodeTaggedInput(t, id, item)
		}
		return out
	case "map":
		var entries [][]json.RawMessage
		_ = json.Unmarshal(tv.V, &entries)
		allStrings := true
		tmp := make(map[any]any, len(entries))
		for _, pair := range entries {
			k := decodeTaggedInput(t, id, pair[0])
			v := decodeTaggedInput(t, id, pair[1])
			if _, ok := k.(string); !ok {
				allStrings = false
			}
			tmp[k] = v
		}
		if allStrings && len(tmp) > 0 {
			sm := make(map[string]any, len(tmp))
			for k, v := range tmp {
				sm[k.(string)] = v
			}
			return sm
		}
		return tmp
	case "std_object":
		obj := el.NewObject("stdClass")
		for k, v := range decodeObjectMap(t, id, tv.Props) {
			obj.WithProperty(k, decodeTaggedInput(t, id, v))
		}
		return obj
	case "strict_object":
		obj := el.NewObject("StrictFixtureObject").
			WithProperty("foo", nil).
			WithProperty("bar", nil).
			WithMethod("bar", func(context.Context, []any) (any, error) { return nil, nil }).
			WithMethod("add", func(_ context.Context, args []any) (any, error) {
				return args[0].(int64) + args[1].(int64), nil
			}).
			WithMethod("echo_arg", func(_ context.Context, args []any) (any, error) {
				return args[0], nil
			}).
			WithMethod("not", func(context.Context, []any) (any, error) { return true, nil })
		for k, v := range decodeObjectMap(t, id, tv.Props) {
			obj.WithProperty(k, decodeTaggedInput(t, id, v))
		}
		return obj
	case "object":
		propsMap := decodeObjectMap(t, id, tv.Props)
		methodsMap := decodeObjectMap(t, id, tv.Methods)
		fo := &fixtureObject{
			props:   make(map[string]any, len(propsMap)),
			methods: make(map[string]fixtureMethodSpec, len(methodsMap)),
		}
		for k, v := range propsMap {
			fo.props[k] = decodeTaggedInput(t, id, v)
		}
		for k, rawM := range methodsMap {
			var s string
			if err := json.Unmarshal(rawM, &s); err == nil {
				switch s {
				case "__counter__":
					fo.methods[k] = fixtureMethodSpec{kind: "counter"}
					continue
				case "__fail__":
					fo.methods[k] = fixtureMethodSpec{kind: "fail"}
					continue
				}
			}
			var dispatch struct {
				Kind  string `json:"__kind"`
				Cases []struct {
					Args   []json.RawMessage `json:"args"`
					Return json.RawMessage   `json:"return"`
				} `json:"cases"`
				Default json.RawMessage `json:"default"`
			}
			if err := json.Unmarshal(rawM, &dispatch); err == nil && dispatch.Kind == "dispatch" {
				spec := fixtureMethodSpec{kind: "dispatch"}
				for _, c := range dispatch.Cases {
					args := make([]any, len(c.Args))
					for i, a := range c.Args {
						args[i] = decodeTaggedInput(t, id, a)
					}
					spec.cases = append(spec.cases, fixtureDispatchCase{
						args: args,
						ret:  decodeTaggedInput(t, id, c.Return),
					})
				}
				if len(dispatch.Default) > 0 {
					spec.hasDefault = true
					spec.defaultVal = decodeTaggedInput(t, id, dispatch.Default)
				}
				fo.methods[k] = spec
				continue
			}
			fo.methods[k] = fixtureMethodSpec{kind: "const", constVal: decodeTaggedInput(t, id, rawM)}
		}
		return fo
	default:
		t.Fatalf("[%s] unknown input tag %q", id, tv.T)
		return nil
	}
}

func decodeTaggedOutput(t *testing.T, id string, raw json.RawMessage) any {
	t.Helper()
	var tv taggedValue
	if err := json.Unmarshal(raw, &tv); err != nil {
		t.Fatalf("[%s] decode output %s: %v", id, string(raw), err)
	}
	switch tv.T {
	case "null":
		return nil
	case "bool":
		var b bool
		_ = json.Unmarshal(tv.V, &b)
		return b
	case "int":
		var n int64
		_ = json.Unmarshal(tv.V, &n)
		return n
	case "float":
		return decodeFloatValue(tv.V)
	case "string":
		var s string
		_ = json.Unmarshal(tv.V, &s)
		return s
	case "list":
		var items []json.RawMessage
		_ = json.Unmarshal(tv.V, &items)
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = decodeTaggedOutput(t, id, item)
		}
		return out
	case "map":
		var entries [][]json.RawMessage
		_ = json.Unmarshal(tv.V, &entries)
		om := el.NewOrderedMap(len(entries))
		for _, pair := range entries {
			k := decodeTaggedOutput(t, id, pair[0])
			v := decodeTaggedOutput(t, id, pair[1])
			om.Set(k, v)
		}
		return om
	case "enum":
		if len(tv.Value) > 0 && string(tv.Value) != "null" {
			return el.NewBackedEnumCase(tv.Class, tv.Name, decodeTaggedOutput(t, id, tv.Value))
		}
		return el.NewUnitEnumCase(tv.Class, tv.Name)
	default:
		t.Fatalf("[%s] unknown output tag %q", id, tv.T)
		return nil
	}
}

func decodeFloatValue(raw json.RawMessage) float64 {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		switch s {
		case "INF":
			return math.Inf(1)
		case "-INF":
			return math.Inf(-1)
		case "NAN":
			return math.NaN()
		}
	}
	var f float64
	_ = json.Unmarshal(raw, &f)
	return f
}

func valuesEqualStrict(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if af, ok := a.(float64); ok {
		bf, ok2 := b.(float64)
		if !ok2 {
			return false
		}
		if math.IsNaN(af) && math.IsNaN(bf) {
			return true
		}
		return af == bf
	}
	if al, ok := a.([]any); ok {
		bl, ok2 := b.([]any)
		if !ok2 || len(al) != len(bl) {
			return false
		}
		for i := range al {
			if !valuesEqualStrict(al[i], bl[i]) {
				return false
			}
		}
		return true
	}
	if am, ok := a.(*el.OrderedMap); ok {
		bm, ok2 := b.(*el.OrderedMap)
		if !ok2 || am.Len() != bm.Len() {
			return false
		}
		ae := am.Entries()
		be := bm.Entries()
		for i := range ae {
			if !valuesEqualStrict(ae[i].Key, be[i].Key) || !valuesEqualStrict(ae[i].Value, be[i].Value) {
				return false
			}
		}
		return true
	}
	if am, ok := a.(map[string]any); ok {
		bm, ok2 := b.(map[string]any)
		if !ok2 || len(am) != len(bm) {
			return false
		}
		for k, va := range am {
			vb, exists := bm[k]
			if !exists || !valuesEqualStrict(va, vb) {
				return false
			}
		}
		return true
	}
	if am, ok := a.(map[any]any); ok {
		bm, ok2 := b.(map[any]any)
		if !ok2 || len(am) != len(bm) {
			return false
		}
		for k, va := range am {
			vb, exists := bm[k]
			if !exists || !valuesEqualStrict(va, vb) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

func assertErrorKind(t *testing.T, id string, err error, wantKind, phpMessage string) {
	t.Helper()
	if err == nil {
		t.Fatalf("[%s] expected error (%s: %q), got nil", id, wantKind, phpMessage)
	}
	var wantSentinel error
	switch wantKind {
	case "SyntaxError":
		wantSentinel = el.ErrSyntax
	case "DivisionByZeroError":
		wantSentinel = el.ErrDivisionByZero
	case "TypeError":
		wantSentinel = el.ErrType
	case "InvalidArgumentException":
		wantSentinel = el.ErrInvalidConfig
	case "LogicException":
		wantSentinel = el.ErrLocked
	case "RuntimeException":
		wantSentinel = el.ErrRuntime
	default:
		t.Fatalf("[%s] unknown expected error_kind %q (got err=%v)", id, wantKind, err)
	}
	if !errors.Is(err, wantSentinel) {
		t.Errorf("[%s] error = %v, want %v (PHP %s: %q)", id, err, wantSentinel, wantKind, phpMessage)
	}
}
