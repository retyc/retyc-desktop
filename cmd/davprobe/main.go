// Command davprobe is a throwaway WebDAV server used to measure how the
// Windows WebDAV client (WebClient service, "Map network drive", `net use`)
// behaves against a server on 127.0.0.1: accepted authentication schemes,
// file size limits, throughput, large listings, and what Windows writes in
// clear on its own disk. See docs/measurements/2026-11-windows-webdav-protocol.md.
//
// It serves an in-memory tree by default (webdav.NewMemFS), so that any
// plaintext found on disk afterwards can only have been written by Windows.
// The authentication middleware is the one the agent ships (retyc-cli pkg/dav).
//
// It is a test tool: unlike the agent, it logs file names in clear.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"time"

	"golang.org/x/net/webdav"

	"github.com/retyc/retyc-cli/pkg/dav"
)

// config holds the command-line settings.
type config struct {
	addr        string
	dir         string
	authMode    string
	seed        string
	seedEntries int
	log         bool
	tls         bool
	tlsCertOut  string
}

func main() {
	var cfg config

	flag.StringVar(&cfg.addr, "addr", "127.0.0.1:0",
		"loopback `host:port` to listen on (port 0 picks a free one)")
	flag.StringVar(&cfg.dir, "dir", "", "serve this `directory` instead of an in-memory tree")
	flag.StringVar(&cfg.authMode, "auth", authBasic,
		"authentication: none or basic (user \""+dav.AuthUser+"\", random password per start)")
	flag.StringVar(&cfg.seed, "seed", "",
		"comma-separated `sizes` of test files to create under /seed: decimal MB (49 = 49,000,000 bytes)"+
			" or bytes with a B suffix (50000000B)")
	flag.IntVar(&cfg.seedEntries, "seed-entries", 0, "create a folder /entries-N with `N` small files")
	flag.BoolVar(&cfg.log, "log", false,
		"log every request (method, status, duration, path, Range, Content-Length, auth scheme) on stdout")
	flag.BoolVar(&cfg.tls, "tls", false, "serve HTTPS with a self-signed certificate (written to -tls-cert-out)")
	flag.StringVar(&cfg.tlsCertOut, "tls-cert-out", "davprobe.cer",
		"`file` the self-signed certificate (DER) is written to with -tls")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, cfg, os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "davprobe:", err)
		os.Exit(1)
	}
}

// run serves until ctx ends.
func run(ctx context.Context, cfg config, out io.Writer) error {
	mode, err := parseAuthMode(cfg.authMode)
	if err != nil {
		return err
	}
	// A test server reachable from the network has no use here, and with
	// -auth none it would expose the tree to anyone.
	if !dav.IsLoopbackAddr(cfg.addr) {
		return fmt.Errorf("-addr %q is not a loopback address", cfg.addr)
	}
	sizes, err := parseSizes(cfg.seed)
	if err != nil {
		return err
	}

	fs := webdav.NewMemFS()
	if cfg.dir != "" {
		fs = webdav.Dir(cfg.dir)
	}
	if err := seedAll(ctx, fs, sizes, cfg.seedEntries, out); err != nil {
		return err
	}

	var handler http.Handler = &webdav.Handler{FileSystem: fs, LockSystem: webdav.NewMemLS()}
	password, handler, err := withAuth(mode, handler)
	if err != nil {
		return err
	}
	if cfg.log {
		handler = logRequests(handler, out)
	}

	ln, port, err := listen(ctx, cfg, out)
	if err != nil {
		return err
	}
	printBanner(out, cfg, mode, password, port)

	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 30 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("shutting down: %w", err)
	}
	fmt.Fprintln(out, "stopped")

	return nil
}

// listen opens the listener of cfg, with TLS when asked, and returns it with
// the port it got.
func listen(ctx context.Context, cfg config, out io.Writer) (net.Listener, int, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.addr)
	if err != nil {
		return nil, 0, fmt.Errorf("listening on %s: %w", cfg.addr, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if !cfg.tls {
		return ln, port, nil
	}
	cert, err := selfSignedCert(time.Now())
	if err == nil {
		err = os.WriteFile(cfg.tlsCertOut, cert.Certificate[0], 0o600)
	}
	if err != nil {
		_ = ln.Close()

		return nil, 0, fmt.Errorf("TLS certificate: %w", err)
	}
	fmt.Fprintf(out, "certificate (DER) written to %s\n", cfg.tlsCertOut)
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}

	return tls.NewListener(ln, tlsConfig), port, nil
}

// printBanner prints the URLs, the credentials (once) and the commands that
// map the server as a drive, for both the IP and the hostname forms.
func printBanner(out io.Writer, cfg config, mode, password string, port int) {
	scheme, uncSSL := "http", ""
	if cfg.tls {
		scheme, uncSSL = "https", "@SSL"
	}
	tree := "memory (nothing on disk)"
	if cfg.dir != "" {
		tree = cfg.dir
	}
	p := strconv.Itoa(port)

	fmt.Fprintf(out, "davprobe serving %s, auth %s\n", tree, mode)
	cred := ""
	if mode == authBasic {
		fmt.Fprintf(out, "user: %s\npassword: %s\n", dav.AuthUser, password)
		cred = " /user:" + dav.AuthUser + " " + password
	}
	for _, host := range []string{"127.0.0.1", "localhost"} {
		url := scheme + "://" + host + ":" + p + "/"
		fmt.Fprintf(out, "\nURL: %s\n", url)
		fmt.Fprintf(out, "  net use R: %s%s /persistent:no\n", url, cred)
		fmt.Fprintf(out, "  net use R: \\\\%s%s@%s\\DavWWWRoot%s /persistent:no\n", host, uncSSL, p, cred)
	}
	fmt.Fprintln(out, "\nunmap: net use R: /delete   stop: Ctrl+C")
}
