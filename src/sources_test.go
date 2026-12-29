package main

import (
	"net/http"
	"testing"
)

func TestRefusalText(t *testing.T) {
	res := &http.Response{Status: "403 Forbidden"}
	for body, want := range map[string]string{
		"": "(403 Forbidden)",
		"<html><style>a{}</style><body><h1>Request\n blocked</h1></body></html>": "(403 Forbidden) Request blocked",
		`{"error":"no"}`: `(403 Forbidden) {"error":"no"}`,
	} {
		if got := refusalText(res, []byte(body)); got != want {
			t.Errorf("%q: %q", body, got)
		}
	}
}
