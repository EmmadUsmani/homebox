//go:build darwin || linux

package agentproxy

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCodexRefreshPersistsOnceAcrossConcurrentRequests(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	fixture := `{"auth_mode":"chatgpt","tokens":{"id_token":"fixture","access_token":"old","refresh_token":"refresh","account_id":"account","other_field":true},"other_field":true}`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	var exchanges atomic.Int32
	store := CodexStore{Dir: dir, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		exchanges.Add(1)
		var body map[string]string
		if r.URL.String() != "https://auth.openai.com/oauth/token" ||
			json.NewDecoder(r.Body).Decode(&body) != nil ||
			body["grant_type"] != "refresh_token" || body["refresh_token"] != "refresh" {
			t.Error("unexpected OAuth refresh request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			`{"access_token":"new","refresh_token":"rotated"}`))}, nil
	})}
	rejected := Identity{Access: "old", Account: "account"}
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			identity, err := store.Refresh(t.Context(), rejected)
			if err != nil || identity != (Identity{Access: "new", Account: "account"}) {
				t.Errorf("refresh rejected: %v", err)
			}
		})
	}
	workers.Wait()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 || exchanges.Load() != 1 {
		t.Fatal("refresh did not preserve private permissions or ran twice")
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Count(string(data), `"other_field":true`) != 2 ||
		!strings.Contains(string(data), `"refresh_token":"rotated"`) {
		t.Fatal("rotated refresh token or unrelated state was lost")
	}
}
