// Command box creates and manages homebox development VMs.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/EmmadUsmani/homebox/internal/cli"
	"github.com/EmmadUsmani/homebox/internal/confine"
	"github.com/EmmadUsmani/homebox/internal/isolation"
	"github.com/EmmadUsmani/homebox/internal/vmnet"
	"github.com/EmmadUsmani/homebox/internal/wiring"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if handled, err := confine.DispatchGitWorker(os.Args); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, "Git verifier confinement:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == vmnet.GitSupervisorCommand {
		if err := vmnet.RunGitSupervisor(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "Git verifier supervisor:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "_git-worker" {
		if err := vmnet.RunGitWorker(os.Args[2], os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, "Git verifier:", err)
			os.Exit(1)
		}
		return
	}
	if handled, err := confine.Dispatch(os.Args); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, "box confinement:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == vmnet.CodexBrokerCommand {
		if err := vmnet.RunCodexBroker(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "Codex credential broker:", err)
			os.Exit(1)
		}
		return
	}
	// The per-VM network daemon is box re-executing itself; it needs none of
	// the service wiring below.
	if len(os.Args) > 1 && os.Args[1] == isolation.DaemonCommand {
		os.Exit(runDaemon(os.Args[2:]))
	}
	service, err := wiring.NewService(os.Executable)
	if err != nil {
		fmt.Fprintln(os.Stderr, "box:", err)
		os.Exit(1)
	}
	os.Exit(cli.Execute(service, version))
}

func runDaemon(args []string) int {
	config, err := vmnet.ParseArgs(args)
	if err == nil {
		err = vmnet.Run(context.Background(), config)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "box "+isolation.DaemonCommand+":", err)
		return 1
	}
	return 0
}
