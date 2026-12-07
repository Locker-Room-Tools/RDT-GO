package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"rdt/internal/add"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "rdt-rpc:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("rdt-rpc", flag.ContinueOnError)
	flags.SetOutput(stderr)
	address := flags.String("listen", "127.0.0.1:0", "loopback IP and port (0 selects an available port)")
	project := flags.String("project-dir", ".", "directory containing the Compose files to preview")
	catalog := flags.String("preset-dir", "", "explicit local catalog directory (default: built-in catalog)")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}

	projectDir, err := add.ResolveDirectory(*project)
	if err != nil {
		return fmt.Errorf("project directory: %w", err)
	}
	var presetDir string
	if *catalog != "" {
		presetDir, err = add.ResolveDirectory(*catalog)
		if err != nil {
			return fmt.Errorf("preset directory: %w", err)
		}
	}
	listener, err := listenLoopback(*address)
	if err != nil {
		return err
	}
	defer listener.Close()

	bound := listener.Addr().String()
	server := &http.Server{
		Handler:           newHandler(bound, projectDir, presetDir),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()

	if _, err := fmt.Fprintf(out, "http://%s/rpc\n", bound); err != nil {
		return err
	}
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func listenLoopback(address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return nil, errors.New("--listen requires a loopback IP and port")
	}
	return net.Listen("tcp", address)
}
