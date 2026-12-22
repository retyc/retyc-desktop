// Command retyc-mountdev is a development harness: it mounts the datarooms of
// one user through the mount adapter of the agent (WinFsp on Windows), before
// the agent, its vault and its login exist. It is not shipped.
//
// The agent itself (the main package) supersedes it for users; it stays for
// development: mounting from a console, with the token of retyc-cli and the
// flags of the WinFsp adapter (-network, -drive, -spool-dir).
//
// It logs in the simplest honest way:
//
//   - the login token is the token.json of retyc-cli (`retyc auth login`),
//     read and refreshed in place at the path given with -token: no config
//     directory is looked up;
//   - the key passphrase is prompted on the console, without echo. It is
//     never accepted from a flag or the environment, and never logged.
//
// What it logs follows the rule of the agent: IDs and errno names, never a
// file or dataroom name (fusefs.SafeLogf); the diagnostic output of the core
// is discarded.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"time"

	"golang.org/x/term"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/auth"
	coreconfig "github.com/retyc/retyc-cli/core/config"
	"github.com/retyc/retyc-cli/core/diag"
	"github.com/retyc/retyc-cli/core/service"
	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
	"github.com/retyc/retyc-desktop/internal/session"
)

// config holds the command-line settings.
type config struct {
	apiURL   string
	token    string
	drive    string
	spoolDir string
	network  bool
}

// unmountTimeout bounds the upload of the files still open at Ctrl+C.
const unmountTimeout = 2 * time.Minute

func main() {
	var cfg config
	flag.StringVar(&cfg.apiURL, "api", buildinfo.ProdAPIBaseURL, "Retyc API `URL`")
	flag.StringVar(&cfg.token, "token", "",
		"`path` of the token.json written by `retyc auth login` (required; refreshed in place)")
	flag.StringVar(&cfg.drive, "drive", "", "drive `letter` to mount on (R:); empty takes the first free from R:")
	flag.StringVar(&cfg.spoolDir, "spool-dir", "", "`directory` of the write spools; empty means the temp directory")
	flag.BoolVar(&cfg.network, "network", false, "mount as a network drive instead of a local disk")
	flag.Parse()

	logger := log.New(os.Stderr, "retyc-mountdev: ", log.LstdFlags)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		// A Ctrl+C before the mount stops the login; after it, serve reads
		// the signals itself.
		select {
		case <-sigs:
			cancel()
		case <-ctx.Done():
		}
	}()
	err := run(ctx, cancel, cfg, logger, sigs)
	cancel()
	if err != nil {
		logger.Printf("%s", err)
		os.Exit(1)
	}
}

func run(
	ctx context.Context, stopLogin context.CancelFunc, cfg config, logger *log.Logger, sigs <-chan os.Signal,
) error {
	if cfg.token == "" {
		return errors.New("-token is required: the path of a token.json written by `retyc auth login`")
	}
	// The core's diagnostic output names files (download errors, progress):
	// it is dropped, never copied to the logs.
	diag.SetOutput(io.Discard)
	if err := api.InitTLSRoots(); err != nil {
		return fmt.Errorf("TLS roots: %w", err)
	}
	auth.SetTokenStore(tokenFile{path: cfg.token})

	client, err := login(ctx, cfg.apiURL)
	if err != nil {
		return err
	}
	identity, err := service.UnlockUserIdentity(ctx, &coreconfig.Config{}, client, readPassphrase)
	if err != nil {
		return fmt.Errorf("unlocking the key: %w", err)
	}

	logf := fusefs.SafeLogf(logger.Printf)
	tree := vfs.New(client, fusefs.TreeOptions(vfs.Options{
		Identity: identity,
		Logf:     logf,
		SpoolDir: cfg.spoolDir,
	}))
	defer func() { _ = tree.Close() }()

	stopLogin() // from here on, serve reads the signals

	return serve(tree, cfg, logf, logger, sigs)
}

// serve mounts, waits for Ctrl+C and unmounts. An unmount refused because
// files are open for writing is reported, and a second Ctrl+C forces it.
func serve(tree *vfs.FS, cfg config, logf func(string, ...any), logger *log.Logger, sigs <-chan os.Signal) error {
	m, err := newMounter(tree, logf, cfg.network)
	if err != nil {
		return err
	}
	point, err := m.Mount(context.Background(), cfg.drive)
	if err != nil {
		return fmt.Errorf("mount: %w", err)
	}
	logger.Printf("mounted on %s; Ctrl+C to unmount", point)
	force := false
	for {
		<-sigs
		logger.Printf("unmounting")
		uctx, cancel := context.WithTimeout(context.Background(), unmountTimeout)
		err := m.Unmount(uctx, force)
		cancel()
		switch {
		case err == nil:
			logger.Printf("unmounted")

			return nil
		case errors.Is(err, mount.ErrBusy) && !force:
			logger.Printf("%s: close them, or press Ctrl+C again to unmount anyway", err)
			force = true
		default:
			return fmt.Errorf("unmount: %w", err)
		}
	}
}

// login returns a client of the API that authenticates with the stored
// token, refreshed when it expires (and written back to the token file).
// One client, one session for the process.
func login(ctx context.Context, apiURL string) (*api.Client, error) {
	if _, err := auth.Tokens().Load(); err != nil {
		return nil, fmt.Errorf("reading the token: %w", err)
	}
	httpClient := session.NewHTTPClient(buildinfo.UserAgent())
	oidc, err := api.FetchOIDCConfig(ctx, apiURL, httpClient)
	if err != nil {
		return nil, fmt.Errorf("fetching the OIDC configuration: %w", err)
	}
	tok, err := auth.GetValidToken(ctx, *oidc, httpClient)
	if err != nil {
		return nil, fmt.Errorf("token (log in again with `retyc auth login`): %w", err)
	}
	src := auth.NewRefreshingTokenSource(tok, *oidc, httpClient, true)

	return api.New(apiURL, buildinfo.UserAgent(), src, false), nil
}

// readPassphrase prompts for the key passphrase on the console, without
// echo. A stdin that is not a terminal is refused: the passphrase is not
// read from a pipe, a file or the environment.
func readPassphrase() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("the passphrase is read from a console only")
	}
	fmt.Fprint(os.Stderr, "Key passphrase: ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("reading the passphrase: %w", err)
	}
	// The core takes a string, which cannot be wiped; the bytes read can.
	defer clear(b)

	return string(b), nil
}
