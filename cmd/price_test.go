package cmd

import (
	"net/http"
	"testing"

	"github.com/zebracatai/zebracat-cli/internal/apitest"
)

func TestVideoPriceNeedsNoSignIn(t *testing.T) {
	srv, _ := setup(t)
	t.Setenv("ZEBRACAT_API_KEY", "")
	r := run(t, "video", "price", "--seconds", "30", "--quality", "quick")
	if r.exit() != 0 {
		t.Fatal(r.stderr)
	}
	c, _ := srv.Last("GET", "/video/price")
	if c.Query != "quality=quick&seconds=30" {
		t.Fatalf("query %v", c.Query)
	}
	t.Setenv("ZEBRACAT_API_KEY", "sk-dummy")
	run(t, "video", "price")
	if c, _ = srv.Last("GET", "/video/price"); c.Header.Get("X-API-KEY") != "" {
		t.Fatal("the key was sent to a route that needs none")
	}
}

func TestPostEditSendsOnlyWhatChanged(t *testing.T) {
	srv, _ := setup(t)
	if r := run(t, "post", "edit", "311"); r.exit() != 2 || srv.Count(http.MethodPatch, "/posts/311") != 0 {
		t.Fatalf("nothing to change: exit %d", r.exit())
	}
	srv.On(http.MethodPatch, "/posts/{scheduling_id}", apitest.Answer{Raw: `{"success":true,"scheduling":{"id":311}}`})
	if r := run(t, "post", "edit", "311", "--caption", "New words"); r.exit() != 0 {
		t.Fatal(r.stderr)
	}
	c, _ := srv.Last(http.MethodPatch, "/posts/311")
	if c.Body["caption"] != "New words" || len(c.Body) != 1 {
		t.Fatalf("body %v", c.Body)
	}
}
