package githubproxy

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"io"
)

const (
	maxInflatedObject = 32 << 20
	maxInflatedPack   = 128 << 20
)

// checkPackLimits accounts for inflated objects and delta targets before Git
// expands the pack. Git validates the actual objects, deltas and checksum.
func checkPackLimits(ctx context.Context, pack []byte) error {
	if !validPackHeader(pack) {
		return errGitVerification
	}
	source := bytes.NewReader(pack[12 : len(pack)-20])
	count := binary.BigEndian.Uint32(pack[8:12])
	budget := uint64(maxInflatedPack)
	for i := uint32(0); i < count; i++ {
		if ctx.Err() != nil {
			return errGitVerification
		}
		first, err := source.ReadByte()
		if err != nil {
			return errGitVerification
		}
		kind := (first >> 4) & 7
		size := uint64(first & 15)
		for shift := 4; first&128 != 0; shift += 7 {
			first, err = source.ReadByte()
			if err != nil || shift > 25 {
				return errGitVerification
			}
			size |= uint64(first&127) << shift
		}
		if size > maxInflatedObject || size > budget {
			return errGitVerification
		}
		budget -= size
		switch kind {
		case 1, 2, 3, 4:
		case 6:
			offset, err := source.ReadByte()
			for n := 0; err == nil && offset&128 != 0 && n < 9; n++ {
				offset, err = source.ReadByte()
			}
			if err != nil || offset&128 != 0 {
				return errGitVerification
			}
		case 7:
			if _, err := source.Seek(20, io.SeekCurrent); err != nil {
				return errGitVerification
			}
		default:
			return errGitVerification
		}
		inflated, err := zlib.NewReader(source)
		if err != nil {
			return errGitVerification
		}
		if kind == 6 || kind == 7 {
			prefix := &countingReader{Reader: bufio.NewReaderSize(inflated, 64)}
			_, err := binary.ReadUvarint(prefix)
			target, targetErr := binary.ReadUvarint(prefix)
			if err != nil || targetErr != nil || target > maxInflatedObject || target > budget || prefix.read > size {
				inflated.Close()
				return errGitVerification
			}
			budget -= target
			err = discardExact(prefix, size-prefix.read)
		} else {
			err = discardExact(inflated, size)
		}
		closeErr := inflated.Close()
		if err != nil || closeErr != nil {
			return errGitVerification
		}
	}
	if source.Len() != 0 {
		return errGitVerification
	}
	return nil
}

type countingReader struct {
	*bufio.Reader
	read uint64
}

func (r *countingReader) ReadByte() (byte, error) {
	value, err := r.Reader.ReadByte()
	if err == nil {
		r.read++
	}
	return value, err
}

func discardExact(r io.Reader, size uint64) error {
	if _, err := io.CopyN(io.Discard, r, int64(size)); err != nil {
		return err
	}
	var extra [1]byte
	if n, err := io.ReadFull(r, extra[:]); n != 0 || err != io.EOF {
		return errGitVerification
	}
	return nil
}
