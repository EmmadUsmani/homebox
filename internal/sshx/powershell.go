package sshx

import (
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
)

// PowerShellCommand encodes a script for Windows OpenSSH's default shell.
func PowerShellCommand(script string) string {
	encoded := make([]byte, 0, len(script)*2)
	for _, char := range utf16.Encode([]rune(script)) {
		encoded = binary.LittleEndian.AppendUint16(encoded, char)
	}
	return "powershell.exe -NoProfile -NonInteractive -EncodedCommand " + base64.StdEncoding.EncodeToString(encoded)
}
