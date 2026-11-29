package githubproxy

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const zeroOID = "0000000000000000000000000000000000000000"

type RefUpdate struct {
	Old, New, Ref string
}

// ParsePush returns the ref commands and the exact remaining pack bytes.
func ParsePush(body []byte) ([]RefUpdate, []byte, error) {
	var updates []RefUpdate
	seen := make(map[string]bool)
	for len(body) >= 4 {
		line, rest, err := readPacket(body)
		if err != nil {
			break
		}
		if line == nil && len(updates) > 0 {
			return updates, rest, nil
		}
		if len(line) == 0 || len(updates) >= 256 {
			break
		}
		line = bytes.TrimSuffix(line, []byte("\n"))
		body = rest
		if command, capabilities, ok := bytes.Cut(line, []byte{0}); ok {
			if len(updates) > 0 {
				break
			}
			for _, capability := range strings.Split(string(capabilities), " ") {
				switch capability {
				case "", "report-status", "report-status-v2", "side-band-64k", "quiet", "atomic", "object-format=sha1":
				default:
					if !strings.HasPrefix(capability, "agent=") || len(capability) > 256 || strings.ContainsAny(capability, "\x00\r\n\t") {
						return nil, nil, errors.New("unsupported push capability")
					}
				}
			}
			line = command
		}
		old, remainder, ok := strings.Cut(string(line), " ")
		newOID, ref, refOK := strings.Cut(remainder, " ")
		if !ok || !refOK || !validOID(old) || !validOID(newOID) || !branchRef(ref) || seen[ref] {
			break
		}
		if newOID == zeroOID {
			return nil, nil, fmt.Errorf("branch deletion refused, entire push rejected")
		}
		seen[ref] = true
		updates = append(updates, RefUpdate{Old: old, New: newOID, Ref: ref})
	}
	return nil, nil, errors.New("invalid or unsupported receive-pack commands")
}

func validOID(oid string) bool {
	if len(oid) != len(zeroOID) || strings.ToLower(oid) != oid {
		return false
	}
	_, err := hex.DecodeString(oid)
	return err == nil
}

func branchRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok || name == "" || strings.Contains(name, "..") || strings.Contains(name, "@{") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, c := range name {
		if c <= ' ' || c >= 127 || strings.ContainsRune("~^:?*[\\", c) {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func readPacket(body []byte) ([]byte, []byte, error) {
	if len(body) >= 4 {
		size, err := strconv.ParseUint(string(body[:4]), 16, 16)
		if err == nil && size <= 65520 && size <= uint64(len(body)) {
			if size == 0 {
				return nil, body[4:], nil
			}
			if size >= 4 {
				return body[4:size], body[size:], nil
			}
		}
	}
	return nil, nil, errGitVerification
}
