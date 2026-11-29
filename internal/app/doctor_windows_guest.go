package app

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/EmmadUsmani/homebox/internal/sshx"
	"github.com/EmmadUsmani/homebox/internal/state"
	"github.com/EmmadUsmani/homebox/internal/vm"
)

func windowsDoctor(ctx context.Context, box state.Box, endpoint vm.Endpoint, script []byte,
	env map[string]string, stdout, stderr io.Writer) error {
	endpoint.Port = box.SSHPort
	return runWindowsScript(ctx, endpoint, box.SSHHostKeys, script, env, stdout, stderr)
}

func runWindowsScript(ctx context.Context, endpoint vm.Endpoint, pins []string, script []byte,
	env map[string]string, stdout, stderr io.Writer) error {
	client, err := sshx.DialPinned(ctx, endpoint, pins)
	if err != nil {
		return err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stop()
	var source strings.Builder
	source.WriteString("$ProgressPreference = 'SilentlyContinue'\n")
	for _, name := range slices.Sorted(maps.Keys(env)) {
		fmt.Fprintf(&source, "$env:%s = '%s'\n", name, strings.ReplaceAll(env[name], "'", "''"))
	}
	source.Write(script)
	session.Stdout, session.Stderr = stdout, stderr
	return session.Run(sshx.PowerShellCommand(source.String()))
}
