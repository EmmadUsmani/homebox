package githubproxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

const maxVerificationMetadata = 64 << 10

var workerRefusals = map[string]error{
	"ancestry":      errAncestry,
	"pack-limits":   errPackLimits,
	"workflow":      errWorkflow,
	"cache":         errors.New("push refused: verifier could not prepare its Git cache"),
	"upstream-pack": errors.New("push refused: verifier could not index the upstream Git pack"),
	"quarantine":    errors.New("push refused: verifier could not prepare its quarantine"),
	"push-pack":     errors.New("push refused: verifier could not index the incoming Git pack"),
	"commit":        errors.New("push refused: the proposed tip is not a verified commit"),
	"workflow-diff": errors.New("push refused: verifier could not check workflow changes"),
}

type verification struct {
	Head           string
	Updates        []RefUpdate
	AllowWorkflows bool
}

func sendVerification(pipe io.Writer, command verification, base, pack []byte) error {
	data, err := json.Marshal(command)
	if err != nil {
		return err
	}
	for _, frame := range [][]byte{data, base, pack} {
		if err := writeFrame(pipe, frame); err != nil {
			return err
		}
	}
	return nil
}

func writeFrame(w io.Writer, data []byte) error {
	header := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	if _, err := w.Write(header); err != nil || len(data) == 0 {
		return err
	}
	_, err := w.Write(data)
	return err
}

func readFrame(r io.Reader, limit uint32) ([]byte, error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(size[:])
	if length > limit {
		return nil, errGitVerification
	}
	data := make([]byte, length)
	_, err := io.ReadFull(r, data)
	return data, err
}

// RunWorker reads verification jobs over an inherited socket after confinement.
func RunWorker(pipe io.ReadWriter, git, root string) error {
	for {
		metadata, err := readFrame(pipe, maxVerificationMetadata)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		var command verification
		if err := json.Unmarshal(metadata, &command); err != nil || len(command.Updates) == 0 || len(command.Updates) > 256 {
			return errGitVerification
		}
		base, err := readFrame(pipe, pushBodyLimit)
		if err != nil {
			return err
		}
		pack, err := readFrame(pipe, pushBodyLimit)
		if err != nil {
			return err
		}
		result := verifyJob(git, root, command, base, pack)
		reply := "refuse"
		if result == nil {
			reply = "ok"
		}
		for code, refusal := range workerRefusals {
			if errors.Is(result, refusal) {
				reply = code
				break
			}
		}
		if err := writeFrame(pipe, []byte(reply)); err != nil {
			return err
		}
	}
}

func verifyJob(git, root string, job verification, base, pack []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), verifyTimeout)
	defer cancel()
	work, err := os.MkdirTemp(root, "verify-")
	if err != nil {
		return errGitVerification
	}
	defer os.RemoveAll(work)
	cache := filepath.Join(work, "cache")
	run := func(input []byte, args ...string) error {
		cmd := exec.CommandContext(ctx, git, args...)
		cmd.Dir = work
		cmd.Env = []string{"HOME=" + work, "TMPDIR=" + work, "LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOC_LIMIT=134217728"}
		cmd.Stdin = bytes.NewReader(input)
		_, err := gitOutput(cmd)
		return err
	}
	if err := run(nil, "init", "--bare", "--template=", "--object-format=sha1", cache); err != nil {
		return workerRefusals["cache"]
	}
	if len(base) > 0 {
		if checkPackLimits(ctx, base) != nil {
			return errPackLimits
		}
		if err := run(base, "--git-dir="+cache, "index-pack", "--stdin", "--strict", "--threads=1"); err != nil {
			return workerRefusals["upstream-pack"]
		}
	}
	quarantine, err := makeQuarantine(work)
	if err != nil {
		return workerRefusals["quarantine"]
	}
	return verifyGitObjects(ctx, git, cache, quarantine, job.Head, job.Updates, pack, job.AllowWorkflows)
}
