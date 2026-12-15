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
| Stack overflow or quadratic parse time from deeply nested or huge expressions | Enforce `MaxExpressionLength` (default 64 KiB), variable declaration count/byte budgets, `MaxTokens` (default 8192), `MaxNodes` (default 4096), and `MaxNestingDepth` (default 256, matching Symfony's `Parser::MAX_NESTING_LEVEL`) before sorting or building cache keys. Both active recursion depth and final AST depth (iterative `checkDepth`) are checked. Suggestion edit-distance scans cap candidate count and length delta. Hand-written linear-time lexer avoids regex backtracking. | `limits.go`, `engine.go`, `lexer.go`, `parser.go`, `errors.go` |
| CPU exhaustion during evaluation (wide trees, collection scans, string ops, huge ranges, deep value comparisons) | Track an explicit evaluation step budget (`MaxSteps`, default 10,000) across every node evaluation, collection iteration (`in`, `not in`, `min`, `max`, `count` recursive, equality/ordering comparisons — direct zero-copy traversal for slices and `*OrderedMap`, and budget-charged deterministic key sorting including string key bytes and duplicate-key maps for unordered Go maps), range step, `strings.Contains`/`HasPrefix`/`HasSuffix` and numeric-string scans, regex matching (weighted by subject length and compiled program cost using overflow-safe 64-bit math), and function/method calls. Bound recursive value comparison depth (`maxValueComparisonDepth = 64`). Check `ctx.Err()` on every step. | `eval.go`, `ops.go`, `functions.go`, `regex.go`, `limits.go` |
| Memory exhaustion from string doubling (`a ~ a`), giant ranges (`0..100000000`), array unions, or AST formatting | Track an explicit engine allocation budget (`MaxMemoryBytes`, default 1 MiB) across string concatenations, bitwise string buffers, range construction, array/hash literals, overflow-safe pre-checked array unions, and function/method argument slices. Enforce `MaxStringLength` (default 256 KiB) and `MaxRangeLength` (default 10,000) before allocating. Bound `Node.String()` output (64 KiB), visit short-ternary conditions once, and defer `Target.Dump()` to error paths only. | `eval.go`, `ops.go`, `ast.go`, `limits.go` |
| ReDoS, compiled-program blowup, or pattern-broadening via `matches` | Translate PCRE patterns in a single syntax-aware pass (`\Q...\E`, `[...]` with POSIX classes, `/x` comments, delimiter escapes, terminal non-`/m` non-`/D` `$`) onto Go's linear-time RE2 engine, failing closed with `ErrRegexUnsupported` on backreferences, lookarounds, non-terminal `$` without `/m`/`/D`, inline `(?m)` with default `$`, and `/x` whitespace inside `{...}`. Check pattern/subject byte lengths before cache lookup, estimate expanded AST cost BEFORE `Simplify()`/`syntax.Compile()` and verify final `syntax.Prog` cost (`maxRegexProgInsts = 4096`), coalesce concurrent misses with context-aware waiting (single-flight), weight the regex LRU by instruction count, and fail closed on malformed UTF-8 under `/u`. | `regex.go`, `cache.go`, `limits.go` |
| Arbitrary code execution or reflection access to unexposed Go fields/methods | Core package imports only the Go standard library and never imports `reflect` (enforced by `stdlib_test.go`). Property access requires `PropertyResolver` (or `Object`); method calls require `MethodInvoker` (or `Object`); indexing requires built-in slices/maps/`*OrderedMap`/strings or `ArrayAccess`. Typed-nil `*Object`/`*EnumCase`/`*OrderedMap` are unwrapped before dispatch. Only explicitly registered functions may be called; registration locks atomically before first `Parse`, `Lint`, or `Evaluate`. | `value.go`, `eval.go`, `engine.go`, `stdlib_test.go` |
| Constant/enum scope escape via `constant()` or `enum()` | Built-in unrestricted `constant()` and `enum()` are not registered by default. `ConstantFunctionProvider` validates constant names (rejecting control characters, duplicate canonical keys, and non-string/int backed enum values), blocks `self::`, `static::`, `parent::` (any case), rejects `\\` prefixes before wildcard matching, and keeps `*` from crossing `::`. | `constants.go` |
| Cache key collisions, cross-policy cache bypass, foreign ASTs, or AST mutation | Internal LRU keys use collision-free length-prefixed SHA-256 tuples; both internal and external `Cache` hits verify exact `policyHash` (parse-time limits + sorted function names) and `parseKey`. `NewParsedExpression` and `EvaluateParsedContext` validate foreign/manually constructed ASTs (typed-nil nodes, cycles, depth, node count, scalar constant immutability, function allow-list). `Nodes()` returns a detached deep copy. | `engine.go`, `cache.go`, `ast.go` |
| Runtime value disclosure in core errors | Core runtime errors report error categories and operations without interpolating runtime keys, non-numeric string values, constant names, or dynamic regex patterns. | `ops.go`, `eval.go`, `constants.go`, `regex.go`, `value.go` |
| Integer overflow, division by zero, negative bit shifts, or `math.MinInt64` negation panics | Guard `/` and `%` against zero (`ErrDivisionByZero`) and `math.MinInt64 / -1` or `% -1`. Reject negative bit shifts (`<<`, `>>`) with `ErrRuntime`. Promote overflowing integer `+`, `-`, `*`, `**`, unary `-` to `float64` and clamp out-of-range float-to-int conversions deterministically. | `ops.go` |
| Crash or unexpected behaviour on malformed inputs | Native Go fuzz targets exercise `Lexer.Tokenize`, `Parser.Parse`, `ExpressionLanguage.Evaluate`, and PCRE `matches` with committed seed corpora, verifying no panics and bounded execution. | `fuzz_test.go`, `testdata/fuzz/` |

## Assumptions

- Callers who register custom `Function` callbacks or `MethodInvoker` implementations ensure those callbacks respect `ctx.Done()`, enforce their own domain invariants, and do not expose privileged side effects to untrusted expressions.
- Callers who raise `Limits` above defaults accept the corresponding CPU and memory ceiling for their threat model.
- When using the Laravel adapter's validation rule (`laravelexpression.Rule()`), request body sizes are additionally bounded by Laravel for Go's HTTP limits.

## Pre-release verification

Before releasing, run the independent `review-port` audit, the independent `gpt-6.2-astra` security review at `xhigh`, all PHP parity conformance tests, security limit and concurrency (`-race`) tests, and the Go fuzz targets over their seed corpora.
