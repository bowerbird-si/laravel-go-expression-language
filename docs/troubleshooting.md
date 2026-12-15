# Troubleshooting

Diagnose common syntax, runtime, regex, type, lock, and resource-limit errors with the sentinel values to match and how to fix each failure.

## Error sentinels

Test returned errors with `errors.Is`:

| Sentinel | Typical cause | Fix |
| --- | --- | --- |
| `ErrSyntax` | Malformed token, unclosed bracket/comment, unknown variable or function, invalid regex delimiter | Inspect the `*SyntaxError` message (`Cursor`, `Suggestion`); pass all allowed variable names to `Parse`/`Lint` or register missing functions |
| `ErrRuntime` | Property/method access on `nil` or non-object, missing method, undefined array key, denied constant, invalid UTF-8 on `/u` regex | Guard nullable chains with `?.` or `??`; expose properties/methods via `*Object`, `PropertyResolver`, or `MethodInvoker`; allow-list constants in `ConstantFunctionProvider` |
| `ErrDivisionByZero` | Division (`/`) or modulo (`%`) by zero | Guard the divisor with a ternary (`b != 0 ? a / b : 0`) |
| `ErrType` | Non-array right-hand side of `in`/`not in`, non-numeric arithmetic operand, non-enum constant passed to `enum()`, wrong function arity | Validate operand types or coerce explicitly before passing values |
| `ErrLocked` | Calling `Register`, `AddFunction`, or `RegisterProvider` after `Parse`, `Lint`, or `Evaluate` | Register all functions and providers before first use, or pass them via `WithFunction` / `WithProvider` to `New` |
| `ErrLimitExceeded` | Expression exceeded `MaxExpressionLength`, `MaxTokens`, `MaxNestingDepth`, `MaxNodes`, `MaxSteps`, `MaxMemoryBytes`, `MaxRangeLength`, `MaxStringLength`, `MaxRegexLength`, or `MaxRegexInputBytes` | Reject abusive untrusted input, or raise the specific bound via `WithLimits` for trusted expressions |
| `ErrRegexUnsupported` | PCRE pattern uses backreferences (`\1`) or lookarounds (`(?=...)`) not supported by RE2 | Rewrite the pattern without backtracking constructs, or combine `contains` / `starts with` / `ends with` with `and` / `not` |
| `ErrInvalidConfig` | Negative or out-of-range `Limits`, nil function evaluator, or bare class name in `ConstantFunctionProvider` | Keep every `Limits` field within its valid range; use `ClassName::*` instead of `ClassName` |

## Common symptoms

### `Unable to get property "foo" of non-object "bar"` when passing a Go struct or `map[string]any`

**Cause:** Plain Go structs are not inspected via reflection, and `map[string]any` represents a PHP array (indexed with `bar["foo"]`), not an object.

**Fix:** Use `bar["foo"]` for maps, or wrap exposed fields in `expressionlanguage.NewObject("Bar").WithProperty("foo", val)` (or implement `PropertyResolver`).

### `The function "constant" does not exist`

**Cause:** Unrestricted `constant()` and `enum()` are not registered by default.

**Fix:** Construct `NewConstantFunctionProvider(values, allowedPatterns)` and register it with `WithProvider` (or set `cfg.Constants` and `cfg.AllowedConstants` in `laravelexpression.Config`).

### `matches` returns `1` instead of `true`

**Cause:** Symfony's `matches` operator returns PHP's `preg_match()` integer result (`1` or `0`).

**Fix:** Compare explicitly (`(s matches "/foo/") == 1`) or use it in boolean context (`s matches "/foo/" and other`), where `1` is truthy and `0` is falsy.
