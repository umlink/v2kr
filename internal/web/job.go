package web

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/umlink/v2kr/internal/media"
)

// File statuses shown per file. pending/running live before compression;
// compressed/skipped/failed mirror the CLI outcomes; canceled marks files
// that a stopped batch never produced.
const (
	statusPending    = "pending"
	statusRunning    = "running"
	statusCompressed = "compressed"
	statusSkipped    = "skipped"
	statusFailed     = "failed"
	statusCanceled   = "canceled"
)

type jobFile struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Dir     string `json:"dir"`
	Status  string `json:"status"`
	Before  int64  `json:"before"`
	After   int64  `json:"after"`
	Message string `json:"message"`
}

type jobTotals struct {
	Total      int   `json:"total"`
	Processed  int   `json:"processed"`
	Compressed int   `json:"compressed"`
	Skipped    int   `json:"skipped"`
	Failed     int   `json:"failed"`
	Canceled   int   `json:"canceled"`
	Saved      int64 `json:"saved"`
}

// fileProcessor is the compression entry the batch uses. media.Processor
// satisfies it; tests inject a fake to run job flows without FFmpeg.
type fileProcessor interface {
	ProcessFile(ctx context.Context, src, dst string, quality int, preset string) (before, after int64, status media.Status, err error)
}

type jobState struct {
	Running         bool      `json:"running"`
	CancelRequested bool      `json:"cancelRequested"`
	Finished        bool      `json:"finished"`
	WasCanceled     bool      `json:"wasCanceled"`
	CurrentID       string    `json:"currentId"`
	Files           []jobFile `json:"files"`
	Totals          jobTotals `json:"totals"`
	Quality         int       `json:"quality"`
	Preset          string    `json:"preset"`
	OutputDir       string    `json:"outputDir"`
}

// start validates the batch preconditions and launches the compression
// goroutine. Parameters are snapshotted, so later edits cannot affect the
// running batch.
func (a *appState) start() *apiError {
	if a.job != nil && a.job.Running {
		return &apiError{Status: 409, Code: "job-running", Message: "已有压缩任务在进行中，请等待其完成或先取消"}
	}
	var checked []*Candidate
	for _, c := range a.candidates {
		if c.Checked {
			checked = append(checked, c)
		}
	}
	if len(checked) == 0 {
		return &apiError{Status: 400, Code: "no-files", Message: "请先勾选要压缩的文件"}
	}
	if a.toolsErr != nil {
		return &apiError{Status: 400, Code: "tools-missing",
			Message: fmt.Sprintf("未找到可用的 FFmpeg/ffprobe：%v。请使用完整发行包（内含 bin 目录）或安装 FFmpeg 后重试", a.toolsErr)}
	}
	output := a.effectiveOutput()
	if err := a.validateOutput(output, checked); err != nil {
		return err
	}

	job := &jobState{
		Running:   true,
		Quality:   a.quality,
		Preset:    a.preset,
		OutputDir: output,
		Totals:    jobTotals{Total: len(checked)},
	}
	for _, c := range checked {
		job.Files = append(job.Files, jobFile{
			ID: c.ID, Name: c.Name, Dir: c.Dir, Status: statusPending, Before: c.Size,
		})
	}
	a.job = job
	ctx, cancel := context.WithCancel(context.Background())
	a.jobCancel = cancel
	a.jobDone = make(chan struct{})
	go a.runJob(ctx, job)
	return nil
}

func (a *appState) runJob(ctx context.Context, job *jobState) {
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		job.Running = false
		job.Finished = true
		job.CurrentID = ""
		job.WasCanceled = ctx.Err() != nil
		close(a.jobDone)
	}()
	for i := range job.Files {
		f := &job.Files[i]
		if ctx.Err() != nil {
			a.markCanceled(job, i)
			continue
		}
		a.mu.Lock()
		f.Status = statusRunning
		job.CurrentID = f.ID
		a.mu.Unlock()

		src := a.candidatePath(f.ID)
		kind := media.KindForName(filepath.Ext(f.Name))
		dst := filepath.Join(job.OutputDir, media.OutputName(f.Name, kind))
		before, after, status, err := a.tools.ProcessFile(ctx, src, dst, job.Quality, job.Preset)
		a.mu.Lock()
		f.Before, f.After = before, after
		switch {
		case errors.Is(err, context.Canceled):
			f.Status = statusCanceled
			f.Message = "任务已取消，未生成输出"
			job.Totals.Canceled++
		case err == nil:
			f.Status = statusCompressed
			f.Message = fmt.Sprintf("已保存到 %s", dst)
			job.Totals.Compressed++
			job.Totals.Saved += before - after
		case status == media.Skipped:
			f.Status = statusSkipped
			f.Message = skipMessage(err)
			job.Totals.Skipped++
		default:
			f.Status = statusFailed
			f.Message = err.Error()
			job.Totals.Failed++
		}
		job.CurrentID = ""
		job.Totals.Processed++
		a.mu.Unlock()
	}
}

// candidatePath resolves a snapshot file back to its source path. Removed
// candidates cannot be part of a running batch, so a miss is impossible; the
// empty string surfaces the bug instead of compressing the wrong file.
func (a *appState) candidatePath(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.candidates {
		if c.ID == id {
			return c.Path
		}
	}
	return ""
}

func (a *appState) markCanceled(job *jobState, from int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := from; i < len(job.Files); i++ {
		f := &job.Files[i]
		if f.Status == statusPending {
			f.Status = statusCanceled
			f.Message = "任务已取消，未生成输出"
			job.Totals.Canceled++
			job.Totals.Processed++
		}
	}
}

// skipMessage translates the reuse-with-CLI skip outcomes into actionable
// Chinese text.
func skipMessage(err error) string {
	switch {
	case errors.Is(err, fs.ErrExist):
		return "输出已存在同名文件，未覆盖；如需重新压缩请先移走已有输出"
	case errors.Is(err, media.ErrNotSmaller):
		return "压缩结果没有变小，已放弃，保留原文件"
	case errors.Is(err, media.ErrUnsupported):
		return "不支持的媒体格式或损坏文件，已跳过：" + err.Error()
	default:
		return err.Error()
	}
}

func (a *appState) jobRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.job != nil && a.job.Running
}

// requestCancel stops the running batch after the page's confirmation. Temp
// files of unfinished encodings are removed by the media layer; published
// outputs and the originals stay untouched.
func (a *appState) requestCancel() *apiError {
	a.mu.Lock()
	if a.job == nil || !a.job.Running {
		a.mu.Unlock()
		return &apiError{Status: 409, Code: "no-job", Message: "当前没有正在进行的压缩任务"}
	}
	if a.jobCancel != nil {
		a.job.CancelRequested = true
		a.jobCancel()
	}
	a.mu.Unlock()
	a.waitJobDone()
	return nil
}

// cancelJobAndWait cancels any running batch and waits for the goroutine to
// release its state. Safe to call repeatedly from quit paths.
func (a *appState) cancelJobAndWait() {
	a.quitMu.Lock()
	defer a.quitMu.Unlock()
	a.mu.Lock()
	cancel := a.jobCancel
	running := a.job != nil && a.job.Running
	a.mu.Unlock()
	if running && cancel != nil {
		cancel()
	}
	a.waitJobDone()
}

func (a *appState) waitJobDone() {
	a.mu.Lock()
	running := a.job != nil && a.job.Running
	done := a.jobDone
	a.mu.Unlock()
	if running {
		select {
		case <-done:
		case <-time.After(30 * time.Second):
		}
	}
}
