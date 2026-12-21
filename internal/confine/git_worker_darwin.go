package confine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func GitWorkerCommand(executable, root string) (*exec.Cmd, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "/usr/bin/xcrun", "--find", "git").Output()
	if err != nil {
		return nil, fmt.Errorf("find Xcode Git: %w", err)
	}
	git, err := filepath.EvalSymlinks(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, err
	}
	gitPath, err := profilePath(git)
	if err != nil {
		return nil, err
	}
	// Seatbelt matches resolved paths, so allow and run the real binary and
	// directory. /var/folders and Homebrew links are symlinks.
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	work, err := profilePath(root)
	if err != nil {
		return nil, err
	}
	var rules strings.Builder
	rules.WriteString("(version 1)\n(allow default)\n(deny network*)\n")
	if err := writeFilesAndProcesses(&rules, Rules{Daemon: true, RuntimeDir: root, Executable: executable}, work); err != nil {
		return nil, err
	}
	profile := strings.Replace(rules.String(), "(deny process-fork)\n", "", 1)
	profile += "(allow file-write-data (literal \"/dev/null\"))\n"
	profile += fmt.Sprintf("(allow file-read* (literal %[1]s))\n(allow process-exec (literal %[1]s))\n", gitPath)
	command := exec.Command("/usr/bin/sandbox-exec", "-p", profile, "-D", "BOX_PROBE="+executable, executable, "_git-worker", git, root)
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "TMPDIR=" + root}
	command.Stderr = os.Stderr
	return command, nil
}
