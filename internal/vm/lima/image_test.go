package lima

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrepareImageSSHKey(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("saved VZ images require macOS")
	}
	home := t.TempDir()
	driver := New(Options{Home: home})
	if err := driver.prepareImageSSHKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(home, "_config", "user")
	before, err := os.Stat(key)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode().Perm() != 0600 {
		t.Fatalf("private key permissions = %o", before.Mode().Perm())
	}
	if _, err := os.Stat(key + ".pub"); err != nil {
		t.Fatal(err)
	}
	if err := driver.prepareImageSSHKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(key)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("existing private key replaced: %v", err)
	}
}

func TestStageMacCheckpointMakesIndependentBootFiles(t *testing.T) {
	source := limaMacCheckpoint(t.TempDir())
	for _, path := range []string{source.Disk, source.HardwareModel, source.AuxiliaryStorage} {
		if err := os.WriteFile(path, []byte("installer fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if err := stageMacCheckpoint(t.Context(), source, dir); err != nil {
		t.Fatal(err)
	}
	clone := limaMacCheckpoint(dir)
	for _, files := range [][2]string{
		{source.Disk, clone.Disk},
		{source.HardwareModel, clone.HardwareModel},
		{source.AuxiliaryStorage, clone.AuxiliaryStorage},
	} {
		if err := os.WriteFile(files[1], []byte("clone writes"), 0600); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(files[0])
		if err != nil || string(data) != "installer fixture" {
			t.Fatalf("clone changed source file: %q, %v", data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "disk.patched")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vz-identifier")); !os.IsNotExist(err) {
		t.Fatalf("clone must receive its identifier at start: %v", err)
	}
}
