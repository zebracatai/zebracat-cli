// Package signin is the one sign-in behind `zebracat login` and /login in the
// conversation: the two ways in and what each spends, the browser sign-in step
// by step, and storing, replacing and dropping what is stored. The callers only
// draw it.
package signin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/zebracatai/zebracat-cli/internal/auth"
	"github.com/zebracatai/zebracat-cli/internal/client"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
)

// Way is how a person signs in.
type Way int

const (
	Account Way = iota // the browser, with their Zebracat account
	Key                // an API key
)

// Choice is one line of the sign-in menu.
type Choice struct {
	Way    Way
	Label  string
	Spends string // the balance this way spends
}

// Question is what the menu asks.
const Question = "How do you want to sign in?"

// Choices is the menu, the first one preselected.
var Choices = []Choice{
	{Account, "Sign in with your Zebracat account (opens your browser)", "Videos spend your plan's credit, as on zebracat.ai."},
	{Key, "Enter an API key", "Videos spend your API dollar balance (pay as you go)."},
}

// BrowserWait is how long the browser has to come back (a test shortens it).
var BrowserWait = 5 * time.Minute

const (
	callTime = 30 * time.Second // one step's calls to the sign-in server
	dropTime = 10 * time.Second // revoking is best effort
	lockTime = 45 * time.Second // longer than a dead run's lock takes to go stale
)

// OpenBrowser opens a link (a test swaps it).
var OpenBrowser = func(u string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", u)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		c = exec.Command("xdg-open", u)
	}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }() // reaped, since the conversation may stay open for hours
	return nil
}

// Headless reports a machine where a browser can't open here: an SSH session,
// or Linux/BSD with no display (a test swaps it).
var Headless = func() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return true
	}
	switch runtime.GOOS {
	case "darwin", "windows":
		return false
	}
	return os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

// Flow is one account sign-in under way. Nothing is stored until Store.
type Flow struct {
	Link  string // the page where the person signs in and presses Allow
	Paste bool   // that page shows a code to paste, instead of coming back here

	base, clientID, verifier, redirect string
	meta                               *auth.Metadata
	lb                                 *auth.Loopback
}

// Start prepares a sign-in to the API at base and, unless paste, listens on
// 127.0.0.1 for the browser. Close the flow when done with it.
func Start(ctx context.Context, base string, paste bool) (*Flow, error) {
	ctx, cancel := context.WithTimeout(ctx, callTime)
	defer cancel()
	f := &Flow{Paste: paste, base: strings.TrimRight(base, "/")}
	var err error
	if f.meta, err = auth.Discover(ctx, f.base); err != nil {
		return nil, err
	}
	// The client is registered with a loopback URI either way; the paste flow
	// then asks for the server's copy-the-code page instead.
	if f.lb, err = auth.Listen(); err != nil {
		return nil, clierr.API("could not open a local port for the browser to come back to: %v", err)
	}
	if f.clientID, err = auth.Register(ctx, f.meta, f.lb.RedirectURI); err != nil {
		f.Close()
		return nil, err
	}
	var challenge string
	f.verifier, challenge = auth.PKCE()
	state := auth.NewState()
	f.redirect = f.lb.RedirectURI
	if paste {
		f.redirect = auth.OOBRedirect
		f.Close() // nothing comes back here
	} else {
		f.lb.Serve(state)
	}
	f.Link = auth.AuthorizeURL(f.meta, f.clientID, f.redirect, state, challenge)
	return f, nil
}

// Code waits for the browser to come back with the code. It ends with an error
// when the person said no, ctx was cancelled, or BrowserWait ran out.
func (f *Flow) Code(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, BrowserWait)
	defer cancel()
	return f.lb.Wait(ctx)
}

// Exchange trades the code (or what the person pasted) for a sign-in.
func (f *Flow) Exchange(code string) (*config.Credentials, error) {
	code = auth.ParsePasted(code)
	if code == "" {
		return nil, clierr.Usage("no code was pasted; nothing was saved")
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	defer cancel()
	tok, err := auth.Exchange(ctx, f.meta, f.clientID, code, f.verifier, f.redirect)
	if err != nil {
		return nil, err
	}
	creds := &config.Credentials{}
	auth.Apply(creds, tok, f.meta, f.clientID, f.base)
	return creds, nil
}

// Close frees the local port. It may be called more than once.
func (f *Flow) Close() { f.lb.Close() }

// Store saves creds as the one stored sign-in. It holds the credentials lock,
// so a renewal running in another process can't write the old sign-in back over
// it. It returns the account sign-in it replaced, for Revoke (nil when none).
func Store(creds *config.Credentials) (replaced *config.Credentials, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), lockTime)
	defer cancel()
	unlock, err := config.LockCredentials(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	old, _ := config.LoadCredentials() // an unreadable file is replaced
	if err := config.SaveCredentials(creds); err != nil {
		return nil, err
	}
	if old.HasAccount() && old.RefreshToken != creds.RefreshToken {
		return old, nil
	}
	return nil, nil
}

// StoreKey is Store for an API key.
func StoreKey(key string) (replaced *config.Credentials, err error) {
	return Store(&config.Credentials{APIKey: key})
}

// Revoke ends an account sign-in on the server and reports whether the server
// confirmed it. It is best effort.
func Revoke(creds *config.Credentials) bool {
	if !creds.HasAccount() || creds.RevocationEndpoint == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), dropTime)
	defer cancel()
	// The refresh token first: revoking it ends the grant.
	err1 := auth.Revoke(ctx, creds.RevocationEndpoint, creds.RefreshToken)
	err2 := auth.Revoke(ctx, creds.RevocationEndpoint, creds.AccessToken)
	return err1 == nil && err2 == nil
}

// Clear removes what is stored and returns it, for Revoke.
func Clear() (old *config.Credentials, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), dropTime)
	defer cancel()
	// A renewal under way would write the sign-in back; past dropTime the file goes anyway.
	if unlock, err := config.LockCredentials(ctx); err == nil {
		defer unlock()
	}
	old, _ = config.LoadCredentials()
	return old, config.ClearCredentials()
}

// Facts reads /account with the account sign-in that was just stored, whatever
// key the environment holds.
func Facts(ctx context.Context, creds *config.Credentials) (map[string]any, error) {
	own := *creds // a renewal here must not change what the caller is using
	c := client.New(own.BaseURL, &own, "")
	c.ForceStored = true
	ctx, cancel := context.WithTimeout(ctx, callTime)
	defer cancel()
	var acct map[string]any
	_, err := c.Do(ctx, "GET", "/api/v1/public/account", nil, &acct)
	return acct, err
}

// EnvKeySet reports whether ZEBRACAT_API_KEY overrides what is stored.
func EnvKeySet() bool { return strings.TrimSpace(os.Getenv("ZEBRACAT_API_KEY")) != "" }

// EnvKeyWins is the warning after an account sign-in while ZEBRACAT_API_KEY is
// set, with how to unset it.
func EnvKeyWins() string {
	unset := "unset ZEBRACAT_API_KEY"
	if runtime.GOOS == "windows" {
		unset = "Remove-Item Env:ZEBRACAT_API_KEY"
	}
	return "ZEBRACAT_API_KEY is set and still wins: videos spend the API dollar balance.\n" +
		"  To use your account, run `" + unset + "` and start zebracat again."
}

// PlanName is the plan's name in an /account answer ("" when none).
func PlanName(acct map[string]any) string {
	for _, k := range []string{"plan_name", "plan"} {
		if s, _ := acct[k].(string); s != "" {
			return s
		}
	}
	return ""
}

// CreditLine is "Pro plan · 480 of 600 credits left" from an /account answer.
func CreditLine(acct map[string]any) string {
	plan := "No plan"
	if p := PlanName(acct); p != "" {
		plan = p + " plan"
	}
	ac, _ := acct["account_credit"].(map[string]any)
	if ac == nil {
		return plan
	}
	return fmt.Sprintf("%s · %s of %s credits left", plan, Num(ac["remaining"]), Num(ac["limit"]))
}

// Num prints a JSON number without a trailing ".0" (480, 12.5).
func Num(v any) string {
	if f, ok := v.(float64); ok {
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", f), "0"), ".")
	}
	return fmt.Sprint(v)
}
