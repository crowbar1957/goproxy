package main

import (
	"context"
	"net/http"
)

func withRouteContext(request *http.Request, route ParsedRoute) context.Context {
	return context.WithValue(request.Context(), routeContextKey{}, routeContext{Route: route})
}
