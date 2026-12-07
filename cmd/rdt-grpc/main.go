package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"

	"rdt/internal/add"
	rpc "rdt/internal/rpcv1"
	"rdt/internal/version"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Fprintf(os.Stdout, "rdt-grpc %s\n", version.Value)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "rdt-grpc:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("rdt-grpc", flag.ContinueOnError)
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
	server := grpc.NewServer(grpc.MaxRecvMsgSize(256 * 1024))
	rpc.RegisterRdtPreviewServer(server, previewServer{projectDir: projectDir, catalogDir: presetDir})
	stop := context.AfterFunc(ctx, server.Stop)
	defer stop()

	if _, err := fmt.Fprintf(out, "http://%s\n", bound); err != nil {
		return err
	}
	if err := server.Serve(listener); !errors.Is(err, grpc.ErrServerStopped) {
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
