package laravelexpression_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-expression-language/laravelexpression"
	laravel "go.laravel.com"
)

func ExampleNew() {
	opts := laravel.Options{
		Packages: []laravel.Package{
			laravelexpression.New(func(cfg *laravelexpression.Config) {
				cfg.Limits.MaxSteps = 2000
			}),
		},
	}
	fmt.Println(len(opts.Packages))
	// Output: 1
}
