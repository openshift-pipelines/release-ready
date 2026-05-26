package pacbuilder

import (
	"strings"
	"testing"
)

const digestRef = "registry.redhat.io/openshift-pipelines/pipelines-pipelines-as-code-cli-rhel9@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestUpdateDockerfileReplacesExactlyOnePACBuilderArg(t *testing.T) {
	before := "FROM registry.access.redhat.com/ubi9/go-toolset\nARG PAC_BUILDER=old.example/pac@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\nRUN echo ok\n"
	after, err := UpdateDockerfile(before, digestRef)
	if err != nil {
		t.Fatalf("UpdateDockerfile: %v", err)
	}
	if !strings.Contains(after, "ARG PAC_BUILDER="+digestRef) {
		t.Fatalf("updated dockerfile missing PAC_BUILDER ref:\n%s", after)
	}
	if strings.Contains(after, "old.example") {
		t.Fatalf("old ref remained:\n%s", after)
	}
}

func TestUpdateDockerfileErrorsOnMissingOrMultiple(t *testing.T) {
	if _, err := UpdateDockerfile("FROM scratch\n", digestRef); err == nil {
		t.Fatalf("expected missing ARG error")
	}
	multi := "ARG PAC_BUILDER=old@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\nARG PAC_BUILDER=old@sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc\n"
	if _, err := UpdateDockerfile(multi, digestRef); err == nil {
		t.Fatalf("expected multiple ARG error")
	}
}
