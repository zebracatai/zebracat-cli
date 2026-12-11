// Package config handles the CLI's on-disk settings and credentials.
//
// Files live under ~/.zebracat/ :
//
//	config.json       — { base_url, mcp_url, output }
//	credentials.json  — { api_key } or the account sign-in's OAuth tokens (0600)
//
// Environment variables override files: ZEBRACAT_API_KEY, ZEBRACAT_BASE_URL,
// ZEBRACAT_OUTPUT. With ZEBRACAT_API_KEY set, nothing reads the TTY — the CLI is
// safe for CI and agents out of the box.
package config

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const (
	DefaultBaseURL = "https://api.zebracat.ai"
	DefaultMCPURL  = "https://mcp.zebracat.ai"
)

// Settings is the non-secret configuration.
type Settings struct {
	BaseURL string `json:"base_url,omitempty"`
	MCPURL  string `json:"mcp_url,omitempty"`
	Output  string `json:"output,omitempty"` // "json" (default) or "human"
}

// Credentials holds the secrets used to authenticate requests.
type Credentials struct {
	// API key path (pay-as-you-go, billed from api_dollar_balance).
	APIKey string `json:"api_key,omitempty"`
	// Account sign-in (`zebracat login`, OAuth): billed from the plan's credit.
	// One sign-in at a time: saving one kind clears the other.
	AccessToken        string    `json:"access_token,omitempty"`
	RefreshToken       string    `json:"refresh_token,omitempty"`
	TokenType          string    `json:"token_type,omitempty"`
	ExpiresAt          time.Time `json:"expires_at,omitempty"`
	ClientID           string    `json:"client_id,omitempty"`
	Scope              string    `json:"scope,omitempty"`
	TokenEndpoint      string    `json:"token_endpoint,omitempty"`
	RevocationEndpoint string    `json:"revocation_endpoint,omitempty"`
	// BaseURL is the API the tokens were issued for: they are never sent to
	// another one (a DEV sign-in stays on DEV).
	BaseURL string `json:"base_url,omitempty"`
}

// HasAccount reports whether the file holds an account sign-in (older
// versions wrote OAuth tokens without a base URL; those are not used).
func (c *Credentials) HasAccount() bool {
	return c != nil && c.AccessToken != "" && c.RefreshToken != "" && c.BaseURL != "" && c.TokenEndpoint != ""
}

// Dir returns ~/.zebracat, creating it if needed.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".zebracat")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes v to path (mode 0600) through a temp file and a rename,
// so a crash or a full disk never leaves a half-written file behind.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// LoadSettings reads config.json (missing file -> zero Settings, no error).
func LoadSettings() (*Settings, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	s := &Settings{}
	if err := readJSON(filepath.Join(dir, "config.json"), s); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

// SaveSettings persists config.json.
func SaveSettings(s *Settings) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "config.json"), s)
}

// LoadCredentials reads credentials.json (missing file -> empty creds, no error).
func LoadCredentials() (*Credentials, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	c := &Credentials{}
	if err := readJSON(filepath.Join(dir, "credentials.json"), c); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return c, nil
}

// SaveCredentials persists credentials.json with 0600 perms.
func SaveCredentials(c *Credentials) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "credentials.json"), c)
}

// ClearCredentials removes credentials.json (logout).
func ClearCredentials() error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(dir, "credentials.json"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// ResolveBaseURL: ZEBRACAT_BASE_URL env > config > default.
func ResolveBaseURL(s *Settings) string {
	if v := os.Getenv("ZEBRACAT_BASE_URL"); v != "" {
		return v
	}
	if s != nil && s.BaseURL != "" {
		return s.BaseURL
	}
	return DefaultBaseURL
}

// ResolveMCPURL: config > default.
func ResolveMCPURL(s *Settings) string {
	if s != nil && s.MCPURL != "" {
		return s.MCPURL
	}
	return DefaultMCPURL
}

// ResolveOutput: ZEBRACAT_OUTPUT env > config > "json".
func ResolveOutput(s *Settings) string {
	if v := os.Getenv("ZEBRACAT_OUTPUT"); v != "" {
		return v
	}
	if s != nil && s.Output != "" {
		return s.Output
	}
	return "json"
}

// lockStale: a lock file older than this was left by a run that died.
const lockStale = 30 * time.Second

// LockCredentials takes ~/.zebracat/credentials.lock (created exclusively, so
// it works the same on every OS). It waits for another holder until ctx ends;
// a lock older than 30 s is taken over. The returned func releases it.
func LockCredentials(ctx context.Context) (func(), error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "credentials.lock")
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if st, serr := os.Stat(path); serr == nil && time.Since(st.ModTime()) > lockStale {
			_ = os.Remove(path)
			continue
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
