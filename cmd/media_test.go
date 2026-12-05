package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/zebracatai/zebracat-cli/internal/apitest"
)

// A media job answers a media_id; --wait follows GET /media/{media_id} to the
// end, and the POST carries an Idempotency-Key.
func TestMediaJobWaitsOnItsMediaID(t *testing.T) {
	srv, _ := setup(t)
	srv.On("POST", "/clips/generate", apitest.Answer{Status: "202", Raw: `{"media_id":"m1","kind":"clip","status":"queued"}`})
	srv.On("GET", "/media/{media_id}",
		apitest.Answer{Status: "200", Raw: `{"media_id":"m1","kind":"clip","status":"running"}`},
		apitest.Answer{Status: "200", Raw: `{"media_id":"m1","kind":"clip","status":"done","result":{"url":"https://cdata.zebracat.ai/c.mp4"}}`})
	r := run(t, "media", "clip", "a paper boat", "--yes", "--wait")
	post, _ := srv.Last("POST", "/api/v1/public/clips/generate")
	if r.exit() != 0 || post.Header.Get("Idempotency-Key") == "" || r.JSON(t)["status"] != "done" {
		t.Fatalf("exit %d key %q\n%s\n%s", r.exit(), post.Header.Get("Idempotency-Key"), r.stdout, r.stderr)
	}
	if n := srv.Count("GET", "/api/v1/public/media/m1"); n != 2 {
		t.Fatalf("polled %d times", n)
	}

	// Without --wait it answers the job at once.
	srv, _ = setup(t)
	srv.On("POST", "/clips/generate", apitest.Answer{Status: "202", Raw: `{"media_id":"m1","kind":"clip","status":"queued"}`})
	if r := run(t, "media", "clip", "a paper boat", "--yes"); r.exit() != 0 || r.JSON(t)["media_id"] != "m1" || srv.Count("GET", "/api/v1/public/media/m1") != 0 {
		t.Fatalf("no wait: exit %d %s", r.exit(), r.stdout)
	}
}

// --dry-run needs no --yes and sends dry_run; only the flags given are sent.
func TestMediaDryRunNeedsNoYes(t *testing.T) {
	srv, _ := setup(t)
	srv.Handle("/api/v1/public/media/upscale", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"dry_run":true,"valid":true,"credits":3}`))
	})
	r := run(t, "media", "upscale", "--task-id", gapTask, "--dry-run")
	c, _ := srv.Last("POST", "/api/v1/public/media/upscale")
	if r.exit() != 0 || c.Body["dry_run"] != true || c.Body["task_id"] != gapTask {
		t.Fatalf("exit %d body %v %s", r.exit(), c.Body, r.stderr)
	}
	if _, sent := c.Body["target"]; sent {
		t.Fatalf("an unset flag was sent: %v", c.Body)
	}
}

// A tool that works on a file needs one, before any call.
func TestMediaToolNeedsItsSource(t *testing.T) {
	for _, args := range [][]string{
		{"media", "reframe", "--yes"},
		{"media", "clips", "--count", "3", "--yes"},
		{"media", "avatar-talk", "--script", "hi", "--yes"},
		{"media", "upscale", "--url", "not-a-file", "--yes"},
	} {
		srv, _ := setup(t)
		r := run(t, args...)
		if r.exit() != 2 || len(srv.Calls()) != 0 {
			t.Fatalf("%v: exit %d, %d calls", args, r.exit(), len(srv.Calls()))
		}
	}
}

// A local file given to --url is uploaded first and its library url is sent.
func TestMediaLocalFileIsUploadedFirst(t *testing.T) {
	srv, _ := setup(t)
	_, _, _ = linkServer(t, srv, "PUT")
	clip := tmpFile(t, "talk.mp4", mp4Bytes)
	srv.Handle("/api/v1/public/media/transcribe", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	r := run(t, "media", "transcribe", "--url", clip, "--yes")
	c, _ := srv.Last("POST", "/api/v1/public/media/transcribe")
	if r.exit() != 0 || c.Body["url"] != "https://cdata.example.com/u/clip.mp4" {
		t.Fatalf("exit %d body %v %s", r.exit(), c.Body, r.stderr)
	}
}

// `media image` is `image`: the same route, body and wait.
func TestMediaImageIsImage(t *testing.T) {
	var bodies []string
	for _, prefix := range [][]string{{"image"}, {"media", "image"}} {
		srv, _ := setup(t)
		openapiWith(srv, "/api/v1/public/images/generate", "/api/v1/public/media/{media_id}")
		srv.On("POST", "/images/generate", apitest.Answer{Status: "202", Raw: `{"media_id":"m1","kind":"image","status":"queued"}`})
		srv.On("GET", "/media/{media_id}", apitest.Answer{Status: "200", Raw: `{"media_id":"m1","kind":"image","status":"done","result":{"url":"https://cdata.zebracat.ai/i.png"}}`})
		r := run(t, append(prefix, "a red apple", "--aspect", "16:9", "--yes")...)
		c, found := srv.Last("POST", "/api/v1/public/images/generate")
		if r.exit() != 0 || !found || c.Body["prompt"] != "a red apple" || r.JSON(t)["status"] != "done" {
			t.Fatalf("%v: exit %d %s", prefix, r.exit(), r.stderr)
		}
		b, _ := json.Marshal(c.Body)
		bodies = append(bodies, string(b))
	}
	if bodies[0] != bodies[1] {
		t.Fatalf("bodies differ: %s vs %s", bodies[0], bodies[1])
	}
}

// `video edit` without --base-rev reads the rev with a dry run, then applies
// the same ops on it.
func TestVideoEditReadsTheRevFirst(t *testing.T) {
	srv, _ := setup(t)
	path := "/api/v1/public/videos/" + gapTask + "/edits"
	srv.Handle(path, func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b["dry_run"] == true {
			_, _ = w.Write([]byte(`{"dry_run":true,"credits":0,"rev":"r7"}`))
			return
		}
		_, _ = w.Write([]byte(`{"rev":"r8","render":{"status":"queued"}}`))
	})
	r := run(t, "video", "edit", gapTask, "--ops", `[{"op":"change_line","line":2,"text":"Hi"}]`, "--yes")
	calls := srv.Calls()
	if r.exit() != 0 || len(calls) != 2 || calls[0].Body["dry_run"] != true || calls[1].Body["base_rev"] != "r7" || calls[1].Header.Get("Idempotency-Key") == "" {
		t.Fatalf("exit %d calls %+v %s", r.exit(), calls, r.stderr)
	}
	if _, sent := calls[1].Body["dry_run"]; sent {
		t.Fatalf("the apply sent dry_run: %v", calls[1].Body)
	}
	// --ops must be a JSON list.
	if r := run(t, "video", "edit", gapTask, "--ops", `{"op":"captions"}`, "--yes"); r.exit() != 2 {
		t.Fatalf("object ops: exit %d", r.exit())
	}
}

// Deleting for good asks on a terminal and needs --yes off one, before any call.
func TestDeleteNeedsYes(t *testing.T) {
	for _, args := range [][]string{
		{"video", "delete", "42"},
		{"workflow", "delete", "12"},
	} {
		srv, _ := setup(t)
		r := run(t, args...)
		if r.exit() != 2 || r.err.Code != "confirmation_required" || len(srv.Calls()) != 0 {
			t.Fatalf("%v: exit %d %+v", args, r.exit(), r.err)
		}
		srv, _ = setup(t)
		interactive = func() bool { return true }
		var q string
		confirm = func(s string) bool { q = s; return false }
		if r := run(t, args...); r.exit() != 0 || len(srv.Calls()) != 0 || !strings.Contains(q, "for good") {
			t.Fatalf("%v declined: exit %d, %d calls, asked %q", args, r.exit(), len(srv.Calls()), q)
		}
	}
}

// Usage errors in the Library and Workflows commands stop before any call.
func TestLibraryAndWorkflowUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"glossary", "create", "--name", "Brand"},
		{"glossary", "update", "7"},
		{"voice", "design", "save", "m7", "--name", "x"},
		{"avatar", "look", "use", "812", "latest"},
		{"workflow", "get", "abc"},
		{"workflow", "create"},
		{"workflow", "create", "--settings", "{not json"},
		{"workflow", "approve", "12", "maybe", "--yes"},
		{"workflow", "next", "12", "later"},
		{"workflow", "auto-approve", "12", "yes"},
		{"workflow", "approve-all", "--draft", "d-3", "--yes"},
	} {
		srv, _ := setup(t)
		r := run(t, args...)
		if r.exit() != 2 || len(srv.Calls()) != 0 {
			t.Errorf("%v: exit %d, %d calls", args, r.exit(), len(srv.Calls()))
		}
	}
}

// Glossary terms come from --term and --terms-file, one a line.
func TestGlossaryTermsFile(t *testing.T) {
	srv, _ := setup(t)
	srv.Handle("/api/v1/public/glossaries", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	file := tmpFile(t, "terms.txt", []byte("Zebracat\n\n  Bean Co  \n"))
	r := run(t, "glossary", "create", "--name", "Brand", "--term", "Omni", "--terms-file", file)
	c, _ := srv.Last("POST", "/api/v1/public/glossaries")
	if r.exit() != 0 || fmt.Sprint(c.Body["terms"]) != "[Omni Zebracat Bean Co]" {
		t.Fatalf("exit %d body %v %s", r.exit(), c.Body, r.stderr)
	}
}
