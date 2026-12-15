# Functions, values, and caching

Register custom functions and providers, expose Go data without reflection, configure allow-listed constants, and cache parsed ASTs.

## Built-in functions

`expressionlanguage.New()` registers three safe built-in functions by default:

- `min(a, b, ...)` and `min(array)`: smallest value using PHP comparison rules.
- `max(a, b, ...)` and `max(array)`: largest value using PHP comparison rules.
- `count(arrayOrCountable)`: item count of a slice, map, or `Countable` value as `int64`.

Pass `expressionlanguage.WithoutDefaultFunctions()` to start with an empty function table. Unrestricted `constant()` and `enum()` are not registered by default; opt in with `ConstantFunctionProvider`.

## Custom functions and providers

Register functions through options at construction time (`WithFunction`, `WithProvider`) or before the first `Parse`, `Lint`, or `Evaluate` call (`Register`, `AddFunction`, `RegisterProvider`):

```go
el, err := expressionlanguage.New(
	expressionlanguage.WithFunction(expressionlanguage.NewFunction("lower", func(
		_ context.Context,
		_ map[string]any,
		args []any,
	) (any, error) {
		if len(args) != 1 {
			return nil, errors.New("lower() expects 1 argument")
		}
		s, _ := args[0].(string)
		return strings.ToLower(s), nil
	})),
)
```

Once `Parse`, `Lint`, or `Evaluate` runs, the function table locks permanently and later registration attempts return `ErrLocked`.

## Exposing constants and enums

Use `NewConstantFunctionProvider(values, allowedPatterns)` to expose explicit constants and `EnumCase` values via `constant()` and `enum()`:

- Patterns match case-sensitively, allow at most one leading backslash, and treat `*` as any characters except `:` (so `*` never crosses `::`).
- `self::`, `static::`, and `parent::` are always denied regardless of allow-list patterns.
- `EnumCase` values created with `NewUnitEnumCase` or `NewBackedEnumCase` expose `.name` (and `.value` for backed enums). Passing a non-enum constant to `enum()` returns `ErrType`.

## Exposing Go objects and collections

The core package never uses `reflect`. Expose structured data through explicit types and interfaces:

| Expression syntax | Supported Go types |
| --- | --- |
| `obj.prop` / `obj?.prop` | `*Object` or any type implementing `PropertyResolver` |
| `obj.method(a, b)` | `*Object` or any type implementing `MethodInvoker` |
| `arr[0]`, `map["k"]`, `str[0]` | `[]any`, `[]string`, `[]int`, `[]int64`, `[]float64`, `[]bool`, `map[string]any`, `map[int]any`, `map[int64]any`, `map[any]any`, `string`, or `ArrayAccess` |
| `count(x)` | Built-in slices/maps or any type implementing `Countable` |

Plain maps are arrays (subscripted with `["key"]`), while `PropertyResolver` / `MethodInvoker` values are objects (accessed with `.prop` / `.method()`). Accessing a property on a plain map fails with `ErrRuntime`, matching PHP.

## Parsing, linting, and caching

- `Parse(expr, names)` returns an immutable `*ParsedExpression` safe to evaluate concurrently across goroutines with `EvaluateParsed` or `EvaluateParsedContext`.
- `Lint(expr, names)` and `LintWithFlags(expr, names, flags)` validate syntax without caching or evaluating. Supported flags are `IgnoreUnknownVariables` and `IgnoreUnknownFunctions`.
- Parsed expressions are cached in a built-in mutex-protected LRU cache capped at `Limits.MaxCacheEntries` (default `1024`). Pass `WithCache(cache)` to add a secondary external `Cache`, or `WithoutCache()` to disable the in-memory LRU.
- Cache keys sort variable names so `["a", "b"]` and `["b", "a"]` share one entry, while distinct `ParseFlags` stay isolated.
