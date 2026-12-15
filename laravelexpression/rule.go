package laravelexpression

import (
	"context"
	"slices"
	"strings"

	el "github.com/bowerbird-si/laravel-go-expression-language"
	"go.laravel.com/validation"
)

// ValidationRule validates that a string field contains a syntactically valid
// expression referencing only allowed variable names and registered functions.
//
// Attach it to form fields in your form's Rules method:
//
//	type RuleForm struct {
//		Condition string `json:"condition"`
//	}
//
//	func (f *RuleForm) Rules() validation.Rules {
//		return validation.For(f,
//			rule.Field(&f.Condition, rule.Required, laravelexpression.Rule("user", "order")),
//		)
//	}
type ValidationRule struct {
	names   []string
	flags   el.ParseFlags
	message string
	engine  *el.ExpressionLanguage
}

// Rule returns a [ValidationRule] that lints expression strings against the
// application's registered [*Service] using allowedNames.
func Rule(allowedNames ...string) ValidationRule {
	return ValidationRule{
		names: slices.Clone(allowedNames),
	}
}

// WithFlags configures [el.ParseFlags] (such as [el.IgnoreUnknownVariables])
// for this validation rule.
func (r ValidationRule) WithFlags(flags el.ParseFlags) ValidationRule {
	r.flags = flags
	return r
}

// Message overrides the validation failure message template for this field.
// Supports :attribute substitution.
func (r ValidationRule) Message(message string) ValidationRule {
	r.message = message
	return r
}

// WithEngine lints expressions against engine instead of resolving the
// application's [*Service] from ctx.
func (r ValidationRule) WithEngine(engine *el.ExpressionLanguage) ValidationRule {
	r.engine = engine
	return r
}

// Validate checks that field carries a valid expression string. Missing, nil,
// or blank string values are skipped unless paired with rule.Required;
// non-string values fail validation.
func (r ValidationRule) Validate(ctx context.Context, field validation.Field) error {
	if !field.Present || field.Value == nil {
		return nil
	}

	msg := r.message
	engine := r.engine
	if engine != nil {
		if msg == "" {
			msg = DefaultValidationMessage
		}
	} else {
		svc := From(ctx)
		engine = svc.engine
		if msg == "" {
			msg = svc.message
		}
	}

	var text string
	switch v := field.Value.(type) {
	case string:
		text = v
	case *string:
		if v == nil {
			return nil
		}
		text = *v
	default:
		return field.Fail(msg)
	}

	if len(text) > engine.Limits().MaxExpressionLength {
		return field.Fail(msg)
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if err := engine.LintWithFlags(text, r.names, r.flags); err != nil {
		return field.Fail(msg)
	}
	return nil
}
