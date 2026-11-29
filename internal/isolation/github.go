package isolation

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/EmmadUsmani/homebox/internal/githubproxy"
	"github.com/EmmadUsmani/homebox/internal/state"
	"github.com/EmmadUsmani/homebox/internal/vmnet"
)

func (h *Host) githubLaunch(ctx context.Context, box state.Box) (*vmnet.GitHubLaunch, error) {
	output, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", githubproxy.GitHost).Output()
	token := strings.TrimSpace(string(output))
	if err != nil || token == "" || strings.ContainsAny(token, " \r\n\t") {
		return nil, fmt.Errorf("GitHub proxy requires a host gh login for github.com")
	}
	cert, key, err := githubproxy.Issue(h.Store.Root)
	if err != nil {
		return nil, err
	}
	rootPath := "/etc/ssl/cert.pem"
	if runtime.GOOS == "linux" {
		rootPath = "/etc/ssl/certs/ca-certificates.crt"
	}
	roots, err := os.ReadFile(rootPath)
	if err != nil {
		return nil, err
	}
	return &vmnet.GitHubLaunch{Cert: cert, Key: key, Roots: roots, Token: token,
		AllowWorkflows: box.GitHubWorkflows}, nil
}
