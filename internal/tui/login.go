// /login: the choice between the account and an API key, then the account
// sign-in while the conversation stays alive. The steps themselves are
// internal/signin, shared with `zebracat login`.
package tui

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/zebracatai/zebracat-cli/internal/auth"
	"github.com/zebracatai/zebracat-cli/internal/client"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
	"github.com/zebracatai/zebracat-cli/internal/signin"
)

// ---- the menu ---------------------------------------------------------------

// loginMenu is the two ways to sign in, drawn the same in the conversation and
// by `zebracat login`.
type loginMenu struct{ at int }

// key moves the highlight; done is true once the person chose or cancelled.
func (l *loginMenu) key(msg tea.KeyMsg) (done, ok bool) {
	switch msg.Type {
	case tea.KeyUp, tea.KeyShiftTab:
		l.at = (l.at + len(signin.Choices) - 1) % len(signin.Choices)
	case tea.KeyDown, tea.KeyTab:
		l.at = (l.at + 1) % len(signin.Choices)
	case tea.KeyEnter:
		return true, true
	case tea.KeyEsc, tea.KeyCtrlC:
		return true, false
	}
	return false, false
}

func (l loginMenu) way() signin.Way { return signin.Choices[l.at].Way }

func (l loginMenu) view(width int) string {
	lines := []string{ansi.Wrap(signin.Question, width, ""), ""}
	for i, c := range signin.Choices {
		if i == l.at {
			lines = append(lines, hangAt(width, stKey.Render("❯ "), stKey.Render(c.Label)))
		} else {
			lines = append(lines, hangAt(width, "  ", c.Label))
		}
		lines = append(lines, hangAt(width, "  ", stMuted.Render(c.Spends)))
	}
	return strings.Join(lines, "\n")
}

const loginMenuKeys = "↑↓ enter choose · esc cancel"

// askLogin is the menu alone, for `zebracat login`.
type askLogin struct {
	menu     loginMenu
	width    int
	done, ok bool
}

func (a *askLogin) Init() tea.Cmd { return nil }

func (a *askLogin) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
	case tea.KeyMsg:
		if a.done, a.ok = a.menu.key(msg); a.done {
			return a, tea.Quit
		}
	}
	return a, nil
}

func (a *askLogin) View() string {
	if a.done {
		return ""
	}
	w := a.width - 1
	if w < 20 {
		w = 79
	}
	return a.menu.view(w) + "\n\n" + stMuted.Render(ansi.Truncate("  "+loginMenuKeys, w, "…")) + "\n"
}

// AskLogin shows the menu on stderr and returns the way picked; ok is false
// when the person cancelled.
func AskLogin() (way signin.Way, ok bool, err error) {
	applyColorEnv()
	a := &askLogin{}
	if _, err := tea.NewProgram(a, tea.WithOutput(os.Stderr)).Run(); err != nil {
		return 0, false, err
	}
	return a.menu.way(), a.ok, nil
}

// ---- the sign-in in the conversation ------------------------------------------

type loginStep int

const (
	loginChoosing loginStep = iota // the menu
	loginStarting                  // asking the server for a link
	loginBrowser                   // waiting for Allow in the browser
	loginCode                      // waiting for the code to be pasted
	loginChecking                  // trading the pasted code
	loginSaving                    // storing the sign-in: past the point of cancelling
)

// login is one /login under way (nil when none). Its messages carry it, so an
// answer that comes after Esc is recognised and dropped.
type login struct {
	step   loginStep
	menu   loginMenu
	flow   *signin.Flow
	code   textinput.Model
	since  time.Time
	ctx    context.Context
	cancel context.CancelFunc
}

type loginStartedMsg struct {
	l    *login
	flow *signin.Flow
	err  error
}

type loginTokenMsg struct { // the browser came back, or the pasted code was traded
	l     *login
	creds *config.Credentials
	err   error
}

type browserFailedMsg struct{ l *login }

type loginStoredMsg struct {
	l        *login
	creds    *config.Credentials
	replaced *config.Credentials
	err      error
}

type loginFactsMsg struct { // the account that just signed in, and what it has left
	cl   *client.Client
	acct map[string]any
	err  error
}

func (m *model) openLogin() {
	m.login = &login{}
	m.in.Blur()
}

func (m *model) closeLogin() {
	if m.login.cancel != nil {
		m.login.cancel()
	}
	m.login = nil
	m.in.Focus()
}

// loginKey takes every key while /login is open.
func (m *model) loginKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	l := m.login
	if l.step == loginSaving {
		return m, nil
	}
	if msg.Type == tea.KeyEsc || msg.Type == tea.KeyCtrlC {
		m.closeLogin()
		return m, m.note("Cancelled.")
	}
	switch l.step {
	case loginChoosing:
		if done, _ := l.menu.key(msg); !done {
			return m, nil
		}
		if l.menu.way() == signin.Key {
			m.closeLogin()
			return m.askForKey()
		}
		return m, m.startLogin()
	case loginCode:
		if msg.Type != tea.KeyEnter {
			var cmd tea.Cmd
			l.code, cmd = l.code.Update(msg)
			return m, cmd
		}
		code := strings.TrimSpace(l.code.Value())
		if code == "" {
			return m, nil
		}
		l.code.Reset()
		l.step, l.since = loginChecking, m.now()
		return m, func() tea.Msg {
			creds, err := l.flow.Exchange(code)
			return loginTokenMsg{l, creds, err}
		}
	}
	return m, nil
}

// askForKey opens the hidden API-key field.
func (m *model) askForKey() (tea.Model, tea.Cmd) {
	ask := "Paste your Zebracat API key and press Enter. Create one at " + stKey.Render(client.KeysURL) + "."
	if m.cl.IsAuthenticated() && !m.keyRejected {
		ask = "Paste the API key to use instead and press Enter (Esc cancels). It replaces the saved sign-in only if it works."
	}
	m.askKey = true
	m.in.Blur()
	return m, tea.Sequence(m.assistant(ask), m.key.Focus())
}

func (m *model) startLogin() tea.Cmd {
	l := m.login
	l.step, l.since = loginStarting, m.now()
	l.ctx, l.cancel = context.WithCancel(context.Background())
	base := m.baseURL
	return func() tea.Msg {
		flow, err := signin.Start(l.ctx, base, signin.Headless())
		return loginStartedMsg{l, flow, err}
	}
}

func (m *model) onLoginStarted(msg loginStartedMsg) (tea.Model, tea.Cmd) {
	l := msg.l
	if m.login != l { // cancelled meanwhile
		return m, func() tea.Msg {
			if msg.flow != nil {
				msg.flow.Close()
			}
			return nil
		}
	}
	if msg.err != nil {
		return m, m.loginFailed(msg.err)
	}
	l.flow, l.since = msg.flow, m.now()
	if l.flow.Paste {
		l.step = loginCode
		l.code = textinput.New()
		l.code.Prompt = ""
		l.code.Placeholder = "Paste the code and press Enter"
		return m, tea.Sequence(
			m.assistant("Open this link on any device, sign in to Zebracat and press Allow. Then paste the code it shows here."),
			m.sayLink(l.flow.Link), l.code.Focus())
	}
	l.step = loginBrowser
	return m, tea.Batch(
		tea.Sequence(
			m.assistant("Opening your browser to sign in to Zebracat. If it didn't open, go to:"),
			m.sayLink(l.flow.Link),
			func() tea.Msg {
				if signin.OpenBrowser(l.flow.Link) != nil {
					return browserFailedMsg{l}
				}
				return nil
			}),
		func() tea.Msg {
			defer l.flow.Close()
			code, err := l.flow.Code(l.ctx)
			if err != nil {
				return loginTokenMsg{l: l, err: err}
			}
			creds, err := l.flow.Exchange(code)
			return loginTokenMsg{l, creds, err}
		})
}

func (m *model) onLoginToken(msg loginTokenMsg) (tea.Model, tea.Cmd) {
	l := msg.l
	if m.login != l { // cancelled while the server answered: the sign-in is not kept
		return m, revokeCmd(msg.creds)
	}
	if msg.err != nil {
		if _, refused := msg.err.(*auth.RefreshError); refused && l.step == loginChecking {
			l.step = loginCode
			return m, m.sayErr("That code wasn't accepted. Nothing was changed.",
				"Paste it again, or press Esc and /login for a new link (a code works once, for 5 minutes).")
		}
		return m, m.loginFailed(msg.err)
	}
	l.step = loginSaving
	return m, func() tea.Msg {
		replaced, err := signin.Store(msg.creds)
		return loginStoredMsg{l, msg.creds, replaced, err}
	}
}

func (m *model) onLoginStored(msg loginStoredMsg) (tea.Model, tea.Cmd) {
	m.closeLogin()
	if msg.err != nil {
		return m, tea.Batch(revokeCmd(msg.creds),
			m.sayErr("Couldn't save the sign-in: "+msg.err.Error()+". "+m.kept(), "Check your ~/.zebracat folder, then /login again."))
	}
	m.cl = client.New(m.baseURL, msg.creds, "")
	m.acct, m.keyRejected = nil, false
	m.busy = true
	cl := m.cl
	return m, tea.Batch(revokeCmd(msg.replaced), func() tea.Msg {
		acct, err := signin.Facts(context.Background(), msg.creds)
		return loginFactsMsg{cl, acct, err}
	})
}

func (m *model) onLoginFacts(msg loginFactsMsg) (tea.Model, tea.Cmd) {
	if m.cl != msg.cl { // signed out or in another way meanwhile
		return m, nil
	}
	m.busy = false
	who, left := "your account", ""
	if msg.err == nil {
		a := accountOf(msg.acct)
		if a.email != "" {
			who = clean(a.email)
		}
		left = clean(signin.CreditLine(msg.acct))
		if m.cl.AuthMode() == "account" {
			m.acct = a
		}
	}
	out := []tea.Cmd{m.say(stOK.Render("✓ ") + "Signed in as " + who)}
	if left != "" {
		out = append(out, m.note(left))
	}
	out = append(out, m.note("Videos you make here spend your plan's credit."))
	if signin.EnvKeySet() {
		out[len(out)-1] = m.note(signin.EnvKeyWins())
		out = append(out, m.refreshAccount()) // the footer shows the key's account
	}
	return m, tea.Sequence(out...)
}

// loginFailed ends /login with what went wrong. What was stored is untouched.
func (m *model) loginFailed(err error) tea.Cmd {
	m.closeLogin()
	what, fix := err.Error(), "/login to try again, or to use an API key instead."
	if ce, ok := err.(*clierr.Error); ok {
		switch {
		case ce.Code == "network_error":
			what, fix = "Can't reach Zebracat right now", "Check your internet connection, then /login again."
		case ce.Exit == clierr.CodeTimeout:
			what = "No answer from the browser in time"
		}
	}
	what = strings.TrimSuffix(what, "; nothing was saved")
	return m.sayErr("Not signed in: "+what+". "+m.kept(), fix)
}

// kept says what a sign-in that didn't work left in place.
func (m *model) kept() string {
	switch {
	case !m.cl.IsAuthenticated():
		return "Nothing was saved."
	case m.cl.AuthMode() == "account":
		return "Your current sign-in is kept."
	}
	return "Your current key is kept."
}

// revokeCmd ends a sign-in nobody uses any more on the server (nil: nothing to do).
func revokeCmd(creds *config.Credentials) tea.Cmd {
	if !creds.HasAccount() {
		return nil
	}
	return func() tea.Msg {
		signin.Revoke(creds)
		return nil
	}
}

// loginView is what /login shows above the input: the menu, or what it waits for.
func (m *model) loginView() string {
	l := m.login
	verb := ""
	switch l.step {
	case loginChoosing:
		return l.menu.view(m.cols()) + "\n"
	case loginStarting:
		verb = "Getting a sign-in link"
	case loginBrowser:
		verb = "Waiting for you to press Allow in the browser"
	case loginChecking:
		verb = "Checking the code"
	case loginSaving:
		verb = "Signing in"
	default:
		return ""
	}
	tail := ""
	if l.step != loginSaving {
		tail = stMuted.Render(" (" + clock(m.now().Sub(l.since)) + " · esc to cancel)")
	}
	return m.fit(m.sp.View()+" "+stKey.Render(verb+"…")+tail) + "\n"
}

func (l *login) hints() []string {
	switch l.step {
	case loginChoosing:
		return strings.Split(loginMenuKeys, " · ")
	case loginCode:
		return []string{"enter send the code", "esc cancel"}
	case loginSaving:
		return []string{"signing in"}
	}
	return []string{"esc cancel"}
}
