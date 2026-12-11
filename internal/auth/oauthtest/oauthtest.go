// Package oauthtest is a test-only authorization server with the backend's
// rules (oauth_provider/views.py): RFC 8414 metadata under /api/oauth/ only (as
// bc-dev routes it), dynamic registration with exact redirect URIs, PKCE S256,
// the copy-the-code (OOB) page, one-use codes, 24 h access tokens, rotating
// refresh tokens whose reuse revokes the whole grant, and RFC 7009 revoke. Its
// /authorize approves at once (the person pressing Allow).
package oauthtest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// OOB is the copy-and-paste redirect.
const OOB = "urn:ietf:wg:oauth:2.0:oob"

type code struct{ client, redirect, challenge, scope string }

// AS is the fake server's state.
type AS struct {
	mu        sync.Mutex
	base      string
	clients   map[string]string // client_id -> redirect URI
	codes     map[string]code
	access    map[string]string // token -> client ("" when revoked)
	refresh   map[string]string // token -> client
	used      map[string]bool   // rotated refresh tokens
	Deny      bool              // /authorize answers access_denied
	Registers int
	Refreshes int
	Reuses    int
	Revoked   []string
	ExpiresIn int64
}

func rnd(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Mount serves the AS on handle (e.g. apitest.Server.Handle) for base (the
// server's URL).
func Mount(handle func(string, http.HandlerFunc), base string) *AS {
	a := &AS{base: strings.TrimRight(base, "/"), clients: map[string]string{}, codes: map[string]code{},
		access: map[string]string{}, refresh: map[string]string{}, used: map[string]bool{}, ExpiresIn: 86400}
	handle("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r) // bc-dev's nginx: only the /api/oauth/ copy is routed
	})
	handle("/api/oauth/.well-known/oauth-authorization-server", a.metadata)
	handle("/api/oauth/register", a.register)
	handle("/api/oauth/authorize", a.authorize)
	handle("/api/oauth/token", a.token)
	handle("/api/oauth/revoke", a.revoke)
	return a
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *AS) metadata(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"issuer":                 a.base,
		"authorization_endpoint": a.base + "/api/oauth/authorize",
		"token_endpoint":         a.base + "/api/oauth/token",
		"registration_endpoint":  a.base + "/api/oauth/register",
		"revocation_endpoint":    a.base + "/api/oauth/revoke",
	})
}

func (a *AS) register(w http.ResponseWriter, r *http.Request) {
	var meta struct {
		RedirectURIs []string `json:"redirect_uris"`
		Method       string   `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&meta); err != nil || len(meta.RedirectURIs) != 1 || !strings.Contains(meta.RedirectURIs[0], "://") {
		writeJSON(w, 400, map[string]string{"error": "invalid_redirect_uri"})
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id := rnd("cid_")
	a.clients[id] = meta.RedirectURIs[0]
	a.Registers++
	writeJSON(w, 201, map[string]any{"client_id": id, "redirect_uris": meta.RedirectURIs, "token_endpoint_auth_method": meta.Method})
}

// authorize approves at once: a redirect with the code, or the OOB page.
func (a *AS) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a.mu.Lock()
	reg, ok := a.clients[q.Get("client_id")]
	redirect := q.Get("redirect_uri")
	if !ok || (redirect != OOB && redirect != reg) || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		a.mu.Unlock()
		http.Error(w, "bad request", 400)
		return
	}
	if a.Deny {
		a.mu.Unlock()
		http.Redirect(w, r, redirect+"?error=access_denied&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
		return
	}
	c := rnd("code_")
	a.codes[c] = code{client: q.Get("client_id"), redirect: redirect, challenge: q.Get("code_challenge"), scope: q.Get("scope")}
	a.mu.Unlock()
	if redirect == OOB {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<h1>Almost there</h1><div class="code">%s</div>`, c)
		return
	}
	http.Redirect(w, r, redirect+"?code="+c+"&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
}

func (a *AS) pair(client, scope string) map[string]any {
	at, rt := rnd("zoa_"), rnd("zor_")
	a.access[at], a.refresh[rt] = client, client
	return map[string]any{"access_token": at, "refresh_token": rt, "token_type": "Bearer", "expires_in": a.ExpiresIn, "scope": scope}
}

func (a *AS) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	a.mu.Lock()
	defer a.mu.Unlock()
	client := r.PostForm.Get("client_id")
	if _, ok := a.clients[client]; !ok {
		writeJSON(w, 401, map[string]string{"error": "invalid_client"})
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		c, ok := a.codes[r.PostForm.Get("code")]
		delete(a.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		switch {
		case !ok || c.client != client:
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "authorization code invalid, expired or already used"})
		case c.redirect != r.PostForm.Get("redirect_uri"):
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "redirect_uri mismatch"})
		case base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge:
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "PKCE verification failed"})
		default:
			writeJSON(w, 200, a.pair(client, c.scope))
		}
	case "refresh_token":
		rt := r.PostForm.Get("refresh_token")
		a.Refreshes++
		if a.used[rt] {
			// Reuse: every token of this client is revoked (OAuth 2.1 §4.3.1).
			a.Reuses++
			for t, c := range a.access {
				if c == client {
					a.access[t] = ""
				}
			}
			for t, c := range a.refresh {
				if c == client {
					a.refresh[t] = ""
				}
			}
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "refresh token already used; all tokens for this app were revoked"})
			return
		}
		if c := a.refresh[rt]; c == "" || c != client {
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "refresh token expired or revoked"})
			return
		}
		a.used[rt] = true
		a.refresh[rt] = ""
		writeJSON(w, 200, a.pair(client, "video:read video:write publish:write account:read"))
	default:
		writeJSON(w, 400, map[string]string{"error": "unsupported_grant_type"})
	}
}

func (a *AS) revoke(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	a.mu.Lock()
	defer a.mu.Unlock()
	t := r.PostForm.Get("token")
	a.Revoked = append(a.Revoked, t)
	if _, ok := a.access[t]; ok {
		a.access[t] = ""
	}
	if _, ok := a.refresh[t]; ok {
		a.refresh[t] = ""
	}
	w.WriteHeader(200)
}

// Valid reports whether an access token is live.
func (a *AS) Valid(token string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.access[token] != ""
}

// Expire makes a live access token invalid (the server refuses it early).
func (a *AS) Expire(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.access[token] != "" {
		a.access[token] = ""
	}
}

// Account serves /api/v1/public/account for a live bearer token, 401 otherwise.
func (a *AS) Account(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !a.Valid(tok) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"detail":"Authentication failed. Please log in."}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}
