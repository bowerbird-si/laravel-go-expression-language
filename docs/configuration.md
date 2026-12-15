# Configuration and Laravel integration

Reference for engine resource limits, Laravel for Go package options, context helpers, and form validation rules.

## Resource limits (`Limits`)

Pass `expressionlanguage.WithLimits(limits)` (or set `cfg.Limits` in `laravelexpression.Config`) to adjust defaults. Zero fields inherit `DefaultLimits()`; negative values or values above the hard maximum return `ErrInvalidConfig`.

| Field | Default | Hard max | What it bounds |
| --- | --- | --- | --- |
| `MaxExpressionLength` | 65,536 | 16 MiB | Input expression length in bytes |
| `MaxTokens` | 8,192 | 1,000,000 | Total lexer tokens per expression |
| `MaxNestingDepth` | 256 | 1,024 | Parser recursion and final AST depth |
| `MaxNodes` | 4,096 | 1,000,000 | Total AST nodes in one expression |
| `MaxSteps` | 10,000 | 10,000,000 | Evaluation steps (nodes, loops, string/regex work, collection comparisons, calls) |
| `MaxMemoryBytes` | 1 MiB | 64 MiB | Engine-allocated buffers during one evaluation (strings, ranges, arrays, hashes, call args; excludes Go runtime overhead and allocations inside custom callbacks) |
| `MaxRangeLength` | 10,000 | 1,000,000 | Maximum element count for `..` ranges |
| `MaxStringLength` | 256 KiB | 16 MiB | Maximum single string length produced during evaluation |
| `MaxRegexLength` | 4,096 | 64 KiB | Maximum PCRE pattern length for `matches` |
| `MaxRegexInputBytes` | 1 MiB | 16 MiB | Maximum subject byte length for `matches` |
| `MaxCacheEntries` | 1,024 | 65,536 | In-memory parsed-expression LRU capacity |
| `MaxRegexCacheEntries` | 256 | 65,536 | In-memory compiled-regex LRU capacity |

## Laravel package options (`laravelexpression.Config`)

Register `laravelexpression.New(func(cfg *laravelexpression.Config) { ... })` in `laravel.Options.Packages`. `Package.Register` validates the configuration and locks the shared engine during boot.

| Field | Type | Default | Purpose |
| --- | --- | --- | --- |
| `Limits` | `expressionlanguage.Limits` | `DefaultLimits()` | Resource limits applied to every parse, lint, and evaluate call |
| `Providers` | `[]expressionlanguage.Provider` | `nil` | Custom function providers registered at startup |
| `Functions` | `[]expressionlanguage.Function` | `nil` | Individual custom functions registered at startup |
| `Constants` | `map[string]any` | `nil` | Explicit constant/enum table for `ConstantFunctionProvider` |
| `AllowedConstants` | `[]string` | `nil` | Wildcard allow-list patterns for `constant()` and `enum()` |
| `DisableDefaultFunctions` | `bool` | `false` | Omit built-in `min`, `max`, `count` |
| `DisableCache` | `bool` | `false` | Disable the built-in in-memory LRU cache |
| `Cache` | `expressionlanguage.Cache` | `nil` | Optional secondary cache checked after the in-memory LRU |
| `Message` | `string` | `":attribute must be a valid expression."` | Default error message template for `Rule()` |

## Context helpers

All helpers resolve the application's `*laravelexpression.Service` from `ctx`:

- `laravelexpression.From(ctx)` and `laravelexpression.ConfigFrom(ctx)`
- `laravelexpression.Parse(ctx, expr, names)`
- `laravelexpression.Lint(ctx, expr, names)`
- `laravelexpression.Evaluate(ctx, expr, values)`
- `laravelexpression.EvaluateParsed(ctx, parsed, values)`

## Form validation rule (`laravelexpression.Rule`)

Attach `laravelexpression.Rule(allowedNames...)` to string fields in a Laravel form's `Rules()` method to reject invalid syntax, disallowed unknown variables (matching Symfony 8.2, `unknown ?? fallback` is intentionally accepted), and unregistered functions at HTTP validation time:

- `.WithFlags(flags)`: pass `IgnoreUnknownVariables` or `IgnoreUnknownFunctions` when validating templates.
- `.Message(template)`: override the field error message (supports `:attribute`).
- `.WithEngine(engine)`: validate against a standalone engine outside an application context.
