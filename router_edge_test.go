package main

import (
	"context"
	"testing"
)

func TestMatchTieKeepsFileOrder(t *testing.T) {
	router := NewRouter(nil)
	if err := router.AddRule("ab", "echo"); err != nil {
		t.Fatal(err)
	}
	if err := router.AddRule("ab", "upper"); err != nil {
		t.Fatal(err)
	}
	rule, ok := router.Match("abc")
	if !ok || rule.Handler != "echo" {
		t.Fatalf("Match() = %+v, %t", rule, ok)
	}
}

func TestRouteNoMatch(t *testing.T) {
	router := NewRouter(nil)
	if _, _, err := router.Route(context.Background(), "hello"); err == nil {
		t.Fatal("Route() error = nil, want error")
	}
}

func TestRegisterRejectsEmptyName(t *testing.T) {
	router := NewRouter(nil)
	if err := router.Register(" ", EchoHandler{}); err == nil {
		t.Fatal("Register() error = nil, want error")
	}
}
