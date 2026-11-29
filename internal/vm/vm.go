// Package vm defines the boundary between box and a VM layer such as Lima.
//
// Everything box knows about running a VM goes through Driver. A driver turns
// a Spec into a running machine and reports how to reach it over SSH; it knows
// nothing about guest profiles, port allocation or egress policy. Those live
// in other packages and reach the driver only as plain values.
package vm

import (
	"context"
	"errors"
)

// ErrNotFound is returned when a named VM does not exist in the driver.
var ErrNotFound = errors.New("vm not found")

// DarwinGuest is the macOS guest operating system.
const DarwinGuest = "Darwin"

// WindowsGuest is the Microsoft Windows guest operating system.
const WindowsGuest = "Windows"

// Status is the coarse lifecycle state of a VM.
type Status string

const (
	// StatusRunning indicates that the VM is running.
	StatusRunning Status = "running"
	// StatusStopped indicates that the VM exists and is stopped.
	StatusStopped Status = "stopped"
	// StatusBroken indicates that the VM exists in an unknown or unusable state.
	StatusBroken Status = "broken"
)

// Image is a bootable disk image for one CPU architecture.
type Image struct {
	Arch   string // "aarch64" or "x86_64"
	URL    string
	Digest string // "sha256:..." or "sha512:..."; empty means unchecked
}

// PortForward publishes a guest TCP port on the host.
type PortForward struct {
	GuestPort int
	HostPort  int
	HostIP    string // "127.0.0.1", or "0.0.0.0" when the host publishes on the LAN
}

// SocketAttachment is a host Unix stream carrying Ethernet frames for a guest NIC.
type SocketAttachment struct {
	Path        string
	Interface   string
	MAC         string
	RouteMetric int
}

// Spec is everything a driver needs to create a VM.
type Spec struct {
	Name           string
	GuestOS        string
	BootScript     string            // privileged script supplied at boot
	BootParameters map[string]string // values published to the boot script by the driver
	Images         []Image           // the driver picks the one matching the host's arch
	CPUs           int
	MemoryGiB      int
	DiskGiB        int
	User           string        // admin user created in the guest
	SSHPort        int           // host loopback port the driver binds for the guest's sshd
	Forwards       []PortForward // published ports other than SSH
	Socket         SocketAttachment
	NestedVirt     bool

	ImageDisk     string // a local, driver-native disk to copy into the new VM
	ReadOnlyMedia string // trusted host-built virtual media
	MacCheckpoint *MacCheckpoint
	ImageFirmware []byte // EFI boot variables saved with ImageDisk

	// DNS, when set, replaces the guest's resolvers (e.g. a host-side resolver
	// reachable through the VM's network). Empty keeps the driver's default.
	DNS []string
	// HostGateway lets the guest reach the host's loopback at
	// Instance.HostAddress. Set it only when host confinement limits which
	// loopback ports the VM can reach (box allows just its proxy and DNS).
	HostGateway bool
}

// MacCheckpoint is an installed but never booted macOS disk and its VZ platform state.
type MacCheckpoint struct {
	Disk, HardwareModel, AuxiliaryStorage string
}

// Endpoint is how to reach a VM's sshd from the host.
type Endpoint struct {
	GuestOS      string
	HostKeyAlias string // optional alias used by the known-hosts file
	Host         string // usually 127.0.0.1
	Port         int
	User         string
	IdentityFile string // private key the driver authorized in the guest
	KnownHosts   string // file with the guest's host keys, if the driver keeps one
}

// Size is the configured VM allocation.
type Size struct {
	CPUs      int
	MemoryGiB int
	DiskGiB   int
}

// Instance is a VM as the driver sees it.
type Instance struct {
	Name    string
	GuestOS string
	Status  Status
	Size    Size
	// RuntimeDir is the driver's per-VM state directory on the host. The host
	// confinement needs it, because the VM's host process talks over unix
	// sockets kept there.
	RuntimeDir  string
	HostPIDFile string // file maintained by the driver host process
	SSHPIDFile  string // Optional separate SSH listener process PID file.
	HostLog     string // host-process log, when available
	Socket      SocketAttachment
	// HostAddress is the guest-side address of the host's loopback, usable
	// when the VM was created with Spec.HostGateway.
	HostAddress string
}

// StartOptions controls how the VM's host-side process is launched.
type StartOptions struct {
	NestedVirt bool
	// Wrap, when non-empty, is a command prefix the driver runs its start
	// command under, e.g. ["sandbox-exec", "-f", profile]. Host confinement
	// uses it so the VM's network process inherits the host's egress rules.
	Wrap   []string
	Socket SocketAttachment // apply before booting, including existing VMs
	DNS    []string         // bootstrap resolver addresses for the guest
}

// Driver is a VM layer: Lima today, perhaps Incus on Linux later.
type Driver interface {
	// Name identifies the driver, e.g. "lima".
	Name() string
	// Create makes a new, stopped VM. It may download the image.
	Create(ctx context.Context, spec Spec) error
	Start(ctx context.Context, name string, opts StartOptions) error
	Stop(ctx context.Context, name string) error
	// Resize replaces a stopped VM's configured size. Disk growth applies on boot.
	// On error the VM configuration remains unchanged.
	Resize(ctx context.Context, name string, size Size) error
	// Delete removes the VM and its disks. Deleting a missing VM is not an error.
	Delete(ctx context.Context, name string) error
	// Get returns ErrNotFound when the VM doesn't exist.
	Get(ctx context.Context, name string) (Instance, error)
	List(ctx context.Context) ([]Instance, error)
	// SSH reports how to reach a running VM's sshd from the host.
	SSH(ctx context.Context, name string) (Endpoint, error)
	// SetForwards replaces a stopped VM's published ports; they apply at its next start.
	SetForwards(ctx context.Context, name string, forwards []PortForward) error
}
