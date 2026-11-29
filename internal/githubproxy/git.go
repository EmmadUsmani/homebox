package githubproxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const (
	maxPackObjects = 100_000
	verifyTimeout  = 20 * time.Second
)

var (
	errGitVerification = errors.New("push refused: Git objects could not be verified")
	errAncestry        = errors.New("push refused: update is not a verified fast-forward")
	errWorkflow        = errors.New("push refused: workflow file changes require workflow access")
)

// verifyGitObjects runs inside the verifier's sandbox. cache is an upstream-only
// bare repository and defaultTip is its advertised default branch tip.
func verifyGitObjects(ctx context.Context, git, cache, quarantine, defaultTip string, updates []RefUpdate, pack []byte, allowWorkflows bool) error {
	if len(pack) > pushBodyLimit || len(pack) != 0 && checkPackLimits(ctx, pack) != nil {
		return errGitVerification
	}
	ctx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	run := func(input []byte, args ...string) ([]byte, error) {
		command := exec.CommandContext(ctx, git, args...)
		command.Dir = cache
		command.Env = []string{
			"HOME=" + quarantine,
			"TMPDIR=" + quarantine,
			"LANG=C",
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_NO_REPLACE_OBJECTS=1",
			"GIT_TERMINAL_PROMPT=0",
			"GIT_ALLOC_LIMIT=134217728",
			"GIT_OBJECT_DIRECTORY=" + quarantine,
			"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + filepath.Join(cache, "objects"),
		}
		command.Stdin = bytes.NewReader(input)
		return gitOutput(command)
	}
	if len(pack) != 0 {
		if _, err := run(pack, "index-pack", "--stdin", "--fix-thin", "--strict", "--threads=1",
			fmt.Sprintf("--max-input-size=%d", pushBodyLimit)); err != nil {
			return workerRefusals["push-pack"]
		}
	}
	for _, update := range updates {
		if !validOID(update.New) || !validOID(update.Old) || update.New == zeroOID {
			return errGitVerification
		}
		if objectType, err := run(nil, "cat-file", "-t", update.New); err != nil || string(objectType) != "commit\n" {
			return workerRefusals["commit"]
		}
		base := update.Old
		if base != zeroOID {
			if _, err := run(nil, "merge-base", "--is-ancestor", base, update.New); err != nil {
				return errAncestry
			}
		}
		if allowWorkflows {
			continue
		}
		if base == zeroOID && defaultTip != "" {
			if !validOID(defaultTip) || defaultTip == zeroOID {
				return errGitVerification
			}
			result, err := run(nil, "merge-base", defaultTip, update.New)
			if err != nil || !validOID(string(bytes.TrimSpace(result))) {
				return errGitVerification
			}
			base = string(bytes.TrimSpace(result))
		}
		args := []string{"diff-tree", "--no-ext-diff", "--no-renames", "--name-only", "-r", "--diff-filter=AMT", base, update.New, "--", ".github/workflows/"}
		if base == zeroOID {
			args = []string{"ls-tree", "--name-only", "-r", update.New, "--", ".github/workflows/"}
		}
		result, err := run(nil, args...)
		if err != nil {
			return workerRefusals["workflow-diff"]
		}
		if len(result) > 0 {
			return errWorkflow
		}
	}
	return nil
}

func validPackHeader(pack []byte) bool {
	if len(pack) < 32 || string(pack[:4]) != "PACK" {
		return false
	}
	version := binary.BigEndian.Uint32(pack[4:8])
	return (version == 2 || version == 3) && binary.BigEndian.Uint32(pack[8:12]) <= maxPackObjects
}

func makeQuarantine(root string) (string, error) {
	dir, err := os.MkdirTemp(root, "push-")
	if err != nil {
		return "", err
	}
	for _, name := range []string{"pack", "info"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}
