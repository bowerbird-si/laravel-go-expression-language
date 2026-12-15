package expressionlanguage_test

import (
	"fmt"

	expressionlanguage "github.com/bowerbird-si/laravel-go-expression-language"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	el, err := expressionlanguage.New()
	if err != nil {
		panic(err)
	}

	user := expressionlanguage.NewObject("User").
		WithProperty("role", "admin").
		WithProperty("score", 42)

	result, err := el.Evaluate(
		`user.role in ["admin", "editor"] and user.score >= 40`,
		map[string]any{"user": user},
	)
	if err != nil {
		panic(err)
	}

	fmt.Println(result)
	// Output: true
}
