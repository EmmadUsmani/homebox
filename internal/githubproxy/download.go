package githubproxy

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const binaryAsset = "application/octet-stream"

var (
	errReleaseNotFound = errors.New("GitHub release asset not found")
	errDownload        = errors.New("GitHub download unavailable")
)

func (p Proxy) roundTrip(req *http.Request, op Operation) (*http.Response, error) {
	if op == ReleaseFile {
		asset, err := p.releaseAssetRequest(req)
		if err != nil {
			return nil, err
		}
		req, op = asset, ReleaseAsset
	}
	response, err := p.upstreamRequest(req, op != Anonymous)
	if err != nil || response.StatusCode != http.StatusFound {
		return response, err
	}
	if op != Archive && (op != ReleaseAsset || req.Header.Get("Accept") != binaryAsset) {
		return response, nil
	}
	response.Body.Close()
	target, err := url.Parse(response.Header.Get("Location"))
	if err != nil || !downloadRedirect(req.URL, target, op) {
		return nil, errDownload
	}
	// The signed URL authorizes this download. Send it only upstream, with no credentials or guest headers.
	download, err := http.NewRequestWithContext(req.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, errDownload
	}
	response, err = p.Transport.RoundTrip(download)
	if err != nil {
		return nil, errDownload
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, errDownload
	}
	return response, nil
}

// GitHub's browser download route needs a browser session for private releases.
// Look up the release and asset name using the supported API instead.
func (p Proxy) releaseAssetRequest(req *http.Request) (*http.Request, error) {
	parts := strings.Split(req.URL.Path[1:], "/")
	api := "https://" + APIHost + "/repos/" + parts[0] + "/" + parts[1] + "/releases/"
	lookup := "latest"
	if parts[3] == "download" {
		tag := url.PathEscape(strings.Join(parts[4:len(parts)-1], "/"))
		lookup = "tags/" + tag
	}
	metadata, err := http.NewRequestWithContext(req.Context(), http.MethodGet, api+lookup, nil)
	if err != nil {
		return nil, errDownload
	}
	metadata.Header.Set("Accept", "application/vnd.github+json")
	response, err := p.upstreamRequest(metadata, true)
	if err != nil {
		return nil, errDownload
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound:
		return nil, errReleaseNotFound
	case http.StatusOK:
	default:
		return nil, errDownload
	}
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	var release struct {
		Assets []struct {
			ID   int64
			Name string
		}
	}
	if err != nil || len(body) > limit || json.Unmarshal(body, &release) != nil {
		return nil, errDownload
	}
	for _, asset := range release.Assets {
		if asset.Name == parts[len(parts)-1] && asset.ID > 0 {
			download, err := http.NewRequestWithContext(req.Context(), http.MethodGet, api+"assets/"+strconv.FormatInt(asset.ID, 10), nil)
			if err != nil {
				return nil, errDownload
			}
			download.Header.Set("Accept", binaryAsset)
			return download, nil
		}
	}
	return nil, errReleaseNotFound
}

func downloadRedirect(source, target *url.URL, op Operation) bool {
	if target.Scheme != "https" || target.User != nil || target.Fragment != "" || target.Opaque != "" {
		return false
	}
	parts := strings.Split(target.Path, "/")
	for _, part := range parts[1:] {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	if op == ReleaseAsset {
		return target.Host == ReleaseAssetHost && target.RawPath == "" && len(parts) == 4 &&
			parts[1] == "github-production-release-asset" && decimalID.MatchString(parts[2]) && segment.MatchString(parts[3])
	}
	if target.Host != ArchiveHost || len(parts) < 5 {
		return false
	}
	sourceParts := strings.Split(source.Path[1:], "/")
	format := archiveFormat(sourceParts[len(sourceParts)-1])
	if source.Host == APIHost {
		format = "legacy.zip"
		if sourceParts[3] == "tarball" {
			format = "legacy.tar.gz"
		}
		sourceParts = sourceParts[1:]
	}
	return strings.EqualFold(parts[1], sourceParts[0]) && strings.EqualFold(parts[2], sourceParts[1]) && parts[3] == format
}
