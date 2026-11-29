package app

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"strings"

	"github.com/EmmadUsmani/homebox/internal/githubproxy"
	"github.com/EmmadUsmani/homebox/internal/guest"
	"github.com/EmmadUsmani/homebox/internal/state"
	"github.com/EmmadUsmani/homebox/internal/vm"
	"github.com/EmmadUsmani/homebox/internal/vmnet"
)

//go:embed github_guest.sh
var githubGuestScript []byte

// ConfigureGitHub sets the host policy for the next start of a stopped Ubuntu VM.
func (s *Service) ConfigureGitHub(ctx context.Context, name string, enabled, workflows bool) error {
	return s.Store.WithLock(func() error {
		box, err := s.load(name)
		if err != nil {
			return err
		}
		if box.Profile != guest.DefaultProfile || box.ImageBuild {
			return fmt.Errorf("GitHub proxy requires an Ubuntu VM")
		}
		instance, err := s.Driver.Get(ctx, name)
		if err != nil {
			return err
		}
		if instance.Status != vm.StatusStopped || s.Isolation.Running(name) {
			return fmt.Errorf("stop %q before changing its GitHub proxy policy", name)
		}
		box.GitHub, box.GitHubWorkflows, box.GitHubConfigured = enabled, enabled && workflows, true
		return s.Store.Save(box)
	})
}

func (s *Service) configureGitHubGuest(ctx context.Context, box state.Box, endpoint vm.Endpoint) error {
	env := map[string]string{
		"HOMEBOX_GIT_IP": vmnet.GitHubGitIP, "HOMEBOX_API_IP": vmnet.GitHubAPIIP,
		"HOMEBOX_GITHUB_PLACEHOLDER": githubproxy.Placeholder,
	}
	if box.GitHub {
		cert, err := githubproxy.PublicCA(s.Store.Root)
		if err != nil {
			return err
		}
		env["HOMEBOX_GITHUB_CA"] = strings.TrimSpace(string(cert))
	}
	return s.GuestSSH.RunScript(ctx, endpoint, githubGuestScript, env, true, s.Progress, os.Stderr)
}
