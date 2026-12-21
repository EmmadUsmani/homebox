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

var denied = errors.New("GitHub operation refused by homebox")

type Operation string

const (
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

func (p Policy) Classify(req *http.Request, authority string) (Operation, error) {
	if (req.Host != authority && req.Host != authority+":443") || req.URL.IsAbs() || req.URL.RawPath != "" ||
		req.URL.EscapedPath() != req.URL.Path || req.URL.Fragment != "" {
		return "", denied
	}
	// gh checks OAuth scopes on the API root after resolving the viewer.
	if authority == APIHost && req.Method == http.MethodGet && req.URL.Path == "/" && req.URL.RawQuery == "" {
		return API, nil
	}
	parts := strings.Split(strings.TrimPrefix(req.URL.Path, "/"), "/")
	for _, part := range parts {
		if !segment.MatchString(part) || part == "." || part == ".." {
			return "", denied
		}
	}
	switch authority {
	case GitHost:
		if req.Method == http.MethodGet && req.URL.RawQuery == "" && len(parts) >= 4 {
			switch {
			case parts[2] == "archive" && archiveFormat(parts[len(parts)-1]) != "":
				return Archive, nil
			case parts[2] == "releases":
				if (len(parts) >= 6 && parts[3] == "download") ||
					(len(parts) == 6 && parts[3] == "latest" && parts[4] == "download") {
					return ReleaseFile, nil
				}
			}
		}
		return gitOperation(req, parts)
	case APIHost:
		if req.Method == http.MethodPost && req.URL.Path == "/graphql" && req.URL.RawQuery == "" {
			return API, nil
		}
		if req.Method == http.MethodGet && req.URL.RawQuery == "" && len(parts) >= 4 && parts[0] == "repos" {
			switch {
			case parts[3] == "zipball" || parts[3] == "tarball":
				return Archive, nil
			case len(parts) == 6 && parts[3] == "releases" && parts[4] == "assets" && decimalID.MatchString(parts[5]):
				return ReleaseAsset, nil
			}
		}
		for _, r := range routes {
			if req.Method == r.method && (!r.workflows || p.AllowWorkflows) && matches(r.path, parts) {
				return API, nil
			}
		}
	}
	return "", denied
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

func gitOperation(req *http.Request, parts []string) (Operation, error) {
	if len(parts) < 3 || parts[1] == ".git" {
		return "", denied
	}
	switch {
	case req.Method == http.MethodGet && len(parts) == 4 && parts[2] == "info" && parts[3] == "refs":
		switch req.URL.RawQuery {
		case "service=git-upload-pack", "service=git-receive-pack":
			return Discovery, nil
		}
	case req.Method == http.MethodPost && len(parts) == 3 && req.URL.RawQuery == "":
		switch parts[2] {
		case "git-upload-pack":
			return UploadPack, nil
		case "git-receive-pack":
			return ReceivePack, nil
		}
	}
	return "", denied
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
		for _, selection := range op.SelectionSet {
			field, ok := selection.(*ast.Field)
			if !ok || !safeMutation(field.Name) {
				return denied
			}
		}
		return nil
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
