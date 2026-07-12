package graph

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// Stable machine-readable error codes carried in extensions.code. Tests (and
// from M7, monitoring) match on these instead of on error messages.
const (
	CodeNotFound          = "NOT_FOUND"
	CodeBadUserInput      = "BAD_USER_INPUT"
	CodeInsufficientStock = "INSUFFICIENT_STOCK"
	// CodeDemoFailure marks errors produced by an injected M9 demo scenario.
	CodeDemoFailure = "DEMO_FAILURE"
)

// errWithCode builds a client-safe resolver error. Errors without a code are
// treated as unclassified internals by the transport's error presenter and
// have their message masked.
func errWithCode(ctx context.Context, code, message string) *gqlerror.Error {
	return &gqlerror.Error{
		Path:       graphql.GetPath(ctx),
		Message:    message,
		Extensions: map[string]any{"code": code},
	}
}

// demoFailsForProduct deterministically selects roughly half of the products
// for the graphql_partial_error scenario, so re-running the lab reproduces
// the same failing paths.
func demoFailsForProduct(id string) bool {
	var sum int
	for _, b := range []byte(id) {
		sum += int(b)
	}
	return sum%2 == 0
}
