//go:build darwin || linux

package main

import "testing"

func TestRemoteDesktopProfile(t *testing.T) {
	for _, entry := range []struct {
		banner, want string
	}{
		{"SSH-2.0-OpenSSH_for_Windows_10.4", "windows"},
		{"SSH-2.0-OpenSSH_for_Windows_9.5 Win32-OpenSSH", "windows"},
		{"SSH-2.0-OpenSSH_10.2p1 Ubuntu-3", "ubuntu"},
		{"SSH-2.0-OpenSSH_10.2p1 OpenSSH_for_Windows_10.4", "ubuntu"},
	} {
		if got := remoteDesktopProfile([]byte(entry.banner)); got != entry.want {
			t.Errorf("profile for %q is %q, want %q", entry.banner, got, entry.want)
		}
	}
}
