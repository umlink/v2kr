package web

import (
	"os/exec"
	"runtime"
)

// openURL hands the address to the default browser. Failure is not fatal:
// the console keeps the address printed and the page offers copy/reopen.
func openURL(address string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", address).Start()
	case "darwin":
		return exec.Command("open", address).Start()
	default:
		return exec.Command("xdg-open", address).Start()
	}
}

// openDirectory shows the output directory in the platform file manager.
func openDirectory(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}
