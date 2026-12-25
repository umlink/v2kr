package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/umlink/v2kr/internal/media"
)

// Candidate is one entry in the material list. DisplayPath keeps the user
// visible path while Key is the canonicalized form used for deduplication.
type Candidate struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Dir     string `json:"dir"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Kind    string `json:"kind"`
	Checked bool   `json:"checked"`
}

func (c *Candidate) key() (string, error) { return normalizeKey(c.Path) }

// normalizeKey canonicalizes a path for deduplication: absolute, cleaned,
// symlink-resolved when possible, and case-folded on Windows where NTFS
// lookup is case-insensitive.
func normalizeKey(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return abs, nil
}

type appState struct {
	mu sync.Mutex

	seq        int
	candidates []*Candidate
	keys       map[string]struct{}
	output     string // explicit user choice; "" derives from the list
	quality    int
	preset     string

	tools    fileProcessor
	toolsErr error

	dialog    chan struct{}
	job       *jobState
	jobCancel context.CancelFunc
	jobDone   chan struct{}
	quitMu    sync.Mutex
}

func newState(tools fileProcessor, toolsErr error) *appState {
	return &appState{
		keys:     make(map[string]struct{}),
		quality:  media.DefaultQuality,
		preset:   media.DefaultVideoPreset,
		tools:    tools,
		toolsErr: toolsErr,
		dialog:   make(chan struct{}, 1),
		jobDone:  make(chan struct{}),
	}
}

// --- concurrency helpers used by the handlers ---

// mutate decodes a required JSON body, applies fn under the state lock, and
// returns true when the response has already been written (an API error).
func (a *appState) mutate(w http.ResponseWriter, r *http.Request, body any, fn func(*appState) *apiError) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := readJSON(w, r, body); err != nil {
		writeAPIError(w, err)
		return true
	}
	if err := a.requireIdle(); err != nil {
		writeAPIError(w, err)
		return true
	}
	if err := fn(a); err != nil {
		writeAPIError(w, err)
		return true
	}
	return false
}

// mutateOptional is mutate for endpoints whose body is optional or absent.
func (a *appState) mutateOptional(w http.ResponseWriter, r *http.Request, fn func(*appState) *apiError) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := fn(a); err != nil {
		writeAPIError(w, err)
		return true
	}
	return false
}

// beginDialog claims the single system-dialog slot and validates that the
// batch is idle. It writes the error response itself and reports whether the
// dialog may open.
func (a *appState) beginDialog(w http.ResponseWriter) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireIdle(); err != nil {
		writeAPIError(w, err)
		return false
	}
	select {
	case a.dialog <- struct{}{}:
		return true
	default:
		writeAPIError(w, &apiError{Status: http.StatusConflict, Code: "dialog-busy",
			Message: "已有一个选择窗口正在等待确认，请先在窗口中完成操作"})
		return false
	}
}

// finishDialog releases the dialog slot and applies the outcome under the
// state lock.
func (a *appState) finishDialog(fn func(*appState) dialogOutcome) dialogOutcome {
	<-a.dialog
	a.mu.Lock()
	defer a.mu.Unlock()
	return fn(a)
}

func (a *appState) requireIdle() *apiError {
	if a.job != nil && a.job.Running {
		return &apiError{Status: http.StatusConflict, Code: "job-running",
			Message: "压缩任务进行中，参数与列表已锁定；请等待完成或先取消任务"}
	}
	return nil
}

// --- dialog outcomes ---

type dialogKind string

const (
	dialogFiles  dialogKind = "files"
	dialogFolder dialogKind = "folder"
)

type dialogOutcome struct {
	Kind        dialogKind `json:"kind"`
	Added       int        `json:"added"`
	Duplicates  int        `json:"duplicates"`
	Unsupported int        `json:"unsupported"`
	Subdirs     int        `json:"subdirs,omitempty"`
	Dir         string     `json:"dir,omitempty"`
	EmptyReason string     `json:"emptyReason,omitempty"`
	DialogErr   error      `json:"-"`
	ErrMessage  string     `json:"errorMessage,omitempty"`
}

type dialogResponse struct {
	Result dialogOutcome `json:"result"`
	State  snapshot      `json:"state"`
}

// addPaths merges dialog-selected files into the candidate list.
func (a *appState) addPaths(paths []string, dialogErr error, kind dialogKind) dialogOutcome {
	result := dialogOutcome{Kind: kind}
	if dialogErr != nil {
		result.DialogErr = dialogErr
		result.ErrMessage = dialogErr.Error()
		return result
	}
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		path, err := filepath.Abs(trimmed)
		if err != nil {
			continue
		}
		path = filepath.Clean(path)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		key, err := normalizeKey(path)
		if err != nil {
			continue
		}
		if _, dup := a.keys[key]; dup {
			result.Duplicates++
			continue
		}
		a.insert(path, info.Size(), media.KindForName(filepath.Ext(path)), key)
		result.Added++
	}
	a.explainEmpty(&result, result.Added == 0)
	return result
}

// scanFolder adds the supported files of the folder's current layer only;
// subdirectories are counted and reported, never expanded.
func (a *appState) scanFolder(dir string) dialogOutcome {
	result := dialogOutcome{Kind: dialogFolder}
	cleaned, err := filepath.Abs(dir)
	if err != nil {
		result.DialogErr = err
		result.ErrMessage = err.Error()
		return result
	}
	cleaned = filepath.Clean(cleaned)
	entries, err := os.ReadDir(cleaned)
	if err != nil {
		result.ErrMessage = "无法读取文件夹：" + err.Error()
		return result
	}
	for _, entry := range entries {
		if entry.IsDir() {
			result.Subdirs++
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name := entry.Name()
		kind := media.KindForName(filepath.Ext(name))
		if kind == "" {
			result.Unsupported++
			continue
		}
		path := filepath.Join(cleaned, name)
		key, err := normalizeKey(path)
		if err != nil {
			continue
		}
		if _, dup := a.keys[key]; dup {
			result.Duplicates++
			continue
		}
		a.insert(path, info.Size(), kind, key)
		result.Added++
	}
	if result.Subdirs > 0 {
		result.EmptyReason = fmt.Sprintf("文件夹仅扫描当前层，未处理其中的 %d 个子目录", result.Subdirs)
	}
	a.explainEmpty(&result, result.Added == 0)
	return result
}

func (a *appState) insert(path string, size int64, kind, key string) {
	a.seq++
	a.keys[key] = struct{}{}
	a.candidates = append(a.candidates, &Candidate{
		ID:      fmt.Sprintf("f%d", a.seq),
		Path:    path,
		Dir:     filepath.Dir(path),
		Name:    filepath.Base(path),
		Size:    size,
		Kind:    kind,
		Checked: true,
	})
}

func (a *appState) explainEmpty(result *dialogOutcome, empty bool) {
	if !empty {
		return
	}
	if result.ErrMessage != "" {
		return
	}
	switch {
	case result.Duplicates > 0:
		result.EmptyReason = fmt.Sprintf("没有新增文件：%d 个文件已在列表中", result.Duplicates)
	case result.Unsupported > 0:
		result.EmptyReason = fmt.Sprintf("没有可压缩的文件：%d 个文件不是支持的图片或视频格式", result.Unsupported)
	default:
		result.EmptyReason = "没有选择任何文件，或所选文件夹为空"
	}
}

// --- list operations (never touch the disk) ---

func (a *appState) setChecked(ids []string, checked bool) *apiError {
	for _, c := range a.candidates {
		for _, id := range ids {
			if c.ID == id {
				c.Checked = checked
			}
		}
	}
	return nil
}

func (a *appState) setAllChecked(checked bool) *apiError {
	for _, c := range a.candidates {
		c.Checked = checked
	}
	return nil
}

func (a *appState) remove(ids []string) *apiError {
	kept := a.candidates[:0]
	for _, c := range a.candidates {
		remove := false
		for _, id := range ids {
			if c.ID == id {
				remove = true
				break
			}
		}
		if remove {
			if key, err := c.key(); err == nil {
				delete(a.keys, key)
			}
			continue
		}
		kept = append(kept, c)
	}
	a.candidates = kept
	return nil
}

func (a *appState) clear() *apiError {
	a.candidates = nil
	a.keys = make(map[string]struct{})
	return nil
}

// --- output directory ---

// effectiveOutput returns the explicit output when set, otherwise the derived
// default: the sole source directory plus a v2kr subdirectory, or "" when the
// batch spans directories and the user must pick one.
func (a *appState) effectiveOutput() string {
	if a.output != "" {
		return a.output
	}
	dirs := a.sourceDirs()
	if len(dirs) == 1 {
		return filepath.Join(dirs[0], "v2kr")
	}
	return ""
}

func (a *appState) sourceDirs() []string {
	var dirs []string
	seen := make(map[string]struct{})
	for _, c := range a.candidates {
		key, err := normalizeKey(c.Dir)
		if err != nil {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		dirs = append(dirs, c.Dir)
	}
	return dirs
}

func (a *appState) setOutput(path string) *apiError {
	path = strings.TrimSpace(path)
	if path == "" {
		a.output = ""
		return nil
	}
	cleaned, err := filepath.Abs(path)
	if err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "bad-request", Message: "路径无法解析：" + err.Error()}
	}
	cleaned = filepath.Clean(cleaned)
	if info, err := os.Stat(cleaned); err == nil && !info.IsDir() {
		return &apiError{Status: http.StatusBadRequest, Code: "occupied-by-file",
			Message: "所选输出位置已被一个文件占用，请改用空目录或删除该文件"}
	}
	a.output = cleaned
	return nil
}

// validateOutput runs the pre-start blockers for the effective output and
// creates the directory, ready for compression.
func (a *appState) validateOutput(output string, checked []*Candidate) *apiError {
	if output == "" {
		return &apiError{Status: http.StatusBadRequest, Code: "output-required",
			Message: "素材来自多个目录，请先选择一个统一的输出目录"}
	}
	resolved, err := normalizeKey(output)
	if err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "bad-request", Message: "输出路径无法解析：" + err.Error()}
	}
	for _, c := range checked {
		if dirKey, err := normalizeKey(c.Dir); err == nil && dirKey == resolved {
			return &apiError{Status: http.StatusBadRequest, Code: "same-as-source",
				Message: "输出目录不能与素材所在的来源目录相同，否则会覆盖原件，请另选目录"}
		}
	}
	info, err := os.Stat(output)
	switch {
	case err == nil && !info.IsDir():
		return &apiError{Status: http.StatusBadRequest, Code: "occupied-by-file",
			Message: "输出位置已被一个文件占用，请改用空目录或删除该文件"}
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return &apiError{Status: http.StatusBadRequest, Code: "not-writable",
			Message: "无法访问输出路径：" + err.Error()}
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "not-writable",
			Message: "无法创建输出目录：" + err.Error() + "，请检查路径与权限"}
	}
	probe, err := os.CreateTemp(output, ".v2kr-probe-*")
	if err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "not-writable",
			Message: "输出目录没有写入权限：" + err.Error() + "，请换一个可写的目录"}
	}
	name := probe.Name()
	if err := errors.Join(probe.Close(), os.Remove(name)); err != nil {
		return &apiError{Status: http.StatusBadRequest, Code: "not-writable",
			Message: "输出目录写入检查失败：" + err.Error()}
	}
	return nil
}

// --- quality & preset ---

func (a *appState) setQuality(quality *int, preset string) *apiError {
	if quality == nil {
		return &apiError{Status: http.StatusBadRequest, Code: "bad-request", Message: "请提供 1–100 之间的整数质量值"}
	}
	if *quality < 1 || *quality > 100 {
		return &apiError{Status: http.StatusBadRequest, Code: "invalid-quality",
			Message: fmt.Sprintf("质量必须是 1–100 的整数，收到 %d", *quality)}
	}
	if preset == "" {
		preset = media.DefaultVideoPreset
	}
	if !media.IsValidVideoPreset(preset) {
		return &apiError{Status: http.StatusBadRequest, Code: "invalid-preset",
			Message: fmt.Sprintf("视频编码预设仅支持 %s", strings.Join(media.VideoPresets, "、"))}
	}
	a.quality, a.preset = *quality, preset
	return nil
}

// --- state snapshot for the page ---

type toolsState struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// snapshot is the full page state; the front end polls it while a batch runs
// and on every list edit. It is a deep copy taken under the state lock, so the
// caller may read it after the lock is released (e.g. while JSON-encoding).
type snapshot struct {
	Revision       uint64      `json:"revision"`
	Candidates     []Candidate `json:"candidates"`
	CheckedCount   int         `json:"checkedCount"`
	CheckedSize    int64       `json:"checkedSize"`
	OutputDir      string      `json:"outputDir"`
	OutputExplicit bool        `json:"outputExplicit"`
	Quality        int         `json:"quality"`
	Preset         string      `json:"preset"`
	Tools          toolsState  `json:"tools"`
	Job            *jobState   `json:"job"`
	DialogBusy     bool        `json:"dialogBusy"`
}

func (a *appState) snapshot() snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := snapshot{
		Candidates:     make([]Candidate, len(a.candidates)),
		OutputExplicit: a.output != "",
		Quality:        a.quality,
		Preset:         a.preset,
		Tools: toolsState{
			OK:    a.toolsErr == nil,
			Error: errorText(a.toolsErr),
		},
		DialogBusy: len(a.dialog) > 0,
	}
	for i, c := range a.candidates {
		s.Candidates[i] = *c
		if c.Checked {
			s.CheckedCount++
			s.CheckedSize += c.Size
		}
	}
	s.OutputDir = a.effectiveOutput()
	if a.job != nil {
		job := *a.job
		job.Files = make([]jobFile, len(a.job.Files))
		copy(job.Files, a.job.Files)
		s.Job = &job
	}
	return s
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
