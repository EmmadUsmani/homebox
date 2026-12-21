package githubproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

const (
	GitHost          = "github.com"
	APIHost          = "api.github.com"
	ArchiveHost      = "codeload.github.com"
	ReleaseAssetHost = "release-assets.githubusercontent.com"
)

var (
	denied               = errors.New("GitHub operation refused by homebox")
	errAnonymousMutation = errors.New("unlisted GraphQL mutation")
)

type Mode string

const (
	Strict Mode = "strict"
	Trust  Mode = "trust"
)

func ModeForToken(token string) Mode {
	if strings.HasPrefix(token, "github_pat_") {
		return Trust
	}
	return Strict
}

type Operation string

const (
	Anonymous    Operation = "anonymous"
	API          Operation = "api"
	Discovery    Operation = "git-discovery"
	UploadPack   Operation = "git-upload-pack"
	ReceivePack  Operation = "git-receive-pack"
	Archive      Operation = "archive"
	ReleaseAsset Operation = "release-asset"
	ReleaseFile  Operation = "release-download"
	apiBodyLimit           = 2 << 20
)

type Policy struct {
	AllowWorkflows bool
}

type route struct {
	method, path string
	workflows    bool
}

var routes = []route{
	{"GET", "/user", false},
	{"GET", "/user/repos", false},
	{"GET", "/user/orgs", false},
	{"GET", "/users/:name", false},
	{"GET", "/orgs/:name", false},
	{"GET", "/orgs/:name/repos", false},
	{"POST", "/user/repos", false},
	{"POST", "/orgs/:name/repos", false},
	{"GET", "/repos/:owner/:repo", false},
	{"GET", "/repos/:owner/:repo/:collection", false},
	{"GET", "/repos/:owner/:repo/:collection/:id", false},
	{"GET", "/repos/:owner/:repo/releases/tags/*", false},
	{"GET", "/repos/:owner/:repo/contents/*", false},
	{"GET", "/repos/:owner/:repo/git/ref/*", false},
	{"GET", "/repos/:owner/:repo/git/matching-refs/*", false},
	{"GET", "/repos/:owner/:repo/pulls/:id/:pullread", false},
	{"GET", "/repos/:owner/:repo/issues/:id/comments", false},
	{"GET", "/repos/:owner/:repo/compare/:comparison", false},
	{"GET", "/repos/:owner/:repo/actions/:actionsread", false},
	{"GET", "/repos/:owner/:repo/actions/:actionsread/:id", false},
	{"POST", "/repos/:owner/:repo/:creation", false},
	{"PATCH", "/repos/:owner/:repo/:editable/:id", false},
	{"POST", "/repos/:owner/:repo/issues/:id/comments", false},
	{"POST", "/repos/:owner/:repo/pulls/:id/comments", false},
	{"POST", "/repos/:owner/:repo/pulls/:id/reviews", false},
	{"PUT", "/repos/:owner/:repo/pulls/:id/merge", false},
	{"POST", "/repos/:owner/:repo/dispatches", true},
	{"POST", "/repos/:owner/:repo/actions/workflows/:id/dispatches", true},
	{"POST", "/repos/:owner/:repo/actions/runs/:id/:rerun", true},
	{"POST", "/repos/:owner/:repo/actions/runs/:id/cancel", false},
}

var segment = regexp.MustCompile(`^[A-Za-z0-9_.~+@-]+$`)

func (p Policy) Classify(req *http.Request, authority string, mode Mode) (Operation, error) {
	if (authority != GitHost && authority != APIHost) ||
		(req.Host != authority && req.Host != authority+":443") ||
		req.URL.IsAbs() || req.URL.Opaque != "" || req.URL.User != nil ||
		!strings.HasPrefix(req.URL.Path, "/") || req.URL.Fragment != "" {
		return "", denied
	}
	parts := strings.Split(req.URL.Path[1:], "/")
	for _, part := range parts {
		if part == "." || part == ".." || strings.Contains(part, "\\") {
			return "", denied
		}
	}
	if mode == Strict {
		if req.URL.RawPath != "" || req.URL.EscapedPath() != req.URL.Path {
			return "", denied
		}
		for i, part := range parts {
			if (part != "" || i != len(parts)-1) && !segment.MatchString(part) {
				return "", denied
			}
		}
	}
	canonical := req.URL.Path == "/" || parts[len(parts)-1] != ""
	if op := protocolOperation(req, authority, parts); op != "" && (mode == Trust || canonical) {
		if mode == Strict && (op == ReceivePack || op == UploadPack) && req.URL.RawQuery != "" {
			return op, denied
		}
		return op, nil
	}
	if mode == Trust {
		return API, nil
	}
	// gh probes the API root for OAuth scopes.
	if authority == APIHost && req.Method == http.MethodGet && req.URL.Path == "/" && req.URL.RawQuery == "" {
		return API, nil
	}
	if req.Method == http.MethodDelete {
		return "", denied
	}
	if authority == GitHost {
		if len(parts) >= 3 && strings.EqualFold(parts[2], "git-receive-pack") {
			return ReceivePack, denied
		}
		return Anonymous, nil
	}
	if req.Method == http.MethodPost && strings.EqualFold(strings.TrimSuffix(req.URL.Path, "/"), "/graphql") {
		if req.URL.Path != "/graphql" || req.URL.RawQuery != "" {
			return "", denied
		}
		return API, nil
	}
	for _, r := range routes {
		if canonical && req.Method == r.method && matches(r.path, parts) {
			if r.workflows && !p.AllowWorkflows {
				return "", denied
			}
			return API, nil
		}
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		path := strings.TrimSuffix(strings.ToLower(req.URL.Path), "/")
		if deniedRESTMutation(strings.Split(strings.TrimPrefix(path, "/"), "/")) {
			return "", denied
		}
	}
	return Anonymous, nil
}

func protocolOperation(req *http.Request, authority string, parts []string) Operation {
	if authority == GitHost {
		if req.Method == http.MethodGet && len(parts) >= 4 && req.URL.RawQuery == "" &&
			segment.MatchString(parts[0]) && segment.MatchString(parts[1]) {
			switch {
			case parts[2] == "archive" && archiveFormat(parts[len(parts)-1]) != "":
				return Archive
			case parts[2] == "releases" && parts[len(parts)-1] != "":
				if (len(parts) >= 6 && parts[3] == "download") ||
					(len(parts) == 6 && parts[3] == "latest" && parts[4] == "download") {
					return ReleaseFile
				}
			}
		}
		return gitOperation(req, parts)
	}
	if req.Method == http.MethodGet && req.URL.RawQuery == "" && len(parts) >= 4 && parts[0] == "repos" &&
		segment.MatchString(parts[1]) && segment.MatchString(parts[2]) {
		switch {
		case parts[3] == "zipball" || parts[3] == "tarball":
			return Archive
		case len(parts) == 6 && parts[3] == "releases" && parts[4] == "assets" && decimalID.MatchString(parts[5]):
			return ReleaseAsset
		}
	}
	return ""
}

var deniedRESTPaths = []string{
	"/repos/:owner/:repo",
	"/repos/:owner/:repo/git/refs",
	"/repos/:owner/:repo/git/refs/*",
	"/repos/:owner/:repo/rulesets",
	"/repos/:owner/:repo/rulesets/*",
	"/repos/:owner/:repo/branches/:name/protection",
	"/repos/:owner/:repo/branches/:name/protection/*",
	"/repos/:owner/:repo/collaborators",
	"/repos/:owner/:repo/collaborators/*",
	"/repos/:owner/:repo/keys",
	"/repos/:owner/:repo/keys/*",
	"/repos/:owner/:repo/hooks",
	"/repos/:owner/:repo/hooks/*",
	"/repos/:owner/:repo/actions/secrets",
	"/repos/:owner/:repo/actions/secrets/*",
	"/repos/:owner/:repo/dependabot/secrets/*",
	"/repos/:owner/:repo/codespaces/secrets/*",
	"/repos/:owner/:repo/environments/:name/secrets/*",
	"/orgs/:name/actions/secrets/*",
	"/orgs/:name/dependabot/secrets/*",
	"/orgs/:name/codespaces/secrets/*",
	"/orgs/:name/rulesets",
	"/orgs/:name/rulesets/*",
	"/orgs/:name/hooks",
	"/orgs/:name/hooks/*",
	"/repos/:owner/:repo/dispatches",
	"/repos/:owner/:repo/actions/workflows/:id/dispatches",
	"/repos/:owner/:repo/actions/runs/:id/:rerun",
}

func deniedRESTMutation(parts []string) bool {
	for _, pattern := range deniedRESTPaths {
		if matches(pattern, parts) {
			return true
		}
	}
	return false
}

func archiveFormat(filename string) string {
	for _, format := range []string{"zip", "tar.gz"} {
		if len(filename) > len(format)+1 && strings.HasSuffix(filename, "."+format) {
			return format
		}
	}
	return ""
}

var decimalID = regexp.MustCompile(`^[1-9][0-9]*$`)

func gitOperation(req *http.Request, parts []string) Operation {
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" || parts[1] == ".git" {
		return ""
	}
	switch {
	case req.Method == http.MethodGet && len(parts) == 4 && parts[2] == "info" && parts[3] == "refs":
		switch req.URL.RawQuery {
		case "service=git-upload-pack", "service=git-receive-pack":
			return Discovery
		}
	case req.Method == http.MethodPost && len(parts) == 3:
		switch parts[2] {
		case "git-upload-pack":
			return UploadPack
		case "git-receive-pack":
			return ReceivePack
		}
	}
	return ""
}

var pathValues = map[string]string{
	":collection":  " branches commits tags issues pulls releases labels ",
	":pullread":    " files commits comments reviews ",
	":actionsread": " runs workflows ",
	":creation":    " issues pulls releases ",
	":editable":    " issues pulls releases ",
	":rerun":       " rerun rerun-failed-jobs ",
}

func matches(pattern string, parts []string) bool {
	spec := strings.Split(pattern[1:], "/")
	for i, part := range spec {
		if i >= len(parts) {
			return false
		}
		if part == "*" {
			return true
		}
		if choices, restricted := pathValues[part]; restricted {
			if !strings.Contains(choices, " "+parts[i]+" ") {
				return false
			}
		} else if !strings.HasPrefix(part, ":") && part != parts[i] {
			return false
		}
	}
	return len(parts) == len(spec)
}

func authorizeAPI(req *http.Request, body []byte) error {
	if req.Method == http.MethodGet {
		if len(body) != 0 {
			return denied
		}
		return nil
	}
	if len(body) == 0 && req.URL.Path != "/graphql" {
		return nil
	}
	body = bytes.TrimSpace(body)
	if !json.Valid(body) || len(body) == 0 || body[0] != '{' {
		return denied
	}
	if req.URL.Path != "/graphql" {
		return nil
	}
	var payload struct {
		Query string
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return denied
	}
	doc, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: payload.Query}, 4096)
	if err != nil || len(doc.Operations) != 1 {
		return denied
	}
	op := doc.Operations[0]
	switch op.Operation {
	case ast.Query:
		return nil
	case ast.Mutation:
		var result error
		for _, selection := range op.SelectionSet {
			field, ok := selection.(*ast.Field)
			if !ok || deniedGraphQLMutation(field.Name) {
				return denied
			}
			if !safeMutation(field.Name) {
				result = errAnonymousMutation
			}
		}
		return result
	default:
		return denied
	}
}

func safeMutation(name string) bool {
	switch name {
	case "createRepository", "createIssue", "addComment", "createPullRequest", "updateIssue", "updatePullRequest",
		"addPullRequestReview", "addPullRequestReviewComment", "submitPullRequestReview",
		"mergePullRequest", "closePullRequest", "reopenPullRequest", "closeIssue", "reopenIssue",
		"markPullRequestReadyForReview", "convertPullRequestToDraft":
		return true
	default:
		return false
	}
}

func deniedGraphQLMutation(name string) bool {
	switch name {
	case "createRef", "updateRef":
		return true
	}
	if strings.HasPrefix(name, "delete") {
		return true
	}
	name = strings.ToLower(name)
	for _, target := range []string{"ruleset", "branchprotection", "collaborator", "deploykey", "webhook", "secret", "dispatch"} {
		if strings.Contains(name, target) {
			return true
		}
	}
	return false
}
