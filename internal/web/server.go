// Package web serves the local compression UI. The server binds only to
// 127.0.0.1, picks a free port at startup, and gates every API call behind a
// per-run token plus Host/Origin checks, so pages from other sites or the
// local network cannot reach the file operations.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/umlink/v2kr/internal/media"
)

// Run starts the local web service and returns its exit code. Args after
// "serve" are only checked for the help flag; the port is always assigned by
// the system so that an occupied port is impossible by construction.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, lookPath func(string) (string, error)) int {
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			fmt.Fprintln(stderr, "Usage: v2kr serve\n\nStarts the local web interface on 127.0.0.1 with a free port\nand opens it in the default browser.")
			return 0
		default:
			fmt.Fprintln(stderr, "Usage: v2kr serve\n\nThe local web interface takes no options; the port is chosen automatically.")
			return 2
		}
	}

	tools, toolsErr := media.FindTools(lookPath)
	if toolsErr != nil {
		fmt.Fprintln(stderr, toolsErr)
		fmt.Fprintln(stderr, "页面仍会启动；在提供 FFmpeg 之前压缩功能保持禁用。")
	}

	token, err := newToken()
	if err != nil {
		fmt.Fprintln(stderr, "generate session token:", err)
		return 1
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(stderr, "bind 127.0.0.1:", err)
		return 1
	}
	port := listener.Addr().(*net.TCPAddr).Port

	dist, err := fs.Sub(distFS, "dist")
	if err != nil {
		fmt.Fprintln(stderr, "load embedded web assets:", err)
		return 1
	}

	s := &server{
		port:  port,
		token: token,
		dist:  dist,
		state: newState(tools, toolsErr),
	}
	s.srv = &http.Server{Handler: s.routes()}

	serveErr := make(chan error, 1)
	go func() { serveErr <- s.srv.Serve(listener) }()

	address := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, token)
	fmt.Fprintf(stdout, "v2kr 本地服务已启动: %s\n", address)
	fmt.Fprintln(stdout, "关闭此窗口或按 Ctrl+C 也可退出服务；页面中的“退出本地服务”按钮同样有效。")
	if err := openURL(address); err != nil {
		fmt.Fprintln(stdout, "未能自动打开浏览器，请手动访问上面的地址。")
	}

	// Ctrl+C: stop the batch first, then the listener. A page quit performs
	// the same sequence from its handler.
	go func() {
		<-ctx.Done()
		s.state.cancelJobAndWait()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(stderr, "shutdown:", err)
		}
	}()

	<-serveErr
	return 0
}

func newToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

type server struct {
	port  int
	token string
	dist  fs.FS
	state *appState
	srv   *http.Server
}

func (s *server) host() string { return fmt.Sprintf("127.0.0.1:%d", s.port) }

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("POST /api/select-files", s.handleSelectFiles)
	mux.HandleFunc("POST /api/select-folder", s.handleSelectFolder)
	mux.HandleFunc("POST /api/files/checked", s.handleFilesChecked)
	mux.HandleFunc("POST /api/files/select-all", s.handleFilesSelectAll)
	mux.HandleFunc("POST /api/files/remove", s.handleFilesRemove)
	mux.HandleFunc("POST /api/files/clear", s.handleFilesClear)
	mux.HandleFunc("POST /api/output", s.handleOutput)
	mux.HandleFunc("POST /api/quality", s.handleQuality)
	mux.HandleFunc("POST /api/start", s.handleStart)
	mux.HandleFunc("POST /api/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/open-output", s.handleOpenOutput)
	mux.HandleFunc("POST /api/quit", s.handleQuit)

	// noStore keeps hashed asset URLs authoritative so an upgraded bundle is
	// picked up on the next refresh.
	mux.Handle("/", noStore(http.FileServerFS(s.dist)))
	return s.guard(mux)
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// guard enforces the three access checks in order: an exact loopback Host, a
// same-origin Origin/Referer when the browser sent one, and — for every API
// call, including reads — the session token in constant time.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.host() {
			writeJSON(w, http.StatusForbidden, apiError{Code: "forbidden", Message: "仅允许通过本机 127.0.0.1 地址访问"})
			return
		}
		if !sameOrigin(r.Header.Get("Origin"), s.port) || !sameOrigin(r.Header.Get("Referer"), s.port) {
			writeJSON(w, http.StatusForbidden, apiError{Code: "forbidden", Message: "请求来源不在本机服务的允许范围内"})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			provided := r.Header.Get("X-v2kr-Token")
			if subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) != 1 {
				writeJSON(w, http.StatusUnauthorized, apiError{Code: "unauthorized", Message: "缺少有效的会话授权，请从启动窗口给出的地址进入"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(headerValue string, port int) bool {
	if headerValue == "" {
		return true
	}
	u, err := url.Parse(headerValue)
	if err != nil {
		return false
	}
	return u.Scheme == "http" && u.Host == fmt.Sprintf("127.0.0.1:%d", port)
}

// --- handlers ---

func (s *server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleSelectFiles(w http.ResponseWriter, r *http.Request) {
	if !s.state.beginDialog(w) {
		return
	}
	paths, dialogErr := pickFiles(r.Context())
	result := s.state.finishDialog(func(a *appState) dialogOutcome {
		return a.addPaths(paths, dialogErr, dialogFiles)
	})
	writeJSON(w, http.StatusOK, dialogResponse{Result: result, State: s.state.snapshot()})
}

func (s *server) handleSelectFolder(w http.ResponseWriter, r *http.Request) {
	var purpose struct {
		Purpose string `json:"purpose"`
	}
	_ = readOptionalJSON(r, &purpose)
	if !s.state.beginDialog(w) {
		return
	}
	dir, dialogErr := pickFolder(r.Context())
	result := s.state.finishDialog(func(a *appState) dialogOutcome {
		if dialogErr != nil {
			return dialogOutcome{DialogErr: dialogErr}
		}
		if dir == "" {
			return dialogOutcome{}
		}
		if purpose.Purpose == "output" {
			if err := a.setOutput(dir); err != nil {
				return dialogOutcome{Kind: dialogFolder, DialogErr: errors.New(err.Message), ErrMessage: err.Message}
			}
			return dialogOutcome{Kind: dialogFolder, Dir: dir}
		}
		return a.scanFolder(dir)
	})
	writeJSON(w, http.StatusOK, dialogResponse{Result: result, State: s.state.snapshot()})
}

func (s *server) handleFilesChecked(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs     []string `json:"ids"`
		Checked bool     `json:"checked"`
	}
	if s.state.mutate(w, r, &req, func(a *appState) *apiError { return a.setChecked(req.IDs, req.Checked) }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleFilesSelectAll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Checked bool `json:"checked"`
	}
	if s.state.mutate(w, r, &req, func(a *appState) *apiError { return a.setAllChecked(req.Checked) }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleFilesRemove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if s.state.mutate(w, r, &req, func(a *appState) *apiError { return a.remove(req.IDs) }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleFilesClear(w http.ResponseWriter, r *http.Request) {
	if s.state.mutateOptional(w, r, func(a *appState) *apiError { return a.clear() }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleOutput(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if s.state.mutate(w, r, &req, func(a *appState) *apiError { return a.setOutput(req.Path) }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleQuality(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Quality *int   `json:"quality"`
		Preset  string `json:"preset"`
	}
	if s.state.mutate(w, r, &req, func(a *appState) *apiError { return a.setQuality(req.Quality, req.Preset) }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleStart(w http.ResponseWriter, r *http.Request) {
	if s.state.mutateOptional(w, r, func(a *appState) *apiError { return a.start() }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleCancel(w http.ResponseWriter, r *http.Request) {
	if s.state.mutateOptional(w, r, func(a *appState) *apiError { return a.requestCancel() }) {
		return
	}
	writeJSON(w, http.StatusOK, s.state.snapshot())
}

func (s *server) handleOpenOutput(w http.ResponseWriter, r *http.Request) {
	dir := s.state.effectiveOutput()
	if dir == "" {
		writeAPIError(w, &apiError{Status: http.StatusBadRequest, Code: "output-required", Message: "还没有可打开的输出目录，请先设置输出位置"})
		return
	}
	if err := openDirectory(dir); err != nil {
		writeAPIError(w, &apiError{Status: http.StatusBadRequest, Code: "open-failed", Message: "无法打开输出目录：" + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleQuit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Force bool `json:"force"`
	}
	_ = readOptionalJSON(r, &req)
	if s.state.jobRunning() && !req.Force {
		writeAPIError(w, &apiError{Status: http.StatusConflict, Code: "confirm-quit",
			Message: "压缩仍在进行中，退出会中止本次任务并清理未完成的文件。请确认是否退出。"})
		return
	}
	s.state.cancelJobAndWait()
	// Shutdown must not wait for this very handler, so it runs alongside.
	go func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "shutdown:", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- small JSON helpers ---

type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"error"`
	Message string `json:"message"`
}

func writeAPIError(w http.ResponseWriter, e *apiError) {
	writeJSON(w, e.Status, *e)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) *apiError {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "bad-request", Message: "请求内容无法解析：" + err.Error()}
	}
	return nil
}

// readOptionalJSON tolerates an empty body for endpoints that carry no or
// optional payload (start, cancel, quit).
func readOptionalJSON(r *http.Request, v any) *apiError {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "bad-request", Message: "请求内容无法读取：" + err.Error()}
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "bad-request", Message: "请求内容无法解析：" + err.Error()}
	}
	return nil
}
