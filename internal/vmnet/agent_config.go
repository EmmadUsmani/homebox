package vmnet

type AgentLaunch struct {
	Cert, Key, Roots []byte
	ClaudeToken      string
	CodexDir         string `json:"-"`
	Codex            bool
}

const CodexBrokerCommand = "_codex-auth"
