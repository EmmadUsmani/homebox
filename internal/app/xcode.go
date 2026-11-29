package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/EmmadUsmani/homebox/internal/guest"
	"github.com/EmmadUsmani/homebox/internal/vm"
)

const xcodeDeveloperDir = "/Volumes/HomeboxXcode/Xcode.app/Contents/Developer"

var xcodeVersionPattern = regexp.MustCompile(`^[0-9]{1,3}\.[0-9]{1,3}(\.[0-9]{1,3})?$`)

func (s *Service) xcodeCache(version string) (string, error) {
	if !xcodeVersionPattern.MatchString(version) {
		return "", fmt.Errorf("invalid Xcode version %q; use a release version such as 16.2", version)
	}
	return filepath.Join(s.Store.Root, "cache", "xcode", version), nil
}

func (s *Service) xcodeMedia(version string) (string, error) {
	cache, err := s.xcodeCache(version)
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "media.cdr"), nil
}

func (s *Service) prepareXcode(ctx context.Context, options NewOptions, profile guest.Profile) error {
	if options.XcodeVersion == "" {
		if options.XcodeSource != "" {
			return errors.New("--xcode-source requires --xcode VERSION")
		}
		return nil
	}
	if profile.OS != vm.DarwinGuest {
		return errors.New("--xcode requires --profile macos")
	}
	cache, err := s.xcodeCache(options.XcodeVersion)
	if err != nil {
		return err
	}
	media := filepath.Join(cache, "media.cdr")
	// A supplied source is an explicit request to rebuild the cached media.
	if options.XcodeSource == "" {
		if info, err := os.Lstat(media); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return nil
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	source := options.XcodeSource
	if source == "" {
		source = filepath.Join(cache, "Xcode.xip")
		if _, err := os.Stat(source); err != nil {
			return fmt.Errorf("place the signed Xcode %s archive at %s: %w", options.XcodeVersion, source, err)
		}
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(cache, ".build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	payload := filepath.Join(work, "payload")
	if err := os.Mkdir(payload, 0700); err != nil {
		return err
	}
	bundle := filepath.Join(payload, "Xcode.app")
	s.progress("Preparing Xcode %s read-only media", options.XcodeVersion)
	switch strings.ToLower(filepath.Ext(source)) {
	case ".xip":
		expanded := filepath.Join(work, "expanded")
		if err := os.Mkdir(expanded, 0700); err != nil {
			return err
		}
		if _, err := hostXcodeCommand(ctx, expanded, "/usr/bin/xip", "--expand", source); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(expanded, "Xcode.app"), bundle); err != nil {
			return err
		}
	case ".app":
		s.progress("Using an installed Xcode application as the source")
		if _, err := hostXcodeCommand(ctx, work, "/usr/bin/ditto", "--norsrc", "--noextattr", "--noacl", source, bundle); err != nil {
			return err
		}
	default:
		return errors.New("--xcode-source must be a signed .xip or an installed .app")
	}
	if _, err := hostXcodeCommand(ctx, work, "/usr/bin/codesign", "--verify", "--deep", "--strict",
		"-R=anchor apple and identifier \"com.apple.dt.Xcode\"", bundle); err != nil {
		return fmt.Errorf("verify Apple-signed Xcode: %w", err)
	}
	version, err := hostXcodeCommand(ctx, work, "/usr/libexec/PlistBuddy", "-c",
		"Print :CFBundleShortVersionString", filepath.Join(bundle, "Contents", "Info.plist"))
	if err != nil {
		return err
	}
	if version != options.XcodeVersion {
		return fmt.Errorf("Xcode source version is %q, expected %q", version, options.XcodeVersion)
	}
	output := filepath.Join(work, "media")
	if _, err := hostXcodeCommand(ctx, work, "/usr/bin/hdiutil", "create", "-srcfolder", payload,
		"-fs", "APFS", "-layout", "GPTSPUD", "-format", "UDTO", "-volname", "HomeboxXcode", output); err != nil {
		return err
	}
	if err := os.Chmod(output+".cdr", 0400); err != nil {
		return err
	}
	return os.Rename(output+".cdr", media)
}

func hostXcodeCommand(ctx context.Context, dir, binary string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, binary, args...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	result := strings.TrimSpace(string(output))
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", filepath.Base(binary), err, result)
	}
	return result, nil
}

type guestUploader interface {
	Upload(context.Context, vm.Endpoint, []string, io.Reader, io.Writer, io.Writer) error
}

func (s *Service) installXcode(ctx context.Context, version string, endpoint vm.Endpoint, log *provisionLog) error {
	if endpoint.KnownHosts == "" {
		return errors.New("Xcode setup requires pinned SSH host keys")
	}
	cache, err := s.xcodeCache(version)
	if err != nil {
		return err
	}
	script, err := s.Profiles.ReadScript("macos/xcode-setup.sh")
	if err != nil {
		return err
	}
	env := map[string]string{"DEVELOPER_DIR": xcodeDeveloperDir}
	s.progress("Running first-launch setup for Xcode %s", version)
	if err := log.runScript(ctx, s.GuestSSH, endpoint, script, env, false); err != nil {
		return err
	}
	check, err := s.Profiles.ReadScript("macos/xcode-runtime-ready.sh")
	if err != nil {
		return err
	}
	if s.GuestSSH.RunScript(ctx, endpoint, check, env, false, io.Discard, io.Discard) == nil {
		return nil
	}
	if err := s.prepareIOSRuntime(ctx, cache, endpoint, env, log); err != nil {
		return err
	}
	return log.runScript(ctx, s.GuestSSH, endpoint, check, env, false)
}

func (s *Service) prepareIOSRuntime(ctx context.Context, cache string, endpoint vm.Endpoint, env map[string]string, log *provisionLog) error {
	bundle := filepath.Join(cache, "iOS.exportedBundle")
	if info, err := os.Stat(bundle); err == nil {
		if !info.IsDir() {
			return errors.New("cached iOS.exportedBundle must be a directory")
		}
		tar := exec.CommandContext(ctx, "/usr/bin/tar", "-cf", "-", "-C", bundle, ".")
		input, err := tar.StdoutPipe()
		if err != nil {
			return err
		}
		if err := tar.Start(); err != nil {
			return err
		}
		uploadErr := s.uploadIOSRuntime(ctx, endpoint, log, "bundle", input)
		_ = input.Close()
		return errors.Join(uploadErr, tar.Wait())
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	path := filepath.Join(cache, "iOS.dmg")
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		s.progress("Downloading the iOS Simulator runtime in the guest")
		return log.runScript(ctx, s.GuestSSH, endpoint, []byte("exec xcodebuild -downloadPlatform iOS"), env, false)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("cached Simulator runtime must be a nonempty disk image")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return s.uploadIOSRuntime(ctx, endpoint, log, "dmg", file)
}

func (s *Service) uploadIOSRuntime(ctx context.Context, endpoint vm.Endpoint, log *provisionLog, format string, input io.Reader) error {
	uploader, ok := s.GuestSSH.(guestUploader)
	if !ok {
		return errors.New("guest SSH client does not support runtime uploads")
	}
	s.progress("Sending the cached iOS Simulator runtime over pinned SSH")
	runtimeSetup, err := s.Profiles.ReadScript("macos/xcode-runtime.sh")
	if err != nil {
		return err
	}
	stdout, stderr := &logFramer{emit: log.line}, &logFramer{emit: log.line}
	err = uploader.Upload(ctx, endpoint, []string{"env", "DEVELOPER_DIR=" + xcodeDeveloperDir,
		"sh", "-c", string(runtimeSetup), "homebox-runtime", format}, input, stdout, stderr)
	for _, stream := range []*logFramer{stdout, stderr} {
		if len(stream.pending) > 0 {
			err = errors.Join(err, stream.finish())
		}
	}
	return err
}
