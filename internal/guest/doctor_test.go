package guest_test

import (
	"io/fs"
	"os/exec"
	"strings"
	"testing"

	guestfs "github.com/EmmadUsmani/homebox/guest"
)

func TestDoctorOverlappingIPv4(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 is required for the Ubuntu doctor fixture")
	}
	script, err := fs.ReadFile(guestfs.FS, "common/doctor.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, code, found := strings.Cut(string(script), "<<'PYTHON'\n")
	definitions, _, ended := strings.Cut(code, "\nbuiltin = ")
	if !found || !ended {
		t.Fatal("cannot find the guest doctor definitions")
	}
	cmd := exec.CommandContext(t.Context(), python, "-")
	cmd.Stdin = strings.NewReader(definitions + `
from unittest.mock import patch

host = "192.0.2.9"
for device, router in (("egress", "192.0.2.1"), ("ingress", "198.51.100.1")):
    def route_to(address):
        if address == host:
            return {"type": "local", "dev": "lo"}
        assert address == router
        return {"dev": device, "prefsrc": host}

    for status in (0, 1, 42):
        with patch.object(subprocess, "run") as run:
            run.return_value.returncode = status
            _, denied = blocked("icmp", host + ":80", device, router)
            assert denied == (status == 42)
            assert run.call_args.args[0] == [
                "sudo", "-n", "python3", "-I", "-c", link_echo, device, host, router, host,
            ]

def route_to(_address):
    return {"dev": "egress"}

with patch.object(subprocess, "run") as run:
    run.return_value.returncode = 1
    assert blocked("icmp", host + ":80", "egress", router)[1]
    assert run.call_args.args[0] == ["ping", "-4", "-c", "1", "-W", "1", "-I", "egress", host]

helper = {}
exec(link_echo, helper)
checksum = helper["checksum"]
mac = bytes.fromhex("020000000001")
peer = bytes.fromhex("020000000002")
ip = socket.inet_aton(host)
router_ip = socket.inet_aton(router)

class Link:
    def __init__(self, response):
        self.response = response
        self.frames = []

    def settimeout(self, timeout):
        assert 0 < timeout <= 1

    def sendall(self, frame):
        self.frames.append(frame)

    def recvfrom(self, _size):
        if len(self.frames) == 1:
            return (mac + peer + bytes.fromhex("08060001080006040002") +
                    peer + router_ip + mac + ip), ("test", 0x0806, 0)
        if self.response == "none":
            raise TimeoutError
        outgoing = self.frames[1]
        message = b"\0" * 4 + outgoing[38:]
        message = message[:2] + struct.pack("!H", checksum(message)) + message[4:]
        frame = mac + peer + outgoing[12:34] + message
        packet_type = 0 if self.response == "echo" else 4
        self.response = "none"
        return frame, ("test", 0x0800, packet_type)

# A matching inbound echo fails the check. Outgoing traffic and a timeout
# count only after the request was sent to the router with the original IPs.
helper["socket"].PACKET_OUTGOING = 4
for response in ("echo", "outgoing", "none"):
    link = Link(response)
    assert helper["probe"](link, mac, ip, router_ip, ip) == (response != "echo")
    arp, echo = link.frames
    assert arp[:6] == b"\xff" * 6 and arp[38:42] == router_ip
    assert echo[:14] == peer + mac + b"\x08\0"
    assert echo[26:34] == ip + ip and echo[34:36] == b"\x08\0"
    assert checksum(echo[14:34]) == checksum(echo[34:]) == 0
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("guest doctor regression: %v\n%s", err, out)
	}
}
