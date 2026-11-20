package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/webdav"
)

const (
	// seedDir holds the seeded files of -seed.
	seedDir = "/seed"
	// blockSize is the period of the canary lines in a seeded file.
	blockSize = 4096
	// megabyte is a decimal megabyte: the WebClient limit is set in bytes
	// (FileSizeLimitInBytes, 50,000,000 by default), so test sizes are
	// decimal to fall on both sides of it.
	megabyte = 1_000_000
)

// canaryPrefix returns the marker written in clear in every seeded block and
// entry, to be searched for on the Windows disk. It is built at run time
// from a reversed literal so that the davprobe binary itself does not
// contain it and cannot be a false positive of the search.
func canaryPrefix() string {
	r := []rune("YRANAC-EBORPVAD")
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}

	return string(r)
}

// seedSize is a test file to create: its name under seedDir and its size.
type seedSize struct {
	name string
	size int64
}

// parseSizes parses the -seed list: "10,49,51" (decimal MB) or "50000000B"
// (bytes). An empty list is valid; a repeated size is created once.
func parseSizes(s string) ([]seedSize, error) {
	var sizes []seedSize
	seen := make(map[string]bool)
	for item := range strings.SplitSeq(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		digits, unit, suffix := item, int64(megabyte), "MB.bin"
		if trimmed, ok := strings.CutSuffix(strings.ToUpper(item), "B"); ok {
			digits, unit, suffix = trimmed, 1, "B.bin"
		}
		n, err := strconv.ParseInt(digits, 10, 64)
		if err != nil || n <= 0 || n > (1<<40)/unit {
			return nil, fmt.Errorf("-seed: invalid size %q", item)
		}
		name := strconv.FormatInt(n, 10) + suffix
		if seen[name] {
			continue
		}
		seen[name] = true
		sizes = append(sizes, seedSize{name: name, size: n * unit})
	}

	return sizes, nil
}

// seedReader produces the deterministic content of a seeded file: blocks of
// blockSize bytes, each starting with a canary line naming the file and the
// block, then pseudo-random bytes from a ChaCha8 stream keyed by the file
// name. The content depends on the name and the size only, so a copy can be
// checked against the SHA-256 printed at start.
type seedReader struct {
	name   string
	size   int64
	pos    int64
	rng    *rand.ChaCha8
	header []byte
	block  int64
}

func newSeedReader(name string, size int64) *seedReader {
	return &seedReader{name: name, size: size, rng: rand.NewChaCha8(sha256.Sum256([]byte(name))), block: -1}
}

func (s *seedReader) Read(p []byte) (int, error) {
	if s.pos >= s.size {
		return 0, io.EOF
	}
	p = p[:min(int64(len(p)), s.size-s.pos)]
	total := 0
	for len(p) > 0 {
		block, off := s.pos/blockSize, s.pos%blockSize
		if block != s.block {
			s.block = block
			s.header = fmt.Appendf(s.header[:0], "%s:%s:%08d\n", canaryPrefix(), s.name, block)
		}
		var n int
		if off < int64(len(s.header)) {
			n = copy(p, s.header[off:])
		} else {
			n = int(min(int64(len(p)), blockSize-off))
			_, _ = s.rng.Read(p[:n]) // never fails
		}
		p = p[n:]
		s.pos += int64(n)
		total += n
	}

	return total, nil
}

// seedAll creates the files of sizes and, when entries > 0, the folder of
// small files, and prints what it created with the SHA-256 of each file.
func seedAll(ctx context.Context, fs webdav.FileSystem, sizes []seedSize, entries int, out io.Writer) error {
	if len(sizes) > 0 {
		if err := mkdir(ctx, fs, seedDir); err != nil {
			return err
		}
	}
	for _, s := range sizes {
		sum, err := seedFile(ctx, fs, path.Join(seedDir, s.name), s.name, s.size)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "seeded %s/%s  %d bytes  sha256 %s\n", seedDir, s.name, s.size, sum)
	}
	if entries > 0 {
		dir, err := seedEntries(ctx, fs, entries)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "seeded %s  %d files\n", dir, entries)
	}

	return nil
}

// seedFile writes the deterministic content of name (size bytes) at p and
// returns its SHA-256 in hex.
func seedFile(ctx context.Context, fs webdav.FileSystem, p, name string, size int64) (string, error) {
	f, err := fs.OpenFile(ctx, p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", fmt.Errorf("seeding %s: %w", p, err)
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), newSeedReader(name, size))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("seeding %s: %w", p, err)
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// seedEntries creates /entries-N with n small files and returns its path.
func seedEntries(ctx context.Context, fs webdav.FileSystem, n int) (string, error) {
	dir := "/entries-" + strconv.Itoa(n)
	if err := mkdir(ctx, fs, dir); err != nil {
		return "", err
	}
	for i := range n {
		p := path.Join(dir, fmt.Sprintf("e%06d.txt", i))
		f, err := fs.OpenFile(ctx, p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return "", fmt.Errorf("seeding %s: %w", p, err)
		}
		_, err = fmt.Fprintf(f, "%s:entry:%06d\n", canaryPrefix(), i)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return "", fmt.Errorf("seeding %s: %w", p, err)
		}
	}

	return dir, nil
}

func mkdir(ctx context.Context, fs webdav.FileSystem, p string) error {
	if err := fs.Mkdir(ctx, p, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("creating %s: %w", p, err)
	}

	return nil
}
