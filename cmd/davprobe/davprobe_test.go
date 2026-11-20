package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"golang.org/x/net/webdav"

	"github.com/retyc/retyc-cli/pkg/dav"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestParseAuthMode(t *testing.T) {
	for _, s := range []string{authNone, authBasic} {
		if got, err := parseAuthMode(s); err != nil || got != s {
			t.Errorf("parseAuthMode(%q) = %q, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "Basic", "digest", "ntlm"} {
		if _, err := parseAuthMode(s); err == nil {
			t.Errorf("parseAuthMode(%q): want an error", s)
		}
	}
}

func TestWithAuthNone(t *testing.T) {
	password, h, err := withAuth(authNone, okHandler())
	if err != nil || password != "" {
		t.Fatalf("withAuth(none) = %q, %v", password, err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "PROPFIND", "/", nil))
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestWithAuthBasic(t *testing.T) {
	password, h, err := withAuth(authBasic, okHandler())
	if err != nil {
		t.Fatal(err)
	}
	// 128 bits, raw URL-safe base64.
	if len(password) != 22 {
		t.Errorf("password length = %d, want 22", len(password))
	}
	other, _, err := withAuth(authBasic, okHandler())
	if err != nil {
		t.Fatal(err)
	}
	if other == password {
		t.Error("two starts got the same password")
	}

	cases := []struct {
		name       string
		user, pass string
		setAuth    bool
		want       int
	}{
		{"no credentials", "", "", false, http.StatusUnauthorized},
		{"wrong password", dav.AuthUser, "nope", true, http.StatusUnauthorized},
		{"wrong user", "admin", password, true, http.StatusUnauthorized},
		{"right credentials", dav.AuthUser, password, true, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), "PROPFIND", "/", nil)
			if tc.setAuth {
				r.SetBasicAuth(tc.user, tc.pass)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusUnauthorized && !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Basic ") {
				t.Errorf("WWW-Authenticate = %q, want a Basic challenge", rec.Header().Get("WWW-Authenticate"))
			}
		})
	}
}

func TestParseSizes(t *testing.T) {
	got, err := parseSizes(" 10, 49,50000000B ,,1024,49,50000000b")
	if err != nil {
		t.Fatal(err)
	}
	want := []seedSize{
		{"10MB.bin", 10_000_000},
		{"49MB.bin", 49_000_000},
		{"50000000B.bin", 50_000_000},
		{"1024MB.bin", 1_024_000_000},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %v, want %v", i, got[i], want[i])
		}
	}
	if got, err := parseSizes(""); err != nil || len(got) != 0 {
		t.Errorf(`parseSizes("") = %v, %v`, got, err)
	}
	for _, bad := range []string{"x", "0", "-1", "10MB", "1.5", "B", "99999999999"} {
		if _, err := parseSizes(bad); err == nil {
			t.Errorf("parseSizes(%q): want an error", bad)
		}
	}
}

func TestCanaryPrefixNotInSource(t *testing.T) {
	if got := canaryPrefix(); got != "DAVPROBE"+"-CANARY" {
		t.Fatalf("canaryPrefix() = %q", got)
	}
	src, err := os.ReadFile("seed.go")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(src, []byte(canaryPrefix())) {
		t.Error("seed.go contains the canary literally: the binary would match the disk search")
	}
}

func TestSeedReaderDeterministic(t *testing.T) {
	const size = 3*blockSize + 123
	all, err := io.ReadAll(newSeedReader("a.bin", size))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != size {
		t.Fatalf("len = %d, want %d", len(all), size)
	}
	// Reading byte by byte gives the same content.
	slow, err := io.ReadAll(iotest.OneByteReader(newSeedReader("a.bin", size)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(all, slow) {
		t.Error("content depends on the read size")
	}
	if err := iotest.TestReader(newSeedReader("a.bin", size), all); err != nil {
		t.Error(err)
	}
	// Each block starts with a canary line naming the file and the block.
	for b := range 4 {
		line := canaryPrefix() + ":a.bin:" + strings.Repeat("0", 7) + strconv.Itoa(b) + "\n"
		if !bytes.HasPrefix(all[b*blockSize:], []byte(line)) {
			t.Errorf("block %d does not start with %q", b, line)
		}
	}
	// Another name gives other content.
	other, _ := io.ReadAll(newSeedReader("b.bin", size))
	if bytes.Equal(all[100:blockSize], other[100:blockSize]) {
		t.Error("two names share their random bytes")
	}
}

func TestSeedAll(t *testing.T) {
	fs := webdav.NewMemFS()
	sizes := []seedSize{{"small.bin", 10}, {"two.bin", 2*blockSize + 1}}
	var out bytes.Buffer
	if err := seedAll(t.Context(), fs, sizes, 25, &out); err != nil {
		t.Fatal(err)
	}
	for _, s := range sizes {
		f, err := fs.OpenFile(t.Context(), seedDir+"/"+s.name, os.O_RDONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(data)) != s.size {
			t.Errorf("%s: %d bytes, want %d", s.name, len(data), s.size)
		}
		sum := sha256.Sum256(data)
		line := s.name + "  " + strconv.FormatInt(s.size, 10) + " bytes  sha256 " + hex.EncodeToString(sum[:])
		if !strings.Contains(out.String(), line) {
			t.Errorf("output does not report %s with its hash:\n%s", s.name, out.String())
		}
	}

	dir, err := fs.OpenFile(t.Context(), "/entries-25", os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	infos, err := dir.Readdir(-1)
	_ = dir.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 25 {
		t.Errorf("/entries-25 has %d entries, want 25", len(infos))
	}

	// Seeding again (e.g. into an existing -dir) succeeds.
	if err := seedAll(t.Context(), fs, sizes, 25, io.Discard); err != nil {
		t.Errorf("second seeding: %v", err)
	}
}

func TestLogRequests(t *testing.T) {
	var out bytes.Buffer
	_, h, err := withAuth(authBasic, okHandler())
	if err != nil {
		t.Fatal(err)
	}
	h = logRequests(h, newLogger(&out))

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/dir/a%20b.txt", strings.NewReader("hello"))
	r.Header.Set("Authorization", "Basic c2VjcmV0")
	r.Header.Set("User-Agent", "Microsoft-WebDAV-MiniRedir/10.0.26100")
	r.Header.Set("Range", "bytes=0-1")
	h.ServeHTTP(httptest.NewRecorder(), r)

	got := out.String()
	for _, want := range []string{
		`user-agent: "Microsoft-WebDAV-MiniRedir/10.0.26100"`,
		`PUT "/dir/a b.txt" status=401`,
		"auth=Basic ", "range=bytes=0-1", "reqlen=5", "resplen=",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "c2VjcmV0") {
		t.Error("log contains the credentials")
	}
}

func TestSelfSignedCert(t *testing.T) {
	cert, err := selfSignedCert(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	for _, host := range []string{"localhost", "127.0.0.1", "::1"} {
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: pool}); err != nil {
			t.Errorf("verify for %s: %v", host, err)
		}
	}
}

func TestNewHandlerLogsHandlerErrors(t *testing.T) {
	var out bytes.Buffer
	_, h, err := newHandler(webdav.NewMemFS(), authNone, newLogger(&out))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "PROPFIND", "/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	got := out.String()
	for _, want := range []string{`handler error: PROPFIND "/missing"`, `PROPFIND "/missing" status=404`} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q:\n%s", want, got)
		}
	}
}

func TestOpenLogFile(t *testing.T) {
	p := t.TempDir() + "/davprobe.log"
	var stdout bytes.Buffer
	logger, closeLog, err := openLog(config{logFile: p}, &stdout)
	if err != nil {
		t.Fatal(err)
	}
	logger.Print("hello")
	closeLog()
	data, err := os.ReadFile(p) //nolint:gosec // the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hello") || stdout.Len() != 0 {
		t.Errorf("file = %q, stdout = %q", data, stdout.String())
	}
	if logger, _, _ := openLog(config{}, &stdout); logger != nil {
		t.Error("a logger without -log nor -log-file")
	}
}

func TestListenIPv6SamePort(t *testing.T) {
	lns, port, err := listen(t.Context(), config{addr: "127.0.0.1:0", ipv6: true}, io.Discard)
	if err != nil {
		t.Skipf("no IPv6 loopback here: %v", err)
	}
	defer func() {
		for _, l := range lns {
			_ = l.Close()
		}
	}()
	if len(lns) != 2 {
		t.Fatalf("%d listeners, want 2", len(lns))
	}
	for _, l := range lns {
		if got := l.Addr().(*net.TCPAddr).Port; got != port {
			t.Errorf("%s: port %d, want %d", l.Addr(), got, port)
		}
	}
}
