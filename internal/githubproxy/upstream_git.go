package githubproxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

type PackVerifier struct {
	Transport http.RoundTripper
	Token     string
	// OpenWorker borrows a connection for one job. The caller closes it and
	// requests replacement after any interrupted exchange.
	OpenWorker func(ctx context.Context, replace bool) (net.Conn, error)

	mu            sync.Mutex
	replaceWorker bool
}

func (v *PackVerifier) Verify(ctx context.Context, repo string, updates []RefUpdate, pack []byte, workflows bool) error {
	if len(pack) > 0 && !validPackHeader(pack) {
		return errPackLimits
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cache, head, err := v.fetchBase(ctx, repo, updates)
	if err != nil {
		return errFetchBase
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if ctx.Err() != nil {
		return errVerifyTimeout
	}
	worker, err := v.OpenWorker(ctx, v.replaceWorker)
	if err != nil {
		return errWorkerUnavailable
	}
	defer worker.Close()
	v.replaceWorker = false
	if ctx.Err() != nil {
		return errVerifyTimeout
	}
	deadline, _ := ctx.Deadline()
	if err := worker.SetDeadline(deadline); err != nil {
		return v.workerFailed(err)
	}
	if err := sendVerification(worker, verification{Head: head, Updates: updates, AllowWorkflows: workflows}, cache, pack); err != nil {
		return v.workerFailed(err)
	}
	answer, err := readFrame(worker, 1024)
	if err != nil {
		return v.workerFailed(err)
	}
	switch string(answer) {
	case "ok":
		return nil
	case "refuse":
		return errGitVerification
	}
	if refusal, ok := workerRefusals[string(answer)]; ok {
		return refusal
	}
	v.replaceWorker = true
	return errWorkerProtocol
}

func (v *PackVerifier) workerFailed(err error) error {
	v.replaceWorker = true
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return errVerifyTimeout
	}
	if errors.Is(err, errGitVerification) {
		return errWorkerProtocol
	}
	return errWorkerChannel
}

func (v *PackVerifier) fetchBase(ctx context.Context, repo string, updates []RefUpdate) ([]byte, string, error) {
	base := "https://" + GitHost + "/" + repo + ".git"
	advertisement, err := v.gitRequest(ctx, http.MethodGet, base+"/info/refs?service=git-upload-pack", nil, apiBodyLimit)
	if err != nil {
		return nil, "", err
	}
	refs, err := advertisedRefs(advertisement)
	if err != nil {
		return nil, "", err
	}
	head := refs["HEAD"]
	var wants []string
	if head != "" {
		wants = append(wants, head)
	}
	for _, update := range updates {
		if update.Old != zeroOID && refs[update.Ref] != update.Old {
			return nil, "", errAncestry
		}
	}
	// send-pack can omit objects reachable from any advertised branch or tag,
	// including the parent of a new branch based on a non-default branch.
	for _, ref := range slices.Sorted(maps.Keys(refs)) {
		if !strings.HasPrefix(ref, "refs/heads/") && !strings.HasPrefix(ref, "refs/tags/") {
			continue
		}
		if oid := refs[ref]; !slices.Contains(wants, oid) {
			if len(wants) == 256 {
				return nil, "", errGitVerification
			}
			wants = append(wants, oid)
		}
	}
	if len(wants) == 0 {
		if len(refs) != 0 {
			return nil, "", errGitVerification
		}
		return nil, "", nil
	}
	var request strings.Builder
	for _, want := range wants {
		line := "want " + want + "\n"
		fmt.Fprintf(&request, "%04x%s", len(line)+4, line)
	}
	request.WriteString("00000009done\n")
	data, err := v.gitRequest(ctx, http.MethodPost, base+"/git-upload-pack", strings.NewReader(request.String()), pushBodyLimit+8)
	if err != nil {
		return nil, "", err
	}
	pack, ok := bytes.CutPrefix(data, []byte("0008NAK\n"))
	if !ok || !validPackHeader(pack) {
		return nil, "", errGitVerification
	}
	return pack, head, nil
}

func (v *PackVerifier) gitRequest(ctx context.Context, method, url string, body io.Reader, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("x-access-token", v.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/x-git-upload-pack-request")
	}
	resp, err := v.Transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errGitVerification
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errGitVerification
	}
	return data, nil
}

func advertisedRefs(data []byte) (map[string]string, error) {
	var ok bool
	data, ok = bytes.CutPrefix(data, []byte("001e# service=git-upload-pack\n0000"))
	if !ok {
		return nil, errGitVerification
	}
	refs := make(map[string]string)
	for {
		line, remainder, err := readPacket(data)
		if err != nil {
			return nil, err
		}
		if len(line) == 0 && len(remainder) == 0 {
			return refs, nil
		}
		oid, name, ok := strings.Cut(strings.TrimSuffix(string(line), "\n"), " ")
		if !ok || !validOID(oid) {
			return nil, errGitVerification
		}
		name, _, _ = strings.Cut(name, "\x00")
		if oid != zeroOID {
			refs[name] = oid
		}
		data = remainder
	}
}
