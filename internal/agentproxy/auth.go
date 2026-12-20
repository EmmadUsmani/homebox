//go:build darwin || linux

package agentproxy

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const codexClientID = "app_EMoamEEZ73f0CkXaXp7hrann"

type CodexStore struct {
	Dir       string
	Transport http.RoundTripper
}

type authFile struct {
	AuthMode string   `json:"auth_mode"`
	Tokens   tokenSet `json:"tokens"`
}

type tokenSet struct {
	Access  string `json:"access_token"`
	ID      string `json:"id_token"`
	Refresh string `json:"refresh_token"`
	Account string `json:"account_id"`
}

func (s CodexStore) Identity() (Identity, error) {
	_, tokens, err := s.load()
	return Identity{Access: tokens.Access, Account: tokens.Account}, err
}

func (s CodexStore) load() (map[string]json.RawMessage, tokenSet, error) {
	path := filepath.Join(s.Dir, "auth.json")
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, tokenSet{}, errors.New("Codex proxy requires dedicated host ChatGPT sign-in")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 128<<10 {
		return nil, tokenSet{}, errors.New("Codex auth.json must be an owner-only regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 128<<10))
	var auth authFile
	var document map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &auth) != nil || json.Unmarshal(raw, &document) != nil ||
		auth.AuthMode != "chatgpt" || !validCredential(auth.Tokens.Access) || !validCredential(auth.Tokens.ID) ||
		!validCredential(auth.Tokens.Refresh) || !validCredential(auth.Tokens.Account) {
		return nil, tokenSet{}, errors.New("Codex proxy requires dedicated host ChatGPT sign-in")
	}
	var tokens map[string]json.RawMessage
	if json.Unmarshal(document["tokens"], &tokens) != nil {
		return nil, tokenSet{}, errors.New("invalid Codex token record")
	}
	var provenance struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"client_id"`
	}
	if raw := tokens["oauth_provenance"]; len(raw) != 0 &&
		(json.Unmarshal(raw, &provenance) != nil ||
			(provenance.Issuer != "" && strings.TrimSuffix(provenance.Issuer, "/") != "https://"+CodexAuthHost) ||
			(provenance.ClientID != "" && provenance.ClientID != codexClientID)) {
		return nil, tokenSet{}, errors.New("unsupported Codex OAuth issuer or client")
	}
	return document, auth.Tokens, nil
}

func (s CodexStore) Refresh(ctx context.Context, rejected Identity) (Identity, error) {
	lock, err := os.OpenFile(filepath.Join(s.Dir, ".homebox-refresh.lock"), os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return Identity{}, errors.New("Codex refresh lock unavailable")
	}
	defer lock.Close()
	for {
		err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return Identity{}, errors.New("Codex refresh lock unavailable")
		}
		select {
		case <-ctx.Done():
			return Identity{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	document, tokens, err := s.load()
	if err != nil || tokens.Account != rejected.Account {
		return Identity{}, errors.New("Codex sign-in changed")
	}
	if tokens.Access != rejected.Access {
		return Identity{Access: tokens.Access, Account: tokens.Account}, nil
	}
	updated, err := s.exchange(ctx, tokens)
	if err != nil {
		return Identity{}, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(document["tokens"], &fields) != nil {
		return Identity{}, errors.New("invalid Codex token record")
	}
	fields["id_token"], _ = json.Marshal(updated.ID)
	fields["access_token"], _ = json.Marshal(updated.Access)
	fields["refresh_token"], _ = json.Marshal(updated.Refresh)
	document["tokens"], _ = json.Marshal(fields)
	document["last_refresh"], _ = json.Marshal(time.Now().UTC())

	_, current, err := s.load()
	if err != nil || current != tokens {
		return Identity{}, errors.New("Codex sign-in changed during refresh")
	}
	if err := s.save(document); err != nil {
		return Identity{}, errors.New("save refreshed Codex sign-in failed")
	}
	return Identity{Access: updated.Access, Account: updated.Account}, nil
}

func (s CodexStore) exchange(ctx context.Context, tokens tokenSet) (tokenSet, error) {
	payload, _ := json.Marshal(map[string]string{
		"client_id": codexClientID, "grant_type": "refresh_token", "refresh_token": tokens.Refresh,
	})
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+CodexAuthHost+"/oauth/token", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.Transport.RoundTrip(req)
	if err != nil {
		return tokenSet{}, errors.New("Codex OAuth refresh unavailable")
	}
	defer resp.Body.Close()
	var result tokenSet
	if resp.StatusCode != http.StatusOK ||
		json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&result) != nil ||
		!validCredential(result.Access) {
		return tokenSet{}, errors.New("Codex OAuth refresh rejected")
	}
	if result.ID != "" {
		if tokenAccount(result.ID) != tokens.Account {
			return tokenSet{}, errors.New("Codex OAuth refresh account mismatch")
		}
		tokens.ID = result.ID
	}
	if result.Refresh != "" {
		if !validCredential(result.Refresh) {
			return tokenSet{}, errors.New("invalid Codex refresh credential")
		}
		tokens.Refresh = result.Refresh
	}
	tokens.Access = result.Access
	return tokens, nil
}

func tokenAccount(id string) string {
	parts := strings.Split(id, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Auth struct {
			Account string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if err != nil || json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	return claims.Auth.Account
}

func (s CodexStore) save(document map[string]json.RawMessage) error {
	file, err := os.CreateTemp(s.Dir, ".homebox-auth-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(document)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.Dir, "auth.json")); err != nil {
		return err
	}
	dir, err := os.Open(s.Dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
