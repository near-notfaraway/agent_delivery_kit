package delivery_dashboard

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_control"
)

// handler serves one session and retains only the selected source directories.
type handler struct {
	host   string       // Local address when no connection context is available.
	prefix string       // Random URL root for this process.
	token  string       // Additional token for source registration.
	mu     sync.RWMutex // Protects the source list.
	source []Source     // Startup and browser-registered directories.
	issues []string     // Startup discovery errors with surviving sources.

	directoryPicker func(context.Context) (string, error) // Opens the native directory chooser.
	pickerMu        sync.Mutex                            // Allows only one native panel per session.
}

// NewHandler sets up a read-only dashboard with a session-scoped source registry.
func NewHandler(host, prefix string, sources []Source) (http.Handler, error) {
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	h := &handler{host: host, prefix: prefix, token: token, directoryPicker: nativeDirectoryPicker()}
	for _, source := range sources {
		canonical, err := normalizeSource(source)
		if err == nil {
			_, err = canonical.discover()
		}
		if err != nil {
			h.issues = append(h.issues, fmt.Sprintf("%s：%v", source.Path, err))
			continue
		}
		h.register(canonical)
	}
	if len(h.source) == 0 {
		return nil, fmt.Errorf("没有可读取的看板来源：%s", strings.Join(h.issues, "；"))
	}
	return h, nil
}

func randomToken() (string, error) {
	var data [24]byte
	_, err := rand.Read(data[:])
	return fmt.Sprintf("%x", data), err
}

// Serve prints the private local address and runs until the context is canceled.
func Serve(ctx context.Context, sources []Source, stdout io.Writer) error {
	prefix, err := randomToken()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
	h, err := NewHandler(host, "/"+prefix+"/", sources)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
	defer server.Close()
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	if _, printErr := fmt.Fprintf(stdout, "http://%s/%s/\n", host, prefix); printErr != nil {
		return printErr
	}
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (h *handler) register(source Source) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Contains(h.source, source) {
		h.source = append(h.source, source)
	}
}

func (h *handler) entries() (map[string]entry, []string) {
	h.mu.RLock()
	sources := append([]Source(nil), h.source...)
	h.mu.RUnlock()
	entries, issues := map[string]entry{}, append([]string(nil), h.issues...)
	for _, source := range sources {
		found, err := source.discover()
		if err != nil {
			issues = append(issues, fmt.Sprintf("%s：%v", source.Path, err))
			continue
		}
		for _, e := range found {
			entries[e.ID] = e
		}
	}
	return entries, issues
}

// requestHostMatches restricts Host to the IP and port that received the connection.
func (h *handler) requestHostMatches(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok {
		return r.Host == h.host
	}
	host, port, err := net.SplitHostPort(r.Host)
	return err == nil && port == strconv.Itoa(local.Port) &&
		(net.ParseIP(host).Equal(local.IP) || (strings.EqualFold(host, "localhost") && local.IP.IsLoopback()))
}

// canImportSources keeps local filesystem registration and native UI on loopback.
func canImportSources(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.Host)
	peer, _, peerErr := net.SplitHostPort(r.RemoteAddr)
	return err == nil && peerErr == nil && net.ParseIP(peer).IsLoopback() &&
		(net.ParseIP(host).IsLoopback() || strings.EqualFold(host, "localhost"))
}

// ServeHTTP enforces session boundaries before dispatching the small route set.
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	// Keep the Origin on same-origin form posts without leaking the session URL externally.
	header.Set("Referrer-Policy", "same-origin")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	if !h.requestHostMatches(r) {
		http.Error(w, "Invalid Host", http.StatusForbidden)
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, h.prefix)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost && (path == "sources" || path == "sources/pick") {
		if !h.readSourceForm(w, r) {
			return
		}
		if path == "sources/pick" {
			h.pickSourceDirectory(w, r)
		} else {
			h.importSource(w, r)
		}
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch {
	case path == "":
		h.overview(w, r, http.StatusOK, "")
	case path == "dashboard.css":
		serveAsset(w, r, "text/css; charset=utf-8", stylesheet)
	case path == "dashboard.js":
		serveAsset(w, r, "text/javascript; charset=utf-8", script)
	case strings.HasPrefix(path, "deliveries/"):
		h.detail(w, r, strings.TrimPrefix(path, "deliveries/"))
	default:
		http.NotFound(w, r)
	}
}

func serveAsset(w http.ResponseWriter, r *http.Request, contentType, text string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(text)))
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, text)
	}
}

// readSourceForm verifies the shared boundary for source registration and the native picker.
func (h *handler) readSourceForm(w http.ResponseWriter, r *http.Request) bool {
	if !canImportSources(r) {
		http.Error(w, "Source registration is only available on loopback", http.StatusForbidden)
		return false
	}
	if r.Header.Get("Origin") != "http://"+r.Host {
		http.Error(w, "Invalid Origin", http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		h.overview(w, r, http.StatusBadRequest, "无法读取导入表单")
		return false
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("token")), []byte(h.token)) != 1 {
		http.Error(w, "Invalid form token", http.StatusForbidden)
		return false
	}
	return true
}

// importSource adds a verified source without writing to any delivery directory.
func (h *handler) importSource(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.PostForm.Get("path"))
	if !filepath.IsAbs(path) {
		h.overview(w, r, http.StatusBadRequest, "请输入本机绝对目录路径")
		return
	}
	source, err := normalizeSource(Source{Kind: r.PostForm.Get("kind"), Path: path})
	if err != nil {
		h.overview(w, r, http.StatusBadRequest, "目录不可用："+err.Error())
		return
	}
	found, err := source.discover()
	if err != nil || len(found) == 0 {
		message := "所选目录没有可导入的需求"
		if err != nil {
			message += "：" + err.Error()
		}
		h.overview(w, r, http.StatusBadRequest, message)
		return
	}
	var usable []entry
	for _, e := range found {
		if _, err := delivery_control.ReadDashboard(e.Dir, e.read, false); err == nil {
			usable = append(usable, e)
		}
	}
	if len(usable) == 0 {
		h.overview(w, r, http.StatusBadRequest, "所选目录没有可读取的交付记录")
		return
	}
	current, _ := h.entries()
	added := 0
	for _, e := range usable {
		if _, exists := current[e.ID]; !exists {
			added++
		}
	}
	h.register(source)
	http.Redirect(w, r, fmt.Sprintf("%s?added=%d&existing=%d&failed=%d", h.prefix, added, len(usable)-added, len(found)-len(usable)), http.StatusSeeOther)
}
