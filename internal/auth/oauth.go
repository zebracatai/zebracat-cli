// Package auth signs the CLI in with a Zebracat account: OAuth 2.1 with PKCE
// against the server's own authorization server (the one Claude and ChatGPT
// use for the MCP connector). Calls made with the resulting token spend the
// account's plan credit, like the web app; an API key keeps spending the API
// dollar balance.
//
// Two ways to finish the sign-in:
//   - loopback (default): the CLI listens on 127.0.0.1, opens the browser, and
//     the browser comes back to the CLI with the code after "Allow";
//   - paste (--no-browser, and on SSH or a machine with no display): the CLI
//     prints the link, the person opens it on any device, and pastes the code
//     the page shows.
//
// Tokens are refreshed before they run out. The server rotates refresh tokens
// and revokes the whole grant when one is used twice, so a refresh holds a lock
// file: two CLI runs at once never send the same refresh token.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
)

// Scope is what the CLI asks for: everything its commands do. The consent page
// lists each one in plain words (it says that making videos uses credits and
// that posts are public).
const Scope = "video:read video:write publish:write account:read"

// OOBRedirect is the server's copy-and-paste redirect: after "Allow" the page
// shows the code instead of sending it anywhere.
const OOBRedirect = "urn:ietf:wg:oauth:2.0:oob"

// ClientName is what the consent page and "Connected apps" call the CLI.
const ClientName = "Zebracat CLI"

// Metadata is the part of RFC 8414 discovery the CLI uses.
type Metadata struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint"`
	RevocationEndpoint    string `json:"revocation_endpoint"`
}

// HTTP is the client every auth call uses (tests swap it).
var HTTP = &http.Client{Timeout: 30 * time.Second}

// Now is the clock (tests swap it).
var Now = time.Now

func randString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// PKCE returns a verifier and its S256 challenge.
func PKCE() (verifier, challenge string) {
	verifier = randString(48)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

// sameHost reports whether u is on host (scheme https, or http only on a
// loopback host for local servers and tests).
func sameHost(raw, host string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname())) {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

func isLoopback(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// Discover reads the authorization server's metadata for the API at baseURL.
// The API host answers it at its root (api.zebracat.ai); behind some proxies
// only the /api/oauth/ copy is routed, so that is tried second. Every
// endpoint must be on the API's own host: a token never goes anywhere else.
func Discover(ctx context.Context, baseURL string) (*Metadata, error) {
	base := strings.TrimRight(baseURL, "/")
	bu, err := url.Parse(base)
	if err != nil || bu.Host == "" {
		return nil, clierr.Usage("bad base URL %q", baseURL)
	}
	var lastErr error
	for _, path := range []string{"/.well-known/oauth-authorization-server", "/api/oauth/.well-known/oauth-authorization-server"} {
		m, err := fetchMetadata(ctx, base+path)
		if err != nil {
			lastErr = err
			continue
		}
		for _, ep := range []string{m.AuthorizationEndpoint, m.TokenEndpoint} {
			if !sameHost(ep, bu.Host) {
				return nil, clierr.API("the sign-in server named an endpoint off %s (%s); not signing in", bu.Host, ep)
			}
		}
		for _, ep := range []string{m.RegistrationEndpoint, m.RevocationEndpoint} {
			if ep != "" && !sameHost(ep, bu.Host) {
				return nil, clierr.API("the sign-in server named an endpoint off %s (%s); not signing in", bu.Host, ep)
			}
		}
		return m, nil
	}
	e := clierr.API("this server has no account sign-in: %v", lastErr)
	e.Hint = "Sign in with an API key instead: zebracat auth login --with-api-key"
	return nil, e
}

func fetchMetadata(ctx context.Context, u string) (*Metadata, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", u, resp.StatusCode)
	}
	var m Metadata
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %v", u, err)
	}
	if m.AuthorizationEndpoint == "" || m.TokenEndpoint == "" {
		return nil, fmt.Errorf("%s has no authorize or token endpoint", u)
	}
	return &m, nil
}

// Register makes a public client (no secret) for this sign-in with one
// loopback redirect URI (RFC 7591). The server deletes a client that never got
// a token after a week; logout revokes the tokens of the one that did.
func Register(ctx context.Context, m *Metadata, redirectURI string) (string, error) {
	if m.RegistrationEndpoint == "" {
		return "", clierr.API("this server does not let the CLI register for a sign-in")
	}
	body, _ := json.Marshal(map[string]any{
		"client_name":                ClientName,
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"scope":                      Scope,
		"client_uri":                 "https://github.com/zebracatai/zebracat-cli",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.RegistrationEndpoint, strings.NewReader(string(body)))
	if err != nil {
		return "", clierr.API("registration: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := HTTP.Do(req)
	if err != nil {
		return "", clierr.Network("could not reach the sign-in server: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		e := clierr.API("too many sign-ins from this network in the last hour")
		e.Code, e.Type, e.Retryable = "rate_limited", "rate_limited", true
		e.Hint = "Try again in an hour, or sign in with an API key: zebracat auth login --with-api-key"
		return "", e
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", clierr.API("the sign-in server refused the CLI (%d): %s", resp.StatusCode, oneLine(raw))
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.ClientID == "" {
		return "", clierr.API("the sign-in server's answer has no client_id")
	}
	return out.ClientID, nil
}

// AuthorizeURL is the consent page link.
func AuthorizeURL(m *Metadata, clientID, redirectURI, state, challenge string) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", Scope)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	sep := "?"
	if strings.Contains(m.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	return m.AuthorizationEndpoint + sep + q.Encode()
}

// Token is the token endpoint's answer.
type Token struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
}

// Exchange trades the code for tokens.
func Exchange(ctx context.Context, m *Metadata, clientID, code, verifier, redirectURI string) (*Token, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", verifier)
	form.Set("client_id", clientID)
	return postToken(ctx, m.TokenEndpoint, form)
}

// RefreshError is a refused refresh: the sign-in is over and the person must
// sign in again.
type RefreshError struct{ Reason string }

func (e *RefreshError) Error() string { return "the sign-in ended: " + e.Reason }

func postToken(ctx context.Context, endpoint string, form url.Values) (*Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, clierr.API("token: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := HTTP.Do(req)
	if err != nil {
		return nil, clierr.Network("could not reach the sign-in server: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
			Desc  string `json:"error_description"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "invalid_grant" || e.Error == "invalid_client" {
			reason := e.Desc
			if reason == "" {
				reason = e.Error
			}
			return nil, &RefreshError{Reason: reason}
		}
		return nil, clierr.API("the sign-in server answered %d: %s", resp.StatusCode, oneLine(raw))
	}
	var t Token
	if err := json.Unmarshal(raw, &t); err != nil || t.AccessToken == "" {
		return nil, clierr.API("the sign-in server's answer has no access token")
	}
	return &t, nil
}

// Revoke tells the server to drop a token (RFC 7009). The server answers 200
// for any token, so only a network failure is an error.
func Revoke(ctx context.Context, endpoint, token string) error {
	if endpoint == "" || token == "" {
		return nil
	}
	form := url.Values{"token": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("revoke answered %d", resp.StatusCode)
	}
	return nil
}

// Apply stores a token answer in creds (the account fields; the API key is
// cleared: one sign-in at a time).
func Apply(creds *config.Credentials, t *Token, m *Metadata, clientID, baseURL string) {
	creds.APIKey = ""
	creds.AccessToken = t.AccessToken
	if t.RefreshToken != "" {
		creds.RefreshToken = t.RefreshToken
	}
	creds.TokenType = t.TokenType
	if t.ExpiresIn > 0 {
		creds.ExpiresAt = Now().Add(time.Duration(t.ExpiresIn) * time.Second).UTC()
	} else {
		creds.ExpiresAt = time.Time{}
	}
	if t.Scope != "" {
		creds.Scope = t.Scope
	}
	if m != nil {
		creds.TokenEndpoint = m.TokenEndpoint
		creds.RevocationEndpoint = m.RevocationEndpoint
	}
	if clientID != "" {
		creds.ClientID = clientID
	}
	if baseURL != "" {
		creds.BaseURL = strings.TrimRight(baseURL, "/")
	}
}

// RefreshSkew: a token this close to its end is refreshed before use.
const RefreshSkew = 2 * time.Minute

// NeedsRefresh reports whether creds' access token is gone or about to end.
func NeedsRefresh(c *config.Credentials) bool {
	if c.AccessToken == "" {
		return true
	}
	return !c.ExpiresAt.IsZero() && Now().Add(RefreshSkew).After(c.ExpiresAt)
}

// Refresh gets a new access token for the stored sign-in and saves it. It holds
// the credentials lock, then reads the file again: when another CLI run has
// refreshed meanwhile, its token is used and no refresh is sent. force skips
// the "still fresh" shortcut (after the server refused the current token),
// unless another run has already replaced that token.
func Refresh(ctx context.Context, creds *config.Credentials, force bool) error {
	unlock, err := config.LockCredentials(ctx)
	if err != nil {
		return clierr.API("could not lock the credentials file: %v", err)
	}
	defer unlock()

	disk, err := config.LoadCredentials()
	if err != nil {
		return clierr.API("could not read credentials: %v", err)
	}
	if disk.RefreshToken == "" || disk.AccessToken == "" {
		return &RefreshError{Reason: "signed out"}
	}
	replaced := disk.AccessToken != creds.AccessToken
	if replaced || (!force && !NeedsRefresh(disk)) {
		*creds = *disk // another run refreshed (or the stored token is still good)
		return nil
	}
	if disk.TokenEndpoint == "" || disk.ClientID == "" {
		return &RefreshError{Reason: "the stored sign-in has no token endpoint"}
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", disk.RefreshToken)
	form.Set("client_id", disk.ClientID)
	t, err := postToken(ctx, disk.TokenEndpoint, form)
	if err != nil {
		return err
	}
	Apply(disk, t, nil, "", "")
	if err := config.SaveCredentials(disk); err != nil {
		return clierr.API("could not save the refreshed sign-in: %v", err)
	}
	*creds = *disk
	return nil
}

// CallbackResult is what the browser brought back to the loopback listener.
type CallbackResult struct {
	Code string
	Err  error
}

// Loopback is a one-shot listener on 127.0.0.1 for the browser's redirect.
type Loopback struct {
	ln          net.Listener
	srv         *http.Server
	RedirectURI string
	result      chan CallbackResult
}

// Listen opens the loopback listener on a free port.
func Listen() (*Loopback, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	return &Loopback{
		ln:          ln,
		RedirectURI: fmt.Sprintf("http://127.0.0.1:%d/callback", port),
		result:      make(chan CallbackResult, 1),
	}, nil
}

// Serve answers the browser's redirect once: it checks state (constant time),
// shows a page that says to go back to the terminal, and hands the code over.
func (l *Loopback) Serve(state string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var res CallbackResult
		switch {
		case subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1:
			// Not our sign-in (a stale tab or another page): answer and keep waiting.
			writePage(w, http.StatusBadRequest, "This sign-in link is out of date", "Go back to your terminal and sign in again.")
			return
		case q.Get("error") != "":
			msg := q.Get("error")
			if d := q.Get("error_description"); d != "" {
				msg += ": " + d
			}
			if q.Get("error") == "access_denied" {
				res.Err = clierr.Auth("you chose Deny on the Zebracat page; nothing was saved")
			} else {
				res.Err = clierr.Auth("the sign-in was refused: %s", msg)
			}
			writePage(w, http.StatusOK, "Not signed in", "Nothing was saved. You can close this tab.")
		case q.Get("code") == "":
			writePage(w, http.StatusBadRequest, "No code", "The page came back without a code. Go back to your terminal and sign in again.")
			return
		default:
			res.Code = q.Get("code")
			writePage(w, http.StatusOK, "You're signed in", "Go back to your terminal. You can close this tab.")
		}
		select {
		case l.result <- res:
		default:
		}
	})
	l.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = l.srv.Serve(l.ln) }()
}

// Wait returns the code, or an error when the browser said no, the context
// ended, or the wait timed out.
func (l *Loopback) Wait(ctx context.Context) (string, error) {
	select {
	case r := <-l.result:
		return r.Code, r.Err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			e := clierr.Timeout("no answer from the browser in time; nothing was saved")
			e.Hint = "Run `zebracat login` again, or `zebracat login --no-browser` to paste a code instead."
			return "", e
		}
		return "", clierr.Auth("sign-in cancelled")
	}
}

// Close stops the listener; the port is free when it returns.
func (l *Loopback) Close() {
	if l.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if l.srv.Shutdown(ctx) != nil {
			_ = l.srv.Close() // a browser's spare connection must not outlive the sign-in
		}
	}
	_ = l.ln.Close() // a server stopped before it began to serve leaves this to us
}

func writePage(w http.ResponseWriter, status int, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s · Zebracat</title>
<style>body{font-family:system-ui,-apple-system,Segoe UI,sans-serif;background:#f6f5fb;color:#1d1b26;display:flex;min-height:100vh;align-items:center;justify-content:center;margin:0}
.card{background:#fff;border-radius:16px;padding:32px 36px;max-width:420px;box-shadow:0 8px 30px rgba(40,20,90,.08)}h1{font-size:22px;margin:0 0 8px;color:#6b3bf4}p{margin:0;line-height:1.5}code{background:#f1edfe;padding:2px 6px;border-radius:6px}</style>
</head><body><div class="card"><h1>%s</h1><p>%s</p></div></body></html>`, html.EscapeString(title), html.EscapeString(title), body)
}

// ParsePasted takes what the person pasted at the code prompt: the code itself,
// or the whole callback URL when they copied the address bar instead.
func ParsePasted(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "code=") {
		if u, err := url.Parse(s); err == nil {
			if c := u.Query().Get("code"); c != "" {
				return c
			}
		}
	}
	return s
}

// NewState is a fresh random state value.
func NewState() string { return randString(24) }

func oneLine(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
