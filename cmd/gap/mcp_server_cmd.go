package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func runMCPEntry(args []string) bool {
	if !slices.Contains(args, "mcp") {
		return false
	}
	root := rootCmd()
	cmd, _, e := root.Find(args)
	if e != nil || cmd.Name() != "mcp" {
		return false
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root.SetArgs(args)
	root.SetOut(os.Stderr)
	root.SetErr(os.Stderr)
	if e = root.ExecuteContext(ctx); e != nil {
		fmt.Fprintln(os.Stderr, "gap mcp:", e)
		stop()
		os.Exit(1)
	}
	return true
}

func newGapMCPCommand() *cobra.Command {
	var transport, project, profile, listen, network, file string
	var origins, hosts []string
	var opts gapMCPServerOptions
	c := &cobra.Command{Use: "mcp", GroupID: "inspect", Short: "Serve GAP tools over stdio or authenticated local HTTP", Example: "  gap mcp\n  gap mcp --transport http --token-file /private/path/gap-token", Args: cobra.NoArgs}
	f := c.Flags()
	f.StringVar(&transport, "transport", "stdio", "stdio or http")
	f.StringVar(&project, "project", "", "absolute project directory, fixed for this process")
	f.StringVar(&profile, "profile", "", "operator-selected GAP profile")
	f.BoolVar(&opts.AllowMutations, "allow-mutations", false, "enable guarded package changes and diagnostics")
	f.BoolVar(&opts.AllowHooks, "allow-hooks", false, "allow hook requests, not execution: M2 refuses all required hooks")
	f.StringVar(&listen, "listen", "127.0.0.1:0", "numeric listener address and port (HTTP only)")
	f.StringVar(&network, "network", "loopback", "loopback or verified tailnet (HTTP only)")
	f.StringVar(&file, "token-file", "", "owner-only file containing a random bearer token (HTTP only)")
	f.StringArrayVar(&origins, "allow-origin", nil, "allow this exact browser origin (HTTP only)")
	f.StringArrayVar(&hosts, "allow-host", nil, "allow this additional canonical host:port (HTTP only)")
	c.RunE = func(cmd *cobra.Command, _ []string) (finalErr error) {
		ctx := cmd.Context()
		if transport != "stdio" && transport != "http" {
			return errors.New("transport must be stdio or http")
		}
		env, hasToken := os.LookupEnv("GAP_MCP_TOKEN")
		if hasToken {
			if err := os.Unsetenv("GAP_MCP_TOKEN"); err != nil {
				return errors.New("could not isolate the bearer token")
			}
		}
		var token string
		var addr netip.AddrPort
		if transport == "stdio" {
			for _, flag := range []string{"listen", "network", "token-file", "allow-origin", "allow-host"} {
				if f.Changed(flag) {
					return errors.New("HTTP flags are not valid for stdio")
				}
			}
			if hasToken {
				return errors.New("GAP_MCP_TOKEN is only valid for HTTP")
			}
		} else {
			var err error
			token, err = gapMCPToken(file, env)
			if err != nil {
				return err
			}
			var own []netip.Addr
			if network == "tailnet" {
				own, err = gapLocalTailnet(ctx)
				if err != nil {
					return err
				}
			}
			addr, err = gapMCPBind(listen, network, own)
			if err != nil {
				return err
			}
		}
		home, src, err := gapHomes()
		if err != nil {
			return err
		}
		if project == "" {
			project, err = invokingProjectRoot()
			if err != nil {
				return err
			}
		}
		p, err := newGapProject(home, src, project, profile)
		if err != nil {
			return errors.New("invalid operator directory or profile")
		}
		svc, err := newGapMCPService(p, opts)
		if err != nil {
			return err
		}
		defer func() {
			end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			finalErr = errors.Join(finalErr, svc.stop(end))
		}()
		server, err := newGapMCPServer(svc)
		if err != nil {
			return err
		}
		if transport == "stdio" {
			fmt.Fprintln(os.Stderr, "GAP MCP stdio ready")
			err = server.Run(ctx, &mcp.StdioTransport{MaxLineLength: gapMCPBodyLimit})
			if errors.Is(err, context.Canceled) && ctx.Err() != nil {
				return nil
			}
			return err
		}
		ln, err := net.Listen("tcp", addr.String())
		if err != nil {
			return err
		}
		defer ln.Close()
		bound := ln.Addr().String()
		sdk := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: gapMCPBodyLimit, PropagateRequestCancellation: true, DisableLocalhostProtection: true})
		handler, err := newGapHTTPGuard(bound, hosts, origins, token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ctx.Err() != nil {
				http.Error(w, "Server shutting down", 503)
				return
			}
			sdk.ServeHTTP(w, r)
		}))
		if err != nil {
			return err
		}
		srv := &http.Server{Handler: handler, MaxHeaderBytes: 16 << 10, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 16 * time.Minute, IdleTimeout: 30 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }, ErrorLog: log.New(io.Discard, "", 0)}
		fmt.Fprintf(os.Stderr, "GAP MCP HTTP ready: http://%s/mcp\n", bound)
		done := make(chan error, 1)
		go func() { done <- srv.Serve(ln) }()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := srv.Shutdown(end)
			if err != nil {
				srv.Close()
			}
			return err
		}
	}
	return c
}
