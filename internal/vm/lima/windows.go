package lima

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	guestfs "github.com/EmmadUsmani/homebox/guest"
	"github.com/EmmadUsmani/homebox/internal/confine"
	"github.com/EmmadUsmani/homebox/internal/vmnet"
	"golang.org/x/crypto/ssh"
)

// These extents belong to the SHA-256-pinned Server evaluation media in the
// Windows profile. The optical overlay leaves the original ISO intact.
const (
	serverEFIBootOffset  = 1122304
	serverNoPromptOffset = 8114972672
	serverEFIBootSize    = 1474560
	serverISOMediaSize   = 8152356864
	windowsBootMedia     = "homebox-windows-install.qcow2"
	windowsInstallMarker = "win-done-installation"
)

func (d *Driver) prepareWindowsInstall(ctx context.Context, dir, name string, dns []string) error {
	answer := filepath.Join(dir, confine.WindowsAnswerMedia)
	pin := filepath.Join(dir, "ssh.known_hosts")
	if _, err := os.Stat(filepath.Join(dir, windowsInstallMarker)); err == nil {
		if info, err := os.Stat(pin); err != nil || info.Size() == 0 {
			return errors.New("installed Windows guest is missing its trusted SSH host key")
		}
		return removeWindowsAnswer(answer)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Lstat(answer); err == nil {
		if info, err := os.Stat(pin); err != nil || info.Size() == 0 {
			return errors.New("Windows answer media has no matching SSH host-key pin")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Lstat(pin); !errors.Is(err, os.ErrNotExist) {
		return errors.New("refusing to replace an existing Windows SSH host-key pin")
	}

	work, err := os.MkdirTemp(dir, ".windows-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	files := filepath.Join(work, "answer")
	if err := os.Mkdir(files, 0700); err != nil {
		return err
	}
	if err := d.writeWindowsAnswer(ctx, files, dns); err != nil {
		return err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	private, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		return err
	}
	public, err := ssh.NewPublicKey(key.Public())
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(files, "ssh_host_ed25519_key"), pem.EncodeToMemory(private), 0600); err != nil {
		return err
	}
	media := filepath.Join(work, "answer.iso")
	if err := windowsTool(ctx, "", "genisoimage", "-quiet", "-J", "-V", "HBSETUP", "-o", media, files); err != nil {
		return err
	}
	if err := os.Chmod(media, 0600); err != nil {
		return err
	}
	if err := prepareWindowsBootMedia(ctx, dir, work); err != nil {
		return err
	}
	if err := os.Rename(media, answer); err != nil {
		return err
	}
	line := append([]byte("lima-"+name+" "), ssh.MarshalAuthorizedKey(public)...)
	if err := os.WriteFile(pin, line, 0600); err != nil {
		return errors.Join(err, removeWindowsAnswer(answer))
	}
	return nil
}

func removeWindowsAnswer(path string) error {
	if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (d *Driver) writeWindowsAnswer(ctx context.Context, dir string, dns []string) error {
	identity := filepath.Join(d.options.Home, "_config", "user")
	if _, err := os.Stat(identity); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(identity), 0700); err != nil {
			return err
		}
		if err := windowsTool(ctx, "", "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "lima", "-f", identity); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	client, err := os.ReadFile(identity + ".pub")
	if err != nil {
		return err
	}
	if _, _, _, _, err := ssh.ParseAuthorizedKey(client); err != nil {
		return fmt.Errorf("read Lima client public key: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "client.pub"), client, 0600); err != nil {
		return err
	}
	xml, err := guestfs.FS.ReadFile("windows/autounattend.xml")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "autounattend.xml"), []byte(strings.ReplaceAll(string(xml), "@@PASSWORD@@", "Hb!"+rand.Text())), 0600); err != nil {
		return err
	}
	provision, err := guestfs.FS.ReadFile("windows/provision.ps1")
	if err != nil {
		return err
	}
	addresses := make([]string, 0, len(dns))
	for _, addr := range dns {
		addresses = append(addresses, "'"+strings.ReplaceAll(addr, "'", "''")+"'")
	}
	mac := func(addr string) string { return strings.ToUpper(strings.ReplaceAll(addr, ":", "-")) }
	script := strings.NewReplacer(
		"@@GATEWAY_MAC@@", mac(vmnet.GuestMAC()),
		"@@INGRESS_MAC@@", mac(confine.WindowsSSHMAC),
		"@@INGRESS_ADDRESS@@", confine.LinuxSSHGuestAddress,
		"@@GUEST_ADDRESS@@", vmnet.GuestAddress,
		"@@GATEWAY_ADDRESS@@", vmnet.GatewayIP,
		"@@DNS@@", strings.Join(addresses, ","),
	).Replace(string(provision))
	if err := os.WriteFile(filepath.Join(dir, "provision.ps1"), []byte(script), 0600); err != nil {
		return err
	}
	desktop, err := guestfs.FS.ReadFile("windows/desktop.ps1")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "desktop.ps1"), desktop, 0600)
}

func prepareWindowsBootMedia(ctx context.Context, dir, work string) error {
	source, err := os.Open(filepath.Join(dir, "iso"))
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if info.Size() != serverISOMediaSize {
		return errors.New("Windows install media does not match the supported Server evaluation image")
	}
	noPrompt := filepath.Join(work, "efi-noprompt")
	out, err := os.OpenFile(noPrompt, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.NewSectionReader(source, serverNoPromptOffset, serverEFIBootSize))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	media := filepath.Join(dir, windowsBootMedia)
	temporary := filepath.Join(work, "boot-media")
	if err := windowsTool(ctx, dir, "qemu-img", "create", "-q", "-f", "qcow2", "-F", "raw", "-b", filepath.Join(dir, "iso"), temporary); err != nil {
		return err
	}
	if err := windowsTool(ctx, work, "qemu-io", "-f", "qcow2", "-c", fmt.Sprintf("write -q -s %s %d %d", filepath.Base(noPrompt), serverEFIBootOffset, serverEFIBootSize), temporary); err != nil {
		return err
	}
	return os.Rename(temporary, media)
}

func windowsTool(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, filepath.Join("/usr/bin", name), args...)
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s for Windows install media: %w", name, err)
	}
	return nil
}
