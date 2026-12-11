package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/auth"
	"github.com/zebracatai/zebracat-cli/internal/client"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
	"github.com/zebracatai/zebracat-cli/internal/ui"
)

// loginOpts are the flags `login` and `auth login` share.
var loginOpts struct {
	withAPIKey bool
	noBrowser  bool
	web        bool
}

const loginLong = `Sign in with your Zebracat account: a browser page asks you to Allow, and
the CLI is signed in. Videos you make then spend your plan's credit, the
same as on zebracat.ai. Check what you have left with ` + "`zebracat whoami`" + `.

On SSH or a machine with no browser, the CLI prints a link to open on any
device and asks for the code that page shows (--no-browser forces this).

API keys still work and spend the API dollar balance instead: pipe the key
in, pass --with-api-key to paste it, or set ZEBRACAT_API_KEY and skip login.
A key is checked first and saved only when it works. Avoid --api-key: it
stays in your shell history and shows in ps.

One sign-in is stored at a time (~/.zebracat/credentials.json, readable only
by you); signing in one way replaces the other.`

const loginExample = `  zebracat login                       # sign in with your account (browser)
  zebracat login --no-browser          # on SSH: open the link anywhere, paste the code
  zebracat login --with-api-key        # paste an API key instead (hidden)
  echo "$KEY" | zebracat auth login    # read an API key from stdin (CI)
  export ZEBRACAT_API_KEY=...          # or skip login entirely`

func addLoginFlags(c *cobra.Command) {
	c.Flags().BoolVar(&loginOpts.withAPIKey, "with-api-key", false, "Sign in with an API key (pasted hidden, or piped on stdin) instead of your account")
	c.Flags().BoolVar(&loginOpts.noBrowser, "no-browser", false, "Don't open a browser: print the link and paste the code it shows")
	c.Flags().BoolVar(&loginOpts.web, "web", false, "Sign in with your account even when stdin is not a terminal")
}

// runLogin picks the way in. A key given any way (--api-key, --with-api-key,
// or piped on stdin) keeps the old key login, byte for byte; otherwise a
// person at a terminal signs in with the account.
func runLogin() error {
	if loginOpts.withAPIKey || strings.TrimSpace(flagAPIKey) != "" {
		return apiKeyLogin()
	}
	if !loginOpts.web && !ui.IsTTY(os.Stdin) {
		return apiKeyLogin()
	}
	return accountLogin()
}

// openBrowser opens a link (a test swaps it).
var openBrowser = func(u string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", u).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	}
	return exec.Command("xdg-open", u).Start()
}

// headless reports a machine where a browser can't open here: an SSH session,
// or Linux/BSD with no display.
var headless = func() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return true
	}
	switch runtime.GOOS {
	case "darwin", "windows":
		return false
	}
	return os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

// readPasted reads one line (the code) from stdin; a test swaps it for one
// that opens link and reads the code off the page.
var readPasted = func(link string) (string, error) {
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return line, nil
}

// loginWait is how long the browser has to come back.
var loginWait = 5 * time.Minute

func accountLogin() error {
	s, err := settings()
	if err != nil {
		return err
	}
	base := strings.TrimRight(config.ResolveBaseURL(s), "/")
	ctx, cancel := context.WithTimeout(context.Background(), loginWait+time.Minute)
	defer cancel()

	m, err := auth.Discover(ctx, base)
	if err != nil {
		return err
	}
	paste := loginOpts.noBrowser || headless()

	// The client is registered with a loopback URI either way; the paste flow
	// then asks for the server's copy-the-code page instead.
	lb, err := auth.Listen()
	if err != nil {
		return clierr.API("could not open a local port for the browser to come back to: %v", err)
	}
	defer lb.Close()
	clientID, err := auth.Register(ctx, m, lb.RedirectURI)
	if err != nil {
		return err
	}
	verifier, challenge := auth.PKCE()
	state := auth.NewState()
	redirect := lb.RedirectURI
	if paste {
		redirect = auth.OOBRedirect
	}
	link := auth.AuthorizeURL(m, clientID, redirect, state, challenge)

	var code string
	if paste {
		fmt.Fprintf(os.Stderr, "Open this link on any device, sign in to Zebracat and press Allow:\n\n  %s\n\n", link)
		fmt.Fprint(os.Stderr, "Then paste the code it shows here: ")
		line, err := readPasted(link)
		if err != nil {
			return clierr.Usage("no code was pasted; nothing was saved")
		}
		code = auth.ParsePasted(line)
		if code == "" {
			return clierr.Usage("no code was pasted; nothing was saved")
		}
	} else {
		lb.Serve(state)
		if err := openBrowser(link); err != nil {
			fmt.Fprintf(os.Stderr, "Could not open a browser (%v).\n", err)
		}
		fmt.Fprintf(os.Stderr, "Opening your browser to sign in to Zebracat. If it didn't open, go to:\n\n  %s\n\nWaiting for you to press Allow (Ctrl-C to stop)…\n", link)
		wctx, wcancel := context.WithTimeout(ctx, loginWait)
		code, err = lb.Wait(wctx)
		wcancel()
		if err != nil {
			return err
		}
	}

	tok, err := auth.Exchange(ctx, m, clientID, code, verifier, redirect)
	if err != nil {
		if re, ok := err.(*auth.RefreshError); ok {
			e := clierr.Auth("the code was not accepted (%s); nothing was saved", re.Reason)
			e.Hint = "Codes work once and for 5 minutes. Run `zebracat login` again."
			return e
		}
		return err
	}

	creds, err := config.LoadCredentials()
	if err != nil || creds == nil {
		creds = &config.Credentials{}
	}
	old := *creds
	fresh := &config.Credentials{}
	auth.Apply(fresh, tok, m, clientID, base)
	if err := config.SaveCredentials(fresh); err != nil {
		return clierr.API("could not save the sign-in: %v", err)
	}
	// The sign-in this one replaces is dropped on the server too (best effort).
	if old.HasAccount() && old.RefreshToken != tok.RefreshToken {
		rctx, rcancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = auth.Revoke(rctx, old.RevocationEndpoint, old.RefreshToken)
		_ = auth.Revoke(rctx, old.RevocationEndpoint, old.AccessToken)
		rcancel()
	}

	out := map[string]any{"status": "logged_in", "auth": "account", "billing": "plan_credit", "base_url": base, "scope": tok.Scope}
	acct, aerr := accountFacts(fresh, base)
	if aerr == nil {
		for _, k := range []string{"email", "plan_name", "account_credit"} {
			if v, ok := acct[k]; ok {
				out[k] = v
			}
		}
	}
	return emit(out, func() {
		who := fmt.Sprint(out["email"])
		if aerr != nil {
			who = "your account"
		}
		ui.Success("Signed in as %s.", who)
		if aerr == nil {
			ui.Info("%s", creditLine(acct))
		}
		ui.Info("Videos you make here spend your plan's credit. `zebracat whoami` shows what is left.")
		if envAPIKeySet() {
			ui.Warn("ZEBRACAT_API_KEY is set in your environment and is used before this sign-in; unset it to use your account.")
		}
	})
}

// accountFacts reads /account with the account sign-in that was just saved.
func accountFacts(creds *config.Credentials, base string) (map[string]any, error) {
	c := client.New(base, creds, "")
	c.ForceStored = true
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	var acct map[string]any
	_, err := c.Do(ctx, "GET", "/api/v1/public/account", nil, &acct)
	return acct, err
}

// creditLine is "Pro plan · 480 of 600 credits left" from an /account answer.
func creditLine(acct map[string]any) string {
	plan := fmt.Sprint(firstOf(acct, "plan_name", "plan"))
	if plan == "" || plan == "<nil>" {
		plan = "No plan"
	} else {
		plan += " plan"
	}
	ac, _ := acct["account_credit"].(map[string]any)
	if ac == nil {
		return plan
	}
	return fmt.Sprintf("%s · %s of %s credits left", plan, num(ac["remaining"]), num(ac["limit"]))
}

func firstOf(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil && v != "" {
			return v
		}
	}
	return ""
}

// num prints a JSON number without a trailing ".0" (480, 12.5).
func num(v any) string {
	if f, ok := v.(float64); ok {
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", f), "0"), ".")
	}
	return fmt.Sprint(v)
}
