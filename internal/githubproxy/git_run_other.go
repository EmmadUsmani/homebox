//go:build !darwin

package githubproxy

import "os/exec"

func gitOutput(cmd *exec.Cmd) ([]byte, error) {
	var output gitOutputBuffer
	cmd.Stdout = &output
	err := cmd.Run()
	return output.buffer.Bytes(), err
}
