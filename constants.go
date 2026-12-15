// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// maxConstantNameBytes bounds constant name and pattern byte lengths before
// scanning or regex matching in ConstantFunctionProvider.
const maxConstantNameBytes = 4096

// ConstantFunctionProvider provides the `constant()` and `enum()` expression
// functions restricted to an explicit constant table and allow-list of patterns.
//
// Each allowed pattern is a constant name such as `"APP_ENV"` or
// `"App\\Security\\Roles::ROLE_*"` where `*` matches any sequence of characters
// except `:`. Matching is case-sensitive, allows at most one leading backslash,
// rejects trailing newlines, and unconditionally denies `self::`, `static::`,
// and `parent::` (in any case).
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\ConstantFunctionProvider.
type ConstantFunctionProvider struct {
	constants map[string]any
	pattern   *regexp.Regexp
}

// NewConstantFunctionProvider builds a [*ConstantFunctionProvider] backed by
// constants and filtered by allowedPatterns.
//
// If allowedPatterns is empty, every call to `constant()` or `enum()` is denied.
// If an entry in allowedPatterns has no `::` and no `*`, does not match a global
// constant in constants, and matches the class/enum prefix of an entry in
// constants (for example `"FooConstants"` when `"FooConstants::SECRET"` exists),
// NewConstantFunctionProvider returns an error wrapping [ErrInvalidConfig].
func NewConstantFunctionProvider(constants map[string]any, allowedPatterns []string) (*ConstantFunctionProvider, error) {
	normalized := make(map[string]any, len(constants))
	classPrefixes := make(map[string]struct{})
	for k, v := range constants {
		if len(k) > maxConstantNameBytes || hasControlChar(k) || strings.Contains(k, `\\`) {
			return nil, fmt.Errorf("%w: constant name is invalid or exceeds maximum length", ErrInvalidConfig)
		}
		clean := trimSingleLeadingBackslash(k)
		if _, dup := normalized[clean]; dup {
			return nil, fmt.Errorf("%w: duplicate canonical constant %q", ErrInvalidConfig, clean)
		}
		nv := normalizeNumber(v)
		if ec, ok := nv.(EnumCase); ok && ec.Backed {
			bn := normalizeNumber(ec.Value)
			switch bn.(type) {
			case string, int64:
				ec.Value = bn
				nv = ec
			default:
				return nil, fmt.Errorf("%w: backed enum case must have string or int value", ErrInvalidConfig)
			}
		}
		normalized[clean] = nv
		if idx := strings.Index(clean, "::"); idx > 0 {
			classPrefixes[clean[:idx]] = struct{}{}
		}
	}

	var compiled *regexp.Regexp
	if len(allowedPatterns) > 0 {
		parts := make([]string, 0, len(allowedPatterns))
		for _, pat := range allowedPatterns {
			if pat == "" {
				continue
			}
			if len(pat) > maxConstantNameBytes || hasControlChar(pat) || strings.Contains(pat, `\\`) {
				return nil, fmt.Errorf("%w: constant pattern is invalid or exceeds maximum length", ErrInvalidConfig)
			}
			cleanPat := strings.TrimPrefix(pat, `\`)
			if !strings.Contains(cleanPat, "::") && !strings.Contains(cleanPat, "*") {
				if _, isConst := normalized[cleanPat]; !isConst {
					if _, isClass := classPrefixes[cleanPat]; isClass {
						return nil, fmt.Errorf(`%w: "%s" is a class name, use "%s::*" to allow its constants`, ErrInvalidConfig, pat, pat)
					}
				}
			}
			// Quote regex metacharacters, then replace \* with [^:]* so * never crosses ::.
			quoted := regexp.QuoteMeta(cleanPat)
			rePart := strings.ReplaceAll(quoted, `\*`, `[^:]*`)
			parts = append(parts, rePart)
		}
		if len(parts) > 0 {
			expr := `\A\\?(?:` + strings.Join(parts, "|") + `)\z`
			re, err := regexp.Compile(expr)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid constant pattern: %v", ErrInvalidConfig, err)
			}
			compiled = re
		}
	}

	return &ConstantFunctionProvider{
		constants: normalized,
		pattern:   compiled,
	}, nil
}

// Functions implements [Provider], returning the `constant` and `enum` functions.
func (p *ConstantFunctionProvider) Functions() []Function {
	return []Function{
		NewFunction("constant", p.evaluateConstant),
		NewFunction("enum", p.evaluateEnum),
	}
}

// IsAllowed reports whether name is permitted by this provider's allow-list.
func (p *ConstantFunctionProvider) IsAllowed(name string) bool {
	if p == nil || p.pattern == nil {
		return false
	}
	if name == "" || len(name) > maxConstantNameBytes || hasControlChar(name) || strings.Contains(name, `\\`) {
		return false
	}
	if isForbiddenScopeConstant(name) {
		return false
	}
	return p.pattern.MatchString(name)
}

// GetConstant resolves an allowed constant by name.
func (p *ConstantFunctionProvider) GetConstant(name string) (any, error) {
	if !p.IsAllowed(name) {
		return nil, newRuntimeError(ErrRuntime, "Constant is not allowed.")
	}
	clean := trimSingleLeadingBackslash(name)
	v, ok := p.constants[clean]
	if !ok {
		return nil, newRuntimeError(ErrRuntime, "Undefined constant.")
	}
	return v, nil
}

// GetEnumCase resolves an allowed [EnumCase] by name.
func (p *ConstantFunctionProvider) GetEnumCase(name string) (EnumCase, error) {
	if !p.IsAllowed(name) {
		return EnumCase{}, newRuntimeError(ErrRuntime, "Enum case is not allowed.")
	}
	clean := trimSingleLeadingBackslash(name)
	v, ok := p.constants[clean]
	if !ok {
		return EnumCase{}, newRuntimeError(ErrRuntime, "Undefined constant.")
	}
	ec, ok := v.(EnumCase)
	if !ok {
		return EnumCase{}, newRuntimeError(ErrType, "The value is not the name of a valid enum case.")
	}
	return ec, nil
}

func (p *ConstantFunctionProvider) evaluateConstant(_ context.Context, _ map[string]any, args []any) (any, error) {
	if len(args) != 1 {
		return nil, newRuntimeError(ErrType, "constant() expects exactly 1 argument, %d given", len(args))
	}
	name, ok := args[0].(string)
	if !ok {
		return nil, newRuntimeError(ErrType, "constant() expects argument #1 to be string, %T given", args[0])
	}
	return p.GetConstant(name)
}

func (p *ConstantFunctionProvider) evaluateEnum(_ context.Context, _ map[string]any, args []any) (any, error) {
	if len(args) != 1 {
		return nil, newRuntimeError(ErrType, "enum() expects exactly 1 argument, %d given", len(args))
	}
	name, ok := args[0].(string)
	if !ok {
		return nil, newRuntimeError(ErrType, "enum() expects argument #1 to be string, %T given", args[0])
	}
	return p.GetEnumCase(name)
}

func isForbiddenScopeConstant(name string) bool {
	s := trimSingleLeadingBackslash(name)
	idx := strings.Index(s, "::")
	if idx < 0 {
		return false
	}
	prefix := s[:idx]
	return strings.EqualFold(prefix, "self") || strings.EqualFold(prefix, "static") || strings.EqualFold(prefix, "parent")
}

func trimSingleLeadingBackslash(s string) string {
	if len(s) > 0 && s[0] == '\\' {
		return s[1:]
	}
	return s
}

func hasControlChar(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}
