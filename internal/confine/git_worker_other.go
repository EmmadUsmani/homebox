//go:build !linux

package confine

func DispatchGitWorker([]string) (bool, error) {
	return false, nil
}
