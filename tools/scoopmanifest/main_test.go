package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const goodSums = `1111111111111111111111111111111111111111111111111111111111111111  zebracat_darwin_arm64.tar.gz
4444444444444444444444444444444444444444444444444444444444444444  zebracat_linux_amd64.tar.gz
5555555555555555555555555555555555555555555555555555555555555555  zebracat_windows_amd64.zip
6666666666666666666666666666666666666666666666666666666666666666  zebracat_windows_arm64.zip
7777777777777777777777777777777777777777777777777777777777777777  zebracat_linux_amd64.deb
`

// Each Scoop architecture gets its own Windows zip and that zip's sum.
func TestManifestPairsEachArchiveWithItsSum(t *testing.T) {
	s, err := sums(strings.NewReader(goodSums))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Manifest("v0.9.1", "", s)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version      string
		Bin          string
		Architecture map[string]struct{ URL, Hash string }
		Autoupdate   struct {
			Architecture map[string]struct{ URL string }
			Hash         struct{ URL string }
		}
	}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if m.Version != "0.9.1" || m.Bin != "zebracat.exe" {
		t.Errorf("version %q bin %q", m.Version, m.Bin)
	}
	want := map[string][2]string{
		"64bit": {"https://github.com/zebracatai/zebracat-cli/releases/download/v0.9.1/zebracat_windows_amd64.zip", strings.Repeat("5", 64)},
		"arm64": {"https://github.com/zebracatai/zebracat-cli/releases/download/v0.9.1/zebracat_windows_arm64.zip", strings.Repeat("6", 64)},
	}
	for arch, w := range want {
		got := m.Architecture[arch]
		if got.URL != w[0] || got.Hash != w[1] {
			t.Errorf("%s: got %+v, want %v", arch, got, w)
		}
		if !strings.HasSuffix(m.Autoupdate.Architecture[arch].URL, "/v$version/"+strings.TrimPrefix(w[0], "https://github.com/zebracatai/zebracat-cli/releases/download/v0.9.1/")) {
			t.Errorf("%s autoupdate url %q", arch, m.Autoupdate.Architecture[arch].URL)
		}
	}
	if len(m.Architecture) != 2 {
		t.Errorf("architectures: %v", m.Architecture)
	}
	if m.Autoupdate.Hash.URL != "$baseurl/checksums.txt" {
		t.Errorf("autoupdate hash url %q", m.Autoupdate.Hash.URL)
	}
}

// A missing archive or a bad sum writes nothing.
func TestManifestRefusesMissingOrBadSums(t *testing.T) {
	short := strings.ReplaceAll(goodSums, "zebracat_windows_arm64.zip", "other.zip")
	s, _ := sums(strings.NewReader(short))
	if _, err := Manifest("0.9.1", "", s); err == nil || !strings.Contains(err.Error(), "windows_arm64") {
		t.Fatalf("missing archive: %v", err)
	}
	if _, err := sums(strings.NewReader("xyz  zebracat_windows_amd64.zip\n")); err == nil {
		t.Fatal("a non-hex sum was taken")
	}
	ok, _ := sums(strings.NewReader(goodSums))
	if _, err := Manifest(`0.9.1" x`, "", ok); err == nil {
		t.Fatal("a bad version was taken")
	}
}

// -base points the links at a local copy.
func TestManifestBase(t *testing.T) {
	s, _ := sums(strings.NewReader(goodSums))
	out, err := Manifest("0.9.1", "http://127.0.0.1:8000/rel/", s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"url": "http://127.0.0.1:8000/rel/zebracat_windows_amd64.zip"`) {
		t.Errorf("base not used:\n%s", out)
	}
}
