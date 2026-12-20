package cli

import (
	"context"

	"github.com/spf13/cobra"
)

func agentProxyCommand(service Application, provider, label string) *cobra.Command {
	command := &cobra.Command{Use: provider, Short: "Configure a stopped VM's experimental " + label + " proxy"}
	command.AddCommand(
		namedCommand("on NAME", "Enable the proxy on the next start", func(ctx context.Context, name string) error {
			return service.ConfigureAgentProxy(ctx, name, provider, true)
		}),
		namedCommand("off NAME", "Disable the proxy on the next start", func(ctx context.Context, name string) error {
			return service.ConfigureAgentProxy(ctx, name, provider, false)
		}),
	)
	return command
}
