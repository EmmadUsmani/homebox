package githubproxy

import "errors"

type pushRefusal struct {
	reason  string
	message string
}

func (err *pushRefusal) Error() string { return err.message }

var (
	errPushCapability    = &pushRefusal{"push-capability", "unsupported push capability"}
	errPushDeletion      = &pushRefusal{"branch-deletion", "branch deletion refused, entire push rejected"}
	errPushCommands      = &pushRefusal{"push-commands", "invalid or unsupported receive-pack commands"}
	errVerifierMissing   = &pushRefusal{"worker-unavailable", "push verifier unavailable"}
	errFetchBase         = &pushRefusal{"upstream-objects", "push refused: could not fetch the upstream Git objects"}
	errPackLimits        = &pushRefusal{"pack-limits", errGitVerification.Error()}
	errVerifyTimeout     = &pushRefusal{"verification-timeout", errGitVerification.Error()}
	errWorkerUnavailable = &pushRefusal{"worker-unavailable", errGitVerification.Error()}
	errWorkerChannel     = &pushRefusal{"worker-channel", errGitVerification.Error()}
	errWorkerProtocol    = &pushRefusal{"worker-protocol", errGitVerification.Error()}
)

func pushRefusalDetails(err error) (error, string) {
	var refusal *pushRefusal
	if errors.As(err, &refusal) {
		return refusal, refusal.reason
	}
	for reason, known := range workerRefusals {
		if errors.Is(err, known) {
			return known, reason
		}
	}
	return errGitVerification, "verification"
}
