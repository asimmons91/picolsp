package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"

	"github.com/asimmons91/picolsp/internal/lsp"
)

type serverOptions struct {
	logLevel string
	logFile  string
	tcp      string
	stdio    bool
}

func parseServerArgs(args []string) (serverOptions, error) {
	opts := serverOptions{logLevel: "warn"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--stdio":
			opts.stdio = true
		case arg == "--log-level" || strings.HasPrefix(arg, "--log-level="):
			var val string
			if strings.HasPrefix(arg, "--log-level=") {
				val = strings.TrimPrefix(arg, "--log-level=")
			} else {
				if i+1 >= len(args) {
					return opts, fmt.Errorf("--log-level requires a value")
				}
				i++
				val = args[i]
			}
			if _, err := lsp.ParseLogLevel(val); err != nil {
				return opts, err
			}
			opts.logLevel = val
		case arg == "--log-file" || strings.HasPrefix(arg, "--log-file="):
			if strings.HasPrefix(arg, "--log-file=") {
				opts.logFile = strings.TrimPrefix(arg, "--log-file=")
			} else {
				if i+1 >= len(args) {
					return opts, fmt.Errorf("--log-file requires a path")
				}
				i++
				opts.logFile = args[i]
			}
			if opts.logFile == "" {
				return opts, fmt.Errorf("--log-file requires a non-empty path")
			}
		case arg == "--tcp" || strings.HasPrefix(arg, "--tcp="):
			if strings.HasPrefix(arg, "--tcp=") {
				opts.tcp = strings.TrimPrefix(arg, "--tcp=")
			} else {
				if i+1 >= len(args) {
					return opts, fmt.Errorf("--tcp requires host:port")
				}
				i++
				opts.tcp = args[i]
			}
			if opts.tcp == "" {
				return opts, fmt.Errorf("--tcp requires a non-empty host:port")
			}
		default:
			return opts, fmt.Errorf("unknown server option %q", arg)
		}
	}
	return opts, nil
}

func openServerLogger(opts serverOptions, stderr io.Writer) (*log.Logger, func(), error) {
	out := stderr
	closeFn := func() {}
	if opts.logFile != "" {
		f, err := os.OpenFile(opts.logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, nil, err
		}
		out = f
		closeFn = func() { _ = f.Close() }
	}
	return log.New(out, "picolsp: ", log.LstdFlags|log.Lmicroseconds), closeFn, nil
}

func runServer(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, err := parseServerArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "picolsp: %v\n", err)
		fmt.Fprintln(stderr, "usage: picolsp [--stdio] [--log-level error|warn|info|debug] [--log-file path] [--tcp host:port]")
		return 1
	}
	logger, closeLog, err := openServerLogger(opts, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "picolsp: opening log file: %v\n", err)
		return 1
	}
	defer closeLog()
	level, err := lsp.ParseLogLevel(opts.logLevel)
	if err != nil {
		fmt.Fprintf(stderr, "picolsp: %v\n", err)
		return 1
	}
	newServer := func() *lsp.Server {
		srv := lsp.NewServer(logger)
		srv.SetLogLevel(level)
		return srv
	}
	if opts.tcp != "" {
		ln, err := net.Listen("tcp", opts.tcp)
		if err != nil {
			fmt.Fprintf(stderr, "picolsp: listening on %s: %v\n", opts.tcp, err)
			return 1
		}
		defer ln.Close()
		if level >= lsp.LogInfo {
			logger.Printf("listening on %s", ln.Addr())
		}
		for {
			conn, err := ln.Accept()
			if err != nil {
				return 1
			}
			// One session per connection, handled sequentially.
			_ = lsp.Run(context.Background(), conn, logger, newServer())
			_ = conn.Close()
		}
	}
	return lsp.RunIO(context.Background(), stdin, stdout, logger, newServer())
}
