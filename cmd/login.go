package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/auth"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
	"github.com/zebracatai/zebracat-cli/internal/signin"
	"github.com/zebracatai/zebracat-cli/internal/tui"
	"github.com/zebracatai/zebracat-cli/internal/ui"
)

// loginOpts are the flags `login` and `auth login` share.
var loginOpts struct {
	withAPIKey bool
	noBrowser  bool
	web        bool
}

const loginLong = `At a terminal, login asks how you want to sign in:

  Your Zebracat account   a browser page asks you to Allow; your email and
                          password (or Google) are typed only there. Videos
                          spend your plan's credit, the same as on zebracat.ai.
  An API key              pasted hidden. Videos spend the API dollar balance.

Check what you have left with ` + "`zebracat whoami`" + `.

--web goes straight to the browser. On SSH or a machine with no browser, the
CLI prints a link to open on any device and asks for the code that page shows
(--no-browser forces this).

--with-api-key goes straight to the key, and a key piped in is read without a
question; or set ZEBRACAT_API_KEY and skip login. A key is checked first and
saved only when it works. Avoid --api-key: it stays in your shell history and
shows in ps.

One sign-in is stored at a time (~/.zebracat/credentials.json, readable only
by you); signing in one way replaces the other.`

const loginExample = `  zebracat login                       # choose: your account (browser) or an API key
  zebracat login --web                 # straight to the browser
  zebracat login --no-browser          # on SSH: open the link anywhere, paste the code
  zebracat login --with-api-key        # paste an API key instead (hidden)
  echo "$KEY" | zebracat auth login    # read an API key from stdin (CI)
  export ZEBRACAT_API_KEY=...          # or skip login entirely`

func addLoginFlags(c *cobra.Command) {
	c.Flags().BoolVar(&loginOpts.withAPIKey, "with-api-key", false, "Sign in with an API key (pasted hidden, or piped on stdin), without the menu")
	c.Flags().BoolVar(&loginOpts.noBrowser, "no-browser", false, "Don't open a browser: print the link and paste the code it shows")
	c.Flags().BoolVar(&loginOpts.web, "web", false, "Sign in with your account in the browser, without the menu (also when stdin is not a terminal)")
}

// runLogin picks the way in. A key given any way (--api-key, --with-api-key,
// or piped on stdin) takes the key login, and --web or --no-browser the account
// sign-in; only a person at a terminal who gave no flag is asked.
func runLogin() error {
	if loginOpts.withAPIKey || strings.TrimSpace(flagAPIKey) != "" {
		return apiKeyLogin()
	}
	if !loginOpts.web && !stdinIsTerminal() {
		return apiKeyLogin()
	}
	if loginOpts.web || loginOpts.noBrowser || !mayAskLogin() {
		return accountLogin()
	}
	way, ok, err := askLogin()
	switch {
	case err != nil:
		return clierr.API("could not show the sign-in choices: %v", err)
	case !ok:
		return clierr.Auth("sign-in cancelled; nothing was changed")
	case way == signin.Key:
		return apiKeyLogin()
	}
	return accountLogin()
}

// Tests swap these to stand in for a person at a terminal.
var (
	stdinIsTerminal = func() bool { return ui.IsTTY(os.Stdin) }
	askLogin        = tui.AskLogin
)

// mayAskLogin reports whether the menu may be shown: a person reading human
// output on a terminal that can draw it, and not a CI job with a terminal.
var mayAskLogin = func() bool {
	return interactive() && ui.IsTTY(os.Stderr) && os.Getenv("CI") == "" && os.Getenv("TERM") != "dumb"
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

func accountLogin() error {
	s, err := settings()
	if err != nil {
		return err
	}
	ctx := context.Background()
	flow, err := signin.Start(ctx, config.ResolveBaseURL(s), loginOpts.noBrowser || signin.Headless())
	if err != nil {
		return err
	}
	defer flow.Close()

	var code string
	if flow.Paste {
		fmt.Fprintf(os.Stderr, "Open this link on any device, sign in to Zebracat and press Allow:\n\n  %s\n\n", flow.Link)
		fmt.Fprint(os.Stderr, "Then paste the code it shows here: ")
		if code, err = readPasted(flow.Link); err != nil {
			return clierr.Usage("no code was pasted; nothing was saved")
		}
	} else {
		if err := signin.OpenBrowser(flow.Link); err != nil {
			fmt.Fprintf(os.Stderr, "Could not open a browser (%v).\n", err)
		}
		fmt.Fprintf(os.Stderr, "Opening your browser to sign in to Zebracat. If it didn't open, go to:\n\n  %s\n\nWaiting for you to press Allow (Ctrl-C to stop)…\n", flow.Link)
		if code, err = flow.Code(ctx); err != nil {
			return err
		}
	}

	creds, err := flow.Exchange(code)
	if err != nil {
		if re, ok := err.(*auth.RefreshError); ok {
			e := clierr.Auth("the code was not accepted (%s); nothing was saved", re.Reason)
			e.Hint = "Codes work once and for 5 minutes. Run `zebracat login` again."
			return e
		}
		return err
	}
	replaced, err := signin.Store(creds)
	if err != nil {
		signin.Revoke(creds)
		return clierr.API("could not save the sign-in: %v", err)
	}
	signin.Revoke(replaced)

	out := map[string]any{"status": "logged_in", "auth": "account", "billing": "plan_credit", "base_url": creds.BaseURL, "scope": creds.Scope}
	acct, aerr := signin.Facts(ctx, creds)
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
			ui.Info("%s", signin.CreditLine(acct))
		}
		ui.Info("Videos you make here spend your plan's credit. `zebracat whoami` shows what is left.")
		if signin.EnvKeySet() {
			ui.Warn("%s", signin.EnvKeyWins())
		}
	})
}
