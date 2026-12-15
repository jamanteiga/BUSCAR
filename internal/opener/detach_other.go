//go:build windows || plan9 || js || wasip1

package opener

import "os/exec"

func detach(*exec.Cmd) {}
