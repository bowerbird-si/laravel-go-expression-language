# Migrating from PHP

Map Symfony ExpressionLanguage 8.2 classes, methods, and custom providers to Go, and review every deliberate difference from PHP.

## Side-by-side example

PHP (`symfony/expression-language`):

```php
use Symfony\Component\ExpressionLanguage\ExpressionLanguage;

$el = new ExpressionLanguage();
$el->register('lower', fn ($s) => "strtolower($s)", fn ($args, $s) => strtolower($s));
$ok = $el->evaluate('lower(user.role) in ["admin", "editor"]', ['user' => $user]);
```

Go (`laravel-go-expression-language`):

```go
el, err := expressionlanguage.New(
	expressionlanguage.WithFunction(expressionlanguage.NewFunction("lower", func(
		_ context.Context, _ map[string]any, args []any,
	) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("lower() expects exactly 1 argument, %d given", len(args))
		}
		s, _ := args[0].(string)
		return strings.ToLower(s), nil
	})),
)
if err != nil {
	return err
}

user := expressionlanguage.NewObject("User").WithProperty("role", "Admin")
ok, err := el.Evaluate(`lower(user.role) in ["admin", "editor"]`, map[string]any{"user": user})
```

## API mapping

| PHP (`symfony/expression-language` 8.2) | Go (`expressionlanguage`) |
| --- | --- |
| `new ExpressionLanguage($cache, $providers)` | `expressionlanguage.New(WithCache(c), WithProvider(p))` |
| `$el->evaluate($expr, $values)` | `el.Evaluate(expr, values)` / `el.EvaluateContext(ctx, expr, values)` |
| `$el->evaluate($parsed, $values)` | `el.EvaluateParsed(parsed, values)` / `el.EvaluateParsedContext(ctx, parsed, values)` |
| `$el->parse($expr, $names, $flags)` | `el.Parse(expr, names)` / `el.ParseWithFlags(expr, names, flags)` |
| `$el->lint($expr, $names, $flags)` | `el.Lint(expr, names)` / `el.LintWithFlags(expr, names, flags)` |
| `$el->register($name, $compiler, $evaluator)` | `el.Register(name, evaluator)` (no PHP compiler callable) |
| `$el->addFunction($fn)` | `el.AddFunction(fn)` |
| `$el->registerProvider($provider)` | `el.RegisterProvider(provider)` |
| `new ConstantFunctionProvider($allowed)` | `NewConstantFunctionProvider(values, allowed)` |
| `Parser::IGNORE_UNKNOWN_VARIABLES` | `expressionlanguage.IgnoreUnknownVariables` |
| `Parser::IGNORE_UNKNOWN_FUNCTIONS` | `expressionlanguage.IgnoreUnknownFunctions` |
| `$parsed->getNodes()->dump()` | `parsed.Dump()` |
| `SyntaxError` | `*SyntaxError` (`errors.Is(err, ErrSyntax)`) |
| `DivisionByZeroError` | `*RuntimeError` (`errors.Is(err, ErrDivisionByZero)`) |
| `RuntimeException` | `*RuntimeError` (`errors.Is(err, ErrRuntime)`) |
| `TypeError` | `*RuntimeError` (`errors.Is(err, ErrType)`) |
| `LogicException` | `errors.Is(err, ErrLocked)` |

## Deliberate differences from PHP

- **No `compile()` or `Compiler`:** PHP's `compile()` emits PHP source code, which has no meaning in Go. Parse expressions once with `Parse` and evaluate the cached `*ParsedExpression` with `EvaluateParsed`.
- **No `CompiledExpressionLanguage` or `dumpCompiled()`:** Generating and requiring PHP files of static methods has no Go equivalent. Pre-parse expressions at startup and reuse the immutable `*ParsedExpression` values.
- **No `SerializedParsedExpression`:** PHP's `SerializedParsedExpression` invokes `unserialize()` on serialized AST objects. Go caches parsed expressions in memory as immutable `*ParsedExpression` values via the built-in LRU or `Cache` interface.
- **No `ExpressionFunction::fromPhp()`:** Go has no runtime lookup of global functions by string name. Register explicit Go callbacks via `NewFunction` or `Register`.
- **No default unrestricted `constant()` or `enum()`:** Deprecated in Symfony 8.2. In Go, `constant()` and `enum()` are available only when you register `NewConstantFunctionProvider(values, allowedPatterns)` with an explicit table of values.
- **Explicit object exposure (no reflection):** Passing an arbitrary Go struct does not expose its fields or methods to expressions. Wrap exposed fields and callbacks in `*Object` or implement `PropertyResolver` / `MethodInvoker`.
- **Linear-time RE2 regex engine (`matches`):** Backreferences (`\1`) and lookarounds (`(?=...)`) are rejected with `ErrRegexUnsupported` so untrusted patterns cannot trigger catastrophic backtracking. Go's RE2 engine always interprets UTF-8 runes rather than raw bytes even without `/u`; add `/u` when you also want strict UTF-8 validation of the pattern and subject. Without `/m` or `/D`, terminal `$` matches before an optional trailing newline (`(?:\n?\z)`) matching PHP PCRE, while non-terminal `$`, inline `(?m)` with default `$`, and `/x` whitespace inside `{...}` quantifiers return `ErrRegexUnsupported`.
- **Strict numeric-string coercion in arithmetic:** Arithmetic operators accept PHP's numeric string grammar (`"42"`, `" 3.14 "`, `"1e5"`). Strings with trailing non-numeric text (such as `"12px"`) return `ErrType` in arithmetic rather than PHP's warning-plus-leading-prefix coercion (loose comparisons follow PHP's own numeric/string comparison rules).
- **Ordered hash literals:** Expression-created associative arrays (`{a: 1, b: 2}`) evaluate to `*OrderedMap` so insertion order is preserved for strict equality (`===`), relational comparison, and `min`/`max`. Native Go `map[string]any` inputs are compared deterministically in sorted key order.
- **Default resource limits:** Expression length, tokens, AST nodes, nesting depth, evaluation steps, range length, string size, memory budget, and regex input size and compiled program complexity are bounded by default. Adjust them with `WithLimits` if your trusted expressions need larger ceilings.
