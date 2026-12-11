package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zebracatai/zebracat-cli/internal/auth/oauthtest"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
)

const accountBody = `{"email":"me@example.com","plan":"Pro","plan_name":"Pro","is_paid":true,"active_till":"2026-12-20T00:00:00+00:00","account_credit":{"limit":600,"used":120,"remaining":480},"api_dollar_balance":"12.50"}`

// accountSetup: the fake API plus the fake sign-in server on the same host, no
// API key in the environment, and a "browser" that follows the authorize link.
func accountSetup(t *testing.T) *oauthtest.AS {
	t.Helper()
	srv, _ := setup(t)
	t.Setenv("ZEBRACAT_API_KEY", "")
	as := oauthtest.Mount(srv.Handle, srv.URL)
	srv.Handle("/api/v1/public/account", as.Account(accountBody))
	oldOpen, oldHeadless, oldPaste := openBrowser, headless, readPasted
	openBrowser = func(u string) error {
		go func() {
			if resp, err := http.Get(u); err == nil {
				resp.Body.Close()
			}
		}()
		return nil
	}
	headless = func() bool { return false }
	t.Cleanup(func() { openBrowser, headless, readPasted = oldOpen, oldHeadless, oldPaste })
	return as
}

func storedCreds(t *testing.T) (*config.Credentials, os.FileInfo) {
	t.Helper()
	c, err := config.LoadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(filepath.Join(os.Getenv("HOME"), ".zebracat", "credentials.json"))
	return c, st
}

// `zebracat login` (browser): the sign-in replaces a stored key, the file is
// 0600, and the answer names the account, its plan credit and what pays.
func TestAccountLoginLoopback(t *testing.T) {
	as := accountSetup(t)
	writeCreds(t, "sk-old")
	r := run(t, "login", "--web")
	if r.exit() != 0 {
		t.Fatalf("exit %d: %s %s", r.exit(), r.stdout, r.stderr)
	}
	out := r.JSON(t)
	if out["auth"] != "account" || out["billing"] != "plan_credit" || out["email"] != "me@example.com" || out["plan_name"] != "Pro" {
		t.Fatalf("out %v", out)
	}
	c, st := storedCreds(t)
	if c.APIKey != "" || !c.HasAccount() || !as.Valid(c.AccessToken) {
		t.Fatalf("stored %+v", c)
	}
	if os.PathSeparator == '/' && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

// --no-browser: the link is opened elsewhere and the code pasted back.
func TestAccountLoginPaste(t *testing.T) {
	as := accountSetup(t)
	readPasted = func(link string) (string, error) {
		if !strings.Contains(link, "redirect_uri=urn%3Aietf%3Awg%3Aoauth%3A2.0%3Aoob") {
			t.Errorf("paste link is not OOB: %s", link)
		}
		resp, err := http.Get(link)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		_, rest, ok := strings.Cut(string(b), `class="code">`)
		code, _, _ := strings.Cut(rest, "<")
		if !ok || code == "" {
			t.Fatalf("no code on the page: %s", b)
		}
		return code + "\n", nil
	}
	r := run(t, "auth", "login", "--web", "--no-browser")
	c, _ := storedCreds(t)
	if r.exit() != 0 || !as.Valid(c.AccessToken) {
		t.Fatalf("exit %d %s %s", r.exit(), r.stdout, r.stderr)
	}
}

// Deny on the page: an auth error and nothing saved.
func TestAccountLoginDenied(t *testing.T) {
	as := accountSetup(t)
	as.Deny = true
	path, before := writeCreds(t, "sk-keep")
	r := run(t, "login", "--web")
	if r.exit() != 3 {
		t.Fatalf("exit %d %s", r.exit(), r.stderr)
	}
	if b, _ := os.ReadFile(path); string(b) != string(before) {
		t.Fatalf("file changed: %s", b)
	}
}

// After `login`, whoami sends the bearer token, says the plan's credit pays,
// and a token at its end is refreshed first (and saved) without a word.
func TestWhoamiWithAccountRefreshes(t *testing.T) {
	as := accountSetup(t)
	if r := run(t, "login", "--web"); r.exit() != 0 {
		t.Fatalf("login: %s", r.stderr)
	}
	c, _ := storedCreds(t)
	first := c.AccessToken
	c.ExpiresAt = time.Now().Add(-time.Hour)
	_ = config.SaveCredentials(c)

	r := run(t, "whoami")
	out := r.JSON(t)
	if r.exit() != 0 || out["auth"] != "account" || out["billing"] != "plan_credit" || out["email"] != "me@example.com" {
		t.Fatalf("whoami %d %s %s", r.exit(), r.stdout, r.stderr)
	}
	c2, _ := storedCreds(t)
	if c2.AccessToken == first || !as.Valid(c2.AccessToken) || as.Refreshes != 1 {
		t.Fatalf("not refreshed: %+v (refreshes %d)", c2, as.Refreshes)
	}
}

// A token the server refuses early (401) is renewed once and the call retried.
func TestRefusedTokenIsRenewedOnce(t *testing.T) {
	as := accountSetup(t)
	run(t, "login", "--web")
	c, _ := storedCreds(t)
	as.Expire(c.AccessToken)
	if r := run(t, "auth", "whoami"); r.exit() != 0 || as.Refreshes != 1 {
		t.Fatalf("exit %d refreshes %d: %s", r.exit(), as.Refreshes, r.stderr)
	}
}

// logout revokes the refresh token on the server and removes the file; the
// next call is signed out.
func TestLogoutRevokes(t *testing.T) {
	as := accountSetup(t)
	run(t, "login", "--web")
	c, _ := storedCreds(t)
	r := run(t, "logout")
	if r.exit() != 0 || r.JSON(t)["revoked"] != true {
		t.Fatalf("logout %d %s", r.exit(), r.stdout)
	}
	revoked := strings.Join(as.Revoked, " ")
	if !strings.Contains(revoked, c.RefreshToken) || as.Valid(c.AccessToken) {
		t.Fatalf("revoked %v", as.Revoked)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".zebracat", "credentials.json")); !os.IsNotExist(err) {
		t.Fatal("credentials.json still there")
	}
	if r := run(t, "whoami"); r.exit() != 3 {
		t.Fatalf("after logout: exit %d", r.exit())
	}
}

// A sign-in for one server is never sent to another.
func TestAccountStaysOnItsServer(t *testing.T) {
	accountSetup(t)
	run(t, "login", "--web")
	t.Setenv("ZEBRACAT_BASE_URL", "https://other.example")
	r := run(t, "whoami")
	if r.exit() != 3 || r.err.Code != "signed_in_elsewhere" {
		t.Fatalf("exit %d %+v", r.exit(), r.err)
	}
	st := run(t, "auth", "status")
	if st.JSON(t)["auth"] != "none" || st.JSON(t)["signed_in_to"] == nil {
		t.Fatalf("status %s", st.stdout)
	}
}

// ZEBRACAT_API_KEY still wins over the stored account sign-in, as before.
func TestEnvKeyWinsOverAccount(t *testing.T) {
	accountSetup(t)
	run(t, "login", "--web")
	t.Setenv("ZEBRACAT_API_KEY", "sk-env")
	r := run(t, "auth", "status")
	if r.JSON(t)["auth"] != "api_key" || r.JSON(t)["billing"] != "api_dollar_balance" {
		t.Fatalf("status %s", r.stdout)
	}
}

// Off a terminal with nothing piped and no --web, login keeps the key path (CI
// scripts), and --with-api-key forces it.
func TestKeyLoginStillDefaultOffATerminal(t *testing.T) {
	accountSetup(t)
	stdin = strings.NewReader("")
	r := run(t, "login")
	var ce *clierr.Error = r.err
	if r.exit() != 2 || ce == nil || !strings.Contains(ce.Message, "no API key") {
		t.Fatalf("exit %d %+v", r.exit(), r.err)
	}
}

// whoami's JSON carries the account fields as the server sent them.
func TestWhoamiJSONKeepsServerFields(t *testing.T) {
	accountSetup(t)
	run(t, "login", "--web")
	r := run(t, "whoami")
	var out map[string]any
	_ = json.Unmarshal([]byte(r.stdout), &out)
	ac, _ := out["account_credit"].(map[string]any)
	if ac["remaining"] != float64(480) || out["api_dollar_balance"] != "12.50" {
		t.Fatalf("whoami %s", r.stdout)
	}
}
