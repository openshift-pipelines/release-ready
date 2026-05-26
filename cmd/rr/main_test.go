package main

import (
	"bytes"
	"testing"
)

func TestParseGitHubRepoURLVariants(t *testing.T) {
	cases := []string{
		"https://github.com/openshift-pipelines/release-ready",
		"https://github.com/openshift-pipelines/release-ready.git",
		"git@github.com:openshift-pipelines/release-ready.git",
		"github.com/openshift-pipelines/release-ready",
	}
	for _, raw := range cases {
		owner, repo, err := parseGitHubRepoURL(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		if owner != "openshift-pipelines" || repo != "release-ready" {
			t.Fatalf("parse %q = %s/%s", raw, owner, repo)
		}
	}
}

func TestRootCommandIncludesReleaseCaptainTasks(t *testing.T) {
	cmd := newRootCommand()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("help: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"snapshots", "images", "qe-gate", "release-cr", "cli"} {
		if !bytes.Contains([]byte(out), []byte(want)) {
			t.Fatalf("root help missing %q:\n%s", want, out)
		}
	}
}
