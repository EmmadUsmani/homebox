package cli

import (
	"context"

	"github.com/spf13/cobra"
)

func githubCommand(service Application) *cobra.Command {
	root := &cobra.Command{Use: "github", Short: "Configure a stopped VM's GitHub proxy"}
	var workflows bool
	on := namedCommand("on NAME", "Enable the GitHub proxy on the next start", func(ctx context.Context, name string) error {
		return service.ConfigureGitHub(ctx, name, true, workflows)
	})
	on.Flags().BoolVar(&workflows, "allow-workflows", false, "Allow workflow changes and dispatches")
	root.AddCommand(on, namedCommand("off NAME", "Disable the GitHub proxy on the next start", func(ctx context.Context, name string) error {
		return service.ConfigureGitHub(ctx, name, false, false)
	}))
	return root
}
