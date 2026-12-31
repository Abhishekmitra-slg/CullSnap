package provision

import (
	"context"
	"cullsnap/internal/netguard"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Download describes one file to fetch whole and check.
type Download struct {
	URL string
	// Digest is the lowercase hex digest the download must have, made with Hash.
	Digest string
	Hash   func() hash.Hash
	// Limit bounds the size, so that a hostile server cannot fill the disk before
	// the digest is known.
	Limit int64
	// Timeout bounds the whole download; zero means the ten minutes of Ensure. A
	// download that stops receiving is ended after a minute in any case.
	Timeout time.Duration
	// Received, if set, is told the number of bytes as they arrive.
	Received func(n int)
}

// ToFile writes the download to path, which must not exist, and keeps it only if
// its digest is the pinned one. It is for archives that are checked as they come,
// before anything in them is unpacked.
func ToFile(ctx context.Context, client *http.Client, path string, d Download) (err error) {
	if d.Hash == nil || len(d.Digest) != hex.EncodedLen(d.Hash().Size()) {
		return fmt.Errorf("no valid digest pinned for %s", d.URL)
	}
	timeout := d.Timeout
	if timeout == 0 {
		timeout = downloadTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.URL, http.NoBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	resp, err := netguard.Do(client, req, stallTimeout)
	if err != nil {
		return fmt.Errorf("failed to download: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only response body
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download %s: %s", d.URL, resp.Status)
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", filepath.Base(path), err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to finish writing %s: %w", filepath.Base(path), closeErr)
		}
		if err != nil {
			if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("failed to remove the unfinished download: %w", rmErr))
			}
		}
	}()

	sum := d.Hash()
	body := &counter{reader: io.LimitReader(resp.Body, d.Limit+1), received: d.Received}
	n, err := io.Copy(io.MultiWriter(file, sum), body)
	if err != nil {
		return fmt.Errorf("failed to download %s: %w", d.URL, err)
	}
	if n > d.Limit {
		return fmt.Errorf("%s is larger than %d bytes", d.URL, d.Limit)
	}
	return compare(d.URL, hex.EncodeToString(sum.Sum(nil)), d.Digest)
}

type counter struct {
	reader   io.Reader
	received func(n int)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	if n > 0 && c.received != nil {
		c.received(n)
	}
	return n, err
}
