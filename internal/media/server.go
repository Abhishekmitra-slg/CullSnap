// Package media serves photos and videos to the pages of the app over a local HTTP server.
package media

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"cullsnap/internal/heic"
	"cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/safely"
	"cullsnap/internal/scanner"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	mediaPath     = "/wails-media"
	preferredPort = 34342
)

// Server serves the photos and videos in the folders that the user opened, and the
// cached thumbnails. Any website and program on this computer can reach a local port,
// so each request needs a secret that only the pages of the app get.
type Server struct {
	token         string
	sem           chan struct{}      // limits concurrent file-serving goroutines
	ctx           context.Context    // cancelled on app shutdown
	cacheDir      string             // thumbnails, always allowed
	allowedMu     sync.RWMutex       // protects allowedDirs
	allowedDirs   []string           // directories the user has explicitly opened
	heicGroup     singleflight.Group // dedup concurrent HEIC conversions
	rawGroup      singleflight.Group // dedup concurrent RAW extractions, which are read-only once shared
	sizes         *image.Sizes       // prepared copies of photos, smaller than the original
	useNativeSips bool               // controls sips vs FFmpeg for HEIC conversion

	// Replaced in tests.
	extractPreview func(path string) (data []byte, complete bool, err error)
	convertHEIC    func(heicPath, jpegPath string, useSips bool) error
}

// NewServer creates a server that handles up to maxConnections requests at a time until
// ctx is done.
func NewServer(ctx context.Context, cacheDir string, maxConnections int, useNativeSips bool) *Server {
	return &Server{
		token:         rand.Text(),
		sem:           make(chan struct{}, maxConnections),
		ctx:           ctx,
		cacheDir:      cacheDir,
		useNativeSips: useNativeSips,
		sizes:         image.NewSizes(ctx, cacheDir),

		extractPreview: raw.ViewerPreview,
		convertHEIC:    heic.ConvertToJPEG,
	}
}

// Start listens on this computer only and returns the address for the pages of the app,
// to which they add "&path=" and the file. The address contains the secret, so it must
// not be logged.
func (h *Server) Start() (string, error) {
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferredPort))
	if err != nil {
		// Usually a second window of the app, whose server does not know this secret.
		logger.Log.Warn("media: port is in use, choosing another one", "port", preferredPort, "error", err)
		if listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return "", fmt.Errorf("failed to start media server: %w", err)
		}
	}
	server := &http.Server{
		Handler:      panicRecoveryMiddleware(h),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 0, // MUST be 0 — streaming large video files has no fixed deadline
		IdleTimeout:  30 * time.Second,
		BaseContext:  func(_ net.Listener) context.Context { return h.ctx },
	}
	go func() {
		<-h.ctx.Done()
		server.Close() //nolint:errcheck,gosec // best-effort shutdown
	}()
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Log.Error("media: server stopped", "error", err)
		}
	}()
	logger.Log.Debug("media: server started", "address", listener.Addr().String())
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		return "", fmt.Errorf("failed to read media server port: %w", err)
	}
	// Not localhost, which can also lead to another program at the IPv6 address.
	return "http://127.0.0.1:" + port + mediaPath + "?token=" + h.token, nil
}

// AllowDirectory adds a directory to the ones that the server may serve files from.
func (h *Server) AllowDirectory(dir string) {
	if dir == "" {
		return
	}
	cleaned := filepath.Clean(dir)
	h.allowedMu.Lock()
	defer h.allowedMu.Unlock()
	for _, d := range h.allowedDirs {
		if d == cleaned {
			return
		}
	}
	h.allowedDirs = append(h.allowedDirs, cleaned)
}

// Allowed reports whether the server would serve the file at path, for calls that
// read a photo the window names without going through the server.
func (h *Server) Allowed(path string) bool {
	return h.isPathAllowed(filepath.Clean(path))
}

// AllowedFolder reports whether dir is a folder that the server serves files
// from: an allowed directory, or a folder below one that the scanner enters. The
// thumbnail cache is not one, because the person did not open it.
func (h *Server) AllowedFolder(dir string) bool {
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir) //nolint:gosec // only looks at the kind of file
	if err != nil || !info.IsDir() {
		logger.Log.Debug("media: not a folder", "path", dir, "error", err)
		return false
	}
	h.allowedMu.RLock()
	dirs := slices.Clone(h.allowedDirs)
	h.allowedMu.RUnlock()
	return slices.ContainsFunc(dirs, func(allowed string) bool {
		return dir == allowed || isInside(allowed, dir) && entersFolders(allowed, dir)
	})
}

// entersFolders reports whether every folder from below dir down to folder, which
// is below dir by name, is a real folder: the scanner does not enter linked ones.
func entersFolders(dir, folder string) bool {
	rel, err := filepath.Rel(dir, folder)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	for name := range strings.SplitSeq(rel, string(filepath.Separator)) {
		dir = filepath.Join(dir, name)
		info, err := os.Lstat(dir) //nolint:gosec // only looks at the kind of file
		if err != nil || !info.IsDir() {
			logger.Log.Debug("media: not a folder that the scanner enters", "path", dir, "error", err)
			return false
		}
	}
	return true
}

// isPathAllowed reports whether filePath is a photo or video in an allowed directory or
// in the thumbnail cache.
func (h *Server) isPathAllowed(filePath string) bool {
	h.allowedMu.RLock()
	dirs := append([]string{h.cacheDir}, h.allowedDirs...)
	h.allowedMu.RUnlock()
	for _, dir := range dirs {
		if isInside(dir, filePath) && isMediaInside(dir, filePath) {
			return true
		}
	}
	return false
}

// isMediaInside reports whether filePath, which is below dir by name, is a photo or video
// that the scanner lists: it lists a photo that is itself a link, wherever it leads, but
// it does not enter linked folders. Only the folders below dir are checked, because the
// user chose dir, also if there is a link in its own path.
func isMediaInside(dir, filePath string) bool {
	if !entersFolders(dir, filepath.Dir(filePath)) {
		return false
	}

	target, err := followLinks(filePath)
	if err != nil {
		logger.Log.Debug("media: cannot follow link", "path", filePath, "error", err)
		return false
	}
	info, err := os.Stat(filePath) //nolint:gosec // only looks at the kind of file
	if err != nil {
		logger.Log.Debug("media: cannot read file", "path", filePath, "error", err)
		return false
	}
	// The name of the target only counts if the system opens that same file.
	targetInfo, err := os.Stat(target) //nolint:gosec // only looks at the kind of file
	if err != nil || !os.SameFile(info, targetInfo) {
		logger.Log.Debug("media: link leads to another file", "path", filePath, "error", err)
		return false
	}
	// Not IsRegular, because Windows marks some files of cloud folders as irregular.
	const special = os.ModeDir | os.ModeNamedPipe | os.ModeSocket | os.ModeDevice
	return info.Mode()&special == 0 && scanner.IsSupportedExt(filepath.Ext(filePath)) &&
		scanner.IsSupportedExt(filepath.Ext(target))
}

// followLinks returns the name of the file that a chain of links leads to. It leaves
// links in the folders on the way alone, because filepath.EvalSymlinks fails for some
// kinds that Windows has.
func followLinks(path string) (string, error) {
	const maxLinks = 40
	for range maxLinks {
		info, err := os.Lstat(path) //nolint:gosec // only looks at the kind of file
		if err != nil {
			return "", fmt.Errorf("failed to read file information: %w", err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return path, nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", fmt.Errorf("failed to read link: %w", err)
		}
		if !filepath.IsAbs(target) {
			// Not filepath.Dir or Join, which remove ".." although a link can come before it.
			folder, _ := filepath.Split(path)
			target = folder + target
		}
		path = target
	}
	return "", errors.New("too many links")
}

// isInside reports whether path is dir or below it, without looking at the disk.
func isInside(dir, path string) bool {
	if !filepath.IsAbs(dir) || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// ServeHTTP serves the file in the "path" parameter. It sends no CORS headers, because
// the app only shows the files and no page needs to read their content.
func (h *Server) ServeHTTP(res http.ResponseWriter, req *http.Request) {
	if req.URL.Path != mediaPath {
		http.Error(res, "Not found", http.StatusNotFound)
		return
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		http.Error(res, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	query := req.URL.Query()
	// Checked before anything else, so that others cannot use up the connections either.
	if subtle.ConstantTimeCompare([]byte(query.Get("token")), []byte(h.token)) != 1 {
		logger.Log.Warn("media: blocked request without the secret of the app", "origin", req.Header.Get("Origin"))
		http.Error(res, "Forbidden", http.StatusForbidden)
		return
	}

	if query.Has("size") {
		h.serveSized(res, req, query.Get("path"), query.Get("size"))
		return
	}

	release, ok := h.acquire(res, req, query.Get("path"))
	if !ok {
		return
	}
	defer release()
	if filePath, ok := h.allowedPath(res, query.Get("path")); ok {
		h.serveFile(res, req, filePath)
	}
}

// acquire takes one of the connections that may serve files at the same time. It blocks
// while all are taken. The web view abandons requests when the user scrolls on, and
// those must neither keep waiting nor do the work. Waiting also ends when the app shuts
// down.
func (h *Server) acquire(res http.ResponseWriter, req *http.Request, filePath string) (release func(), ok bool) {
	select {
	case h.sem <- struct{}{}:
		release = func() { <-h.sem }
	case <-h.ctx.Done():
		http.Error(res, "server shutting down", http.StatusServiceUnavailable)
		return nil, false
	case <-req.Context().Done():
		abandoned(res, filePath)
		return nil, false
	}
	// A free slot and a cancelled request can be ready at once, and select picks either.
	if req.Context().Err() != nil {
		release()
		abandoned(res, filePath)
		return nil, false
	}
	return release, true
}

// allowedPath returns the file that the "path" parameter names, if it may be served, and
// answers the request otherwise.
func (h *Server) allowedPath(res http.ResponseWriter, param string) (string, bool) {
	if param == "" {
		http.Error(res, "Missing path parameter", http.StatusBadRequest)
		return "", false
	}
	// The system goes back from the target of a link at "..", but the check below by name.
	filePath := filepath.Clean(param)
	if !h.isPathAllowed(filePath) {
		logger.Log.Warn("media: blocked request for path outside allowed directories", "path", filePath)
		http.Error(res, "Forbidden", http.StatusForbidden)
		return "", false
	}
	return filePath, true
}

// serveSized serves the copy of a photo in one of the prepared sizes, and the original
// if there is none. Making a copy takes no connection, so that it cannot keep videos and
// thumbnails waiting.
func (h *Server) serveSized(res http.ResponseWriter, req *http.Request, param, sizeName string) {
	filePath, ok := h.allowedPath(res, param)
	if !ok {
		return
	}
	size, ok := image.ParseSize(sizeName)
	if !ok {
		http.Error(res, "Unknown size", http.StatusBadRequest)
		return
	}

	etag := fileETag(filePath)
	var copyPath string
	if open := h.copySource(filePath, etag); open != nil && etag != "" {
		var err error
		copyPath, err = h.sizes.Get(req.Context(), size, strings.Join([]string{string(size), filePath, etag, raw.PreviewVersion}, "\x00"), open)
		switch {
		case errors.Is(err, context.Canceled):
			abandoned(res, filePath)
			return
		case errors.Is(err, image.ErrUseOriginal):
		case err != nil:
			logger.Log.Warn("media: serving the original, because no copy could be made", "path", filePath, "size", size, "error", err)
		}
	}

	release, ok := h.acquire(res, req, filePath)
	if !ok {
		return
	}
	defer release()
	if copyPath != "" {
		// The limit on disk space can have removed it meanwhile.
		f, err := os.Open(copyPath) //nolint:gosec // the name is a hash
		if err == nil {
			defer func() { _ = f.Close() }() // read-only
			// The address names the original, which another program can replace.
			res.Header().Set("Cache-Control", "private, no-cache")
			res.Header().Set("ETag", fmt.Sprintf(`"%s-%s"`, strings.Trim(etag, `"`), size))
			res.Header().Set("Content-Type", "image/jpeg")
			http.ServeContent(res, req, "", time.Time{}, f)
			return
		}
		logger.Log.Debug("media: picture copy is gone", "path", filePath, "error", err)
	}
	h.serveFile(res, req, filePath)
}

// copySource returns what opens the JPEG that the viewer shows for a file, or nil for a
// file that is only served as it is.
func (h *Server) copySource(filePath, etag string) func() (io.ReadSeekCloser, error) {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch {
	case raw.IsRAWExt(ext):
		return func() (io.ReadSeekCloser, error) {
			data, err := raw.GetCachedPreview(filePath)
			if err != nil {
				extracted, err := h.rawPreview(filePath, etag)
				if err != nil {
					return nil, err
				}
				// A copy would be kept for good.
				if !extracted.complete {
					return nil, raw.ErrPartlyRead
				}
				data = extracted.data
			}
			return readerNopCloser{bytes.NewReader(data)}, nil
		}
	case raw.IsHEICExt(ext):
		return func() (io.ReadSeekCloser, error) {
			converted, err := h.heicJPEG(filePath, etag)
			if err != nil {
				return nil, err
			}
			return os.Open(converted) //nolint:gosec // the name is a hash
		}
	case ext == ".jpg" || ext == ".jpeg":
		return func() (io.ReadSeekCloser, error) {
			return os.Open(filePath) //nolint:gosec // checked by isPathAllowed
		}
	}
	return nil
}

// readerNopCloser lets bytes in memory stand in for a file.
type readerNopCloser struct{ *bytes.Reader }

func (readerNopCloser) Close() error { return nil }

// abandoned answers a request that nobody waits for anymore.
func abandoned(res http.ResponseWriter, filePath string) {
	logger.Log.Debug("media: request was abandoned", "path", filePath)
	http.Error(res, "request cancelled", http.StatusServiceUnavailable)
}

// preview is the JPEG of a RAW file. It is complete if the whole file could be read,
// and only then is it kept.
type preview struct {
	data     []byte
	complete bool
}

// rawPreview returns the JPEG preview of a RAW file. Concurrent requests for the same
// content share one extraction and one copy of the result, which must not be changed.
func (h *Server) rawPreview(filePath, etag string) (preview, error) {
	v, err, shared := h.rawGroup.Do(filePath+etag, func() (any, error) {
		var result preview
		// singleflight hands a panic on to every waiting caller, so it becomes an error.
		err := safely.Do("RAW preview extraction", func() error {
			// Another request can have finished since the caller looked.
			if cached, err := raw.GetCachedPreview(filePath); err == nil {
				result = preview{cached, true}
				return nil
			}
			start := time.Now()
			extracted, complete, err := h.extractPreview(filePath)
			if err != nil {
				return fmt.Errorf("failed to extract RAW preview: %w", err)
			}
			if complete {
				if err := raw.CachePreview(filePath, extracted); err != nil {
					logger.Log.Debug("media: RAW preview not cached", "path", filePath, "error", err)
				}
			}
			logger.Log.Debug("media: RAW preview extracted", "path", filePath, "bytes", len(extracted), "complete", complete, "duration", time.Since(start))
			result = preview{extracted, complete}
			return nil
		})
		return result, err
	})
	if err != nil {
		return preview{}, err
	}
	logger.Log.Debug("media: RAW preview ready", "path", filePath, "shared", shared)
	result, _ := v.(preview)
	return result, nil
}

func (h *Server) serveFile(res http.ResponseWriter, req *http.Request, filePath string) {
	logger.Log.Debug("MediaServer serving media", "path", filePath)

	etag := fileETag(filePath)
	setCacheControl(res, filePath, h.cacheDir, etag)

	// RAW files: extract and serve JPEG preview instead of raw binary
	ext := strings.ToLower(filepath.Ext(filePath))
	if raw.IsRAWExt(ext) {
		logger.Log.Debug("media: serving RAW preview", "path", filePath)

		// Try cache first
		if cached, err := raw.GetCachedPreview(filePath); err == nil {
			res.Header().Set("Content-Type", "image/jpeg")
			http.ServeContent(res, req, "", time.Time{}, bytes.NewReader(cached))
			return
		}

		if req.Context().Err() != nil {
			abandoned(res, filePath)
			return
		}
		extracted, err := h.rawPreview(filePath, etag)
		if err != nil {
			logger.Log.Error("media: RAW preview extraction failed", "path", filePath, "error", err)
			http.Error(res, "failed to extract RAW preview", http.StatusInternalServerError)
			return
		}

		if !extracted.complete {
			// Else the page would keep it, and be told that the file has not changed.
			res.Header().Set("Cache-Control", "no-store")
			res.Header().Del("ETag")
		}
		res.Header().Set("Content-Type", "image/jpeg")
		http.ServeContent(res, req, "", time.Time{}, bytes.NewReader(extracted.data))
		return
	}

	// HEIC/HEIF: convert to JPEG, cache, and serve
	if raw.IsHEICExt(ext) {
		cachedPath, err := h.heicJPEG(filePath, etag)
		if err != nil {
			logger.Log.Error("HEIC conversion failed", "path", filePath, "error", err)
			http.Error(res, "HEIC conversion failed", http.StatusInternalServerError)
			return
		}
		res.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(res, req, cachedPath) //nolint:gosec // the name is a hash
		return
	}

	http.ServeFile(res, req, filePath) //nolint:gosec // checked by isPathAllowed
}

// heicJPEG returns the converted copy of a HEIC photo, and converts it first if there is
// none. Concurrent requests for the same content share one conversion.
func (h *Server) heicJPEG(filePath, etag string) (string, error) {
	heicCacheDir := filepath.Join(h.cacheDir, "heic")
	os.MkdirAll(heicCacheDir, 0o700) //nolint:errcheck,gosec // best-effort cache dir creation
	cacheKey := fmt.Sprintf("%x", sha256.Sum256([]byte(filePath+etag)))
	cachedPath := filepath.Join(heicCacheDir, cacheKey+".jpg")

	if image.Touch(cachedPath) {
		logger.Log.Debug("media: cached HEIC conversion", "path", filePath)
		return cachedPath, nil
	}

	logger.Log.Debug("media: converting HEIC to JPEG", "path", filePath, "useSips", h.useNativeSips)
	_, err, _ := h.heicGroup.Do(cacheKey, func() (interface{}, error) {
		// singleflight hands a panic on to every waiting caller, so it becomes an error.
		return nil, safely.Do("HEIC conversion", func() error {
			return h.convertHEIC(filePath, cachedPath, h.useNativeSips)
		})
	})
	if err != nil {
		return "", err
	}
	logger.Log.Debug("media: HEIC conversion complete", "path", filePath, "cached", cachedPath)
	return cachedPath, nil
}

// fileETag identifies the current content of a file, or is empty if it cannot be
// read. The size matters too, because a copied file can have an older time.
func fileETag(filePath string) string {
	info, err := os.Stat(filePath) //nolint:gosec // checked by isPathAllowed
	if err != nil {
		return ""
	}
	if raw.IsHEICExt(filepath.Ext(filePath)) {
		// The served JPEG also depends on how the app converts the photo.
		return fmt.Sprintf(`"%x-%x-v%d"`, info.ModTime().UnixNano(), info.Size(), heic.ConversionVersion)
	}
	return fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size())
}

// setCacheControl sets the caching headers based on the served file type.
func setCacheControl(w http.ResponseWriter, filePath, cacheDir, etag string) {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch {
	case isInside(cacheDir, filePath):
		// Thumbnails: long-lived public cache
		w.Header().Set("Cache-Control", "public, max-age=86400")
	case scanner.IsVideoExt(ext):
		// Videos: never cache — browser cache unsuitable for large range-request files
		w.Header().Set("Cache-Control", "no-store")
	default:
		// Full-res photos: cached, but checked on every use, because another program
		// can replace the file under the same name.
		w.Header().Set("Cache-Control", "private, no-cache")
		if etag != "" {
			w.Header().Set("ETag", etag)
		}
	}
}

// trackingWriter wraps http.ResponseWriter and records whether WriteHeader has been called.
// Used by panicRecoveryMiddleware to avoid a "superfluous WriteHeader" warning when
// http.ServeFile has already started writing before the panic occurred.
type trackingWriter struct {
	http.ResponseWriter
	headerWritten bool
}

func (tw *trackingWriter) WriteHeader(status int) {
	tw.headerWritten = true
	tw.ResponseWriter.WriteHeader(status)
}

func (tw *trackingWriter) Write(b []byte) (int, error) {
	tw.headerWritten = true
	return tw.ResponseWriter.Write(b)
}

// Unwrap returns the underlying ResponseWriter, enabling http.ResponseController
// to traverse wrapper chains (e.g. for Flush or SetWriteDeadline).
func (tw *trackingWriter) Unwrap() http.ResponseWriter {
	return tw.ResponseWriter
}

// panicRecoveryMiddleware wraps any HTTP handler with a deferred recover.
// If the handler panics (e.g. broken pipe when client disconnects mid-stream),
// the panic is logged and a 500 is returned rather than crashing the process.
func panicRecoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tw := &trackingWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("MediaServer: recovered from panic: %v", rec)
				if !tw.headerWritten {
					tw.WriteHeader(http.StatusInternalServerError)
				}
			}
		}()
		next.ServeHTTP(tw, r)
	})
}
