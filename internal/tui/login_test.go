package tui

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/zebracatai/zebracat-cli/internal/apitest"
	"github.com/zebracatai/zebracat-cli/internal/auth/oauthtest"
	"github.com/zebracatai/zebracat-cli/internal/client"
	"github.com/zebracatai/zebracat-cli/internal/config"
	"github.com/zebracatai/zebracat-cli/internal/signin"
)

const signedInBody = `{"email":"me@example.com","plan":"Pro","plan_name":"Pro","account_credit":{"limit":600,"used":120,"remaining":480},"api_dollar_balance":"12.50"}`

// drive runs a command and everything the model answers to it, like the real
// program does, and returns every message.
func drive(m *model, cmd tea.Cmd) []tea.Msg {
	var out []tea.Msg
	for _, msg := range msgs(cmd) {
		if ty := reflect.TypeOf(msg); ty != nil && strings.Contains(ty.PkgPath(), "/bubbles/") {
			continue // a cursor blink asks for the next one for ever
		}
		out = append(out, msg)
		_, next := m.Update(msg)
		out = append(out, drive(m, next)...)
	}
	return out
}

func press(m *model, k tea.KeyType) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: k})
	return cmd
}

// pickKey opens /login and chooses the API key.
func pickKey(m *model) string {
	m.handleSlash("/login", nil)
	press(m, tea.KeyDown)
	return printed(msgs(press(m, tea.KeyEnter)))
}

// allow opens the sign-in page like a person who presses Allow.
func allow(u string) (string, error) {
	resp, err := http.Get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// loginModel is a conversation against the fake API and its sign-in server,
// with stored credentials (nil: signed out). links gets every opened link.
func loginModel(t *testing.T, stored *config.Credentials) (m *model, as *oauthtest.AS, links chan string) {
	t.Helper()
	srv := apitest.New(t)
	as = oauthtest.Mount(srv.Handle, srv.URL)
	account := as.Account(signedInBody)
	srv.Handle("/api/v1/public/account", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("X-API-KEY"), "sk-good") {
			_, _ = w.Write([]byte(signedInBody))
			return
		}
		account(w, r)
	})
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("ZEBRACAT_API_KEY", "")
	if stored != nil {
		if err := config.SaveCredentials(stored); err != nil {
			t.Fatal(err)
		}
	}
	links = make(chan string, 4)
	oldOpen, oldHeadless, oldWait := signin.OpenBrowser, signin.Headless, signin.BrowserWait
	signin.OpenBrowser = func(u string) error { links <- u; return nil }
	signin.Headless = func() bool { return false }
	t.Cleanup(func() { signin.OpenBrowser, signin.Headless, signin.BrowserWait = oldOpen, oldHeadless, oldWait })
	creds, _ := config.LoadCredentials()
	m = newModel(client.New(srv.URL, creds, ""), srv.URL)
	m.width, m.height = 100, 40
	return m, as, links
}

func storedFile(t *testing.T) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".zebracat", "credentials.json"))
	return string(b)
}

// waitBrowser takes /login to the point where it waits for the browser, and
// returns the wait itself.
func waitBrowser(t *testing.T, m *model) (link, out string, wait tea.Cmd) {
	t.Helper()
	m.handleSlash("/login", nil)
	started := find[loginStartedMsg](t, msgs(press(m, tea.KeyEnter)))
	if started.err != nil {
		t.Fatal(started.err)
	}
	_, cmd := m.Update(started)
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("want the opener and the wait, got %T", cmd())
	}
	return started.flow.Link, printed(msgs(batch[0])), batch[1]
}

func portOpen(t *testing.T, link string) bool {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	back, err := url.Parse(u.Query().Get("redirect_uri"))
	if err != nil || back.Hostname() != "127.0.0.1" {
		t.Fatalf("redirect %v %v", back, err)
	}
	c, err := net.DialTimeout("tcp", back.Host, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func TestLoginMenu(t *testing.T) {
	m, _, _ := loginModel(t, nil)
	m.handleSlash("/login", nil)
	v := ansi.Strip(m.View())
	for _, want := range []string{
		"❯ Sign in with your Zebracat account (opens your browser)", "  Enter an API key",
		"plan's credit", "API dollar balance", "esc cancel"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in\n%s", want, v)
		}
	}
	press(m, tea.KeyDown)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "❯ Enter an API key") {
		t.Fatalf("down:\n%s", v)
	}
	press(m, tea.KeyUp)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}) // typing neither chooses nor leaks into the input
	if m.login == nil || m.login.menu.at != 0 || m.in.Value() != "" {
		t.Fatalf("login %+v input %q", m.login, m.in.Value())
	}
	if out := printed(msgs(press(m, tea.KeyEsc))); m.login != nil || !strings.Contains(out, "Cancelled.") {
		t.Fatalf("esc: %q", out)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hi")})
	if m.in.Value() != "hi" {
		t.Fatal("the input must work again after Esc")
	}
	for _, w := range []int{30, 60, 200} {
		m.handleSlash("/login", nil)
		m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		if got := maxWidth(m.liveView()); got > w {
			t.Errorf("width %d: a line of %d", w, got)
		}
		press(m, tea.KeyEsc)
	}
}

func TestLoginWithTheAccount(t *testing.T) {
	m, as, links := loginModel(t, &config.Credentials{APIKey: "sk-good-old"})
	link, out, wait := waitBrowser(t, m)
	if got := <-links; got != link {
		t.Fatalf("opened %q, want %q", got, link)
	}
	if !strings.Contains(out, link) {
		t.Fatalf("the link must be shown whole:\n%s", out)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Waiting for you to press Allow") || !strings.Contains(v, "esc to cancel") {
		t.Fatalf("waiting:\n%s", v)
	}
	go func() { _, _ = allow(link) }()
	out = printed(drive(m, wait))
	for _, want := range []string{"✓ Signed in as me@example.com", "Pro plan · 480 of 600 credits left", "plan's credit"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
	c, _ := config.LoadCredentials()
	if !as.Valid(c.AccessToken) || c.APIKey != "" || m.cl.AuthMode() != "account" || m.login != nil {
		t.Fatalf("mode %s, login %v", m.cl.AuthMode(), m.login)
	}
	if portOpen(t, link) {
		t.Fatal("the local port is still open")
	}

	// Signing in again ends the sign-in it replaces, on the server too.
	link, _, wait = waitBrowser(t, m)
	go func() { _, _ = allow(link) }()
	drive(m, wait)
	if c2, _ := config.LoadCredentials(); as.Valid(c.AccessToken) || !as.Valid(c2.AccessToken) {
		t.Fatal("the replaced sign-in must be revoked, the new one live")
	}
}

func TestLoginWithAKeyReplacesTheAccount(t *testing.T) {
	m, as, _ := loginModel(t, nil)
	link, _, wait := waitBrowser(t, m)
	go func() { _, _ = allow(link) }()
	drive(m, wait)
	old, _ := config.LoadCredentials()

	pickKey(m)
	if !m.askKey {
		t.Fatal("the second choice opens the key field")
	}
	m.key.SetValue("sk-good-new")
	if v := m.View(); strings.Contains(v, "sk-good-new") {
		t.Fatal("the key is on screen")
	}
	out := printed(drive(m, press(m, tea.KeyEnter)))
	c, _ := config.LoadCredentials()
	if !strings.Contains(out, "✓ Signed in") || c.APIKey != "sk-good-new" || c.HasAccount() || as.Valid(old.AccessToken) {
		t.Fatalf("out %q", out)
	}
}

// Esc while the browser is open: the port closes, what was stored stays, and an
// Allow that lands at the same moment is revoked, never stored.
func TestLoginEscWhileWaiting(t *testing.T) {
	for _, k := range []tea.KeyType{tea.KeyEsc, tea.KeyCtrlC} {
		m, _, _ := loginModel(t, &config.Credentials{APIKey: "sk-good"})
		before := storedFile(t)
		link, _, wait := waitBrowser(t, m)
		done := make(chan tea.Msg, 1)
		go func() { done <- wait() }()
		if out := printed(msgs(press(m, k))); !strings.Contains(out, "Cancelled.") {
			t.Fatalf("esc: %q", out)
		}
		select {
		case msg := <-done:
			if out := printed(drive(m, func() tea.Msg { return msg })); out != "" {
				t.Fatalf("after Esc the wait said %q", out)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the wait did not end")
		}
		if portOpen(t, link) || storedFile(t) != before || !m.cl.IsAuthenticated() {
			t.Fatal("Esc must close the port and change nothing")
		}
	}
}

func TestLoginLateAnswerIsRevoked(t *testing.T) {
	m, as, _ := loginModel(t, nil)
	link, _, wait := waitBrowser(t, m)
	go func() { _, _ = allow(link) }()
	late := wait().(loginTokenMsg)
	press(m, tea.KeyEsc)
	drive(m, func() tea.Msg { return late })
	if as.Valid(late.creds.AccessToken) || storedFile(t) != "" || m.cl.IsAuthenticated() {
		t.Fatal("a sign-in that came after Esc must be revoked and dropped")
	}

	// Esc before the link came: the port opened for it is closed.
	m.handleSlash("/login", nil)
	started := find[loginStartedMsg](t, msgs(press(m, tea.KeyEnter)))
	press(m, tea.KeyEsc)
	drive(m, func() tea.Msg { return started })
	if portOpen(t, started.flow.Link) || m.login != nil {
		t.Fatalf("a link that came after Esc must be dropped: port open %v, login %v", portOpen(t, started.flow.Link), m.login != nil)
	}
}

func TestLoginRefusedOrTooLateKeepsTheStoredOne(t *testing.T) {
	m, as, _ := loginModel(t, &config.Credentials{APIKey: "sk-good"})
	before := storedFile(t)
	as.Deny = true
	link, _, wait := waitBrowser(t, m)
	go func() { _, _ = allow(link) }()
	if out := printed(drive(m, wait)); !strings.Contains(out, "you chose Deny") || !strings.Contains(out, "Your current key is kept.") || !strings.Contains(out, "/login") {
		t.Fatalf("deny: %q", out)
	}

	signin.BrowserWait = 50 * time.Millisecond
	link, _, wait = waitBrowser(t, m)
	if out := printed(drive(m, wait)); !strings.Contains(out, "No answer from the browser in time") || strings.Contains(out, "zebracat login") {
		t.Fatalf("timeout: %q", out)
	}
	if portOpen(t, link) || m.login != nil || storedFile(t) != before {
		t.Fatal("a sign-in that failed must close the port and change nothing")
	}

	m.baseURL = "http://127.0.0.1:1"
	m.handleSlash("/login", nil)
	if out := printed(drive(m, press(m, tea.KeyEnter))); !strings.Contains(out, "Not signed in") || storedFile(t) != before {
		t.Fatalf("offline: %q", out)
	}
}

// With no browser here: the link and a field for the code. A wrong code keeps
// the field open; the right one signs in.
func TestLoginWithAPastedCode(t *testing.T) {
	m, as, links := loginModel(t, nil)
	signin.Headless = func() bool { return true }
	m.handleSlash("/login", nil)
	started := find[loginStartedMsg](t, msgs(press(m, tea.KeyEnter)))
	_, cmd := m.Update(started)
	if out := printed(msgs(cmd)); !strings.Contains(out, started.flow.Link) || !strings.Contains(out, "paste the code") {
		t.Fatalf("link: %q", out)
	}
	if len(links) != 0 {
		t.Fatal("no browser may be opened")
	}
	if cmd := press(m, tea.KeyEnter); cmd != nil || m.login.step != loginCode {
		t.Fatal("Enter on an empty field does nothing")
	}
	paste := func(code string) string {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(code)})
		return printed(drive(m, press(m, tea.KeyEnter)))
	}
	if out := paste("nope"); !strings.Contains(out, "wasn't accepted") || m.login == nil || m.login.step != loginCode {
		t.Fatalf("wrong code: %q", out)
	}
	page, err := allow(started.flow.Link)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(page, `class="code">`)
	code, _, _ := strings.Cut(rest, "<")
	if out := paste(code); !strings.Contains(out, "✓ Signed in as me@example.com") {
		t.Fatalf("code: %q", out)
	}
	if c, _ := config.LoadCredentials(); !as.Valid(c.AccessToken) {
		t.Fatal("not stored")
	}

	m.handleSlash("/login", nil)
	drive(m, press(m, tea.KeyEnter))
	before := storedFile(t)
	if out := printed(msgs(press(m, tea.KeyEsc))); !strings.Contains(out, "Cancelled.") || m.login != nil || storedFile(t) != before {
		t.Fatalf("esc in the code field: %q", out)
	}
}

func TestLoginSaysTheEnvironmentKeyStillWins(t *testing.T) {
	m, _, _ := loginModel(t, nil)
	t.Setenv("ZEBRACAT_API_KEY", "sk-good-env")
	link, _, wait := waitBrowser(t, m)
	go func() { _, _ = allow(link) }()
	out := printed(drive(m, wait))
	if !strings.Contains(out, "Signed in as me@example.com") || !strings.Contains(out, "still wins") || m.cl.AuthMode() != "api_key" {
		t.Fatalf("mode %s: %q", m.cl.AuthMode(), out)
	}
}

func TestLogoutRevokesTheAccount(t *testing.T) {
	m, as, _ := loginModel(t, nil)
	link, _, wait := waitBrowser(t, m)
	go func() { _, _ = allow(link) }()
	drive(m, wait)
	c, _ := config.LoadCredentials()
	_, cmd := m.handleSlash("/logout", nil)
	if out := printed(drive(m, cmd)); !strings.Contains(out, "Signed out.") || as.Valid(c.AccessToken) || storedFile(t) != "" {
		t.Fatalf("logout: %q", out)
	}
}

// A link longer than the terminal is printed as one line, so it copies whole,
// and its rows are counted so the input stays at the bottom.
func TestLongLinkIsOneLine(t *testing.T) {
	m := newModel(client.New("http://x", nil, ""), "http://x")
	m.width = 40
	link := "https://example.com/" + strings.Repeat("a", 100)
	if out := printed(msgs(m.sayLink(link))); strings.TrimSpace(ansi.Strip(out)) != link || m.printed != 3 {
		t.Fatalf("rows %d: %q", m.printed, out)
	}
}

// The menu of `zebracat login` on its own.
func TestAskLogin(t *testing.T) {
	a := &askLogin{}
	a.Update(tea.WindowSizeMsg{Width: 80})
	if v := ansi.Strip(a.View()); !strings.Contains(v, "❯ Sign in with your Zebracat account (opens your browser)") || !strings.Contains(v, "Enter an API key") {
		t.Fatalf("menu:\n%s", v)
	}
	a.Update(tea.KeyMsg{Type: tea.KeyDown})
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !a.ok || a.menu.way() != signin.Key || a.View() != "" {
		t.Fatalf("%+v", a)
	}
	a = &askLogin{}
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !a.done || a.ok {
		t.Fatalf("esc: %+v", a)
	}
}
