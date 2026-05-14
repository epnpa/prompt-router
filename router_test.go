package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseRules(t *testing.T) {
	input := "# comment\ncode: = upper\nsummarize: = echo\n* = echo\n"
	rules, err := ParseRules(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseRules() error = %v", err)
	}
	if len(rules) != 3 {
		t.Fatalf("len(rules) = %d, want 3", len(rules))
	}
	if rules[0].Prefix != "code:" || rules[0].Handler != "upper" {
		t.Fatalf("first rule = %+v", rules[0])
	}
}

func TestParseRulesRejectsMalformedLine(t *testing.T) {
	if _, err := ParseRules(strings.NewReader("missing separator\n")); err == nil {
		t.Fatal("ParseRules() error = nil, want error")
	}
}

func TestMatchUsesLongestPrefix(t *testing.T) {
	router := NewRouter(nil)
	if err := router.AddRule("code:", "echo"); err != nil {
		t.Fatal(err)
	}
	if err := router.AddRule("code: go", "upper"); err != nil {
		t.Fatal(err)
	}
	rule, ok := router.Match("code: go test")
	if !ok || rule.Prefix != "code: go" {
		t.Fatalf("Match() = %+v, %t", rule, ok)
	}
}

func TestMatchFallsBack(t *testing.T) {
	router := NewRouter(nil)
	if err := router.AddRule("*", "echo"); err != nil {
		t.Fatal(err)
	}
	rule, ok := router.Match("anything")
	if !ok || rule.Prefix != "*" {
		t.Fatalf("Match() = %+v, %t", rule, ok)
	}
}

func TestRouteUnknownHandler(t *testing.T) {
	router := NewRouter(nil)
	if err := router.AddRule("*", "missing"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := router.Route(context.Background(), "hello"); err == nil {
		t.Fatal("Route() error = nil, want error")
	}
}

func TestServeRoute(t *testing.T) {
	router := NewRouter(log.New(io.Discard, "", 0))
	if err := router.Register("echo", EchoHandler{}); err != nil {
		t.Fatal(err)
	}
	if err := router.AddRule("code:", "echo"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/route", strings.NewReader(`{"prompt":"code: sort"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload routeResponse
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Output != "code: sort" || !payload.Decision.Matched {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestHTTPHandlerForwardsPrompt(t *testing.T) {
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]string
		_ = json.Unmarshal(body, &payload)
		got = payload["prompt"]
		_ = json.NewEncoder(w).Encode(map[string]string{"output": "ok"})
	}))
	defer upstream.Close()
	handler := HTTPHandler{URL: upstream.URL, Client: upstream.Client()}
	output, err := handler.Handle(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if got != "hello" || output != "ok" {
		t.Fatalf("got = %q, output = %q", got, output)
	}
}
