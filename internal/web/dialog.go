package web

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// dialogTimeout bounds how long a native picker may stay open. Closing the
// window by hand or timing out both count as "nothing selected".
const dialogTimeout = 10 * time.Minute

var errDialogBusy = errors.New("已有一个选择窗口正在等待确认")

var errDialogUnsupported = errors.New("当前系统不支持内置选择窗口，请在 Windows 或 macOS 使用发行包，或改用拖入方式")

// pickFiles opens the native multi-file picker and returns the chosen paths.
// A user cancel is not an error: it returns no paths and no error.
func pickFiles(parent context.Context) ([]string, error) {
	switch runtime.GOOS {
	case "darwin":
		const script = `set output to ""
repeat with f in (choose file with multiple selections allowed)
	set output to output & POSIX path of f & linefeed
end repeat
return output`
		return runDialog(parent, "osascript", "-e", script)
	case "windows":
		const script = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms | Out-Null
$dialog = New-Object System.Windows.Forms.OpenFileDialog
$dialog.Multiselect = $true
if ($dialog.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { $dialog.FileNames -join "` + "`n" + `" }`
		return runDialog(parent, "powershell", "-NoProfile", "-STA", "-Command", script)
	default:
		return nil, errDialogUnsupported
	}
}

// pickFolder opens the native folder picker; the result is scanned for its
// current layer only.
func pickFolder(parent context.Context) (string, error) {
	switch runtime.GOOS {
	case "darwin":
		return runDialogOne(parent, "osascript", "-e", `return POSIX path of (choose folder)`)
	case "windows":
		const script = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms | Out-Null
$dialog = New-Object System.Windows.Forms.FolderBrowserDialog
if ($dialog.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { $dialog.SelectedPath }`
		return runDialogOne(parent, "powershell", "-NoProfile", "-STA", "-Command", script)
	default:
		return "", errDialogUnsupported
	}
}

// runDialogOne runs a picker that yields at most one path (the folder picker)
// and returns it, or "" when the user canceled.
func runDialogOne(parent context.Context, name string, args ...string) (string, error) {
	paths, err := runDialog(parent, name, args...)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// runDialog runs one picker process and splits the newline separated output.
func runDialog(parent context.Context, name string, args ...string) ([]string, error) {
	ctx, cancel := context.WithTimeout(parent, dialogTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("选择窗口超时，未取得任何文件")
	}
	if err != nil {
		if isDialogCanceled(err, output) {
			return nil, nil
		}
		return nil, fmt.Errorf("打开系统选择窗口失败：%v", err)
	}
	var paths []string
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line != "" {
			paths = append(paths, line)
		}
	}
	return paths, nil
}

func isDialogCanceled(err error, output []byte) bool {
	detail := string(output)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		detail += string(exitErr.Stderr)
	}
	return strings.Contains(detail, "User canceled") ||
		strings.Contains(detail, "User cancelled") ||
		strings.Contains(detail, "user canceled")
}
