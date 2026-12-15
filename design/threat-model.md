# Threat model

`laravel-go-expression-language` parses, lints, caches, and evaluates Symfony ExpressionLanguage expressions in Go and Laravel for Go applications. Expressions may come from application configuration, administrative rule builders, or untrusted end users.

## Trust boundaries

| Trusted | Untrusted |
| --- | --- |
| Registered `Function` callbacks, `Provider` implementations, `ConstantFunctionProvider` allow-lists, and `Limits` configured by the application | Expression source strings passed to `Parse`, `Lint`, and `Evaluate` |
| Explicit `PropertyResolver`, `MethodInvoker`, `ArrayAccess`, and `Countable` implementations supplied by the caller | Evaluation input values (`values` maps) that may contain attacker-controlled strings, nested collections, or regex patterns |
| Compiled regexes produced by Go's linear-time RE2 engine after PCRE delimiter/flag validation | PCRE-delimited patterns passed to `matches`, including dynamic patterns sourced from variables |

Adversaries:

- An untrusted expression author attempting CPU exhaustion (deeply nested trees, wide ASTs, huge loops/ranges, catastrophic regex backtracking), memory exhaustion (exponential string concatenation via `~`, giant ranges `0..1000000000`, giant array/hash literals, unbounded cache growth), or panics/crashes in the lexer, parser, or evaluator.
- An untrusted expression author attempting privilege escalation or data exfiltration by calling unregistered functions, accessing unexposed struct fields/methods, reading arbitrary constants (`self::`, `static::`, `parent::`, environment/system constants), or mutating shared parsed ASTs across concurrent requests.

## Assets

- Host CPU and memory availability: every `Tokenize`, `Parse`, `Lint`, and `Evaluate` call must finish within bounded time, stack depth, step count, and memory allocation.
- Sandbox integrity: expressions may only call explicitly registered functions and only read properties or invoke methods explicitly exposed by caller-provided `PropertyResolver` / `MethodInvoker` values. Zero `reflect`-based field or method lookup exists in the core engine.
- Concurrency isolation: a single `*ExpressionLanguage` and its cached `*ParsedExpression` ASTs must be immutable and safe for concurrent evaluation across goroutines without cross-request state leaks (such as mutable null-coalesce or short-circuit flags on AST nodes).
- Error hygiene: syntax, runtime, and limit errors describe only the expression failure without leaking host environment details or panicking.

## Threats and mitigations

| Threat | Mitigation | Where |
| --- | --- | --- |
| Stack overflow or quadratic parse time from deeply nested or huge expressions | Enforce `MaxExpressionLength` (default 64 KiB), `MaxTokens` (default 8192), `MaxNodes` (default 4096), and `MaxNestingDepth` (default 256, matching Symfony's `Parser::MAX_NESTING_LEVEL`). Both active recursion depth and final AST depth (iterative `checkDepth`, catching chained binary operators and property chains) are checked. Hand-written linear-time lexer avoids regex backtracking on unterminated strings and comments. | `limits.go`, `lexer.go`, `parser.go` |
| CPU exhaustion during evaluation (wide trees, repeated sub-expressions, large `in` scans, huge ranges) | Track an explicit evaluation step budget (`MaxSteps`, default 10,000) incremented on every node evaluation, collection iteration (`in`, `not in`, `min`, `max`, equality comparisons), range step, and function/method call. Also check `ctx.Err()` on every step so request deadlines and cancellations abort promptly. | `eval.go`, `limits.go` |
| Memory exhaustion from string doubling (`a ~ a`), giant ranges (`0..100000000`), or huge collections | Track an explicit allocation byte budget (`MaxMemoryBytes`, default 1 MiB) across string concatenations, bitwise string ops, range construction, and array/hash allocations. Enforce `MaxStringLength` (default 256 KiB) and `MaxRangeLength` (default 10,000) before allocating. | `eval.go`, `ops.go`, `limits.go` |
| ReDoS via `matches` operator with untrusted regexes or large subjects | Use Go's stdlib `regexp` (RE2, linear-time guaranteed, zero catastrophic backtracking). Parse PCRE delimiters and flags strictly; reject invalid delimiters, unclosed patterns, unknown flags, and unsupported PCRE backtracking constructs (backreferences, lookarounds) with explicit errors. Enforce `MaxRegexLength` (default 4096 bytes) and `MaxRegexInputBytes` (default 1 MiB), and bound compiled regex caching with an LRU cap (`MaxRegexCacheEntries`, default 256). Validate UTF-8 when the `/u` flag is present so invalid UTF-8 fails closed instead of silently returning no match. | `regex.go`, `limits.go` |
| Arbitrary code execution or reflection access to unexposed Go fields/methods | Core package imports only the Go standard library and never imports `reflect` (enforced by `stdlib_test.go`). Property access requires `PropertyResolver` (or `Object`); method calls require `MethodInvoker` (or `Object`); indexing requires built-in slices/maps/strings or `ArrayAccess`. Only explicitly registered functions may be called; function registration locks permanently once `Parse`, `Lint`, or `Evaluate` runs. | `value.go`, `eval.go`, `engine.go`, `stdlib_test.go` |
| Constant/enum scope escape via `constant()` or `enum()` | Built-in unrestricted `constant()` and `enum()` are not registered by default. Callers opt in via `ConstantFunctionProvider` with an explicit map of exposed constant/enum values and wildcard allow-list patterns. `self::`, `static::`, and `parent::` (any case, optional leading backslash) are unconditionally denied, `*` never crosses `::`, and trailing newlines are rejected. | `constants.go` |
| Unbounded parsed-expression cache growth or cross-request AST mutation | Built-in parsed-expression cache is an LRU bounded to `MaxCacheEntries` (default 1024, matching Symfony's `MAX_PARSED_EXPRESSIONS`) guarded by a mutex. AST nodes are never mutated during evaluation; null-coalescing propagation is computed once during parsing and null-safe short-circuiting uses per-evaluation local state. | `engine.go`, `cache.go`, `eval.go`, `ast.go` |
| Integer overflow, division by zero, negative bit shifts, or `math.MinInt64` negation panics | Guard `/` and `%` against zero (returning `ErrDivisionByZero`) and `math.MinInt64 / -1` or `math.MinInt64 % -1` (promoting to `float64` or returning `0` cleanly without SIGFPE). Reject negative bit shift counts (`<<`, `>>`) with `ErrRuntime`. Promote overflowing integer `+`, `-`, `*`, `**`, unary `-` to `float64` matching PHP. | `ops.go` |
| Crash or unexpected behaviour on malformed inputs | Native Go fuzz targets exercise `Lexer.Tokenize`, `Parser.Parse`, `ExpressionLanguage.Evaluate`, and PCRE `parseRegex` with committed seed corpora, verifying no panics and bounded execution. | `fuzz_test.go`, `testdata/fuzz/` |

## Assumptions

- Callers who register custom `Function` callbacks or `MethodInvoker` implementations ensure those callbacks respect `ctx.Done()`, enforce their own domain invariants, and do not expose privileged side effects to untrusted expressions.
- Callers who raise `Limits` above defaults accept the corresponding CPU and memory ceiling for their threat model.
- When using the Laravel adapter's validation rule (`laravelexpression.Rule()`), request body sizes are additionally bounded by Laravel for Go's HTTP limits.

## Pre-release verification

Before releasing, run the independent `review-port` audit, the independent `gpt-6.2-astra` security review at `xhigh`, all PHP parity conformance tests, security limit and concurrency (`-race`) tests, and the Go fuzz targets over their seed corpora.
