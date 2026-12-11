package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zebracatai/zebracat-cli/internal/auth"
	"github.com/zebracatai/zebracat-cli/internal/auth/oauthtest"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/config"
)

func server(t *testing.T) (*httptest.Server, *oauthtest.AS) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	as := oauthtest.Mount(func(p string, h http.HandlerFunc) { mux.HandleFunc(p, h) }, srv.URL)
	return srv, as
}

// signIn runs the loopback flow the way `zebracat login` does, with a "browser"
// that follows the authorize redirect to the CLI's listener.
func signIn(t *testing.T, base string) (*auth.Metadata, *config.Credentials) {
	t.Helper()
	ctx := context.Background()
	m, err := auth.Discover(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	lb, err := auth.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer lb.Close()
	id, err := auth.Register(ctx, m, lb.RedirectURI)
	if err != nil {
		t.Fatal(err)
	}
	verifier, challenge := auth.PKCE()
	state := auth.NewState()
	lb.Serve(state)
	resp, err := http.Get(auth.AuthorizeURL(m, id, lb.RedirectURI, state, challenge))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	code, err := lb.Wait(wctx)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := auth.Exchange(ctx, m, id, code, verifier, lb.RedirectURI)
	if err != nil {
		t.Fatal(err)
	}
	c := &config.Credentials{APIKey: "sk-old"}
	auth.Apply(c, tok, m, id, base)
	if err := config.SaveCredentials(c); err != nil {
		t.Fatal(err)
	}
	return m, c
}

// Discovery finds the /api/oauth/ copy when the root one is not routed (bc-dev).
func TestDiscoverFallsBackToTheAPIPath(t *testing.T) {
	srv, _ := server(t)
	m, err := auth.Discover(context.Background(), srv.URL+"/")
	if err != nil || m.TokenEndpoint != srv.URL+"/api/oauth/token" {
		t.Fatalf("%+v %v", m, err)
	}
}

// A token endpoint on another host is refused: tokens never leave the API host.
func TestDiscoverRefusesAnotherHost(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"authorization_endpoint":"https://evil.example/authorize","token_endpoint":"https://evil.example/token"}`))
	}))
	defer srv.Close()
	if _, err := auth.Discover(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "evil.example") {
		t.Fatalf("want a refusal, got %v", err)
	}
}

// The whole loopback flow: register, PKCE, state, code, tokens; the key is
// cleared and the file is 0600.
func TestLoopbackSignIn(t *testing.T) {
	srv, as := server(t)
	_, c := signIn(t, srv.URL)
	if c.APIKey != "" || !c.HasAccount() || !as.Valid(c.AccessToken) || c.BaseURL != srv.URL {
		t.Fatalf("creds %+v", c)
	}
	if c.ExpiresAt.Sub(time.Now()) < 23*time.Hour {
		t.Fatalf("expires %v", c.ExpiresAt)
	}
	st, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".zebracat", "credentials.json"))
	if err != nil || (st.Mode().Perm() != 0o600 && os.PathSeparator == '/') {
		t.Fatalf("mode %v %v", st, err)
	}
}

// A redirect with someone else's state is not taken; Deny is an auth error.
func TestLoopbackStateAndDeny(t *testing.T) {
	srv, as := server(t)
	ctx := context.Background()
	m, _ := auth.Discover(ctx, srv.URL)
	lb, _ := auth.Listen()
	defer lb.Close()
	id, _ := auth.Register(ctx, m, lb.RedirectURI)
	lb.Serve("right-state")

	resp, _ := http.Get(lb.RedirectURI + "?code=stolen&state=wrong")
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("wrong state answered %d", resp.StatusCode)
	}

	as.Deny = true
	_, challenge := auth.PKCE()
	resp, _ = http.Get(auth.AuthorizeURL(m, id, lb.RedirectURI, "right-state", challenge))
	resp.Body.Close()
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	code, err := lb.Wait(wctx)
	ce, _ := err.(*clierr.Error)
	if code != "" || ce == nil || ce.Exit != clierr.CodeAuth || !strings.Contains(ce.Message, "Deny") {
		t.Fatalf("code %q err %v", code, err)
	}
}

// Paste flow: the OOB page's code, pasted alone or as a callback URL.
func TestParsePasted(t *testing.T) {
	for in, want := range map[string]string{
		"  abc123 \n": "abc123",
		"http://127.0.0.1:5555/callback?code=xyz&state=s": "xyz",
	} {
		if got := auth.ParsePasted(in); got != want {
			t.Errorf("%q -> %q", in, got)
		}
	}
}

// Refresh renews a token about to end and saves the new pair.
func TestRefreshRenewsAndSaves(t *testing.T) {
	srv, as := server(t)
	_, c := signIn(t, srv.URL)
	old := c.AccessToken
	c.ExpiresAt = time.Now().Add(time.Minute) // inside the 2-minute skew
	_ = config.SaveCredentials(c)
	if !auth.NeedsRefresh(c) {
		t.Fatal("a token one minute from its end should refresh")
	}
	if err := auth.Refresh(context.Background(), c, false); err != nil {
		t.Fatal(err)
	}
	disk, _ := config.LoadCredentials()
	if c.AccessToken == old || disk.AccessToken != c.AccessToken || !as.Valid(c.AccessToken) || as.Refreshes != 1 {
		t.Fatalf("refresh: %+v refreshes %d", c, as.Refreshes)
	}
}

// Eight CLI runs that all find the token stale refresh once between them: the
// lock and the re-read stop a second use of the same refresh token, which the
// server answers by revoking the whole sign-in.
func TestParallelRefreshesSendOne(t *testing.T) {
	srv, as := server(t)
	_, c := signIn(t, srv.URL)
	c.ExpiresAt = time.Now().Add(-time.Minute)
	_ = config.SaveCredentials(c)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	tokens := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mine, _ := config.LoadCredentials() // each run read the file before any refresh
			mine.AccessToken, mine.RefreshToken, mine.ExpiresAt = c.AccessToken, c.RefreshToken, c.ExpiresAt
			if err := auth.Refresh(context.Background(), mine, false); err != nil {
				errs <- err
				return
			}
			tokens <- mine.AccessToken
		}()
	}
	wg.Wait()
	close(errs)
	close(tokens)
	for err := range errs {
		t.Errorf("refresh: %v", err)
	}
	seen := map[string]bool{}
	for tok := range tokens {
		seen[tok] = true
	}
	if as.Refreshes != 1 || as.Reuses != 0 || len(seen) != 1 {
		t.Fatalf("refreshes %d reuses %d distinct tokens %d", as.Refreshes, as.Reuses, len(seen))
	}
	for tok := range seen {
		if !as.Valid(tok) {
			t.Fatal("the shared token is not live")
		}
	}
}

// A refused refresh (revoked on the server) is a RefreshError: sign in again.
func TestRefreshAfterRevokeEndsTheSignIn(t *testing.T) {
	srv, _ := server(t)
	m, c := signIn(t, srv.URL)
	if err := auth.Revoke(context.Background(), m.RevocationEndpoint, c.RefreshToken); err != nil {
		t.Fatal(err)
	}
	err := auth.Refresh(context.Background(), c, true)
	if _, ok := err.(*auth.RefreshError); !ok {
		t.Fatalf("want RefreshError, got %v", err)
	}
}

// A stale lock left by a run that died is taken over.
func TestStaleLockIsTakenOver(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, _ := config.Dir()
	p := filepath.Join(dir, "credentials.lock")
	_ = os.WriteFile(p, nil, 0o600)
	old := time.Now().Add(-time.Minute)
	_ = os.Chtimes(p, old, old)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	unlock, err := config.LockCredentials(ctx)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("lock not released")
	}
}
