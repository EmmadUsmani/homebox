package githubproxy

import "bytes"

const maxGitOutput = 64 << 10

type gitOutputBuffer struct {
	buffer bytes.Buffer
}

func (b *gitOutputBuffer) Write(data []byte) (int, error) {
	if len(data) > maxGitOutput-b.buffer.Len() {
		return 0, errGitVerification
	}
	return b.buffer.Write(data)
}
