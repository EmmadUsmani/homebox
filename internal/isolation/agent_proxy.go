package isolation

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/EmmadUsmani/homebox/internal/agentproxy"
	"github.com/EmmadUsmani/homebox/internal/state"
	"github.com/EmmadUsmani/homebox/internal/vmnet"
)

func (h *Host) agentLaunch(home string, box state.Box) (*vmnet.AgentLaunch, error) {
	if box.ImageBuild || !box.ClaudeProxy && !box.CodexProxy {
		return nil, nil
	}
	dir := filepath.Join(home, ".homebox", "agent-credentials")
	if !privateDirectory(dir) {
		return nil, errors.New("agent-credentials must be an owner-only host directory")
	}
	launch := &vmnet.AgentLaunch{}
	if box.ClaudeProxy {
		token, err := readClaudeToken(filepath.Join(dir, "claude-oauth-token"))
		if err != nil {
			return nil, err
		}
		launch.ClaudeToken = token
	}
	if box.CodexProxy {
		launch.Codex = true
		launch.CodexDir = filepath.Join(dir, "codex")
		if !privateDirectory(launch.CodexDir) {
			return nil, errors.New("Codex proxy requires an owner-only host sign-in directory")
		}
	}
	cert, key, err := agentproxy.Authority.Issue(h.Store.Root)
	if err != nil {
		return nil, err
	}
	rootPath := "/etc/ssl/cert.pem"
	if runtime.GOOS == "linux" {
		rootPath = "/etc/ssl/certs/ca-certificates.crt"
	}
	launch.Roots, err = os.ReadFile(rootPath)
	launch.Cert, launch.Key = cert, key
	return launch, err
}

func privateDirectory(path string) bool {
	info, err := os.Lstat(path)
	resolved, pathErr := filepath.EvalSymlinks(path)
	return err == nil && pathErr == nil && resolved == path && info.IsDir() && info.Mode().Perm() == 0700
}

func readClaudeToken(path string) (string, error) {
	errToken := errors.New("Claude proxy requires a dedicated owner-only setup token")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return "", errToken
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errToken
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		return "", errToken
	}
	raw, err := io.ReadAll(io.LimitReader(file, 8193))
	token := strings.TrimSpace(string(raw))
	if err != nil || len(raw) > 8192 {
		return "", errToken
	}
	if _, err := agentproxy.ClaudeToken(token).Identity(); err != nil {
		return "", errToken
	}
	return token, nil
}
