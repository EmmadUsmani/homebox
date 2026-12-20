//go:build darwin || linux

package vmnet

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/EmmadUsmani/homebox/internal/agentproxy"
	"github.com/EmmadUsmani/homebox/internal/confine"
	"golang.org/x/sys/unix"
)

func startCodexBroker(config Config, executable string, launch *AgentLaunch, stderr io.Writer) (*os.File, error) {
	dir := filepath.Join(filepath.Dir(filepath.Dir(config.Socket)), "codex-auth")
	runtimeDir := filepath.Join(dir, "run")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return nil, err
	}
	wrap, err := confine.Prepare(confine.Rules{
		Daemon: true, RuntimeDir: runtimeDir, Executable: executable,
		CodexCredentials: launch.CodexDir, HostPIDFile: config.HostPIDFile,
	}, dir)
	if err != nil {
		return nil, err
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	for _, fd := range fds {
		unix.CloseOnExec(fd)
	}
	gateway := os.NewFile(uintptr(fds[0]), "Codex gateway channel")
	channel := os.NewFile(uintptr(fds[1]), "Codex broker channel")
	defer channel.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		gateway.Close()
		return nil, err
	}
	defer reader.Close()
	command := exec.Command(wrap[0], append(wrap[1:], executable, CodexBrokerCommand, launch.CodexDir)...)
	command.Dir = "/"
	command.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	command.ExtraFiles = []*os.File{channel, reader}
	command.Stderr = stderr
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		gateway.Close()
		writer.Close()
		return nil, err
	}
	go func() { _ = command.Wait() }()
	go func() {
		defer writer.Close()
		_, _ = writer.Write(launch.Roots)
	}()
	return gateway, nil
}

type codexBroker struct {
	conn net.Conn
	mu   sync.Mutex
}

func openCodexBroker(fd uintptr) (*codexBroker, error) {
	file := os.NewFile(fd, "Codex broker connection")
	defer file.Close()
	conn, err := net.FileConn(file)
	if err != nil {
		return nil, errors.New("Codex credential broker unavailable")
	}
	return &codexBroker{conn: conn}, nil
}

func (broker *codexBroker) Identity() (agentproxy.Identity, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return broker.request(ctx, agentproxy.Identity{})
}

func (broker *codexBroker) Refresh(ctx context.Context, rejected agentproxy.Identity) (agentproxy.Identity, error) {
	return broker.request(ctx, rejected)
}

func (broker *codexBroker) request(ctx context.Context, rejected agentproxy.Identity) (agentproxy.Identity, error) {
	broker.mu.Lock()
	defer broker.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return agentproxy.Identity{}, err
	}
	deadline := time.Now().Add(48 * time.Second)
	if sooner, ok := ctx.Deadline(); ok && sooner.Before(deadline) {
		deadline = sooner
	}
	_ = broker.conn.SetDeadline(deadline)
	if err := json.NewEncoder(broker.conn).Encode(rejected); err != nil {
		broker.conn.Close()
		return agentproxy.Identity{}, errors.New("Codex credential broker unavailable")
	}
	var result agentproxy.Identity
	if err := json.NewDecoder(io.LimitReader(broker.conn, 128<<10)).Decode(&result); err != nil {
		broker.conn.Close()
		return agentproxy.Identity{}, errors.New("Codex credential broker unavailable")
	}
	if result.Access == "" {
		return agentproxy.Identity{}, errors.New("Codex host ChatGPT sign-in unavailable")
	}
	return result, nil
}

func RunCodexBroker(dir string) error {
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}); err != nil {
		return errors.New("restrict Codex broker core dumps")
	}
	caFile := os.NewFile(4, "Codex broker CA bundle")
	defer caFile.Close()
	pem, err := io.ReadAll(io.LimitReader(caFile, 2<<20))
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		return errors.New("invalid Codex broker CA bundle")
	}
	channel := os.NewFile(3, "Codex broker channel")
	defer channel.Close()
	transport := agentTransport(hostEgress(), roots, agentproxy.CodexAuthHost)
	defer transport.CloseIdleConnections()
	store := agentproxy.CodexStore{Dir: dir, Transport: transport}
	for {
		var rejected agentproxy.Identity
		err := json.NewDecoder(io.LimitReader(channel, 128<<10)).Decode(&rejected)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errors.New("invalid Codex broker request")
		}
		identity, err := store.Identity()
		if err == nil && rejected.Access != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			identity, err = store.Refresh(ctx, rejected)
			cancel()
		}
		if err != nil {
			identity = agentproxy.Identity{}
		}
		if json.NewEncoder(channel).Encode(identity) != nil {
			return nil
		}
	}
}
