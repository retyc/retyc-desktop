// Command davprobe is a throwaway WebDAV server used to measure how the
// Windows WebDAV client (WebClient service, "Map network drive", `net use`)
// behaves against a server on 127.0.0.1: accepted authentication schemes,
// file size limits, throughput, large listings, and what Windows writes in
// clear on its own disk. See docs/measurements/2026-11-windows-webdav-protocol.md.
//
// It serves an in-memory tree by default (webdav.NewMemFS), so that any
// plaintext found on disk afterwards can only have been written by Windows.
// The authentication middleware is the one the agent ships (retyc-cli
// pkg/dav); the WebDAV handler is the plain x/net/webdav one over MemFS, not
// the pkg/dav tree, which needs an API client.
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
	"log"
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
	ipv6        bool
	dir         string
	authMode    string
	seed        string
	seedEntries int
	log         bool
	logFile     string
	tls         bool
	tlsCertOut  string
}

func main() {
	var cfg config

	flag.StringVar(&cfg.addr, "addr", "127.0.0.1:0",
		"loopback `host:port` to listen on (port 0 picks a free one)")
	flag.BoolVar(&cfg.ipv6, "ipv6", false,
		"also listen on [::1] with the same port (the agent listens on 127.0.0.1 only)")
	flag.StringVar(&cfg.dir, "dir", "", "serve this `directory` instead of an in-memory tree")
	flag.StringVar(&cfg.authMode, "auth", authBasic,
		"authentication: none or basic (user \""+dav.AuthUser+"\", random password per start)")
	flag.StringVar(&cfg.seed, "seed", "",
		"comma-separated `sizes` of test files to create under /seed: decimal MB (49 = 49,000,000 bytes)"+
			" or bytes with a B suffix (50000000B)")
	flag.IntVar(&cfg.seedEntries, "seed-entries", 0, "create a folder /entries-N with `N` small files")
	flag.BoolVar(&cfg.log, "log", false,
		"log every request (method, status, duration, path, Range, Content-Length, auth scheme) on stdout")
	flag.StringVar(&cfg.logFile, "log-file", "", "append the request log to `file` instead of stdout (implies -log)")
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
	logger, closeLog, err := openLog(cfg, out)
	if err != nil {
		return err
	}
	defer closeLog()

	fs := webdav.NewMemFS()
	if cfg.dir != "" {
		fs = webdav.Dir(cfg.dir)
	}
	if err := seedAll(ctx, fs, sizes, cfg.seedEntries, out); err != nil {
		return err
	}
	password, handler, err := newHandler(fs, mode, logger)
	if err != nil {
		return err
	}

	lns, port, err := listen(ctx, cfg, out)
	if err != nil {
		return err
	}
	printBanner(out, cfg, mode, password, port)

	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 30 * time.Second}
	errc := make(chan error, len(lns))
	for _, ln := range lns {
		go func() { errc <- srv.Serve(ln) }()
	}

	select {
	case err := <-errc:
		_ = srv.Close()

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

// openLog returns the request logger of cfg (nil without -log nor -log-file)
// and the function that closes its file.
func openLog(cfg config, out io.Writer) (*log.Logger, func(), error) {
	switch {
	case cfg.logFile != "":
		f, err := os.OpenFile(cfg.logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, nil, fmt.Errorf("opening the log file: %w", err)
		}

		return newLogger(f), func() { _ = f.Close() }, nil
	case cfg.log:
		return newLogger(out), func() {}, nil
	default:
		return nil, func() {}, nil
	}
}

func newLogger(w io.Writer) *log.Logger { return log.New(w, "", log.Ltime|log.Lmicroseconds) }

// newHandler returns the WebDAV handler over fs, behind the authentication
// of mode and, when logger is set, the request log. Errors of the WebDAV
// handler itself are logged too.
func newHandler(fs webdav.FileSystem, mode string, logger *log.Logger) (string, http.Handler, error) {
	h := &webdav.Handler{FileSystem: fs, LockSystem: webdav.NewMemLS()}
	if logger != nil {
		h.Logger = func(r *http.Request, err error) {
			if err != nil {
				logger.Printf("handler error: %s %q: %v", r.Method, r.URL.Path, err)
			}
		}
	}
	password, handler, err := withAuth(mode, h)
	if err != nil {
		return "", nil, err
	}
	if logger != nil {
		handler = logRequests(handler, logger)
	}

	return password, handler, nil
}

// listen opens the listeners of cfg (127.0.0.1, plus [::1] on the same port
// with -ipv6), with TLS when asked, and returns them with the port.
func listen(ctx context.Context, cfg config, out io.Writer) ([]net.Listener, int, error) {
	lc := &net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp", cfg.addr)
	if err != nil {
		return nil, 0, fmt.Errorf("listening on %s: %w", cfg.addr, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	lns := []net.Listener{ln}
	closeAll := func() {
		for _, l := range lns {
			_ = l.Close()
		}
	}
	if cfg.ipv6 {
		addr6 := net.JoinHostPort("::1", strconv.Itoa(port))
		ln6, err := lc.Listen(ctx, "tcp", addr6)
		if err != nil {
			closeAll()

			return nil, 0, fmt.Errorf("listening on %s: %w", addr6, err)
		}
		lns = append(lns, ln6)
	}
	if !cfg.tls {
		return lns, port, nil
	}
	cert, err := selfSignedCert(time.Now())
	if err == nil {
		err = os.WriteFile(cfg.tlsCertOut, cert.Certificate[0], 0o600)
	}
	if err != nil {
		closeAll()

		return nil, 0, fmt.Errorf("TLS certificate: %w", err)
	}
	fmt.Fprintf(out, "certificate (DER) written to %s (a new one at each start)\n", cfg.tlsCertOut)
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	for i, l := range lns {
		lns[i] = tls.NewListener(l, tlsConfig)
	}

	return lns, port, nil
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

	listening, _, _ := net.SplitHostPort(cfg.addr)
	if cfg.ipv6 {
		listening += " and [::1]"
	}
	fmt.Fprintf(out, "davprobe serving %s on %s port %s, auth %s\n", tree, listening, p, mode)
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
