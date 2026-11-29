package cli

import (
	"context"
	"errors"

	"github.com/spf13/cobra"
)

func githubCommand(service Application) *cobra.Command {
	root := &cobra.Command{Use: "github", Short: "Configure a stopped VM's GitHub proxy"}
	configure := func(ctx context.Context, name string, enabled, workflows bool) error {
		manager, ok := service.(interface {
			ConfigureGitHub(context.Context, string, bool, bool) error
		})
		if !ok {
			return errors.New("GitHub proxy is unavailable")
		}
		return manager.ConfigureGitHub(ctx, name, enabled, workflows)
	}
	var workflows bool
	on := namedCommand("on NAME", "Enable the GitHub proxy on the next start", func(ctx context.Context, name string) error {
		return configure(ctx, name, true, workflows)
	})
	on.Flags().BoolVar(&workflows, "allow-workflows", false, "Allow workflow changes and dispatches")
	root.AddCommand(on, namedCommand("off NAME", "Disable the GitHub proxy on the next start", func(ctx context.Context, name string) error {
		return configure(ctx, name, false, false)
	}))
	return root
}
