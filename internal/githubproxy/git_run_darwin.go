package githubproxy

import (
	"os/exec"
	"time"

	"github.com/EmmadUsmani/homebox/internal/hostinfo"
)

func gitOutput(cmd *exec.Cmd) ([]byte, error) {
	var output gitOutputBuffer
	cmd.Stdout = &output
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return output.buffer.Bytes(), err
		case <-ticker.C:
			if footprint := hostinfo.ProcessFootprint(cmd.Process.Pid); footprint != nil && *footprint > 384<<20 {
				cmd.Process.Kill()
				<-done
				return nil, errGitVerification
			}
		}
	}
}
