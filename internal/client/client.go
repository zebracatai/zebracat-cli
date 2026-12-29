// Package client is the thin HTTP layer over the Zebracat public API.
//
// Auth, in this order: --api-key flag > ZEBRACAT_API_KEY env > what
// ~/.zebracat/credentials.json holds (an API key, or the account sign-in of
// `zebracat login`). A key is sent as X-API-KEY and spends the API dollar
// balance; the account sign-in is an OAuth bearer token and spends the plan's
// credit, and it is refreshed before it runs out.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/zebracatai/zebracat-cli/internal/auth"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
	"github.com/zebracatai/zebracat-cli/internal/version"
)

// Client talks to the Zebracat public API.
type Client struct {
	BaseURL    string
	HTTP       *http.Client
	creds      *config.Credentials
	apiKeyFlag string
	// ForceStored uses only the given credentials: ZEBRACAT_API_KEY is not
	// read (login checks the sign-in it just saved).
	ForceStored bool
}

// UserAgent names the CLI, its version and platform, e.g.
// "zebracat-cli/0.9.0 (linux; amd64)".
func UserAgent() string {
	return fmt.Sprintf("zebracat-cli/%s (%s; %s)", version.Version, runtime.GOOS, runtime.GOARCH)
}

// New builds a client. apiKeyFlag (from --api-key) takes top precedence.
//
// The client has no overall timeout: every caller passes a context with its
// own deadline, so a 12 MB upload on a slow link or a 3-minute plan call is not
// cut at 60 s. Connecting and the TLS handshake still give up on their own.
func New(baseURL string, creds *config.Credentials, apiKeyFlag string) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = 15 * time.Second
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		HTTP:       &http.Client{Transport: tr, CheckRedirect: keepKeyOnHost},
		creds:      creds,
		apiKeyFlag: apiKeyFlag,
	}
}

// keepKeyOnHost follows a redirect, but the API key goes only to the API's own
// host: Go forwards custom headers like X-API-KEY to any host by default.
func keepKeyOnHost(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if req.URL.Host != via[0].URL.Host {
		req.Header.Del("X-API-KEY")
		req.Header.Del("Authorization")
	}
	return nil
}

// PricePath answers the same price to everybody, so it is asked without a key
// or a sign-in.
const PricePath = "/api/v1/public/video/price"

func envAPIKey() string { return strings.TrimSpace(os.Getenv("ZEBRACAT_API_KEY")) }

// apiKey returns the effective API key (flag > env > stored), or "".
func (c *Client) apiKey() string {
	if c.apiKeyFlag != "" {
		return c.apiKeyFlag
	}
	if v := envAPIKey(); v != "" && !c.ForceStored {
		return v
	}
	if c.creds != nil {
		return c.creds.APIKey
	}
	return ""
}

// sameBase compares two base URLs, ignoring a trailing slash and case.
func sameBase(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(b, "/"))
}

// account reports whether this run uses the stored account sign-in: no key
// anywhere, and tokens issued for this very API.
func (c *Client) account() bool {
	return c.apiKey() == "" && c.creds.HasAccount() && sameBase(c.creds.BaseURL, c.BaseURL)
}

// IsAuthenticated reports whether an API key or an account sign-in is available.
func (c *Client) IsAuthenticated() bool { return c.apiKey() != "" || c.account() }

// AuthMode returns "api_key", "account" or "none" for display.
func (c *Client) AuthMode() string {
	switch {
	case c.apiKey() != "":
		return "api_key"
	case c.account():
		return "account"
	}
	return "none"
}

// Billing names the balance this run spends: "api_dollar_balance" for a key,
// "plan_credit" for the account sign-in, "" when signed out.
func (c *Client) Billing() string {
	switch c.AuthMode() {
	case "api_key":
		return "api_dollar_balance"
	case "account":
		return "plan_credit"
	}
	return ""
}

// AccountBase is the API the stored account sign-in belongs to ("" when none).
func (c *Client) AccountBase() string {
	if c.creds.HasAccount() {
		return c.creds.BaseURL
	}
	return ""
}

// signInEnded is the error for a sign-in the server no longer honours.
func signInEnded(reason string) *clierr.Error {
	e := clierr.Auth("your Zebracat sign-in has ended (%s)", reason)
	e.Code = "signed_out"
	e.Hint = "Run `zebracat login` to sign in again."
	return e
}

func (c *Client) setAuth(ctx context.Context, req *http.Request) error {
	if req.URL.Path == PricePath {
		return nil
	}
	if key := c.apiKey(); key != "" {
		req.Header.Set("X-API-KEY", key)
		return nil
	}
	if c.account() {
		if auth.NeedsRefresh(c.creds) {
			if err := c.refresh(ctx, false); err != nil {
				return err
			}
		}
		req.Header.Set("Authorization", "Bearer "+c.creds.AccessToken)
		return nil
	}
	if c.creds.HasAccount() {
		e := clierr.Auth("you are signed in to %s, not to %s", c.creds.BaseURL, c.BaseURL)
		e.Code = "signed_in_elsewhere"
		e.Hint = "Run `zebracat login` for this server, or drop --base-url / ZEBRACAT_BASE_URL."
		return e
	}
	return clierr.Auth("not authenticated")
}

// refresh renews the account sign-in (see auth.Refresh).
func (c *Client) refresh(ctx context.Context, force bool) error {
	err := auth.Refresh(ctx, c.creds, force)
	var re *auth.RefreshError
	if errors.As(err, &re) {
		return signInEnded(re.Reason)
	}
	return err
}

// RawBody is a request body sent as is, with its own content type.
type RawBody struct {
	ContentType string
	Data        []byte
}

// Do issues a request and decodes the JSON body into out (may be nil).
// Returns the parsed body bytes and a *clierr.Error on failure.
func (c *Client) Do(ctx context.Context, method, path string, body any, out any) ([]byte, error) {
	return c.DoWith(ctx, method, path, body, nil, out)
}

// DoWith is Do with extra request headers (e.g. Idempotency-Key).
func (c *Client) DoWith(ctx context.Context, method, path string, body any, headers map[string]string, out any) ([]byte, error) {
	raw, resp, err := c.doOnce(ctx, method, path, body, headers)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && c.account() {
		// The access token was refused before its time (revoked, or the
		// server's clock disagrees): renew it once and try again.
		if rerr := c.refresh(ctx, true); rerr != nil {
			return raw, rerr
		}
		if raw, resp, err = c.doOnce(ctx, method, path, body, headers); err != nil {
			return nil, err
		}
	}
	if resp.StatusCode >= 400 {
		return raw, c.accountWords(apiError(resp.StatusCode, raw, resp.Header))
	}
	if out != nil && len(raw) > 0 {
		if jerr := json.Unmarshal(raw, out); jerr != nil {
			e := clierr.API("the server's answer is not valid JSON (HTTP %d): %v", resp.StatusCode, jerr)
			e.Code, e.Status = "bad_response", resp.StatusCode
			e.RequestID = resp.Header.Get("X-Request-ID")
			return raw, e
		}
	}
	return raw, nil
}

func (c *Client) doOnce(ctx context.Context, method, path string, body any, headers map[string]string) ([]byte, *http.Response, error) {
	var reader io.Reader
	contentType := "application/json"
	if raw, ok := body.(RawBody); ok { // a body sent as is (a multipart upload)
		reader, contentType = bytes.NewReader(raw.Data), raw.ContentType
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, nil, clierr.Usage("could not encode request body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	u := c.BaseURL + path
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return nil, nil, clierr.Usage("bad request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", UserAgent())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if err := c.setAuth(ctx, req); err != nil {
		return nil, nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, nil, clierr.Timeout("request timed out")
		}
		return nil, nil, clierr.Network("network error: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, nil, clierr.Timeout("request timed out while reading the answer")
		}
		return nil, nil, clierr.Network("the connection broke while reading the answer: %v", err)
	}
	return raw, resp, nil
}

func apiError(status int, raw []byte, header http.Header) *clierr.Error {
	// Try the {"error": "...", "error_description": "..."} / {"error": {...}} shapes,
	// plus the typed public-API siblings (type, code, retryable, hint, request_id,
	// field, allowed_values, docs_url, errors).
	var generic map[string]any
	msg := strings.TrimSpace(string(raw))
	html := strings.HasPrefix(msg, "<")
	if html {
		// A proxy/CDN answered with an HTML page instead of JSON.
		switch {
		case status >= 500:
			// nginx/Cloudflare in front of a server that is down or restarting.
			msg = fmt.Sprintf("Zebracat is having trouble right now (HTTP %d). Try again in a minute.", status)
		case status == http.StatusNotFound:
			msg = "this server has no such endpoint: it is not deployed there yet, or the base URL is wrong (ZEBRACAT_BASE_URL / --base-url)"
		default:
			msg = "the server returned a non-JSON response — check your base URL (ZEBRACAT_BASE_URL / --base-url)"
		}
	}
	str := func(k string) string { s, _ := generic[k].(string); return s }
	if json.Unmarshal(raw, &generic) == nil {
		if e, ok := generic["error"].(string); ok {
			msg = e
			if d := str("error_description"); d != "" {
				msg = e + ": " + d
			}
		} else if e, ok := generic["error"].(map[string]any); ok {
			if m, ok := e["message"].(string); ok {
				msg = m
			}
		} else if d := str("detail"); d != "" {
			msg = d
		} else if m := str("message"); m != "" {
			msg = m
		}
	}
	retryAfter := parseRetryAfter(header.Get("Retry-After"))
	if retryAfter == 0 {
		// Studio allowances answer retry_after_s in the body.
		if v, ok := generic["retry_after_s"].(float64); ok && v > 0 {
			retryAfter = time.Duration(v * float64(time.Second))
		}
	}
	requestID := str("request_id")
	if requestID == "" {
		requestID = header.Get("X-Request-ID")
	}

	var e *clierr.Error
	if typ := str("type"); typ != "" {
		// A typed error (PLAN §1.6): the server's own type decides the exit
		// code, and its code, hint and retryable reach stderr verbatim.
		code := str("code")
		if code == "" {
			code = typ
		}
		retryable, _ := generic["retryable"].(bool)
		e = &clierr.Error{
			Exit: clierr.ExitForType(typ), Code: code, Message: msg, Hint: str("hint"),
			Type: typ, Retryable: retryable,
		}
	} else {
		e = untypedError(status, msg)
		if code := str("code"); code != "" {
			e.Code = code
		}
		if h := str("hint"); h != "" {
			e.Hint = h
		}
	}
	e.RequestID, e.Status, e.RetryAfter = requestID, status, retryAfter
	e.Field, e.DocsURL = str("field"), str("docs_url")
	e.TopupURL, e.UpgradeURL = str("topup_url"), str("upgrade_url")
	if status == http.StatusPaymentRequired && str("hint") == "" {
		// The server says where the money comes from: API credit is added on
		// the developers page, plan credits by upgrading.
		switch {
		case e.TopupURL != "" && e.UpgradeURL != "":
			e.Hint = "Add API credit at " + e.TopupURL + ", or upgrade at " + e.UpgradeURL
		case e.TopupURL != "":
			e.Hint = "Add API credit at " + e.TopupURL
		case e.UpgradeURL != "":
			e.Hint = "Upgrade at " + e.UpgradeURL
		}
	}
	if v, ok := generic["allowed_values"].([]any); ok {
		e.AllowedValues = v
	}
	if v, ok := generic["errors"].([]any); ok {
		e.Errors = v
	}
	return e
}

// KeysURL is the developers page: API keys are made and API credit is added
// there (the API's own TOPUP_URL).
const KeysURL = "https://studio.zebracat.ai/developers"

// serverLoginSentences are the two untyped 401 bodies the server's framework
// answers to a missing or refused credential, matched by equality.
var serverLoginSentences = map[string]bool{
	"Authentication failed. Please log in.":         true,
	"Authentication credentials were not provided.": true,
}

// untypedError maps an answer without a "type" (an older server, a proxy, a
// framework default) by its HTTP status, so type and retryable are never empty.
func untypedError(status int, msg string) *clierr.Error {
	var e *clierr.Error
	switch {
	case status == http.StatusUnauthorized:
		e = clierr.Auth("%s", msg)
		e.Code = "authentication_failed"
		if serverLoginSentences[msg] {
			// The dashboard's own words ("Please log in.") mean nothing to a
			// key holder: say what was refused and where keys are made.
			e.Message = "The API key was not accepted."
			e.Hint = "Check ZEBRACAT_API_KEY or run `zebracat auth login`; keys are at " + KeysURL
		}
	case status == http.StatusForbidden:
		// The key was read and is valid; it may not do this. Logging in again
		// does not help, so there is no login hint.
		e = clierr.Auth("%s", msg)
		e.Code, e.Type, e.Hint = "permission_denied", clierr.TypePermission, ""
	case status == http.StatusPaymentRequired:
		e = clierr.APIHint("Add API credit at "+KeysURL, "%s", msg)
		e.Code, e.Type = "insufficient_funds", "insufficient_funds"
	case status == http.StatusNotFound:
		e = clierr.API("API error (%d): %s", status, msg)
		e.Code, e.Type = "not_found", "not_found"
	case status == http.StatusConflict:
		e = clierr.API("API error (%d): %s", status, msg)
		e.Type = "conflict"
	case status == http.StatusTooManyRequests:
		e = clierr.API("API error (%d): %s", status, msg)
		e.Code, e.Type, e.Retryable = "rate_limited", "rate_limited", true
	case status >= 500:
		e = clierr.API("%s", msg)
		if !strings.HasPrefix(msg, "Zebracat is having trouble") {
			e.Message = fmt.Sprintf("API error (%d): %s", status, msg)
		}
		e.Code, e.Type, e.Retryable = "server_error", clierr.TypeUnavailable, true
	default:
		e = clierr.API("API error (%d): %s", status, msg)
	}
	return e
}

// parseRetryAfter reads a Retry-After header: delay-seconds or an HTTP date.
func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// accountWords rewrites the untyped key wording for an account sign-in: a
// refused token is an ended sign-in, and running out of money means the plan's
// credit, not the API balance (a typed server answer keeps its own words).
func (c *Client) accountWords(e *clierr.Error) *clierr.Error {
	if e == nil || !c.account() {
		return e
	}
	switch {
	case e.Code == "authentication_failed" && e.Message == "The API key was not accepted.":
		return signInEnded("the server refused the token")
	case e.Code == "insufficient_funds" && e.Hint == "Add API credit at "+KeysURL:
		e.Hint = "Upgrade your plan or buy credits at " + UpgradeURL
	}
	return e
}

// UpgradeURL is where plan credit is added (the API's own UPGRADE_URL).
const UpgradeURL = "https://studio.zebracat.ai/upgrade"
