//go:build !darwin && !linux

package confine

import (
	"fmt"
	"os/exec"
)

func GitWorkerCommand(_, _ string) (*exec.Cmd, error) {
	return nil, fmt.Errorf("Git verifier confinement is unsupported on this host")
}
