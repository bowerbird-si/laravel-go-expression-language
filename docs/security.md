# Security

Trust boundaries, default resource bounds, sandbox guarantees, and application responsibilities when evaluating untrusted expressions.

## Trust boundaries

- **Trusted:** registered `Function` callbacks, `Provider` implementations, `ConstantFunctionProvider` allow-lists, `PropertyResolver` / `MethodInvoker` receivers, and configured `Limits`.
- **Untrusted:** expression source strings, dynamic evaluation values, and dynamic regex patterns passed to `matches`.

For the full threat analysis, see the [threat model](../design/threat-model.md).

## What this package enforces

- **Zero reflection in the core engine:** the root `expressionlanguage` package imports only the Go standard library and never imports `reflect`. Expressions can only read properties returned by `PropertyResolver` (such as `*Object`) and call methods handled by `MethodInvoker`.
- **Explicit function allow-list:** only registered functions may be called. Registration locks permanently after the first `Parse`, `Lint`, or `Evaluate` call (`ErrLocked`).
- **No default unrestricted constants:** `constant()` and `enum()` are disabled unless explicitly opted in via `ConstantFunctionProvider`, which blocks `self::`, `static::`, and `parent::` (any case), rejects trailing newlines, and keeps `*` from crossing `::`.
- **Bounded parsing and evaluation:** `DefaultLimits()` bounds expression byte length (64 KiB), variable declaration count/bytes, tokens (8,192), AST nesting depth (256, including chained binary/property depth), AST nodes (4,096), evaluation steps (10,000, covering nodes, collection scans, string/regex work, and comparisons), engine-owned transient memory allocations (1 MiB), `..` range length (10,000), single string length (256 KiB), and parsed-expression cache entries (1,024).
- **Linear-time regex execution:** `matches` translates PCRE patterns in a single syntax-aware pass onto Go's RE2 engine (no catastrophic backtracking), caps pattern length (4 KiB), subject length (1 MiB), and compiled RE2 program size (4,096 instructions), coalesces concurrent compilations, bounds compiled-regex cache size by both entry count (256) and total instruction weight, and fails closed on malformed UTF-8 under `/u`.
- **Policy-bound caches and isolated ASTs:** Parsed-expression cache hits verify both a collision-free SHA-256 parse key and the engine's parse-policy hash (parse-time limits + registered function names). Foreign or manually constructed `*ParsedExpression` trees are validated before evaluation, and `ParsedExpression.Nodes()` returns a detached deep copy so caller mutations cannot affect cached trees.
- **Minimal runtime error disclosure:** Core runtime errors report error categories and operations without interpolating secret runtime values (keys, constant names, non-numeric strings, or dynamic regex patterns).

## What your application must still do

- **Keep custom functions and methods safe:** never register functions or `MethodInvoker` callbacks that execute shell commands, access arbitrary files, or bypass tenant authorization. Respect `ctx.Done()` in any callback that does I/O.
- **Pass request contexts with timeouts:** use `EvaluateContext` / `EvaluateParsedContext` (or `laravelexpression.Evaluate(r, ...)`) with a bounded deadline so slow custom callbacks abort promptly.
- **Tighten `Limits` for multi-tenant untrusted rules:** lower `MaxExpressionLength`, `MaxNestingDepth`, `MaxSteps`, `MaxRangeLength`, and `MaxMemoryBytes` when end users author rules directly.
- **Avoid exposing raw evaluation errors blindly if variable names are sensitive:** `SyntaxError` can include Levenshtein suggestions naming valid variables (`Did you mean "..."?`). Return a generic validation message (such as `laravelexpression.Rule()`'s default) to unprivileged callers.

## Reporting a vulnerability

Report security issues privately following the [security policy](../SECURITY.md).
