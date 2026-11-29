package app

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/EmmadUsmani/homebox/internal/vm"
)

type runtimeUpload struct {
	testSSH
	format string
	data   []byte
}

func (u *runtimeUpload) Upload(_ context.Context, _ vm.Endpoint, argv []string, input io.Reader, _, _ io.Writer) error {
	u.format = argv[len(argv)-1]
	var err error
	u.data, err = io.ReadAll(input)
	return err
}

func TestCachedIOSRuntimeFormats(t *testing.T) {
	cache := t.TempDir()
	ssh := &runtimeUpload{}
	s := Service{Profiles: testProfiles{}, GuestSSH: ssh}
	ep := vm.Endpoint{KnownHosts: "pins"}
	log := &provisionLog{}
	prepare := func() {
		t.Helper()
		if err := s.prepareIOSRuntime(t.Context(), cache, ep, nil, log); err != nil {
			t.Fatal(err)
		}
	}
	prepare()
	if len(ssh.calls) != 1 || ssh.calls[0] != "exec xcodebuild -downloadPlatform iOS" {
		t.Fatalf("empty cache setup = %q", ssh.calls)
	}

	if err := os.WriteFile(filepath.Join(cache, "iOS.dmg"), []byte("dmg fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	prepare()
	if ssh.format != "dmg" || string(ssh.data) != "dmg fixture" {
		t.Fatalf("DMG upload = %q, %q", ssh.format, ssh.data)
	}

	bundle := filepath.Join(cache, "iOS.exportedBundle")
	if err := os.Mkdir(bundle, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "payload"), []byte("bundle fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	prepare()
	if ssh.format != "bundle" {
		t.Fatalf("bundle upload format = %q", ssh.format)
	}
	archive := tar.NewReader(bytes.NewReader(ssh.data))
	for {
		entry, err := archive.Next()
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name == "./payload" {
			payload, err := io.ReadAll(archive)
			if err != nil || string(payload) != "bundle fixture" {
				t.Fatalf("exported runtime payload = %q, %v", payload, err)
			}
			break
		}
	}
}
