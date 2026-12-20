//go:build !linux

package confine

import "errors"

func SelectUSBSpikeDevice(_ *Rules, _ string) error {
	return errors.New("USB spike requires Linux")
}
