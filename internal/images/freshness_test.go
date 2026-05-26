package images

import (
	"testing"
	"time"

	"github.com/openshift-pipelines/release-ready/internal/config"
	"github.com/openshift-pipelines/release-ready/internal/state"
)

func TestValidateProjectImagesDigestAndSnapshotMatch(t *testing.T) {
	project := &config.Project{Images: []config.ImageEntry{
		{Name: "IMAGE_OK", Value: "quay.io/org/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{Name: "IMAGE_TAG", Value: "quay.io/org/app:latest"},
	}}
	st := &state.SnapshotState{Snapshot: state.SnapshotSummary{
		CreatedAt:  time.Date(2026, 5, 27, 10, 0, 0, 0, time.UTC),
		Components: []state.SnapshotComponent{{Name: "app", Digest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
	}}
	results := ValidateProjectImages(project, ValidationOptions{
		SnapshotState:        st,
		RequireSnapshotMatch: true,
		MaxSnapshotAge:       72 * time.Hour,
		Now:                  time.Date(2026, 5, 28, 10, 0, 0, 0, time.UTC),
		AllowImageNames:      map[string]string{},
	})
	byName := map[string]ValidationResult{}
	for _, result := range results {
		byName[result.Name] = result
	}
	if byName["IMAGE_OK"].Severity != SeverityPass {
		t.Fatalf("IMAGE_OK severity = %s checks=%v", byName["IMAGE_OK"].Severity, byName["IMAGE_OK"].Checks)
	}
	if byName["IMAGE_TAG"].Severity != SeverityFail {
		t.Fatalf("IMAGE_TAG severity = %s", byName["IMAGE_TAG"].Severity)
	}
}

func TestValidateProjectImagesStaleSnapshotBlocks(t *testing.T) {
	project := &config.Project{Images: []config.ImageEntry{{Name: "IMAGE_OK", Value: "quay.io/org/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}}
	st := &state.SnapshotState{Snapshot: state.SnapshotSummary{CreatedAt: time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)}}
	results := ValidateProjectImages(project, ValidationOptions{
		SnapshotState:  st,
		MaxSnapshotAge: 72 * time.Hour,
		Now:            time.Date(2026, 5, 27, 10, 0, 0, 0, time.UTC),
	})
	if !HasBlockingResults(results, "fail") {
		t.Fatalf("expected stale snapshot to block: %#v", results)
	}
}
