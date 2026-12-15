# Syntax and operators

Reference for every literal, comment, operator precedence tier, range, regex match, ternary, null-safe chain, and null-coalescing rule.

## Literals and comments

- **Booleans and null:** `true`, `TRUE`, `false`, `FALSE`, `null`, `NULL`.
- **Numbers:** integers (`42`, `1_000`), decimals (`0.787`, `.1234`, `188_165.1_178`), and scientific notation (`1e3`, `1.99E+3`, `-.7_189e+10`). Integers evaluate as `int64`; literals with a decimal point, exponent, or `int64` overflow evaluate as `float64`.
- **Strings:** single- or double-quoted strings with C-style backslash escapes (`\n`, `\r`, `\t`, `\v`, `\f`, `\a`, `\b`, `\\`, `\"`, `\'`, `\xHH`, octal `\0`–`\377`). Literal newlines and tabs inside quotes are preserved.
- **Arrays and hashes:** `[1, 2, 3]` and `{a: 1, "b": 2, (expr): 3}` (trailing commas allowed). Associative hashes evaluate to `*OrderedMap`, preserving insertion order for strict equality (`===`), relational comparisons, and `min`/`max`.
- **Comments:** `/* ... */` (single-line or multi-line, non-nested). Unclosed comments fail with `ErrSyntax`.

## Operator precedence

Operators are listed from lowest to highest precedence. Every binary operator is left-associative except `**`, which is right-associative (`2 ** 3 ** 2` equals `512`).

| Precedence | Operators | Notes |
| --- | --- | --- |
| Conditional | `? :`, `?:`, `?` | Ternary, short ternary (condition evaluated once), else-less ternary (defaults to `null`) |
| Null-coalesce | `??` | Evaluates right side only when left side is `null`; tolerates missing properties/keys/unknown variables |
| 10 | `or`, `\|\|` | Short-circuit logical OR (returns `bool`) |
| 12 | `xor` | Logical XOR (returns `bool`) |
| 15 | `and`, `&&` | Short-circuit logical AND (returns `bool`) |
| 16 | `\|` | Bitwise OR (`int64` or bytewise `string`) |
| 17 | `^` | Bitwise XOR (`int64` or bytewise `string`) |
| 18 | `&` | Bitwise AND (`int64` or bytewise `string`) |
| 20 | `==`, `!=`, `===`, `!==`, `<`, `<=`, `>`, `>=`, `in`, `not in`, `contains`, `starts with`, `ends with`, `matches` | Loose (`==`) vs strict (`===`) equality; strict `in`/`not in`; `matches` returns `int64(1)` or `int64(0)` |
| 25 | `..`, `<<`, `>>` | Inclusive range (`1..3`, `3..1`, `"a".."c"`); bit shifts reject negative shift counts |
| 30 | `+`, `-` | Arithmetic with `int64` overflow promotion to `float64`; `+` performs array union when both sides are arrays |
| 40 | `~` | String concatenation (bounded by `MaxStringLength` and `MaxMemoryBytes`) |
| 50 (unary) | `not`, `!` | Logical NOT |
| 60 | `*`, `/`, `%` | Exact `int64` division when divisible, else `float64`; zero divisor returns `ErrDivisionByZero` |
| 200 | `**` | Right-associative exponentiation |
| 500 (unary) | `+`, `-`, `~` | Numeric plus/minus and bitwise NOT |
| Postfix | `.prop`, `?.prop`, `.method()`, `?.method()`, `[k]`, `?.[k]` | Member and subscript access |

## Regex matching (`matches`)

The `matches` operator takes a string subject on the left (`null` coerces to `""`) and a PCRE-delimited pattern on the right (for example `"/^[a-z]+$/i"`, `"#a/b#"`, `"{foo}ms"`):

- Returns `int64(1)` on match and `int64(0)` on no match, matching PHP's `preg_match()`.
- Supported flags: `i` (case-insensitive), `m` (multiline), `s` (dotall), `x` (free-spacing), `u` (strict UTF-8 validation), `U` (ungreedy), `D` (strict end-of-text `$`), `A` (anchored). Without `/m` or `/D`, terminal `$` matches before an optional trailing newline (`(?:\n?\z)`), matching PHP PCRE; non-terminal `$`, inline `(?m)` without `/m` or `/D`, and `/x` whitespace inside `{...}` quantifiers fail closed with `ErrRegexUnsupported`.
- Patterns compile on Go's linear-time RE2 engine to prevent catastrophic backtracking; compiled RE2 program complexity is also bounded to block counted-repetition blowups. Backreferences and lookarounds are rejected with `ErrRegexUnsupported`. Note that RE2 always operates on UTF-8 runes rather than raw bytes even without `/u`.
- With `/u`, invalid UTF-8 in the pattern or subject fails closed with `ErrSyntax` / `ErrRuntime` instead of returning `0`.

## Null-safe and null-coalescing chains

- `foo?.bar.baz` short-circuits the entire postfix chain to `nil` when `foo` is `nil`. If `foo` is an object whose `bar` property is `nil`, reading `.baz` without `?.` still returns `ErrRuntime`, matching Symfony 8.2.
- `foo?.["bar"]` returns `nil` when `foo` is `nil` and returns `ErrRuntime` when `foo` is a non-array (such as an object without `ArrayAccess`).
- `foo.bar ?? "default"` and `unknown_var ?? "default"` return `"default"` when the left side is missing or `nil`. Coalescing stops at method calls (`foo.bar.baz() ?? "default"` still errors if `foo` is `nil`) and never swallows errors inside subscript key expressions (`foo[bar.baz] ?? "default"`).
