package app

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/EmmadUsmani/homebox/internal/agentproxy"
	"github.com/EmmadUsmani/homebox/internal/guest"
	"github.com/EmmadUsmani/homebox/internal/state"
	"github.com/EmmadUsmani/homebox/internal/vm"
	"github.com/EmmadUsmani/homebox/internal/vmnet"
)

//go:embed agent_guest.sh
var agentGuestScript []byte

func (s *Service) ConfigureAgentProxy(ctx context.Context, name, provider string, enabled bool) error {
	return s.Store.WithLock(func() error {
		box, err := s.load(name)
		if err != nil {
			return err
		}
		if box.Profile != guest.DefaultProfile || box.ImageBuild {
			return fmt.Errorf("agent proxies require an Ubuntu VM")
		}
		instance, err := s.Driver.Get(ctx, name)
		if err != nil {
			return err
		}
		if instance.Status != vm.StatusStopped || s.Isolation.Running(name) {
			return fmt.Errorf("stop %q before changing its agent proxy policy", name)
		}
		switch provider {
		case "claude":
			box.ClaudeProxy = enabled
		case "codex":
			box.CodexProxy = enabled
		default:
			return fmt.Errorf("unknown agent proxy")
		}
		box.AgentProxyConfigured = true
		return s.Store.Save(box)
	})
}

func (s *Service) configureAgentGuest(ctx context.Context, box state.Box, endpoint vm.Endpoint) error {
	env := map[string]string{
		"HB_CLAUDE": strconv.FormatBool(box.ClaudeProxy), "HB_CODEX": strconv.FormatBool(box.CodexProxy),
		"HB_CLAUDE_IP": vmnet.ClaudeProxyIP, "HB_CODEX_IP": vmnet.CodexProxyIP,
		"HB_CLAUDE_HOST": agentproxy.ClaudeHost, "HB_CODEX_HOST": agentproxy.CodexHost,
		"HB_AGENT_PLACEHOLDER": agentproxy.Placeholder,
	}
	if box.ClaudeProxy || box.CodexProxy {
		cert, err := agentproxy.Authority.PublicCA(s.Store.Root)
		if err != nil {
			return err
		}
		env["HB_AGENT_CA"] = strings.TrimSpace(string(cert))
	}
	return s.GuestSSH.RunScript(ctx, endpoint, agentGuestScript, env, true, s.Progress, os.Stderr)
}
