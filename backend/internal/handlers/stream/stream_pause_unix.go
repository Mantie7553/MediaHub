//go:build !windows

package stream

import (
	"os"
	"syscall"
)

/*
Function:	pauseProcess
Purpose:	pause a process with SIGSTOP, or resume it with SIGCONT. A paused process can still be
killed
Params:
  - p: the process
  - pause: true to pause, false to resume
*/
func pauseProcess(p *os.Process, pause bool) error {
	if pause {
		return p.Signal(syscall.SIGSTOP)
	}
	return p.Signal(syscall.SIGCONT)
}
