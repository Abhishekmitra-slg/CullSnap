//go:build darwin

package icloud

import (
	"bytes"
	"context"
	"cullsnap/internal/cloudsource"
	"cullsnap/internal/logger"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// validatePhotoID rejects characters that could inject AppleScript. Photos IDs are
// UUID-like with optional path segments, e.g. "ABC-123/L0/001".
var validPhotoIDRe = regexp.MustCompile(`^[A-Za-z0-9\-/_]+$`)

// maxDownloadAttempts is how often a single photo export is tried.
const maxDownloadAttempts = 3

// downloadBackoffSeconds defines the wait time (seconds) before each retry attempt.
// downloadBackoffSeconds[0] is the wait before attempt 2, [1] before attempt 3, etc.
var downloadBackoffSeconds = []int{1, 3, 9}

func validatePhotoID(id string) error {
	if !validPhotoIDRe.MatchString(id) {
		return fmt.Errorf("icloud: invalid media ID: %q", id)
	}
	return nil
}

// Provider implements cloudsource.CloudSource for iCloud Photos on macOS.
// It communicates with Photos.app via osascript (AppleScript).
// iCloud Photos uses TCC (Transparency, Consent, and Control) for access — no
// token storage is needed.
type Provider struct{}

// New creates an iCloud Photos provider. The TokenStore is unused: macOS TCC
// permissions govern access.
func New(_ *cloudsource.TokenStore) *Provider {
	return &Provider{}
}

func (p *Provider) ID() string            { return "icloud" }
func (p *Provider) DisplayName() string   { return "iCloud Photos" }
func (p *Provider) IsAvailable() bool     { return true }
func (p *Provider) IsAuthenticated() bool { return true }

// Authenticate is a no-op for iCloud — Photos.app handles TCC permissions.
func (p *Provider) Authenticate(_ context.Context) error {
	logger.Log.Debug("icloud: authenticate is a no-op (TCC handles permissions)")
	return nil
}

// ListAlbums lists the user's albums. It reads properties in bulk ("get X of every
// album"), about 23x faster than one by one, and omits MediaCount to avoid an
// expensive count per album.
func (p *Provider) ListAlbums(ctx context.Context) ([]cloudsource.Album, error) {
	script := `
tell application "Photos"
	set allNames to name of every album
	set allIDs to id of every album

	set output to {}
	repeat with i from 1 to count of allNames
		set end of output to (item i of allNames) & "|||" & (item i of allIDs) & "|||0"
	end repeat
	set AppleScript's text item delimiters to "###"
	return output as text
end tell`

	output, err := runOsascript(ctx, script)
	if err != nil {
		return nil, fmt.Errorf("icloud: failed to list albums: %w", err)
	}

	albums, err := parseAlbumOutput(output)
	if err != nil {
		return nil, fmt.Errorf("icloud: failed to parse album output: %w", err)
	}

	logger.Log.Debug("icloud: listed albums", "count", len(albums))
	return albums, nil
}

// listMediaBulk fetches an album's media with bulk property access. Paging with
// "items X thru Y" fails on large libraries (9,700+ items): AppleScript builds the
// whole list before slicing, and Photos.app errors out.
func (p *Provider) listMediaBulk(ctx context.Context, albumID string) ([]cloudsource.RemoteMedia, error) {
	script := fmt.Sprintf(`
tell application "Photos"
	set targetAlbum to album id %q
	set allNames to filename of every media item of targetAlbum
	set allIDs to id of every media item of targetAlbum
	set allSizes to size of every media item of targetAlbum
	set allDates to date of every media item of targetAlbum

	set output to {}
	repeat with i from 1 to count of allNames
		set end of output to (item i of allNames) & "|||" & (item i of allIDs) & "|||" & ((item i of allDates) as text) & "|||" & (item i of allSizes as text)
	end repeat
	set AppleScript's text item delimiters to "###"
	return output as text
end tell`, albumID)

	logger.Log.Info("icloud: listing all media in album (bulk)", "albumID", albumID)

	output, err := runOsascript(ctx, script)
	if err != nil {
		return nil, fmt.Errorf("icloud: bulk media listing failed for album %s: %w", albumID, err)
	}

	media, parseErr := parseMediaOutput(output)
	if parseErr != nil {
		return nil, fmt.Errorf("icloud: failed to parse bulk media output: %w", parseErr)
	}

	logger.Log.Info("icloud: bulk listing complete", "albumID", albumID, "count", len(media))
	return media, nil
}

// ListMediaInAlbum lists all media items of an album.
func (p *Provider) ListMediaInAlbum(ctx context.Context, albumID string) ([]cloudsource.RemoteMedia, error) {
	if err := validatePhotoID(albumID); err != nil {
		return nil, err
	}
	media, err := p.listMediaBulk(ctx, albumID)
	if err != nil {
		return nil, fmt.Errorf("icloud: failed to list media in album %s: %w", albumID, err)
	}
	logger.Log.Debug("icloud: listed media", "albumID", albumID, "count", len(media))
	return media, nil
}

// IsSequentialDownload implements cloudsource.SequentialDownloader. Photos.app
// serializes AppleScript commands and is unreliable with concurrent access.
func (p *Provider) IsSequentialDownload() bool { return true }

// Download exports a media item from Photos.app to localPath, retrying with
// backoff. An existing file is treated as up to date.
func (p *Provider) Download(ctx context.Context, media cloudsource.RemoteMedia, localPath string, _ func(int64, int64)) error {
	if err := validatePhotoID(media.ID); err != nil {
		return err
	}

	if _, err := os.Stat(localPath); err == nil {
		logger.Log.Debug("icloud: file already exists, skipping", "path", localPath)
		return nil
	}

	var lastErr error
	for attempt := 1; attempt <= maxDownloadAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		logger.Log.Debug("icloud: export attempt",
			"file", media.Filename, "id", media.ID,
			"attempt", fmt.Sprintf("%d/%d", attempt, maxDownloadAttempts))

		lastErr = p.downloadOnce(ctx, media, localPath)
		if lastErr == nil {
			logger.Log.Debug("icloud: exported media item", "id", media.ID, "path", localPath)
			return nil
		}

		logger.Log.Error("icloud: export failed",
			"file", media.Filename, "id", media.ID,
			"attempt", fmt.Sprintf("%d/%d", attempt, maxDownloadAttempts),
			"reason", lastErr)

		if attempt < maxDownloadAttempts {
			backoff := downloadBackoffSeconds[attempt-1]
			logger.Log.Debug("icloud: retrying export",
				"file", media.Filename, "id", media.ID,
				"attempt", fmt.Sprintf("%d/%d", attempt+1, maxDownloadAttempts),
				"backoff", fmt.Sprintf("%ds", backoff))
			timer := time.NewTimer(time.Duration(backoff) * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}

	logger.Log.Error("icloud: export permanently failed",
		"file", media.Filename, "id", media.ID,
		"attempts", maxDownloadAttempts,
		"reason", lastErr)
	return fmt.Errorf("icloud: export permanently failed for %q (id %s) after %d attempts: %w",
		media.Filename, media.ID, maxDownloadAttempts, lastErr)
}

// downloadOnce exports into its own temp directory, so that partial results of
// earlier attempts do not interfere.
func (p *Provider) downloadOnce(ctx context.Context, media cloudsource.RemoteMedia, localPath string) error {
	tmpDir, err := os.MkdirTemp("", "cullsnap-icloud-export-*")
	if err != nil {
		return fmt.Errorf("icloud: create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir) //nolint:errcheck // best-effort temp cleanup

	absTmpDir, err := filepath.Abs(tmpDir)
	if err != nil {
		return fmt.Errorf("icloud: resolve temp dir: %w", err)
	}

	script := fmt.Sprintf(`
with timeout of 300 seconds
	tell application "Photos"
		set targetItem to media item id %q
		export {targetItem} to POSIX file %q with using originals
	end tell
end timeout`, media.ID, absTmpDir)

	if _, err := runOsascript(ctx, script); err != nil {
		return fmt.Errorf("icloud: export failed for %q (id %s): %w", media.Filename, media.ID, err)
	}

	entries, err := os.ReadDir(absTmpDir)
	if err != nil {
		return fmt.Errorf("icloud: read temp dir: %w", err)
	}

	var exported []os.DirEntry
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			exported = append(exported, e)
		}
	}

	if len(exported) == 0 {
		return fmt.Errorf("icloud: Photos.app exported 0 files for %q (id %s)", media.Filename, media.ID)
	}
	if len(exported) > 1 {
		logger.Log.Warn("icloud: Photos.app exported multiple files",
			"count", len(exported), "id", media.ID)
	}

	selected := exported[0]
	for _, e := range exported {
		if strings.EqualFold(e.Name(), media.Filename) {
			selected = e
			break
		}
	}
	srcPath := filepath.Join(absTmpDir, selected.Name())

	if err := os.MkdirAll(filepath.Dir(localPath), 0o700); err != nil {
		return fmt.Errorf("icloud: create dest dir: %w", err)
	}

	// Prefer rename (atomic, fast); fall back to copy for cross-filesystem moves.
	if err := os.Rename(srcPath, localPath); err != nil {
		logger.Log.Debug("icloud: rename failed, falling back to copy", "error", err)
		if cpErr := copyFile(srcPath, localPath); cpErr != nil {
			os.Remove(localPath) //nolint:errcheck,gosec // remove partial file
			return fmt.Errorf("icloud: failed to move exported file: rename=%w, copy=%v", err, cpErr)
		}
	}

	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read-only close

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close() //nolint:errcheck,gosec // best-effort close on copy failure
		return err
	}
	return out.Close() // captures flush error
}

func (p *Provider) Disconnect() error {
	logger.Log.Debug("icloud: disconnect is a no-op")
	return nil
}

// isTCCError reports whether an osascript error message indicates a macOS TCC
// (Transparency, Consent, and Control) Automation permission denial.
func isTCCError(errMsg string) bool {
	return strings.Contains(errMsg, "-1743") || strings.Contains(errMsg, "Not authorized")
}

func runOsascript(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	logger.Log.Debug("icloud: running osascript", "scriptLen", len(script))

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		logger.Log.Debug("icloud: osascript failed", "stderr", errMsg)

		// macOS TCC error -1743: app lacks Automation permission for Photos.app
		if isTCCError(errMsg) {
			logger.Log.Debug("icloud: TCC Automation permission denied", "errMsg", errMsg)
			return "", fmt.Errorf("PERMISSION_DENIED: CullSnap needs Automation permission to access Photos. " +
				"Open System Settings \u2192 Privacy & Security \u2192 Automation and enable Photos for CullSnap, then try again")
		}
		return "", fmt.Errorf("osascript: %s", errMsg)
	}

	return strings.TrimSpace(stdout.String()), nil
}

// parseAlbumOutput parses the osascript output for album listing.
// Expected format: "name|||id|||count###name|||id|||count###..."
func parseAlbumOutput(output string) ([]cloudsource.Album, error) {
	if output == "" {
		return nil, nil
	}

	entries := strings.Split(output, "###")
	albums := make([]cloudsource.Album, 0, len(entries))

	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "|||", 3)
		if len(parts) != 3 {
			logger.Log.Debug("icloud: skipping malformed album entry", "entry", entry)
			continue
		}

		count, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
		albums = append(albums, cloudsource.Album{
			ID:         strings.TrimSpace(parts[1]),
			Title:      strings.TrimSpace(parts[0]),
			MediaCount: count,
		})
	}

	return albums, nil
}

// parseMediaOutput parses the osascript output for media listing.
// Expected format: "filename|||id|||date|||size###..."
func parseMediaOutput(output string) ([]cloudsource.RemoteMedia, error) {
	if output == "" {
		return nil, nil
	}

	entries := strings.Split(output, "###")
	media := make([]cloudsource.RemoteMedia, 0, len(entries))

	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "|||", 4)
		if len(parts) != 4 {
			logger.Log.Debug("icloud: skipping malformed media entry", "entry", entry)
			continue
		}

		filename := strings.TrimSpace(parts[0])
		id := strings.TrimSpace(parts[1])
		dateStr := strings.TrimSpace(parts[2])
		sizeStr := strings.TrimSpace(parts[3])

		sizeBytes, _ := strconv.ParseInt(sizeStr, 10, 64)

		// AppleScript dates come in locale-dependent format; best-effort parse
		createdAt := parseAppleScriptDate(dateStr)

		media = append(media, cloudsource.RemoteMedia{
			ID:        id,
			Filename:  filename,
			SizeBytes: sizeBytes,
			CreatedAt: createdAt,
		})
	}

	return media, nil
}

// AppleScript dates are locale-dependent, so several formats are tried.
func parseAppleScriptDate(s string) time.Time {
	formats := []string{
		"Monday, January 2, 2006 at 3:04:05 PM",
		"January 2, 2006 at 3:04:05 PM",
		"1/2/2006 3:04:05 PM",
		"2006-01-02 15:04:05",
		"Monday, 2 January 2006 at 15:04:05",
		"2 January 2006 at 15:04:05",
		time.RFC3339,
	}

	for _, fmt := range formats {
		if t, err := time.Parse(fmt, s); err == nil {
			return t
		}
	}

	logger.Log.Debug("icloud: could not parse date", "dateStr", s)
	return time.Time{}
}
