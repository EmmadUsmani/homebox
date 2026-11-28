package lima

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/EmmadUsmani/homebox/internal/diskcopy"
	"github.com/EmmadUsmani/homebox/internal/vm"
)

// BuildMacCheckpoint uses Lima create, which installs and patches the disk
// without calling start. Only the three installer artifacts leave this instance.
func (d *Driver) BuildMacCheckpoint(ctx context.Context, spec vm.Spec, destination vm.MacCheckpoint) (err error) {
	if spec.GuestOS != vm.DarwinGuest || spec.MacCheckpoint != nil || spec.ImageDisk != "" {
		return errors.New("a macOS checkpoint build requires a fresh installer spec")
	}
	if _, err := d.find(ctx, spec.Name); !errors.Is(err, vm.ErrNotFound) {
		if err != nil {
			return err
		}
		return fmt.Errorf("Lima instance %q already exists", spec.Name)
	}
	dir := filepath.Join(d.options.Home, spec.Name)
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("Lima instance directory %q already exists", dir)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		err = errors.Join(err, d.Delete(cleanup, spec.Name))
	}()
	if err := d.Create(ctx, spec); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "disk.patched")); err != nil {
		return fmt.Errorf("Lima did not finish patching the installer disk: %w", err)
	}
	return copyMacCheckpoint(ctx, limaMacCheckpoint(dir), destination)
}

func limaMacCheckpoint(dir string) vm.MacCheckpoint {
	return vm.MacCheckpoint{
		Disk:             filepath.Join(dir, "disk"),
		HardwareModel:    filepath.Join(dir, "vz-hwmodel"),
		AuxiliaryStorage: filepath.Join(dir, "vz-aux"),
	}
}

func copyMacCheckpoint(ctx context.Context, source, destination vm.MacCheckpoint) error {
	for _, file := range [][2]string{
		{source.Disk, destination.Disk},
		{source.HardwareModel, destination.HardwareModel},
		{source.AuxiliaryStorage, destination.AuxiliaryStorage},
	} {
		info, err := os.Lstat(file[0])
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("invalid checkpoint file %q", file[0])
		}
		if err := diskcopy.File(ctx, file[0], file[1]); err != nil {
			return err
		}
	}
	return nil
}

func stageMacCheckpoint(ctx context.Context, source vm.MacCheckpoint, dir string) error {
	if err := copyMacCheckpoint(ctx, source, limaMacCheckpoint(dir)); err != nil {
		return err
	}
	// Lima uses this marker to skip the host-side installer patch. No VZ
	// identifier is staged, so Lima generates it when preparing the clone.
	return os.WriteFile(filepath.Join(dir, "disk.patched"), nil, 0600)
}
