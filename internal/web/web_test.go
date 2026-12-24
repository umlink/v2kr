package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/umlink/v2kr/internal/media"
)

// --- test doubles ---

type fakeProcessor struct {
	mu      sync.Mutex
	delay   time.Duration
	calls   []string
	results []fakeResult
	i       int
}

type fakeResult struct {
	before, after int64
	status        media.Status
	err           error
}

func (f *fakeProcessor) ProcessFile(ctx context.Context, src, dst string, quality int, preset string) (int64, int64, media.Status, error) {
	f.mu.Lock()
	f.calls = append(f.calls, src)
	i := f.i
	if i < len(f.results) {
		f.i++
	}
	f.mu.Unlock()
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return 0, 0, media.Failed, ctx.Err()
		}
	}
	if i < len(f.results) {
		r := f.results[i]
		if r.status == media.Compressed && r.err == nil {
			// A real compression publishes dst; the fake mirrors that so
			// tests can assert the output on disk.
			if err := os.WriteFile(dst, make([]byte, r.after), 0o644); err != nil {
				return 0, 0, media.Failed, err
			}
		}
		return r.before, r.after, r.status, r.err
	}
	if err := os.WriteFile(dst, make([]byte, 60), 0o644); err != nil {
		return 0, 0, media.Failed, err
	}
	return 100, 60, media.Compressed, nil
}

func (f *fakeProcessor) callsFor(t *testing.T, src string) int {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == src {
			n++
		}
	}
	return n
}

func newTestState(tools fileProcessor) *appState {
	s := newState(tools, nil)
	return s
}

// mutateForTest applies fn the same way the HTTP handlers do: under the state
// lock and behind the running-job guard.
func mutateForTest(a *appState, fn func(*appState) *apiError) *apiError {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireIdle(); err != nil {
		return err
	}
	return fn(a)
}

func newTestServer(tools fileProcessor) *server {
	s := &server{port: 51820, token: "test-token", dist: distFS, state: newTestState(tools)}
	s.srv = &http.Server{Handler: s.routes()}
	return s
}

func request(t *testing.T, s *server, method, path, token, host, origin string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-v2kr-Token", token)
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec
}

func addCandidate(t *testing.T, a *appState, dir, name string, size int64) *Candidate {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	key, err := normalizeKey(path)
	if err != nil {
		t.Fatal(err)
	}
	a.insert(path, size, media.KindForName(filepath.Ext(name)), key)
	return a.candidates[len(a.candidates)-1]
}

func ok(rec *httptest.ResponseRecorder, want int) bool {
	return rec.Code == want
}

// --- access guard (A6) ---

func TestGuardRejectsForeignAccess(t *testing.T) {
	s := newTestServer(&fakeProcessor{})

	cases := []struct {
		name                        string
		token, host, origin, target string
		want                        int
	}{
		{"static page needs no token", "", "127.0.0.1:51820", "", "/", 200},
		{"api without token", "", "127.0.0.1:51820", "", "/api/state", 401},
		{"api with wrong token", "nope", "127.0.0.1:51820", "", "/api/state", 401},
		{"api with valid token", "test-token", "127.0.0.1:51820", "", "/api/state", 200},
		{"foreign host", "test-token", "localhost:51820", "", "/api/state", 403},
		{"attacker host", "test-token", "evil.example:51820", "", "/api/state", 403},
		{"foreign origin", "test-token", "127.0.0.1:51820", "http://evil.example:51820", "/api/state", 403},
		{"foreign origin on start", "test-token", "127.0.0.1:51820", "http://evil.example:51820", "/api/start", 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, s, http.MethodGet, tc.target, tc.token, tc.host, tc.origin, "")
			if !ok(rec, tc.want) {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}

	// POST endpoints behave like GET under the same guard.
	rec := request(t, s, http.MethodPost, "/api/files/clear", "", "127.0.0.1:51820", "", "")
	if !ok(rec, 401) {
		t.Fatalf("unauthenticated POST status = %d, want 401", rec.Code)
	}
	rec = request(t, s, http.MethodPost, "/api/files/clear", "test-token", "127.0.0.1:51820", "", "{}")
	if !ok(rec, 200) {
		t.Fatalf("authenticated POST status = %d, want 200", rec.Code)
	}
}

// --- candidate list: dedup, merge, list ops (B1, B2, B4) ---

func TestAddPathsDeduplicatesAndMerges(t *testing.T) {
	home := t.TempDir()
	dirA := filepath.Join(home, "相册 一")
	dirB := filepath.Join(home, "album two")
	for _, dir := range []string{dirA, dirB} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sameA := filepath.Join(dirA, "photo.jpg")
	if err := os.WriteFile(sameA, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newTestState(&fakeProcessor{})

	res := a.addPaths([]string{sameA, sameA + "./", filepath.Join(dirA, "missing.jpg")}, nil, dialogFiles)
	if res.Added != 1 || res.Duplicates != 0 {
		t.Fatalf("first add: added=%d dup=%d", res.Added, res.Duplicates)
	}

	// Re-adding the same path is skipped; the same name in another directory
	// is a separate row that keeps its own source directory.
	if err := os.WriteFile(filepath.Join(dirB, "photo.jpg"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = a.addPaths([]string{sameA, filepath.Join(dirB, "photo.jpg")}, nil, dialogFiles)
	if res.Added != 1 || res.Duplicates != 1 {
		t.Fatalf("second add: added=%d dup=%d, want 1/1", res.Added, res.Duplicates)
	}
	if len(a.candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(a.candidates))
	}
	if a.candidates[0].Dir == a.candidates[1].Dir {
		t.Fatal("same-name files must show distinct source directories")
	}
	if !a.candidates[0].Checked || !a.candidates[1].Checked {
		t.Fatal("new candidates must default to checked")
	}

	// Directory entries and paths that do not exist are never listed.
	res = a.addPaths([]string{dirA}, nil, dialogFiles)
	if res.Added != 0 {
		t.Fatalf("directory passed as file: added=%d", res.Added)
	}
}

func TestScanFolderCurrentLayerOnly(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, "图片 1.png"), "png")
	writeFile(t, filepath.Join(home, "notes.txt"), "txt")
	writeFile(t, filepath.Join(home, "clip.mp4"), "mp4")

	a := newTestState(&fakeProcessor{})
	res := a.scanFolder(home)
	if res.Added != 2 || res.Subdirs != 1 || res.Unsupported != 1 {
		t.Fatalf("added=%d subdirs=%d unsupported=%d, want 2/1/1", res.Added, res.Subdirs, res.Unsupported)
	}
	if res.EmptyReason == "" {
		t.Fatal("subdirectories must be reported as not scanned")
	}

	empty := t.TempDir()
	res = a.scanFolder(empty)
	if res.Added != 0 || res.EmptyReason == "" {
		t.Fatalf("empty folder: added=%d reason=%q", res.Added, res.EmptyReason)
	}
}

func TestListOperationsKeepFilesOnDisk(t *testing.T) {
	dir := t.TempDir()
	a := newTestState(&fakeProcessor{})
	one := addCandidate(t, a, dir, "one.jpg", 10)
	two := addCandidate(t, a, dir, "two.jpg", 20)
	two.Checked = false

	// Removing a candidate never deletes the source file.
	a.remove([]string{one.ID})
	if _, err := os.Stat(filepath.Join(dir, "one.jpg")); err != nil {
		t.Fatalf("remove deleted source file: %v", err)
	}
	if len(a.candidates) != 1 || a.candidates[0].ID != two.ID {
		t.Fatalf("candidates after remove = %d", len(a.candidates))
	}
	if a.candidates[0].Checked {
		t.Fatal("existing check state must be preserved across unrelated edits")
	}

	a.setAllChecked(true)
	if !a.candidates[0].Checked {
		t.Fatal("select-all failed")
	}
	a.setChecked([]string{two.ID}, false)
	if a.candidates[0].Checked {
		t.Fatal("uncheck failed")
	}
	a.clear()
	if len(a.candidates) != 0 {
		t.Fatal("clear failed")
	}
	for _, name := range []string{"one.jpg", "two.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("clear deleted source file %s: %v", name, err)
		}
	}
}

// --- output directory (C1, C2) ---

func TestOutputDefaultsAndBlockers(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	a := newTestState(&fakeProcessor{})

	// Single source directory derives <dir>/v2kr.
	addCandidate(t, a, dirA, "a.jpg", 10)
	if got := a.effectiveOutput(); got != filepath.Join(dirA, "v2kr") {
		t.Fatalf("default output = %q", got)
	}

	// Cross-directory sources need an explicit output before starting.
	addCandidate(t, a, dirB, "b.jpg", 10)
	if got := a.effectiveOutput(); got != "" {
		t.Fatalf("cross-directory output = %q, want empty", got)
	}
	if err := a.start(); err == nil || err.Code != "output-required" {
		t.Fatalf("start without output: %+v", err)
	}

	// Setting an output occupied by a regular file is rejected early.
	occupied := filepath.Join(dirB, "occupied")
	writeFile(t, occupied, "x")
	if err := a.setOutput(occupied); err == nil || err.Code != "occupied-by-file" {
		t.Fatalf("setOutput(occupied): %+v", err)
	}
	if err := a.setOutput(dirB + string(os.PathSeparator)); err != nil {
		t.Fatalf("setOutput(valid): %+v", err)
	}

	// Output equal to a source directory is blocked at start: it would
	// overwrite the originals.
	if err := mutateForTest(a, func(*appState) *apiError { return a.setOutput(dirA) }); err != nil {
		t.Fatalf("setOutput(source dir): %+v", err)
	}
	if err := mutateForTest(a, func(*appState) *apiError { return a.validateOutput(a.effectiveOutput(), a.candidates) }); err == nil || err.Code != "same-as-source" {
		t.Fatalf("start with output == source dir: %+v", err)
	}

	// A read-only output directory is blocked by the write probe. Root
	// bypasses file permissions, so the probe would succeed there.
	if os.Getuid() == 0 {
		t.Skip("permission checks are ineffective for root")
	}
	readonly := filepath.Join(dirB, "readonly")
	if err := os.Mkdir(readonly, 0o755); err != nil {
		t.Fatal(err)
	}
	a.output = readonly
	if err := a.validateOutput(readonly, a.candidates); err == nil {
		t.Fatal("read-only output must be blocked")
	} else if err.Code != "not-writable" {
		t.Fatalf("wrong error code: %+v", err)
	}

	// A valid, writable output passes and is created on demand.
	fresh := filepath.Join(dirB, "新 输出")
	if err := a.validateOutput(fresh, a.candidates); err != nil {
		t.Fatalf("valid output rejected: %+v", err)
	}
	if info, err := os.Stat(fresh); err != nil || !info.IsDir() {
		t.Fatalf("output not created: %v", err)
	}
}

// --- quality validation (D1) ---

func TestQualityValidationMatrix(t *testing.T) {
	a := newTestState(&fakeProcessor{})
	for _, tc := range []struct {
		quality *int
		preset  string
		want    string // "" means accepted
	}{
		{intPtr(80), "", ""},
		{intPtr(1), "", ""},
		{intPtr(100), "", ""},
		{intPtr(0), "", "invalid-quality"},
		{intPtr(101), "", "invalid-quality"},
		{nil, "", "bad-request"},
		{intPtr(50), "nope", "invalid-preset"},
		{intPtr(50), "veryslow", ""},
	} {
		err := a.setQuality(tc.quality, tc.preset)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("setQuality(%v, %q) rejected: %+v", tc.quality, tc.preset, err)
		case tc.want != "" && (err == nil || err.Code != tc.want):
			t.Errorf("setQuality(%v, %q): got %+v, want code %s", tc.quality, tc.preset, err, tc.want)
		}
	}
	if a.quality != 50 || a.preset != "veryslow" {
		t.Fatalf("state = %d/%s, want 50/veryslow", a.quality, a.preset)
	}
}

func intPtr(v int) *int { return &v }

func writeFile(t *testing.T, name, contents string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

// --- job lifecycle: start, progress, cancel, quit (D4, E3, A5) ---

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached in time")
}

func TestStartRunsCheckedFilesOnlyAndReportsStatuses(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	fake := &fakeProcessor{results: []fakeResult{
		{before: 100, after: 40, status: media.Compressed},
		{err: fmt.Errorf("probe boom: %w", os.ErrInvalid), status: media.Failed},
		{status: media.Skipped, err: media.ErrNotSmaller},
	}}
	a := newTestState(fake)
	addCandidate(t, a, dirA, "好 图.jpg", 100)
	unchecked := addCandidate(t, a, dirB, "skipped-me.jpg", 100)
	unchecked.Checked = false
	addCandidate(t, a, dirB, "broken.mp4", 100)
	addCandidate(t, a, dirB, "not-smaller.jpg", 100)

	if err := a.setOutput(dirB + string(os.PathSeparator) + "out"); err != nil {
		t.Fatal(err)
	}
	if err := mutateForTest(a, func(*appState) *apiError { return a.start() }); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { snap := a.snapshot(); return snap.Job != nil && !snap.Job.Running })

	snap := a.snapshot()
	if snap.Job == nil || !snap.Job.Finished {
		t.Fatal("job did not finish")
	}
	total := snap.Job.Totals
	if total.Total != 3 || total.Compressed != 1 || total.Failed != 1 || total.Skipped != 1 || total.Saved != 60 {
		t.Fatalf("totals = %+v", total)
	}
	if fake.callsFor(t, unchecked.Path) != 0 {
		t.Fatal("unchecked file was compressed")
	}
	if len(fake.calls) != 3 {
		t.Fatalf("compression calls = %d, want 3", len(fake.calls))
	}
	for _, f := range snap.Job.Files {
		if f.Name == "好 图.jpg" && (f.Status != "compressed" || f.After != 40) {
			t.Errorf("good file: %+v", f)
		}
		if f.Name == "broken.mp4" && f.Status != "failed" {
			t.Errorf("broken file: %+v", f)
		}
	}
}

func TestConcurrentStartProducesSingleJob(t *testing.T) {
	dir := t.TempDir()
	a := newTestState(&fakeProcessor{delay: 200 * time.Millisecond})
	addCandidate(t, a, dir, "a.jpg", 10)
	if err := a.setOutput(filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}

	const workers = 8
	errs := make(chan *apiError, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- mutateForTest(a, func(*appState) *apiError { return a.start() })
		}()
	}
	wg.Wait()
	close(errs)

	accepted, rejected := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case err.Status == 409:
			rejected++
		default:
			t.Fatalf("unexpected start error: %+v", err)
		}
	}
	if accepted != 1 || rejected != workers-1 {
		t.Fatalf("accepted=%d rejected=%d, want 1/%d", accepted, rejected, workers-1)
	}
	a.cancelJobAndWait()
}

func TestCancelMarksRestCanceledAndKeepsFinished(t *testing.T) {
	dir := t.TempDir()
	block := make(chan struct{})
	fake := &fakeProcessor{results: []fakeResult{
		{before: 100, after: 50, status: media.Compressed},
		{status: media.Failed, err: errors.New("context canceled")},
	}}
	// The second call blocks until the test cancels, exercising the real
	// cancel path instead of a fast fake.
	blocked := &gateProcessor{inner: fake, gate: block, gateFrom: 1}
	a := newTestState(blocked)
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		addCandidate(t, a, dir, name, 100)
	}
	if err := a.setOutput(filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	if err := mutateForTest(a, func(*appState) *apiError { return a.start() }); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return a.job != nil && a.job.Running && blocked.callCount() >= 2 })

	if err := a.requestCancel(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { snap := a.snapshot(); return snap.Job != nil && !snap.Job.Running })

	snap := a.snapshot()
	total := snap.Job.Totals
	if total.Compressed != 1 || total.Canceled != 2 || total.Processed != 3 {
		t.Fatalf("totals = %+v", total)
	}
	if !snap.Job.WasCanceled {
		t.Fatal("job must be flagged canceled")
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "a.jpg")); err != nil {
		t.Fatalf("finished output must survive cancellation: %v", err)
	}
	close(block)
}

func TestQuitConfirmThenForceStopsJob(t *testing.T) {
	dir := t.TempDir()
	block := make(chan struct{})
	blocked := &gateProcessor{inner: &fakeProcessor{}, gate: block}
	a := newTestState(blocked)
	addCandidate(t, a, dir, "big.mp4", 1000)
	if err := a.setOutput(filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	if err := mutateForTest(a, func(*appState) *apiError { return a.start() }); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return a.job != nil && a.job.Running })

	s := newTestServer(nil)
	s.state = a
	rec := request(t, s, http.MethodPost, "/api/quit", "test-token", s.host(), "", `{}`)
	if !ok(rec, 409) {
		t.Fatalf("quit without force = %d, want 409", rec.Code)
	}
	rec = request(t, s, http.MethodPost, "/api/quit", "test-token", s.host(), "", `{"force":true}`)
	if !ok(rec, 200) {
		t.Fatalf("quit with force = %d, want 200", rec.Code)
	}
	waitFor(t, func() bool { snap := a.snapshot(); return snap.Job != nil && !snap.Job.Running })
	close(block)
}

func TestParameterEditsAreLockedWhileRunning(t *testing.T) {
	dir := t.TempDir()
	blocked := &gateProcessor{inner: &fakeProcessor{}, gate: make(chan struct{})}
	a := newTestState(blocked)
	addCandidate(t, a, dir, "a.jpg", 10)
	if err := a.setOutput(filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	if err := mutateForTest(a, func(*appState) *apiError { return a.start() }); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return a.job != nil && a.job.Running })

	if err := mutateForTest(a, func(*appState) *apiError { return a.setQuality(intPtr(1), "") }); err == nil || err.Code != "job-running" {
		t.Fatalf("setQuality during run: %+v", err)
	}
	if err := mutateForTest(a, func(*appState) *apiError { return a.clear() }); err == nil || err.Code != "job-running" {
		t.Fatalf("clear during run: %+v", err)
	}
	if err := mutateForTest(a, func(*appState) *apiError { return a.start() }); err == nil || err.Code != "job-running" {
		t.Fatalf("double start: %+v", err)
	}
	a.cancelJobAndWait()
	close(blocked.gate)
}

// gateProcessor delays the inner processor from the n-th call until the gate
// is closed, so tests can interact with a running batch deterministically.
type gateProcessor struct {
	inner    fileProcessor
	gate     chan struct{}
	gateFrom int
	mu       sync.Mutex
	calls    int
}

func (g *gateProcessor) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

func (g *gateProcessor) ProcessFile(ctx context.Context, src, dst string, quality int, preset string) (int64, int64, media.Status, error) {
	g.mu.Lock()
	g.calls++
	g.mu.Unlock()
	if g.calls > g.gateFrom {
		select {
		case <-g.gate:
		case <-ctx.Done():
			return 0, 0, media.Failed, ctx.Err()
		}
	}
	return g.inner.ProcessFile(ctx, src, dst, quality, preset)
}

// --- dialogs ---

func TestDialogSlotIsExclusive(t *testing.T) {
	a := newTestState(&fakeProcessor{})
	claimed := a.beginDialog(httptest.NewRecorder())
	if !claimed {
		t.Fatal("first dialog claim failed")
	}
	rec := httptest.NewRecorder()
	if a.beginDialog(rec) {
		t.Fatal("second concurrent dialog must be rejected")
	}
	if rec.Code != 409 {
		t.Fatalf("second dialog status = %d, want 409", rec.Code)
	}
	a.finishDialog(func(*appState) dialogOutcome { return dialogOutcome{} })
	if !a.beginDialog(httptest.NewRecorder()) {
		t.Fatal("dialog slot must be released")
	}
	a.finishDialog(func(*appState) dialogOutcome { return dialogOutcome{} })
}

func TestDialogErrorIsReportedNotFatal(t *testing.T) {
	a := newTestState(&fakeProcessor{})
	res := a.addPaths(nil, errors.New("选择窗口超时，未取得任何文件"), dialogFiles)
	if res.ErrMessage == "" || res.Added != 0 {
		t.Fatalf("dialog error outcome = %+v", res)
	}
	// A user cancel yields neither error nor message.
	res = a.addPaths(nil, nil, dialogFiles)
	if res.ErrMessage != "" {
		t.Fatalf("empty selection must not be an error: %+v", res)
	}
	if res.EmptyReason == "" {
		t.Fatal("empty selection must explain why nothing was added")
	}
}

// --- path normalization (B1, B4) ---

func TestNormalizeKey(t *testing.T) {
	dir := t.TempDir()
	// The same path with different spelling must collide.
	one, err := normalizeKey(filepath.Join(dir, "图片 1.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	two, err := normalizeKey(filepath.Join(dir, ".", "图片 1.jpg") + string(os.PathSeparator))
	if err != nil {
		t.Fatal(err)
	}
	if one != two {
		t.Fatalf("keys differ: %q vs %q", one, two)
	}
	// Relative resolution agrees with the absolute form.
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	rel, err := normalizeKey("图片 1.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if rel != one {
		t.Fatalf("relative key %q != absolute %q", rel, one)
	}
}

// --- tools gating (C3) ---

func TestMissingToolsBlockStart(t *testing.T) {
	dir := t.TempDir()
	a := newState(&fakeProcessor{}, errors.New("ffmpeg not found"))
	addCandidate(t, a, dir, "a.jpg", 10)
	if err := a.setOutput(filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	err := a.start()
	if err == nil || err.Code != "tools-missing" {
		t.Fatalf("start without tools: %+v", err)
	}
	snap := a.snapshot()
	if snap.Tools.OK || snap.Tools.Error == "" {
		t.Fatalf("tools state = %+v", snap.Tools)
	}
}
