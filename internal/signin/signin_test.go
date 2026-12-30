package signin

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/zebracatai/zebracat-cli/internal/config"
)

func home(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
}

func grant(token string) *config.Credentials {
	return &config.Credentials{AccessToken: token, RefreshToken: "r-" + token, BaseURL: "https://api.example", TokenEndpoint: "https://api.example/token"}
}

// A renewal that holds the lock finishes first, so it can't write the old
// sign-in back over the new one.
func TestStoreWaitsForTheLock(t *testing.T) {
	home(t)
	unlock, err := config.LockCredentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stored := make(chan *config.Credentials, 1)
	go func() {
		old, err := Store(grant("new"))
		if err != nil {
			t.Error(err)
		}
		stored <- old
	}()
	time.Sleep(150 * time.Millisecond)
	if err := config.SaveCredentials(grant("renewed")); err != nil {
		t.Fatal(err)
	}
	unlock()
	if old := <-stored; old == nil || old.AccessToken != "renewed" {
		t.Fatalf("replaced %+v, want the renewed sign-in", old)
	}
	if c, _ := config.LoadCredentials(); c.AccessToken != "new" {
		t.Fatal("the new sign-in was overwritten")
	}
}

func TestStoreKeyKeepsNothingElse(t *testing.T) {
	home(t)
	if _, err := Store(grant("a")); err != nil {
		t.Fatal(err)
	}
	old, err := StoreKey("sk-x")
	c, _ := config.LoadCredentials()
	if err != nil || old == nil || c.APIKey != "sk-x" || c.HasAccount() {
		t.Fatalf("err %v, replaced %v", err, old != nil)
	}
	if old, err := StoreKey("sk-y"); err != nil || old != nil {
		t.Fatalf("a key replaces no account: %v %v", old != nil, err)
	}
	if old, err := Clear(); err != nil || old.APIKey != "sk-y" {
		t.Fatalf("clear: %v", err)
	}
	if c, _ := config.LoadCredentials(); c != nil && c.APIKey != "" {
		t.Fatal("still stored")
	}
}

func TestCreditLine(t *testing.T) {
	for want, acct := range map[string]map[string]any{
		"Pro plan · 480 of 600 credits left": {"plan_name": "Pro", "account_credit": map[string]any{"remaining": 480.0, "limit": 600.0}},
		"Pro plan · 12.5 of 20 credits left": {"plan": "Pro", "account_credit": map[string]any{"remaining": 12.5, "limit": 20.0}},
		"No plan":                            {"email": "me@example.com"},
	} {
		if got := CreditLine(acct); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
