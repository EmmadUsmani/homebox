//go:build darwin || linux

package vmnet

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"syscall"
	"time"

	"github.com/EmmadUsmani/homebox/internal/confine"
	"golang.org/x/sys/unix"
)

const (
	gitWorkerStartupTimeout = 3 * time.Second
	gitWorkerStartInterval  = time.Second

	gitWorkerReuse   = 0
	gitWorkerReplace = 1
	gitWorkerReady   = 1
)

// RunGitSupervisor handles only fixed worker requests and descriptor transfers.
// Git input goes directly between the gateway and the confined worker.
func RunGitSupervisor(root string) error {
	control, err := gitUnixConn(os.NewFile(3, "Git supervisor channel"))
	if err != nil {
		return err
	}
	defer control.Close()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	return superviseGitWorkers(control, executable, root, logger)
}

func superviseGitWorkers(control *net.UnixConn, executable, root string, logger *slog.Logger) error {
	var worker *gitWorkerProcess
	defer func() {
		if worker != nil {
			worker.stop()
		}
	}()
	var nextStart time.Time
	for {
		var request [1]byte
		if _, err := io.ReadFull(control, request[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if request[0] != gitWorkerReuse && request[0] != gitWorkerReplace {
			return errors.New("invalid Git supervisor request")
		}
		if worker != nil && (request[0] == gitWorkerReplace || !worker.idle()) {
			worker.stop()
			worker = nil
		}
		if worker == nil {
			time.Sleep(time.Until(nextStart))
			nextStart = time.Now().Add(gitWorkerStartInterval)
			var err error
			worker, err = startGitWorker(executable, root, logger)
			if err != nil {
				logger.Warn("Git verifier startup failed", "reason", "worker_start", "error", err)
				if _, err := control.Write([]byte{0}); err != nil {
					return err
				}
				continue
			}
		}
		if _, _, err := control.WriteMsgUnix([]byte{gitWorkerReady}, unix.UnixRights(int(worker.channel.Fd())), nil); err != nil {
			return err
		}
	}
}

type gitWorkerProcess struct {
	process *os.Process
	channel *os.File
	done    chan struct{}
}

func startGitWorker(executable, root string, logger *slog.Logger) (*gitWorkerProcess, error) {
	work, err := os.MkdirTemp(root, "worker-")
	if err != nil {
		return nil, err
	}
	worker, err := launchGitWorker(executable, work, logger)
	if err != nil {
		os.RemoveAll(work)
	}
	return worker, err
}

func launchGitWorker(executable, work string, logger *slog.Logger) (*gitWorkerProcess, error) {
	command, err := confine.GitWorkerCommand(executable, work)
	if err != nil {
		return nil, err
	}
	gateway, channel, err := gitSocketPair()
	if err != nil {
		return nil, err
	}
	command.ExtraFiles = []*os.File{channel}
	command.Stderr = nil
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = command.Start()
	channel.Close()
	if err != nil {
		gateway.Close()
		return nil, err
	}
	worker := &gitWorkerProcess{process: command.Process, channel: gateway, done: make(chan struct{})}
	go func() {
		err := command.Wait()
		status := "exit status 0"
		if err != nil {
			status = err.Error()
		}
		logger.Info("Git verifier exited", "reason", "worker_exit", "status", status)
		if err := os.RemoveAll(work); err != nil {
			logger.Warn("Git verifier cleanup failed", "reason", "worker_cleanup")
		}
		close(worker.done)
	}()

	conn, err := net.FileConn(gateway)
	if err == nil {
		defer conn.Close()
		err = conn.SetReadDeadline(time.Now().Add(gitWorkerStartupTimeout))
	}
	var ready [1]byte
	if err == nil {
		_, err = io.ReadFull(conn, ready[:])
	}
	if err != nil || ready[0] != gitWorkerReady {
		worker.stop()
		return nil, errors.New("Git verifier failed confinement or startup")
	}
	return worker, nil
}

func (worker *gitWorkerProcess) idle() bool {
	// A serialized worker has no data to send between jobs. Readability
	// here means EOF or an unexpected reply left in the stream.
	fds := []unix.PollFd{{Fd: int32(worker.channel.Fd()), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, 0)
	return err == nil && n == 0
}

func (worker *gitWorkerProcess) stop() {
	worker.channel.Close()
	_ = worker.process.Kill()
	<-worker.done
}

func requestGitWorker(ctx context.Context, control *net.UnixConn, replace bool) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	request := byte(gitWorkerReuse)
	if replace {
		request = gitWorkerReplace
	}
	// Finish the control exchange even if the push times out so the
	// next push can't receive this request's descriptor.
	if err := control.SetDeadline(time.Now().Add(2*gitWorkerStartupTimeout + gitWorkerStartInterval)); err != nil {
		return nil, err
	}
	if _, err := control.Write([]byte{request}); err != nil {
		control.Close()
		return nil, err
	}
	var response [1]byte
	rights := make([]byte, unix.CmsgSpace(4))
	n, oobn, flags, _, err := control.ReadMsgUnix(response[:], rights)
	if err != nil {
		control.Close()
		return nil, err
	}
	if n == 1 && response[0] == 0 && oobn == 0 {
		return nil, errors.New("Git verifier startup failed")
	}

	messages, err := unix.ParseSocketControlMessage(rights[:oobn])
	var fds []int
	for _, message := range messages {
		received, err := unix.ParseUnixRights(&message)
		if err == nil {
			fds = append(fds, received...)
		}
	}
	if err != nil || flags&unix.MSG_CTRUNC != 0 || n != 1 || response[0] != gitWorkerReady || len(fds) != 1 {
		for _, fd := range fds {
			unix.Close(fd)
		}
		control.Close()
		return nil, errors.New("invalid Git verifier descriptor")
	}
	worker := os.NewFile(uintptr(fds[0]), "Git worker channel")
	defer worker.Close()
	return net.FileConn(worker)
}

func gitSocketPair() (*os.File, *os.File, error) {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return nil, nil, err
	}
	for _, fd := range fds {
		unix.CloseOnExec(fd)
	}
	return os.NewFile(uintptr(fds[0]), "Git gateway channel"), os.NewFile(uintptr(fds[1]), "Git child channel"), nil
}

func gitUnixConn(file *os.File) (*net.UnixConn, error) {
	defer file.Close()
	conn, err := net.FileConn(file)
	if err != nil {
		return nil, err
	}
	return conn.(*net.UnixConn), nil
}
