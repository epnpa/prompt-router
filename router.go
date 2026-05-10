package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	ErrNoMatch        = errors.New("no route matched")
	ErrUnknownHandler = errors.New("handler not registered")
)

type Rule struct {
	Prefix  string `json:"prefix"`
	Handler string `json:"handler"`
}

type Decision struct {
	Prefix  string `json:"prefix,omitempty"`
	Handler string `json:"handler,omitempty"`
	Matched bool   `json:"matched"`
	Reason  string `json:"reason,omitempty"`
}

type Handler interface {
	Handle(context.Context, string) (string, error)
}

type HandlerFunc func(context.Context, string) (string, error)

func (f HandlerFunc) Handle(ctx context.Context, prompt string) (string, error) {
	return f(ctx, prompt)
}

type Router struct {
	rules    []Rule
	handlers map[string]Handler
	logger   *log.Logger
}

func NewRouter(logger *log.Logger) *Router {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Router{
		handlers: make(map[string]Handler),
		logger:   logger,
	}
}

func (r *Router) Register(name string, h Handler) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("handler name is empty")
	}
	if h == nil {
		return fmt.Errorf("handler %q is nil", name)
	}
	r.handlers[name] = h
	return nil
}

func (r *Router) AddRule(prefix, handler string) error {
	prefix = strings.TrimSpace(prefix)
	handler = strings.TrimSpace(handler)
	if prefix == "" {
		return errors.New("rule prefix is empty")
	}
	if handler == "" {
		return fmt.Errorf("rule %q has no handler", prefix)
	}
	r.rules = append(r.rules, Rule{Prefix: prefix, Handler: handler})
	return nil
}

func (r *Router) LoadRules(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	rules, err := ParseRules(file)
	if err != nil {
		return err
	}
	r.rules = rules
	return nil
}

func ParseRules(rd io.Reader) ([]Rule, error) {
	scanner := bufio.NewScanner(rd)
	var rules []Rule
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("line %d: expected prefix = handler", lineNo)
		}
		prefix := strings.TrimSpace(parts[0])
		handler := strings.TrimSpace(parts[1])
		if prefix == "" || handler == "" {
			return nil, fmt.Errorf("line %d: empty prefix or handler", lineNo)
		}
		rules = append(rules, Rule{Prefix: prefix, Handler: handler})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return rules, nil
}

func (r *Router) Match(prompt string) (Rule, bool) {
	var best Rule
	found := false
	bestLen := -1
	for _, rule := range r.rules {
		if rule.Prefix == "*" {
			if !found {
				best = rule
				found = true
				bestLen = 0
			}
			continue
		}
		if strings.HasPrefix(prompt, rule.Prefix) && len(rule.Prefix) > bestLen {
			best = rule
			found = true
			bestLen = len(rule.Prefix)
		}
	}
	return best, found
}

func (r *Router) Route(ctx context.Context, prompt string) (Decision, string, error) {
	rule, ok := r.Match(prompt)
	if !ok {
		decision := Decision{Matched: false, Reason: "no route matched"}
		r.logDecision(decision, len(prompt))
		return decision, "", ErrNoMatch
	}
	handler, ok := r.handlers[rule.Handler]
	if !ok {
		decision := Decision{Prefix: rule.Prefix, Handler: rule.Handler, Matched: true, Reason: "handler not registered"}
		r.logDecision(decision, len(prompt))
		return decision, "", fmt.Errorf("%w: %s", ErrUnknownHandler, rule.Handler)
	}
	output, err := handler.Handle(ctx, prompt)
	if err != nil {
		decision := Decision{Prefix: rule.Prefix, Handler: rule.Handler, Matched: true, Reason: "handler failed"}
		r.logDecision(decision, len(prompt))
		return decision, "", err
	}
	decision := Decision{Prefix: rule.Prefix, Handler: rule.Handler, Matched: true}
	r.logDecision(decision, len(prompt))
	return decision, output, nil
}

func (r *Router) logDecision(d Decision, promptLen int) {
	r.logger.Printf("route prompt_len=%d prefix=%q handler=%q matched=%t reason=%q", promptLen, d.Prefix, d.Handler, d.Matched, d.Reason)
}

type routeRequest struct {
	Prompt string `json:"prompt"`
}

type routeResponse struct {
	Decision Decision `json:"decision"`
	Output   string   `json:"output,omitempty"`
	Error    string   `json:"error,omitempty"`
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	switch {
	case req.Method == http.MethodGet && req.URL.Path == "/healthz":
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":"ok"}`)
		return
	case req.Method == http.MethodPost && req.URL.Path == "/route":
		r.handleRoute(w, req)
		return
	default:
		http.NotFound(w, req)
	}
}

func (r *Router) handleRoute(w http.ResponseWriter, req *http.Request) {
	defer req.Body.Close()
	body, err := io.ReadAll(io.LimitReader(req.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, routeResponse{Error: "read request body"})
		return
	}
	var input routeRequest
	if err := json.Unmarshal(body, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, routeResponse{Error: "invalid json"})
		return
	}
	input.Prompt = strings.TrimSpace(input.Prompt)
	if input.Prompt == "" {
		writeJSON(w, http.StatusBadRequest, routeResponse{Error: "prompt is required"})
		return
	}
	decision, output, err := r.Route(req.Context(), input.Prompt)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNoMatch) {
			status = http.StatusNotFound
		} else if errors.Is(err, ErrUnknownHandler) {
			status = http.StatusUnprocessableEntity
		}
		writeJSON(w, status, routeResponse{Decision: decision, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, routeResponse{Decision: decision, Output: output})
}

func writeJSON(w http.ResponseWriter, status int, payload routeResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type EchoHandler struct{}

func (EchoHandler) Handle(_ context.Context, prompt string) (string, error) {
	return prompt, nil
}

type UpperHandler struct{}

func (UpperHandler) Handle(_ context.Context, prompt string) (string, error) {
	return strings.ToUpper(prompt), nil
}

type HTTPHandler struct {
	URL    string
	Client *http.Client
}

func (h HTTPHandler) Handle(ctx context.Context, prompt string) (string, error) {
	if strings.TrimSpace(h.URL) == "" {
		return "", errors.New("upstream URL is empty")
	}
	body, err := json.Marshal(map[string]string{"prompt": prompt})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("upstream status %d", resp.StatusCode)
	}
	var payload struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal(data, &payload); err == nil && payload.Output != "" {
		return payload.Output, nil
	}
	return strings.TrimSpace(string(data)), nil
}
