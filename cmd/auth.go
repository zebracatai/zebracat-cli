package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/client"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
	"github.com/zebracatai/zebracat-cli/internal/signin"
	"github.com/zebracatai/zebracat-cli/internal/ui"
)

var authCmd = &cobra.Command{
	Use:     "auth",
	Short:   "Log in, log out, and check authentication",
	Example: "  zebracat login\n  zebracat whoami",
}

var authLoginCmd = &cobra.Command{
	Use:     "login",
	Short:   "Sign in with your Zebracat account (or an API key)",
	Long:    loginLong,
	Example: loginExample,
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return runLogin() },
}

// readKey reads the API key: hidden from a terminal, else one line of stdin.
var readKey = func() (string, error) {
	if ui.IsTTY(os.Stdin) {
		fmt.Fprint(os.Stderr, "Enter your Zebracat API key ("+client.KeysURL+"): ")
		b, err := term.ReadPassword(os.Stdin.Fd())
		fmt.Fprintln(os.Stderr)
		return strings.TrimSpace(string(b)), err
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", nil
	}
	return strings.TrimSpace(line), nil
}

// apiKeyLogin checks an API key (from --api-key, stdin, or a hidden prompt)
// against /account and only then saves it. A key that fails the check is
// never written, so the stored key (if any) stays byte for byte.
func apiKeyLogin() error {
	key := strings.TrimSpace(flagAPIKey)
	if key == "" {
		k, err := readKey()
		if err != nil {
			return clierr.Usage("could not read the API key: %v", err)
		}
		key = k
	}
	if key == "" {
		e := clierr.Usage("no API key provided")
		e.Hint = "Paste the key at the prompt, pipe it in (echo \"$KEY\" | zebracat auth login), or set ZEBRACAT_API_KEY."
		return e
	}

	// Check this key and only this key: the flag slot wins over
	// ZEBRACAT_API_KEY and the stored key.
	s, err := settings()
	if err != nil {
		return err
	}
	c := client.New(config.ResolveBaseURL(s), &config.Credentials{}, key)
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	var acct map[string]any
	if _, err := c.Do(ctx, "GET", "/api/v1/public/account", nil, &acct); err != nil {
		ce := asCLIError(err)
		if ce.Exit == clierr.CodeAuth {
			ce.Message = "that API key was rejected: " + ce.Message
		} else {
			ce.Message = "could not check the API key: " + ce.Message
		}
		ce.Hint = strings.TrimSpace(ce.Hint + " Nothing was saved; your stored key (if any) is unchanged.")
		return ce
	}

	replaced, err := signin.StoreKey(key)
	if err != nil {
		return clierr.API("could not save credentials: %v", err)
	}
	signin.Revoke(replaced)
	out := map[string]any{"status": "logged_in", "auth": "api_key", "email": acct["email"]}
	return emit(out, func() {
		ui.Success("Logged in as %v. Key saved to ~/.zebracat/credentials.json", acct["email"])
		if signin.EnvKeySet() {
			ui.Warn("ZEBRACAT_API_KEY is set in your environment and is used before the saved key.")
		}
	})
}

var authLogoutCmd = &cobra.Command{
	Use:     "logout",
	Short:   "Sign out: revoke the account sign-in and remove stored credentials",
	Example: "  zebracat logout",
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return logout() },
}

// logout removes the stored sign-in and says whether the server revoked it.
func logout() error {
	old, err := signin.Clear()
	if err != nil {
		return clierr.API("could not clear credentials: %v", err)
	}
	revoked := signin.Revoke(old)
	return emit(map[string]any{"status": "logged_out", "revoked": revoked}, func() {
		ui.Success("Logged out.")
		if signin.EnvKeySet() {
			ui.Warn("ZEBRACAT_API_KEY is still set in your environment; unset it to stop using that key.")
		}
	})
}

var authStatusCmd = &cobra.Command{
	Use:     "status",
	Short:   "Show how this CLI is signed in (no network call; whoami checks it)",
	Example: "  zebracat auth status --json",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newClient()
		if err != nil {
			return err
		}
		mode := c.AuthMode()
		out := map[string]any{"authenticated": c.IsAuthenticated(), "auth": mode}
		if b := c.Billing(); b != "" {
			out["billing"] = b
		}
		if mode == "none" && c.AccountBase() != "" {
			out["signed_in_to"] = c.AccountBase()
		}
		return emit(out, func() {
			switch {
			case mode == "account":
				ui.Success("Signed in with your Zebracat account (spends plan credit)")
			case c.IsAuthenticated():
				ui.Success("Authenticated (%s)", mode)
			case c.AccountBase() != "":
				ui.Warn("Signed in to %s, not to %s. Run `zebracat login` for this server.", c.AccountBase(), c.BaseURL)
			default:
				ui.Warn("Not signed in. Run `zebracat login` (your Zebracat account or an API key), or set ZEBRACAT_API_KEY.")
			}
		})
	},
}

var authWhoamiCmd = &cobra.Command{
	Use:     "whoami",
	Short:   "Show the signed-in account, its plan, credit left and what pays",
	Example: "  zebracat whoami\n  zebracat whoami --json | jq .account_credit.remaining",
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return whoami() },
}

// whoami reads /account and says which balance this sign-in spends.
func whoami() error {
	c, err := newClient()
	if err != nil {
		return err
	}
	ctx, cancel := ctxTimeout(60 * time.Second)
	defer cancel()
	var acct map[string]any
	if _, err := c.Do(ctx, "GET", "/api/v1/public/account", nil, &acct); err != nil {
		return err
	}
	acct["auth"], acct["billing"] = c.AuthMode(), c.Billing()
	return emit(acct, func() {
		pairs := [][2]string{{"Email", fmt.Sprint(acct["email"])}}
		pairs = append(pairs, [2]string{"Plan", signin.PlanName(acct)})
		if t, ok := acct["active_till"].(string); ok && t != "" {
			if when, err := time.Parse(time.RFC3339, t); err == nil {
				t = when.Format("2 Jan 2006")
			}
			pairs = append(pairs, [2]string{"Plan renews", t})
		}
		if ac, ok := acct["account_credit"].(map[string]any); ok {
			pairs = append(pairs, [2]string{"Plan credit left", fmt.Sprintf("%s of %s", signin.Num(ac["remaining"]), signin.Num(ac["limit"]))})
		}
		pairs = append(pairs, [2]string{"API $ balance", fmt.Sprint(acct["api_dollar_balance"])})
		switch c.AuthMode() {
		case "account":
			pairs = append(pairs, [2]string{"Signed in with", "your account (videos spend plan credit)"})
		case "api_key":
			pairs = append(pairs, [2]string{"Signed in with", "an API key (videos spend the API $ balance)"})
		}
		ui.KV(pairs)
	})
}

// Top-level shortcuts: `zebracat login`, `zebracat logout`, `zebracat whoami`.
var (
	logoutCmd = &cobra.Command{
		Use:     "logout",
		Short:   "Sign out (same as `zebracat auth logout`)",
		Example: authLogoutCmd.Example,
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, args []string) error { return logout() },
	}
	whoamiCmd = &cobra.Command{
		Use:     "whoami",
		Short:   "Show your account, plan and credit left (same as `zebracat auth whoami`)",
		Example: authWhoamiCmd.Example,
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, args []string) error { return whoami() },
	}
)

func init() {
	addLoginFlags(authLoginCmd)
	authCmd.AddCommand(authLoginCmd, authLogoutCmd, authStatusCmd, authWhoamiCmd)
	rootCmd.AddCommand(authCmd, logoutCmd, whoamiCmd)
}
