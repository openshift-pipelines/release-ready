package releasecr

import (
	"strings"
	"testing"
	"time"

	"github.com/openshift-pipelines/release-ready/internal/state"
)

func TestRenderReleaseCRIncludesCoreFields(t *testing.T) {
	st := &state.SnapshotState{
		Phase:       "stage",
		ReleasePlan: "stage-plan",
		Snapshot: state.SnapshotSummary{
			Name:        "app-snapshot",
			Namespace:   "tenant",
			UID:         "uid-123",
			Application: "pipelines",
			Components:  []state.SnapshotComponent{{Name: "component", ContainerImage: "quay.io/org/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		},
	}
	out, err := Render(Input{
		Namespace:      "tenant",
		ReleasePlan:    "stage-plan",
		ReleaseVersion: "5.0.5-593",
		Author:         "captain",
		SnapshotState:  st,
		CVEs:           []string{"CVE-2026-0001"},
		ReleaseNotes:   "release notes",
		GeneratedAt:    time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	y := string(out)
	for _, want := range []string{
		"apiVersion: appstudio.redhat.com/v1alpha1",
		"kind: Release",
		"namespace: tenant",
		"releasePlan: stage-plan",
		"snapshot: app-snapshot",
		"releaseVersion: 5.0.5-593",
		"CVE-2026-0001",
		"release notes",
	} {
		if !strings.Contains(y, want) {
			t.Fatalf("rendered YAML missing %q:\n%s", want, y)
		}
	}
	if strings.Contains(y, "SNAPSHOT_PLACEHOLDER") {
		t.Fatalf("rendered YAML contains placeholder:\n%s", y)
	}
}
