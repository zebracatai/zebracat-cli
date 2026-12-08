package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zebracatai/zebracat-cli/internal/apitest"
	"github.com/zebracatai/zebracat-cli/internal/attach"
)

const gapTask = "7c1e9b2a-4f0d-4c55-9a1e-3d2f6b8a9c01"

// #12: a wait survives failed polls (a 502 HTML page, a 503) and keeps going
// with backoff until the video is done.
func TestWaitSurvivesTwoFailedPolls(t *testing.T) {
	srv, clk := setup(t)
	srv.On("GET", "/videos/{task_id}",
		apitest.Answer{Status: "502", Raw: "<html>Bad Gateway</html>"},
		apitest.Answer{Status: "503", Raw: `{"error":"busy","code":"unavailable"}`},
		apitest.Answer{Example: "completed"})
	r := run(t, "video", "status", gapTask, "--wait")
	if r.exit() != 0 || r.JSON(t)["phase"] != "completed" {
		t.Fatalf("exit %d %s %s", r.exit(), r.stdout, r.stderr)
	}
	if len(clk.sleeps) != 2 || clk.sleeps[1] <= clk.sleeps[0] {
		t.Fatalf("backoff sleeps %v", clk.sleeps)
	}
	// A real error (a 401) still ends the wait at once, with no more sleeps.
	n := len(clk.sleeps)
	srv.On("GET", "/videos/{task_id}", apitest.Answer{Status: "401", Raw: `{"error":"Invalid API key.","code":"invalid_api_key","type":"authentication"}`})
	if r := run(t, "video", "status", gapTask, "--wait"); r.exit() != 3 || len(clk.sleeps) != n {
		t.Fatalf("401: exit %d %+v sleeps %v", r.exit(), r.err, clk.sleeps)
	}
}

// fileServer serves the "finished MP4" and records whether the key reached it.
func fileServer(t *testing.T, srv *apitest.Server, body string) (url string, sawKey *bool) {
	t.Helper()
	saw := false
	srv.Handle("/files/v.mp4", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != "" {
			saw = true
		}
		_, _ = w.Write([]byte(body))
	})
	return srv.URL + "/files/v.mp4", &saw
}

// G14 + #18: download goes through /videos/{id}/download, reads the redirect
// without sending the key to the file host, writes the whole file, answers
// {task_id, path, bytes}, and keeps an existing file unless --force.
func TestDownloadUsesTheVideosRoute(t *testing.T) {
	srv, _ := setup(t)
	mp4, sawKey := fileServer(t, srv, "MP4DATA")
	srv.Handle("/api/v1/public/videos/"+gapTask+"/download", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, mp4, http.StatusFound)
	})
	dest := filepath.Join(t.TempDir(), "out.mp4")
	r := run(t, "video", "download", gapTask, "-o", dest)
	if r.exit() != 0 {
		t.Fatalf("exit %d %s", r.exit(), r.stderr)
	}
	out := r.JSON(t)
	if out["path"] != dest || out["bytes"] != float64(7) {
		t.Fatalf("out %v", out)
	}
	if b, _ := os.ReadFile(dest); string(b) != "MP4DATA" || *sawKey {
		t.Fatalf("file %q, key sent to the file host: %v", b, *sawKey)
	}
	if r := run(t, "video", "download", gapTask, "-o", dest); r.exit() != 2 || r.err.Code != "file_exists" {
		t.Fatalf("existing file: exit %d %+v", r.exit(), r.err)
	}
	if r := run(t, "video", "download", gapTask, "-o", dest, "--force"); r.exit() != 0 {
		t.Fatalf("--force: exit %d", r.exit())
	}
	// Without -o it prints the URL; -o <folder> saves <task_id>.mp4 there.
	if r := run(t, "video", "download", gapTask); r.JSON(t)["video_url"] != mp4 {
		t.Fatalf("url: %s", r.stdout)
	}
	dir := t.TempDir()
	if r := run(t, "video", "download", gapTask, "-o", dir); r.exit() != 0 {
		t.Fatalf("folder: exit %d", r.exit())
	}
	if _, err := os.Stat(filepath.Join(dir, gapTask+".mp4")); err != nil {
		t.Fatal(err)
	}
}

// A server without /videos/{id}/download: the old route's redirect is used.
func TestDownloadFallsBackToTheOldRoute(t *testing.T) {
	srv, _ := setup(t)
	mp4, _ := fileServer(t, srv, "OLD")
	srv.On("GET", "/videos/{task_id}/download", apitest.Answer{Status: "404", Raw: `{"error":"Not found.","code":"not_found"}`})
	srv.On("GET", "/video/{task_id}/download", apitest.Answer{Status: "302", Raw: " ", Header: map[string]string{"Location": mp4}})
	if r := run(t, "video", "download", gapTask); r.exit() != 0 || r.JSON(t)["video_url"] != mp4 {
		t.Fatalf("exit %d %s %s", r.exit(), r.stdout, r.stderr)
	}
}

// #18: a cut connection leaves no file and no temporary file behind.
func TestDownloadCutLeavesNoFile(t *testing.T) {
	srv, _ := setup(t)
	srv.Handle("/files/cut.mp4", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("only a little"))
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	})
	srv.Handle("/api/v1/public/videos/"+gapTask+"/download", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/files/cut.mp4", http.StatusFound)
	})
	dir := t.TempDir()
	dest := filepath.Join(dir, "out.mp4")
	r := run(t, "video", "download", gapTask, "-o", dest)
	if r.exit() == 0 {
		t.Fatal("a cut download succeeded")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("left behind: %v", ents)
	}
}

// #4: voice list answers 50 compact rows by default (well under 100 KB) out of
// the nested catalog; --search narrows it, --all lists everything.
func TestVoiceListIsSmallByDefault(t *testing.T) {
	srv, _ := setup(t)
	data := map[string]any{}
	for l := 0; l < 20; l++ {
		lang := fmt.Sprintf("lang%02d", l)
		regions := map[string]any{}
		var vs []any
		for i := 0; i < 100; i++ {
			vs = append(vs, map[string]any{"voice_id": fmt.Sprintf("%s-%d", lang, i), "name": fmt.Sprintf("Voice %d", i),
				"gender": "female", "accent": "neutral", "description": strings.Repeat("calm warm narration ", 20),
				"labels": map[string]any{"big": strings.Repeat("x", 500)}})
		}
		vs[7].(map[string]any)["description"] = "a pirate captain"
		regions["Region"] = vs
		data[lang] = regions
	}
	raw, _ := json.Marshal(map[string]any{"data": data})
	srv.On("GET", "/voices", apitest.Answer{Status: "200", Raw: string(raw)})

	r := run(t, "voice", "list")
	out := r.JSON(t)
	if r.exit() != 0 || out["count"] != float64(50) || out["total"] != float64(2000) || len(r.stdout) > 100_000 {
		t.Fatalf("exit %d count %v total %v size %d", r.exit(), out["count"], out["total"], len(r.stdout))
	}
	first := out["voices"].([]any)[0].(map[string]any)
	if first["language"] != "lang00" || first["region"] != "Region" || first["labels"] != nil {
		t.Fatalf("row %v", first)
	}
	if out := run(t, "voice", "list", "--search", "pirate captain").JSON(t); out["total"] != float64(20) {
		t.Fatalf("search total %v", out["total"])
	}
	if out := run(t, "voice", "list", "--all").JSON(t); out["count"] != float64(2000) || out["truncated"] != false {
		t.Fatalf("--all count %v", out["count"])
	}
}

func tmpFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// mp4Bytes is the start of an MP4 file (an ftyp box).
var mp4Bytes = append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 2, 0, 'i', 's', 'o', 'm', 'm', 'p', '4', '1'}, bytes.Repeat([]byte{1}, 64)...)

// linkServer answers POST /uploads/link and takes the file at the link.
func linkServer(t *testing.T, srv *apitest.Server, method string) (got *[]byte, sawKey *bool, linkBody *map[string]any) {
	t.Helper()
	var data []byte
	var key bool
	var lb map[string]any
	srv.Handle(attach.LinkRoute, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&lb)
		_, _ = fmt.Fprintf(w, `{"upload_url":%q,"url":"https://cdata.example.com/u/clip.mp4","method":%q}`, srv.URL+"/put/abc", method)
	})
	srv.Handle("/put/abc", func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("X-API-KEY") != ""
		if r.Method == "PUT" {
			data, _ = io.ReadAll(r.Body)
		} else {
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(r.Body, params["boundary"])
			for p, err := mr.NextPart(); err == nil; p, err = mr.NextPart() {
				if p.FormName() == "file" {
					data, _ = io.ReadAll(p)
				}
			}
		}
		w.WriteHeader(201) // the server answers the stored file
		_, _ = w.Write([]byte(`{"url":"https://cdata.example.com/u/clip.mp4","use":"clone"}`))
	})
	return &data, &key, &lb
}

// G19: `upload` sends a picture to POST /uploads with its kind and name, and a
// video through the one-time upload link (the link never gets the API key).
func TestUploadAnyMediaFile(t *testing.T) {
	srv, _ := setup(t)
	var form map[string]string
	srv.Handle("/api/v1/public/uploads", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		form = map[string]string{"kind": r.FormValue("kind"), "name": r.FormValue("name")}
		if _, _, err := r.FormFile("file"); err != nil {
			t.Errorf("no file part: %v", err)
		}
		_, _ = w.Write([]byte(`{"url":"https://cdata.example.com/u/mug.png","kind_hint":"product"}`))
	})
	png := tmpFile(t, "mug.png", pngBytes(t))
	r := run(t, "upload", png, "--kind", "product", "--name", "Mug")
	if r.exit() != 0 || r.JSON(t)["url"] != "https://cdata.example.com/u/mug.png" || form["kind"] != "product" || form["name"] != "Mug" {
		t.Fatalf("picture: exit %d %s form %v", r.exit(), r.stdout, form)
	}

	// The link's `use` sets the server's types and caps: a video is for clone
	// unless --use says otherwise.
	for _, tc := range []struct{ method, use string }{{"PUT", ""}, {"POST", ""}, {"PUT", "translate"}} {
		got, sawKey, lb := linkServer(t, srv, tc.method)
		clip := tmpFile(t, "clip.mp4", mp4Bytes)
		args := []string{"upload", clip}
		want := "clone"
		if tc.use != "" {
			args, want = append(args, "--use", tc.use), tc.use
		}
		r = run(t, args...)
		if r.exit() != 0 || r.JSON(t)["url"] != "https://cdata.example.com/u/clip.mp4" {
			t.Fatalf("%v video: exit %d %s %s", tc, r.exit(), r.stdout, r.stderr)
		}
		if !bytes.Equal(*got, mp4Bytes) || *sawKey || (*lb)["content_type"] != "video/mp4" || (*lb)["use"] != want || (*lb)["filename"] != "clip.mp4" {
			t.Fatalf("%v: bytes %d key %v link body %v", tc, len(*got), *sawKey, *lb)
		}
	}
	if r := run(t, "upload", tmpFile(t, "clip.mp4", mp4Bytes), "--use", "movie"); r.exit() != 2 {
		t.Fatalf("an unknown --use: exit %d", r.exit())
	}
	txt := tmpFile(t, "notes.txt", []byte("hello"))
	if r := run(t, "upload", txt); r.exit() != 2 {
		t.Fatalf("a text file: exit %d", r.exit())
	}
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	// 1×1 PNG
	return []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde\x00\x00\x00\x0cIDATx\x9cc\xf8\xcf\xc0\x00\x00\x03\x01\x01\x00\xc9\xfe\x92\xef\x00\x00\x00\x00IEND\xaeB`\x82")
}

// A local file where a URL is taken is uploaded first (clone --url, create --upload).
func TestLocalFilesAreUploadedFirst(t *testing.T) {
	srv, _ := setup(t)
	_, _, lb := linkServer(t, srv, "PUT")
	clip := tmpFile(t, "ref.mp4", mp4Bytes)
	r := run(t, "video", "clone", "--url", clip, "--yes")
	c, _ := srv.Last("POST", "/video/clone")
	if r.exit() != 0 || c.Body["video_url"] != "https://cdata.example.com/u/clip.mp4" || (*lb)["use"] != "clone" {
		t.Fatalf("clone: exit %d body %v %s", r.exit(), c.Body, r.stderr)
	}
	srv.Handle("/api/v1/public/uploads", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"url":"https://cdata.example.com/u/beach.png","kind_hint":"place"}`))
	})
	beach := tmpFile(t, "beach.png", pngBytes(t))
	r = run(t, "video", "create", "--brief", "x", "--no-wait", "--upload", beach+":place")
	post, _ := srv.Last("POST", "/videos")
	ups, _ := post.Body["uploads"].([]any)
	if r.exit() != 0 || len(ups) != 1 || ups[0].(map[string]any)["url"] != "https://cdata.example.com/u/beach.png" || ups[0].(map[string]any)["kind"] != "place" {
		t.Fatalf("create --upload: exit %d %v %s", r.exit(), post.Body["uploads"], r.stderr)
	}
	// The plan's uploads are pictures: a video there is refused before any call.
	if r := run(t, "video", "create", "--brief", "x", "--no-wait", "--upload", clip+":place"); r.exit() != 2 || !strings.Contains(r.err.Message, "picture") {
		t.Fatalf("create --upload video: exit %d %+v", r.exit(), r.err)
	}
}

// D2: every paid command refuses off a terminal without --yes, before any call.
func TestEveryPaidCommandNeedsYes(t *testing.T) {
	clip := "https://example.com/v.mp4"
	for _, args := range [][]string{
		{"video", "generate", gapTask},
		{"video", "clone", "--url", clip},
		{"video", "translate", "--url", clip, "--to", "es"},
		{"swap", "--video", clip, "--character", "https://example.com/f.png", "--consent"},
		{"voice", "clone", "--name", "Me", "--audio", "https://example.com/a.mp3"},
		{"script", "an idea"},
		{"image", "a cat"},
		{"post", "schedule", "--platform", "tiktok", "--caption", "hi", "--video-url", clip},
		{"create", "--audio-file", "https://example.com/a.mp3"},
		{"api", "POST", "/videos", "-d", "{}"},
		// P6a: every paid media tool and the video edit.
		{"media", "image", "a cat"},
		{"media", "clip", "a boat"},
		{"media", "reframe", "--task-id", gapTask},
		{"media", "upscale", "--url", clip},
		{"media", "remove-background", "--upload-id", "9"},
		{"media", "captions", "--task-id", gapTask},
		{"media", "transcribe", "--url", clip},
		{"media", "remove-fillers", "--task-id", gapTask},
		{"media", "lipsync", "--task-id", gapTask, "--script", "hi", "--voice", "v1"},
		{"media", "avatar-talk", "--avatar", "12", "--script", "hi", "--voice", "v1"},
		{"media", "reaction", "--recipe", "r1", "--hook", "wait", "--task-id", gapTask},
		{"media", "clips", "--url", clip},
		{"media", "music", "calm piano"},
		{"media", "sound-effect", "a door"},
		{"media", "virality", "--url", clip},
		{"video", "edit", gapTask, "--ops", "[]"},
		// P6b: paid Library tools and the Workflows commands that start a video now.
		{"voice", "design", "a warm narrator"},
		{"avatar", "look", "create", "812", "navy suit"},
		{"workflow", "run", "12"},
		{"workflow", "approve", "12", "make"},
		{"workflow", "auto-approve", "12", "on"},
		{"workflow", "draft", "12", "d-3", "approve"},
		{"workflow", "approve-all", "--draft", "12:d-3"},
	} {
		srv, _ := setup(t)
		r := run(t, args...)
		if r.exit() != 2 || r.err.Code != "confirmation_required" || !strings.Contains(r.err.Message+r.err.Hint, "--yes") {
			t.Fatalf("%v: exit %d %+v", args, r.exit(), r.err)
		}
		if n := len(srv.Calls()); n != 0 {
			t.Fatalf("%v: %d API calls before the refusal", args, n)
		}
	}
}

// G9: `create` and `video create` are one command: the same help, the same body.
func TestCreateAndVideoCreateAreOneCommand(t *testing.T) {
	setup(t)
	a := run(t, "create", "--help").stdout
	b := run(t, "video", "create", "--help").stdout
	if a == "" || strings.ReplaceAll(b, "zebracat video create", "zebracat create") != a {
		t.Fatalf("help differs:\n--- create\n%s\n--- video create\n%s", a, b)
	}
	var bodies []map[string]any
	for _, prefix := range [][]string{{"create"}, {"video", "create"}} {
		srv, _ := setup(t)
		noShell(t)
		srv.On("GET", "/videos/{task_id}", apitest.Answer{Example: "plan_ready"})
		r := run(t, append(prefix, "a tea video", "--seconds", "20", "--json")...)
		post, _ := srv.Last("POST", "/videos")
		if r.exit() != 0 || r.JSON(t)["phase"] != "plan_ready" || srv.Count("POST", "/generate") != 0 {
			t.Fatalf("%v: exit %d %s", prefix, r.exit(), r.stdout)
		}
		bodies = append(bodies, post.Body)
	}
	ja, _ := json.Marshal(bodies[0])
	jb, _ := json.Marshal(bodies[1])
	if string(ja) != string(jb) || bodies[0]["auto_generate"] != false {
		t.Fatalf("bodies differ: %s vs %s", ja, jb)
	}
}

// G8: every command name of the 0.7.0 help (cli-audit's 71 pages) still runs.
func TestOldCommandNamesStillRun(t *testing.T) {
	setup(t)
	for _, name := range []string{
		"account pricing", "account show", "account usage", "auth login", "auth logout", "auth status", "auth whoami",
		"avatar list", "brand list", "character create", "character list", "chat", "config list", "config set",
		"create", "doctor", "image", "login", "models list", "music list", "plan chat", "plan edit", "plan show",
		"plan undo", "presets list", "script", "style list", "swap", "swap status", "template list", "update",
		"version", "video answer", "video cancel", "video clone", "video create", "video download", "video generate",
		"video get", "video languages", "video list", "video prompt-styles", "video quote", "video status",
		"video translate", "voice clone", "voice list", "webhook create", "webhook delete", "webhook list",
		"commands", "completion",
	} {
		r := run(t, append(strings.Fields(name), "--help")...)
		if r.exit() != 0 || !strings.Contains(r.stdout, "Usage:") {
			t.Errorf("%s --help: exit %d", name, r.exit())
		}
	}
}

// G20, G21, G24 and C2's new commands: each calls its route with the right body.
func TestNewCommandsCallTheirRoutes(t *testing.T) {
	type call struct {
		args         []string
		method, path string
		check        func(apitest.Call) bool
	}
	ok := func(apitest.Call) bool { return true }
	q := func(want string) func(apitest.Call) bool {
		return func(c apitest.Call) bool { return strings.Contains(c.Query, want) }
	}
	body := func(k string, v any) func(apitest.Call) bool {
		return func(c apitest.Call) bool { return fmt.Sprint(c.Body[k]) == fmt.Sprint(v) }
	}
	absent := func(k string) func(apitest.Call) bool {
		return func(c apitest.Call) bool { _, has := c.Body[k]; return !has }
	}
	both := func(checks ...func(apitest.Call) bool) func(apitest.Call) bool {
		return func(c apitest.Call) bool {
			for _, ch := range checks {
				if !ch(c) {
					return false
				}
			}
			return true
		}
	}
	cases := []call{
		{[]string{"inspiration", "search", "skincare", "routine", "--platform", "tiktok"}, "GET", "/inspiration", func(c apitest.Call) bool {
			return strings.Contains(c.Query, "keyword=skincare+routine") && strings.Contains(c.Query, "platforms=tiktok")
		}},
		{[]string{"inspiration", "transcript", "73000", "--language", "es"}, "GET", "/inspiration/73000/transcript", q("language=es")},
		{[]string{"background", "list", "--category", "minecraft"}, "GET", "/video/backgrounds", q("category=minecraft")},
		{[]string{"video", "types"}, "GET", "/video/types", ok},
		{[]string{"upload", "list", "--limit", "5"}, "GET", "/uploads", q("limit=5")},
		{[]string{"webhook", "test", "12"}, "POST", "/webhooks/12/test", ok},
		{[]string{"webhook", "update", "12", "--active", "false"}, "PATCH", "/webhooks/12", body("is_active", false)},
		{[]string{"webhook", "get", "12"}, "GET", "/webhooks/12", ok},
		{[]string{"template", "resolve", "product-hero", "--set", "subject=our espresso machine"}, "POST", "/templates/resolve",
			func(c apitest.Call) bool {
				a, _ := c.Body["answers"].(map[string]any)
				return c.Body["template"] == "product-hero" && a["subject"] == "our espresso machine"
			}},
		{[]string{"swap", "options"}, "GET", "/character-swap/options", ok},
		{[]string{"account", "usage", "--detail", "--page", "2"}, "GET", "/credit/usage/detail", q("page=2")},
		{[]string{"music", "search", "lofi", "piano", "--max-seconds", "60"}, "POST", "/music/search", body("duration_lte", 60)},
		{[]string{"language", "list", "--translate"}, "GET", "/video/translate/languages", ok},
		{[]string{"video", "translate", "--languages"}, "GET", "/video/translate/languages", ok},
		{[]string{"model", "list"}, "GET", "/video/models", ok},
		{[]string{"preset", "list"}, "GET", "/video/presets", ok},
		{[]string{"post", "connected"}, "GET", "/scheduling/connected", ok},
		{[]string{"post", "connect", "tiktok"}, "POST", "/scheduling/connect", body("platform", "tiktok")},
		{[]string{"post", "list", "--status", "scheduled"}, "GET", "/scheduling/posts/list", q("status=scheduled")},
		{[]string{"post", "get", "311"}, "GET", "/scheduling/posts/311", ok},
		{[]string{"post", "cancel", "311"}, "DELETE", "/scheduling/posts/311", ok},
		{[]string{"post", "schedule", "--platform", "tiktok", "--caption", "hi", "--video-url", "https://example.com/v.mp4", "--at", "2026-12-01T09:00:00Z", "--yes"},
			"POST", "/scheduling/posts", body("schedule_time", "2026-12-01T09:00:00Z")},
		{[]string{"brand", "create", "--name", "Bean Co", "--color", "#111111", "--logo", "https://example.com/l.png"}, "POST", "/brands", body("light_logo_src", "https://example.com/l.png")},
		{[]string{"brand", "update", "7", "--website", "https://bean.co"}, "PATCH", "/brands/7", body("website", "https://bean.co")},
		{[]string{"brand", "delete", "7"}, "DELETE", "/brands/7", ok},
		{[]string{"character", "update", "42", "--description", "a pirate cat"}, "PATCH", "/characters/42", body("description", "a pirate cat")},
		{[]string{"character", "delete", "42"}, "DELETE", "/characters/42", ok},
		{[]string{"character", "suggest", "--input", "a heist with cats", "--style", "263"}, "POST", "/characters/suggest", body("style_id", 263)},
		{[]string{"voice", "rename", "abc", "--name", "Podcast"}, "PATCH", "/voice/clone/abc", body("name", "Podcast")},
		{[]string{"voice", "delete", "abc"}, "DELETE", "/voice/clone/abc", ok},
		{[]string{"voice", "clones"}, "GET", "/voice/clone", ok},
		{[]string{"avatar", "clone", "--image", "https://example.com/me.jpg", "--name", "Me"}, "POST", "/avatars/clone", body("image_url", "https://example.com/me.jpg")},
		{[]string{"avatar", "clone", "status", "812"}, "GET", "/avatars/clone/812", ok},
		{[]string{"api", "GET", "/video/models", "--query", "a=b"}, "GET", "/video/models", q("a=b")},
		{[]string{"video", "create", "--brief", "x", "--no-wait", "--webhook-url", "https://example.com/hook"}, "POST", "/videos", body("webhook_url", "https://example.com/hook")},
		{[]string{"video", "clone", "--url", "https://x.com/v", "--yes", "--webhook-url", "https://example.com/hook"}, "POST", "/video/clone", body("webhook_url", "https://example.com/hook")},
		{[]string{"video", "list", "--status", "a b&x=1"}, "GET", "/projects", q("status=a+b%26x%3D1")},
		{[]string{"video", "list", "--offset", "20", "--status", "completed"}, "GET", "/projects", func(c apitest.Call) bool {
			return strings.Contains(c.Query, "offset=20") && strings.Contains(c.Query, "status=completed")
		}},
		// P6a: Media tools and the video extras.
		{[]string{"media", "models"}, "GET", "/media/models", ok},
		// media image: TestMediaImageIsImage (it needs the route in the server's schema).
		{[]string{"media", "clip", "a", "boat", "--seconds", "5", "--ref", "https://cdata.zebracat.ai/r.png", "--yes"}, "POST", "/clips/generate",
			both(body("prompt", "a boat"), body("seconds", 5), body("refs", []string{"https://cdata.zebracat.ai/r.png"}))},
		{[]string{"media", "reframe", "--task-id", gapTask, "--aspect", "1:1", "--yes"}, "POST", "/media/reframe", both(body("task_id", gapTask), body("aspect_ratio", "1:1"))},
		{[]string{"media", "upscale", "--upload-id", "9", "--target", "1080p", "--yes"}, "POST", "/media/upscale", both(body("upload_id", 9), body("target", "1080p"))},
		{[]string{"media", "remove-background", "--url", "https://cdata.zebracat.ai/p.png", "--yes"}, "POST", "/media/remove-background", body("url", "https://cdata.zebracat.ai/p.png")},
		{[]string{"media", "captions", "--task-id", gapTask, "--style", "box", "--position", "top", "--yes"}, "POST", "/media/captions", both(body("style", "box"), body("position", "top"))},
		{[]string{"media", "transcribe", "--url", "https://cdata.zebracat.ai/a.mp3", "--language", "es", "--yes"}, "POST", "/media/transcribe", body("language", "es")},
		{[]string{"media", "remove-fillers", "--task-id", gapTask, "--pauses", "keep", "--yes"}, "POST", "/media/remove-fillers", body("pauses", "keep")},
		{[]string{"media", "lipsync", "--task-id", gapTask, "--script", "hi", "--voice", "v1", "--consent", "--yes"}, "POST", "/media/lipsync",
			both(body("script", "hi"), body("voice_id", "v1"), body("consent", true))},
		{[]string{"media", "avatar-talk", "--avatar", "12", "--audio-upload-id", "5", "--one-speaker", "--yes"}, "POST", "/avatars/talk",
			both(body("avatar_id", 12), body("audio_upload_id", 5), body("one_speaker", true))},
		{[]string{"media", "reactions"}, "GET", "/media/reactions", ok},
		{[]string{"media", "reaction", "--recipe", "r1", "--hook", "wait for it", "--task-id", gapTask, "--still-seconds", "3", "--yes"}, "POST", "/media/reaction",
			both(body("recipe_id", "r1"), body("hook_line", "wait for it"), body("still_seconds", 3))},
		{[]string{"media", "clips", "--url", "https://youtu.be/x", "--count", "3", "--max-seconds", "45", "--yes"}, "POST", "/videos/clips", both(body("count", 3), body("max_seconds", 45))},
		{[]string{"media", "music", "calm", "piano", "--seconds", "60", "--instrumental", "--yes"}, "POST", "/audio/music",
			both(body("description", "calm piano"), body("seconds", 60), body("instrumental", true))},
		{[]string{"media", "sound-effect", "a", "door", "--seconds", "2.5", "--yes"}, "POST", "/audio/sound-effects", both(body("description", "a door"), body("seconds", 2.5))},
		{[]string{"media", "get", "m1"}, "GET", "/media/m1", ok},
		{[]string{"media", "virality", "--url", "https://www.tiktok.com/@a/video/1", "--yes"}, "POST", "/virality", body("url", "https://www.tiktok.com/@a/video/1")},
		{[]string{"video", "virality", gapTask}, "GET", "/videos/" + gapTask + "/virality", ok},
		{[]string{"video", "rename", "42", "Spring", "launch"}, "PUT", "/projects/42", body("name", "Spring launch")},
		{[]string{"video", "delete", "42", "--yes"}, "DELETE", "/projects/42", ok},
		{[]string{"video", "edits", gapTask}, "GET", "/videos/" + gapTask + "/edits", ok},
		{[]string{"video", "edit", gapTask, "--ops", `[{"op":"captions","on":false}]`, "--base-rev", "r3", "--yes"}, "POST", "/videos/" + gapTask + "/edits",
			both(body("base_rev", "r3"), body("ops", []any{map[string]any{"op": "captions", "on": false}}), absent("dry_run"))},
		{[]string{"video", "from-link", "https://brand.com/p", "--variants", "2", "--no-plans"}, "POST", "/videos/from-link",
			both(body("url", "https://brand.com/p"), body("variants", 2), body("start_plans", false))},
		{[]string{"video", "from-link", "status", "j1"}, "GET", "/videos/from-link/j1", ok},
		// P6b: Library and Workflows.
		{[]string{"glossary", "list"}, "GET", "/glossaries", ok},
		{[]string{"glossary", "create", "--name", "Brand", "--term", "Zebracat", "--term", "Bean Co"}, "POST", "/glossaries",
			both(body("name", "Brand"), body("terms", []string{"Zebracat", "Bean Co"}))},
		{[]string{"glossary", "get", "7"}, "GET", "/glossaries/7", ok},
		{[]string{"glossary", "update", "7", "--name", "Brands"}, "PUT", "/glossaries/7", both(body("name", "Brands"), absent("terms"))},
		{[]string{"glossary", "delete", "7"}, "DELETE", "/glossaries/7", ok},
		{[]string{"voice", "design", "a", "warm", "narrator", "--language", "en", "--yes"}, "POST", "/voices/design",
			both(body("description", "a warm narrator"), body("language", "en"))},
		{[]string{"voice", "design", "save", "m7", "--candidate", "c2", "--name", "Narrator"}, "POST", "/voices/design/m7/save",
			both(body("candidate_id", "c2"), body("name", "Narrator"))},
		{[]string{"avatar", "looks", "812"}, "GET", "/avatars/812/looks", ok},
		{[]string{"avatar", "look", "create", "812", "navy", "suit", "--count", "2", "--yes"}, "POST", "/avatars/812/looks",
			both(body("description", "navy suit"), body("count", 2))},
		{[]string{"avatar", "look", "use", "812", "31"}, "POST", "/avatars/812/looks/current", body("look_id", 31)},
		{[]string{"avatar", "look", "use", "812", "none"}, "POST", "/avatars/812/looks/current", func(c apitest.Call) bool {
			v, has := c.Body["look_id"]
			return has && v == nil
		}},
		{[]string{"avatar", "look", "delete", "812", "31"}, "DELETE", "/avatars/812/looks/31", ok},
		{[]string{"workflow", "list"}, "GET", "/workflows", ok},
		{[]string{"workflow", "create", "--name", "Ours", "--settings", `{"source":"ideas"}`, "--paused"}, "POST", "/workflows",
			both(body("name", "Ours"), body("settings", map[string]any{"source": "ideas"}), body("active", false))},
		{[]string{"workflow", "get", "12"}, "GET", "/workflows/12", ok},
		{[]string{"workflow", "update", "12", "--name", "Tips"}, "PATCH", "/workflows/12", both(body("name", "Tips"), absent("settings"))},
		{[]string{"workflow", "delete", "12", "--yes"}, "DELETE", "/workflows/12", ok},
		{[]string{"workflow", "pause", "12"}, "POST", "/workflows/12/pause", ok},
		{[]string{"workflow", "resume", "12"}, "POST", "/workflows/12/resume", ok},
		{[]string{"workflow", "run", "12", "--yes"}, "POST", "/workflows/12/run", ok},
		{[]string{"workflow", "runs", "12", "--page", "2"}, "GET", "/workflows/12/runs", q("page=2")},
		{[]string{"workflow", "input", "12", "cold", "brew", "tips", "--kind", "idea"}, "POST", "/workflows/12/input",
			both(body("text", "cold brew tips"), body("kind", "idea"))},
		{[]string{"workflow", "next", "12", "edit", "--text", "about latte art"}, "POST", "/workflows/12/next",
			both(body("action", "edit"), body("text", "about latte art"))},
		{[]string{"workflow", "approve", "12", "skip"}, "POST", "/workflows/12/approval", body("decision", "skip")},
		{[]string{"workflow", "auto-approve", "12", "off"}, "POST", "/workflows/12/auto-approve", body("on", false)},
		{[]string{"workflow", "drafts", "12"}, "GET", "/workflows/12/drafts", ok},
		{[]string{"workflow", "draft", "12", "d-3", "edit", "--text", "open on the cup"}, "POST", "/workflows/12/drafts/d-3",
			both(body("action", "edit"), body("text", "open on the cup"))},
		{[]string{"workflow", "upcoming"}, "GET", "/workflows/drafts", ok},
		{[]string{"workflow", "approve-all", "--draft", "12:d-3", "--draft", "14:d-1", "--yes"}, "POST", "/workflows/drafts", func(c apitest.Call) bool {
			items, _ := c.Body["items"].([]any)
			return len(items) == 2 && fmt.Sprint(items[1]) == fmt.Sprint(map[string]any{"workflow_id": 14, "draft_id": "d-1"})
		}},
		{[]string{"workflow", "plan", "TikToks", "for", "my", "shop", "--day", "mon", "--day", "FRI", "--time", "09:30", "--delivery", `{"mode":"approve"}`}, "POST", "/workflows/plan",
			both(body("ask", "TikToks for my shop"), body("days", []string{"MON", "FRI"}), body("time", "09:30"), body("delivery", map[string]any{"mode": "approve"}))},
	}
	for _, c := range cases {
		srv, _ := setup(t)
		srv.Handle("/api/v1/public"+c.path, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
		r := run(t, c.args...)
		got, found := srv.Last(c.method, "/api/v1/public"+c.path)
		if r.exit() != 0 || !found || got.Path != "/api/v1/public"+c.path || !c.check(got) {
			t.Errorf("%v: exit %d, %s %s found=%v query=%q body=%v\n%s", c.args, r.exit(), c.method, c.path, found, got.Query, got.Body, r.stderr)
		}
	}
}

// `image` uses POST /images/generate and waits on GET /media/{media_id} when the
// server lists the route; an older server, or the old flags, get the old call.
func TestImageUsesTheCurrentRouteWhenTheServerHasIt(t *testing.T) {
	srv, _ := setup(t)
	openapiWith(srv, "/api/v1/public/images/generate", "/api/v1/public/media/{media_id}")
	srv.On("POST", "/images/generate", apitest.Answer{Status: "202", Raw: `{"media_id":"m1","kind":"image","status":"queued"}`})
	srv.On("GET", "/media/{media_id}", apitest.Answer{Status: "200", Raw: `{"media_id":"m1","kind":"image","status":"done","result":{"url":"https://cdata.zebracat.ai/i.png"}}`})
	r := run(t, "image", "a", "red", "apple", "--aspect", "16:9", "--yes")
	post, found := srv.Last("POST", "/api/v1/public/images/generate")
	if r.exit() != 0 || !found || post.Body["prompt"] != "a red apple" || post.Body["aspect_ratio"] != "16:9" || post.Header.Get("Idempotency-Key") == "" {
		t.Fatalf("exit %d found %v body %v %s", r.exit(), found, post.Body, r.stderr)
	}
	if srv.Count("GET", "/api/v1/public/media/m1") == 0 || r.JSON(t)["status"] != "done" || srv.Count("POST", "/api/v1/public/generate_image") != 0 {
		t.Fatalf("did not wait on the media job: %s", r.stdout)
	}

	srv, _ = setup(t)
	openapiWith(srv, "/api/v1/public/images/generate")
	srv.On("POST", "/images/generate", apitest.Answer{Status: "200", Raw: `{"dry_run":true,"valid":true,"credits":2}`})
	if r := run(t, "image", "a cat", "--dry-run"); r.exit() != 0 || srv.Count("POST", "/api/v1/public/images/generate") != 1 {
		t.Fatalf("dry run needs no --yes: exit %d %s", r.exit(), r.stderr)
	} else if c, _ := srv.Last("POST", "/api/v1/public/images/generate"); c.Body["dry_run"] != true {
		t.Fatalf("dry run body %v", c.Body)
	}

	for _, tc := range []struct {
		schema []string
		args   []string
	}{
		{[]string{"/api/v1/public/videos"}, []string{"image", "a cat", "--yes"}},
		{[]string{"/api/v1/public/images/generate"}, []string{"image", "a cat", "--style", "3", "--yes"}},
	} {
		srv, _ := setup(t)
		openapiWith(srv, tc.schema...)
		srv.Handle("/api/v1/public/generate_image", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"images":[]}`)) })
		r := run(t, tc.args...)
		c, found := srv.Last("POST", "/api/v1/public/generate_image")
		if r.exit() != 0 || !found || c.Header.Get("Idempotency-Key") == "" || srv.Count("POST", "/api/v1/public/images/generate") != 0 {
			t.Fatalf("%v on %v: exit %d found %v %s", tc.args, tc.schema, r.exit(), found, r.stderr)
		}
	}
}

// `video list` in human mode says where the next page starts.
func TestVideoListNamesTheNextPage(t *testing.T) {
	srv, _ := setup(t)
	t.Setenv("ZEBRACAT_OUTPUT", "human")
	srv.Handle("/api/v1/public/projects", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"total":45,"limit":2,"offset":20,"videos":[{"task_id":"a","status":"completed","video_type":"v2","project_id":1,"created_at":"2026-12-01T10:00:00+00:00"},{"task_id":"b","status":"failed","video_type":"v2","project_id":2,"created_at":"2026-12-01T10:00:00+00:00"}]}`))
	})
	r := run(t, "video", "list", "--limit", "2", "--offset", "20")
	if r.exit() != 0 || !strings.Contains(r.stdout+r.stderr, "--offset 22") || !strings.Contains(r.stdout+r.stderr, "of 45") {
		t.Fatalf("exit %d\n%s\n%s", r.exit(), r.stdout, r.stderr)
	}
	if r := run(t, "video", "list", "--limit", "500"); r.exit() != 2 {
		t.Fatalf("--limit 500: exit %d", r.exit())
	}
}

// --webhook-url is https only; a bad one is a usage error before any call.
func TestWebhookURLMustBeHTTPS(t *testing.T) {
	for _, args := range [][]string{
		{"video", "create", "--brief", "x", "--webhook-url", "http://example.com/h"},
		{"video", "clone", "--url", "https://x.com/v", "--yes", "--webhook-url", "ftp://x"},
		{"webhook", "create", "--url", "http://example.com/h"},
	} {
		srv, _ := setup(t)
		if r := run(t, args...); r.exit() != 2 || len(srv.Calls()) != 0 {
			t.Fatalf("%v: exit %d calls %d", args, r.exit(), len(srv.Calls()))
		}
	}
}

// #17: music list falls back to the search when the mood list answers 500.
func TestMusicListFallsBackToSearch(t *testing.T) {
	srv, _ := setup(t)
	srv.On("POST", "/music", apitest.Answer{Status: "500", Raw: `{"status": false, "message": "Oops!"}`})
	srv.On("POST", "/music/search", apitest.Answer{Status: "200", Raw: `{"page":1,"total_page":1,"result":[]}`})
	r := run(t, "music", "list", "--mood", "happy")
	c, found := srv.Last("POST", "/music/search")
	if r.exit() != 0 || !found || c.Body["search"] != "happy" {
		t.Fatalf("exit %d found %v body %v %s", r.exit(), found, c.Body, r.stderr)
	}
}

// #19: --to is read against the server's language list.
func TestTranslateReadsTheServersLanguages(t *testing.T) {
	srv, _ := setup(t)
	srv.On("GET", "/video/translate/languages", apitest.Answer{Status: "200", Raw: `{"languages":[{"code":"es","name":"Spanish"},{"code":"tr","name":"Turkish"}],"count":2}`})
	srv.On("POST", "/video/translate", apitest.Answer{Status: "202", Raw: `{"task_id":"tr1","project_id":5,"status":"pending"}`})
	r := run(t, "video", "translate", "--url", "https://example.com/v.mp4", "--to", "Turkish", "--yes")
	c, _ := srv.Last("POST", "/video/translate")
	if r.exit() != 0 || c.Body["target_language"] != "tr" || c.Header.Get("Idempotency-Key") == "" {
		t.Fatalf("exit %d body %v %s", r.exit(), c.Body, r.stderr)
	}
	if r := run(t, "video", "translate", "--url", "https://example.com/v.mp4", "--to", "klingon", "--yes"); r.exit() != 2 || !strings.Contains(r.err.Hint, "tr (Turkish)") {
		t.Fatalf("unknown language: exit %d %+v", r.exit(), r.err)
	}
}

// Server text shown to a person can't carry terminal escapes.
func TestHumanOutputDropsControlCharacters(t *testing.T) {
	srv, _ := setup(t)
	t.Setenv("ZEBRACAT_OUTPUT", "human")
	srv.Handle("/api/v1/public/inspiration", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"videos":[{"id":"1","author":"x\u001b]0;pwned\u0007y"}]}`))
	})
	r := run(t, "inspiration", "search", "cats")
	if r.exit() != 0 || strings.ContainsRune(r.stdout, 0x1b) && strings.Contains(r.stdout, "pwned\a") || strings.ContainsRune(r.stdout, 0x07) {
		t.Fatalf("escape reached the terminal: %q", r.stdout)
	}
}
