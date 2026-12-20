package githubproxy

import "github.com/EmmadUsmani/homebox/internal/proxytls"

var authority = proxytls.Authority{
	Filename: "github-proxy-ca.pem", Name: "Homebox GitHub proxy", Hosts: []string{GitHost, APIHost},
}

func PublicCA(root string) ([]byte, error) {
	return authority.PublicCA(root)
}

func Issue(root string) ([]byte, []byte, error) {
	return authority.Issue(root)
}
