package agentproxy

import "github.com/EmmadUsmani/homebox/internal/proxytls"

var Authority = proxytls.Authority{
	Filename: "agent-proxy-ca.pem", Name: "Homebox agent proxy", Hosts: []string{ClaudeHost, CodexHost},
}
