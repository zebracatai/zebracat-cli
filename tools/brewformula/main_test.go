package main

import (
	"strings"
	"testing"
)

const goodSums = `1111111111111111111111111111111111111111111111111111111111111111  zebracat_darwin_arm64.tar.gz
2222222222222222222222222222222222222222222222222222222222222222  zebracat_darwin_amd64.tar.gz
3333333333333333333333333333333333333333333333333333333333333333  zebracat_linux_arm64.tar.gz
4444444444444444444444444444444444444444444444444444444444444444  zebracat_linux_amd64.tar.gz
5555555555555555555555555555555555555555555555555555555555555555  zebracat_windows_amd64.zip
`

// Each OS/CPU block gets its own archive and that archive's sum.
func TestFormulaPairsEachArchiveWithItsSum(t *testing.T) {
	s, err := sums(strings.NewReader(goodSums))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Formula("v0.9.0", "", s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`version "0.9.0"`,
		"url \"https://github.com/zebracatai/zebracat-cli/releases/download/v0.9.0/zebracat_darwin_arm64.tar.gz\"\n      sha256 \"1111",
		"zebracat_darwin_amd64.tar.gz\"\n      sha256 \"2222",
		"zebracat_linux_arm64.tar.gz\"\n      sha256 \"3333",
		"zebracat_linux_amd64.tar.gz\"\n      sha256 \"4444",
		`bin.install "zebracat"`,
	} {
		if !strings.Contains(f, want) {
			t.Errorf("formula lacks %q:\n%s", want, f)
		}
	}
	if strings.Contains(f, "windows") {
		t.Error("a Windows archive in the formula")
	}
}

// A missing archive or a bad sum writes nothing.
func TestFormulaRefusesMissingOrBadSums(t *testing.T) {
	short := strings.Join(strings.Split(goodSums, "\n")[1:], "\n")
	s, _ := sums(strings.NewReader(short))
	if _, err := Formula("0.9.0", "", s); err == nil || !strings.Contains(err.Error(), "darwin_arm64") {
		t.Fatalf("missing archive: %v", err)
	}
	if _, err := sums(strings.NewReader("xyz  zebracat_linux_amd64.tar.gz\n")); err == nil {
		t.Fatal("a non-hex sum was taken")
	}
	ok, _ := sums(strings.NewReader(goodSums))
	if _, err := Formula(`0.9.0" ; system "x`, "", ok); err == nil {
		t.Fatal("a version that breaks out of the string was taken")
	}
}

// -base points the links at a local copy (the container test).
func TestFormulaBase(t *testing.T) {
	s, _ := sums(strings.NewReader(goodSums))
	f, _ := Formula("0.9.0", "http://172.17.0.1:8765/", s)
	if !strings.Contains(f, `url "http://172.17.0.1:8765/zebracat_linux_amd64.tar.gz"`) {
		t.Fatal(f)
	}
}
