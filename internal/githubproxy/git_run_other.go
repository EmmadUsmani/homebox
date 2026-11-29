//go:build !darwin

package githubproxy

import "os/exec"

func gitOutput(cmd *exec.Cmd) ([]byte, error) { return cmd.Output() }
