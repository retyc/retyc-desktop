package main

import (
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// statusRecorder captures the status and the size of a response.
type statusRecorder struct {
	http.ResponseWriter

	status int
	bytes  int64
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(p)
	r.bytes += int64(n)

	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests logs one line per request once it is answered, and the
// User-Agent each time it changes. It wraps the authentication, so refused
// requests are logged too, with the scheme the client tried (never the
// credentials).
func logRequests(next http.Handler, out io.Writer) http.Handler {
	logger := log.New(out, "", log.Ltime|log.Lmicroseconds)
	var (
		mu     sync.Mutex
		lastUA string
	)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if ua := r.UserAgent(); ua != lastUA {
			lastUA = ua
			logger.Printf("user-agent: %q", ua)
		}
		mu.Unlock()

		rec := &statusRecorder{ResponseWriter: w}
		start := time.Now()
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		logger.Print(requestLine(r, rec.status, rec.bytes, time.Since(start)))
	})
}

// requestLine formats a request log line.
func requestLine(r *http.Request, status int, written int64, d time.Duration) string {
	var b strings.Builder
	b.WriteString(r.Method)
	b.WriteByte(' ')
	b.WriteString(strconv.Quote(r.URL.Path))
	field := func(name, value string) {
		if value != "" {
			b.WriteString(" " + name + "=" + value)
		}
	}
	field("status", strconv.Itoa(status))
	field("dur", d.Round(time.Microsecond).String())
	scheme, _, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if scheme == "" {
		scheme = "-"
	}
	field("auth", scheme)
	field("depth", r.Header.Get("Depth"))
	field("range", r.Header.Get("Range"))
	if r.ContentLength > 0 {
		field("reqlen", strconv.FormatInt(r.ContentLength, 10))
	}
	field("resplen", strconv.FormatInt(written, 10))
	field("dest", r.Header.Get("Destination"))
	field("overwrite", r.Header.Get("Overwrite"))

	return b.String()
}
