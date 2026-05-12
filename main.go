package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: prouter serve --rules routes.ini")
	}
	if args[0] != "serve" {
		return fmt.Errorf("unknown command %q", args[0])
	}
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	rulesPath := flags.String("rules", "routes.ini", "path to routes file")
	addr := flags.String("addr", ":8080", "listen address")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	logger := log.New(os.Stderr, "prouter ", log.LstdFlags)
	router := NewRouter(logger)
	if err := router.Register("echo", EchoHandler{}); err != nil {
		return err
	}
	if err := router.Register("upper", UpperHandler{}); err != nil {
		return err
	}
	if upstream := os.Getenv("PROMPT_ROUTER_UPSTREAM"); upstream != "" {
		if err := router.Register("upstream", HTTPHandler{URL: upstream}); err != nil {
			return err
		}
	}
	if err := router.LoadRules(*rulesPath); err != nil {
		return err
	}
	server := &http.Server{
		Addr:              *addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Printf("listening addr=%s rules=%s", *addr, *rulesPath)
		errCh <- server.ListenAndServe()
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-stop:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}
}
