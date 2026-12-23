//go:build !windows

package usage

import "os/exec"

func hideConsoleWindow(cmd *exec.Cmd) {}
