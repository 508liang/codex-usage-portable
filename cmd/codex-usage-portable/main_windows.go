package main

import (
	"bytes"
	"os"
	"strings"

	"github.com/zJay26/codex-usage/internal/app"
	"golang.org/x/sys/windows"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		os.Exit((app.CLI{Stdout: os.Stdout, Stderr: os.Stderr, Portable: true}).Run(args))
	}

	// Explorer launches the windowed executable without a console. Surface a
	// startup error where the user can see it, then keep the normal exit code.
	var stdout, stderr bytes.Buffer
	code := (app.CLI{Stdout: &stdout, Stderr: &stderr, Portable: true}).Run(nil)
	if code != 0 {
		showMessage(stderr.String(), windows.MB_ICONERROR)
	} else if address, ok := strings.CutPrefix(stdout.String(), "Dashboard: "); ok {
		url, _, _ := strings.Cut(address, "\n")
		showMessage(url, windows.MB_ICONINFORMATION)
	}
	os.Exit(code)
}

func showMessage(message string, icon uint32) {
	title, _ := windows.UTF16PtrFromString("Codex Usage")
	text, _ := windows.UTF16PtrFromString(strings.TrimSpace(message))
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|icon)
}
