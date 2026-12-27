package main

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The version stands in one file. The build keeps its place in both answers: the app and scripts read it.
func TestVersionSaysTheFileAndKeepsTheBuild(t *testing.T) {
	raw, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(string(raw))
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(want) {
		t.Fatalf("VERSION is %q, want three numbers", want)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut, &stubRunner{}); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !regexp.MustCompile(`^minihost \S+ \(release ` + regexp.QuoteMeta(want) + `\)\n$`).MatchString(out.String()) {
		t.Errorf("text: %q", out.String())
	}
	out.Reset()
	run([]string{"version", "--json"}, &out, &errOut, &stubRunner{})
	var answer struct{ Release, Version string }
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil || answer.Release != want || answer.Version == want {
		t.Errorf("json: %+v, %v", answer, err)
	}
}
