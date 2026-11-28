package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/EmmadUsmani/homebox/internal/guest"
	"github.com/EmmadUsmani/homebox/internal/state"
	"github.com/EmmadUsmani/homebox/internal/vm"
)

const macCheckpointDiskGiB = 40

type macCheckpointBuilder interface {
	BuildMacCheckpoint(context.Context, vm.Spec, vm.MacCheckpoint) error
}

func (s *Service) macCheckpointDigest(profile guest.Profile) (string, error) {
	digest, err := s.baseDigest(profile)
	if err != nil {
		return "", err
	}
	boot, err := s.Profiles.ReadScript(profile.BootScript)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "mac-checkpoint-v1\n%s\n%s", digest, boot))), nil
}

func (s *Service) macProfileBase(options NewOptions, profile guest.Profile) (string, error) {
	name := "base-" + profile.Name
	image, disk, err := s.Store.LoadImage(name)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	digest, err := s.macCheckpointDigest(profile)
	if err != nil {
		return "", err
	}
	if !image.MacCheckpoint || image.Profile != profile.Name || image.BaseDigest != digest ||
		options.DiskGiB < image.DiskGiB || s.checkImageCompatibility(image) != nil {
		return "", nil
	}
	files := state.CheckpointFiles(disk)
	for _, path := range []string{files.Disk, files.HardwareModel, files.AuxiliaryStorage} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 || path == disk && info.Size() != image.DiskBytes {
			return "", nil
		}
	}
	s.progress("Using macOS installer checkpoint %s", name)
	return name, nil
}

func (s *Service) rebuildMacCheckpoint(ctx context.Context, options NewOptions, profile guest.Profile) error {
	driver, ok := s.Driver.(macCheckpointBuilder)
	if !ok || runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" || s.imageBackend() != "vz" {
		return errors.New("macOS checkpoints require Lima VZ on an Apple silicon Mac")
	}
	user, err := defaultUser()
	if err != nil {
		return err
	}
	digest, err := s.macCheckpointDigest(profile)
	if err != nil {
		return err
	}
	options.Name = "b" + strings.ToLower(rand.Text()[:5])
	options.DiskGiB = macCheckpointDiskGiB
	if err := s.validateSocketPaths(options.Name); err != nil {
		return err
	}
	box := state.Box{
		Name: "i" + strings.ToLower(rand.Text()[:5]), Profile: profile.Name, User: user,
		Driver: s.Driver.Name(), CPUs: options.CPUs, MemoryGiB: options.MemoryGiB, DiskGiB: options.DiskGiB,
	}
	spec, err := s.provisionSpec(box, profile)
	if err != nil {
		return err
	}
	spec.SSHPort = 0 // Lima allocates a port; the installer never listens for SSH.
	return s.Store.WithLock(func() error {
		name := "base-" + profile.Name
		s.progress("Building macOS installer checkpoint %s", name)
		err := s.Store.SaveMacCheckpoint(ctx, box, name, options.Version, digest, func(files vm.MacCheckpoint) error {
			if err := driver.BuildMacCheckpoint(ctx, spec, files); err != nil {
				return err
			}
			options.checkpoint = &files
			return s.validateMacCheckpoint(ctx, options, profile, user)
		})
		if err != nil {
			return err
		}
		s.progress("Saved macOS installer checkpoint %s", name)
		return nil
	})
}

func (s *Service) validateMacCheckpoint(ctx context.Context, options NewOptions, profile guest.Profile, user string) (err error) {
	provisionErr := s.newBox(ctx, options, profile, user, true)
	var started *ProvisionError
	if provisionErr == nil || errors.As(provisionErr, &started) {
		defer func() {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			removeErr := s.remove(cleanup, options.Name)
			if removeErr == nil {
				removeErr = os.RemoveAll(s.Store.BoxDir(options.Name))
			}
			err = errors.Join(err, removeErr)
		}()
	}
	if provisionErr != nil {
		return provisionErr
	}
	box, err := s.Store.Load(options.Name)
	if err != nil {
		return err
	}
	return s.doctorBox(ctx, box)
}
