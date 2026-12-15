package expressionlanguage_test

import (
	"errors"
	"strings"
	"testing"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

func TestConstantFunctionProvider(t *testing.T) {
	t.Parallel()

	fooEnum := el.NewUnitEnumCase(`App\Fixtures\FooEnum`, "Foo")
	fooBacked := el.NewBackedEnumCase(`App\Fixtures\FooBackedEnum`, "Bar", "Foo")

	table := map[string]any{
		"PHP_VERSION":                           "8.4.0",
		"PHP_EOL":                               "\n",
		"E_ALL":                                 int64(32767),
		`App\Fixtures\FooConstants::ROLE_ADMIN`: "admin",
		`App\Fixtures\FooConstants::SECRET`:     "secret",
		`App\Fixtures\FooEnum::Foo`:             fooEnum,
		`App\Fixtures\FooBackedEnum::Bar`:       fooBacked,
	}

	allowed := []struct {
		name     string
		patterns []string
		constKey string
		want     any
	}{
		{"exact_class_const", []string{`App\Fixtures\FooConstants::ROLE_ADMIN`}, `App\Fixtures\FooConstants::ROLE_ADMIN`, "admin"},
		{"const_prefix", []string{`App\Fixtures\FooConstants::ROLE_*`}, `App\Fixtures\FooConstants::ROLE_ADMIN`, "admin"},
		{"all_class_consts", []string{`App\Fixtures\FooConstants::*`}, `App\Fixtures\FooConstants::SECRET`, "secret"},
		{"namespace_subnamespaces", []string{`App\*::*`}, `App\Fixtures\FooConstants::SECRET`, "secret"},
		{"leading_backslash_name", []string{`App\Fixtures\FooConstants::ROLE_ADMIN`}, `\App\Fixtures\FooConstants::ROLE_ADMIN`, "admin"},
		{"leading_backslash_pattern", []string{`\App\Fixtures\FooConstants::ROLE_ADMIN`}, `App\Fixtures\FooConstants::ROLE_ADMIN`, "admin"},
		{"exact_global", []string{"PHP_VERSION"}, "PHP_VERSION", "8.4.0"},
		{"global_prefix", []string{"PHP_*"}, "PHP_EOL", "\n"},
		{"one_of_several", []string{"E_ALL", `App\Fixtures\FooConstants::SECRET`}, `App\Fixtures\FooConstants::SECRET`, "secret"},
		{"enum_via_constant", []string{`App\Fixtures\FooEnum::*`}, `App\Fixtures\FooEnum::Foo`, fooEnum},
	}

	for _, tc := range allowed {
		t.Run("allowed/"+tc.name, func(t *testing.T) {
			t.Parallel()
			prov, err := el.NewConstantFunctionProvider(table, tc.patterns)
			if err != nil {
				t.Fatalf("NewConstantFunctionProvider: %v", err)
			}
			engine, err := el.New(el.WithProvider(prov))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			got, err := engine.Evaluate("constant(name)", map[string]any{"name": tc.constKey})
			if err != nil {
				t.Fatalf("Evaluate constant(%q): %v", tc.constKey, err)
			}
			if got != tc.want {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}

	denied := []struct {
		name     string
		patterns []string
		constKey string
	}{
		{"empty_list", nil, "PHP_VERSION"},
		{"global_not_listed", []string{"PHP_*"}, "E_ALL"},
		{"other_class_const", []string{`App\Fixtures\FooConstants::ROLE_*`}, `App\Fixtures\FooConstants::SECRET`},
		{"class_sharing_prefix", []string{`App\Fixtures\FooConstants::*`}, `App\Fixtures\FooConstantsX::SECRET`},
		{"case_mismatch", []string{`App\Fixtures\FooConstants::*`}, `app\fixtures\fooconstants::SECRET`},
		{"wildcard_does_not_cross_scope", []string{`App\Fixtures\*`}, `App\Fixtures\FooConstants::SECRET`},
		{"namespaced_with_allowed_suffix", []string{"PHP_VERSION"}, `Foo\PHP_VERSION`},
		{"trailing_newline", []string{"PHP_VERSION"}, "PHP_VERSION\n"},
		{"two_leading_backslashes", []string{"PHP_VERSION"}, `\\PHP_VERSION`},
		{"self_scope", []string{"*::*"}, "self::SECRET"},
		{"static_scope", []string{"*::*"}, "static::SECRET"},
		{"parent_scope", []string{"*::*"}, "parent::SECRET"},
		{"self_leading_backslash", []string{"*::*"}, `\self::SECRET`},
		{"self_uppercase", []string{"*::*"}, "SELF::SECRET"},
	}

	for _, tc := range denied {
		t.Run("denied/"+tc.name, func(t *testing.T) {
			t.Parallel()
			prov, err := el.NewConstantFunctionProvider(table, tc.patterns)
			if err != nil {
				t.Fatalf("NewConstantFunctionProvider: %v", err)
			}
			engine, err := el.New(el.WithProvider(prov))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			_, err = engine.Evaluate("constant(name)", map[string]any{"name": tc.constKey})
			if !errors.Is(err, el.ErrRuntime) {
				t.Fatalf("expected ErrRuntime, got %v", err)
			}
			want := `Constant "` + tc.constKey + `" is not allowed.`
			if err.Error() != want {
				t.Errorf("err = %q, want %q", err.Error(), want)
			}
		})
	}

	// Enum resolution, property access (.name / .value), denied enum, and non-enum TypeError.
	prov, err := el.NewConstantFunctionProvider(table, []string{`App\Fixtures\Foo*Enum::*`, `App\Fixtures\FooConstants::*`})
	if err != nil {
		t.Fatalf("NewConstantFunctionProvider: %v", err)
	}
	engine, err := el.New(el.WithProvider(prov))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	gotName, err := engine.Evaluate(`enum(n).name`, map[string]any{"n": `App\Fixtures\FooEnum::Foo`})
	if err != nil || gotName != "Foo" {
		t.Errorf("enum.name = (%#v, %v), want (Foo, nil)", gotName, err)
	}
	gotVal, err := engine.Evaluate(`enum(n).value`, map[string]any{"n": `App\Fixtures\FooBackedEnum::Bar`})
	if err != nil || gotVal != "Foo" {
		t.Errorf("enum.value = (%#v, %v), want (Foo, nil)", gotVal, err)
	}

	// Allowed constant that is NOT an enum case must return ErrType.
	_, err = engine.Evaluate(`enum(n)`, map[string]any{"n": `App\Fixtures\FooConstants::SECRET`})
	if !errors.Is(err, el.ErrType) || !strings.Contains(err.Error(), "not the name of a valid enum case") {
		t.Errorf("non-enum err = %v, want ErrType", err)
	}

	// Bare class name without ::* must be rejected with ErrInvalidConfig.
	if _, err := el.NewConstantFunctionProvider(table, []string{`App\Fixtures\FooConstants`}); !errors.Is(err, el.ErrInvalidConfig) {
		t.Errorf("bare class name err = %v, want ErrInvalidConfig", err)
	}

	// By default, constant() and enum() are NOT registered unless opted in.
	defaultEngine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	if _, err := defaultEngine.Evaluate(`constant("PHP_VERSION")`, nil); !errors.Is(err, el.ErrSyntax) {
		t.Errorf("default engine constant() err = %v, want ErrSyntax", err)
	}
	if _, err := defaultEngine.Evaluate(`enum("Foo::Bar")`, nil); !errors.Is(err, el.ErrSyntax) {
		t.Errorf("default engine enum() err = %v, want ErrSyntax", err)
	}
}
