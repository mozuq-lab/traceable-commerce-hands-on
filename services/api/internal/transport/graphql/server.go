// Package graphql mounts the gqlgen execution engine on HTTP. Import it with
// an alias (e.g. graphqltransport) where the gqlgen library is also in scope.
package graphql

import (
	"context"
	"log/slog"
	"net/http"

	gql "github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// NewServer builds the /graphql handler. POST is the only transport: the lab
// teaches one explicit request shape, and GET-with-query-string would invite
// queries in access logs. Introspection follows the playground flag so a
// production-like configuration exposes neither.
func NewServer(es gql.ExecutableSchema, enableIntrospection bool, logger *slog.Logger) http.Handler {
	srv := handler.New(es)
	srv.AddTransport(transport.POST{})
	srv.SetQueryCache(lru.New[*ast.QueryDocument](100))
	if enableIntrospection {
		srv.Use(extension.Introspection{})
	}
	srv.SetErrorPresenter(func(ctx context.Context, err error) *gqlerror.Error {
		presented := gql.DefaultErrorPresenter(ctx, err)
		if presented.Extensions == nil {
			presented.Extensions = map[string]any{}
		}
		if _, ok := presented.Extensions["code"]; !ok {
			// An unclassified error: log the cause server-side, mask the
			// message so internals (SQL, file paths) never reach clients.
			logger.ErrorContext(ctx, "graphql request failed", "error", err)
			presented.Extensions["code"] = "INTERNAL"
			presented.Message = "internal server error"
		}
		return presented
	})
	return srv
}

// PlaygroundHandler serves the GraphQL playground UI for local exploration.
func PlaygroundHandler() http.Handler {
	return playground.Handler("Traceable Commerce GraphQL", "/graphql")
}
