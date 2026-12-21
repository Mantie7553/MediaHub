package stream

import (
	"errors"
	"os"
)

/*
Function:	pauseProcess
Purpose:	Windows has no SIGSTOP, so runs aren't paused there and keep writing ahead
Params:
  - p: the process
  - pause: true to pause, false to resume
*/
func pauseProcess(p *os.Process, pause bool) error {
	return errors.ErrUnsupported
}
