package konflux

import (
	"context"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic/fake"
)

func TestResolveSnapshotsSortsAndValidates(t *testing.T) {
	older := snapshotObject("old", "app", "2026-05-26T10:00:00Z", "component", "quay.io/org/component@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "abc", "True")
	newer := snapshotObject("new", "app", "2026-05-27T10:00:00Z", "component", "quay.io/org/component@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "def", "True")
	wrongApp := snapshotObject("wrong", "other", "2026-05-28T10:00:00Z", "component", "quay.io/org/component@sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", "ghi", "True")
	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{SnapshotGVR: "SnapshotList"}, older, newer, wrongApp)

	candidates, err := ResolveSnapshots(context.Background(), dyn, ResolveOptions{Namespace: "tenant", Application: "app", RequiredConditionType: "Ready", RequireSourceRevision: true})
	if err != nil {
		t.Fatalf("ResolveSnapshots: %v", err)
	}
	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}
	if got := candidates[0].Summary.Name; got != "new" {
		t.Fatalf("newest candidate first = %q", got)
	}
	if !candidates[0].Valid() {
		t.Fatalf("new candidate should be valid: %#v", candidates[0].Validation)
	}
	if got := candidates[0].Summary.Components[0].Digest; got == "" {
		t.Fatalf("expected digest extraction")
	}
}

func TestResolveSnapshotsInvalidComponentBlocks(t *testing.T) {
	obj := snapshotObject("bad", "app", "2026-05-27T10:00:00Z", "component", "quay.io/org/component:latest", "", "False")
	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{SnapshotGVR: "SnapshotList"}, obj)

	candidates, err := ResolveSnapshots(context.Background(), dyn, ResolveOptions{Namespace: "tenant", Application: "app", RequiredConditionType: "Ready", RequireSourceRevision: true})
	if err != nil {
		t.Fatalf("ResolveSnapshots: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate")
	}
	if candidates[0].Valid() {
		t.Fatalf("candidate should be invalid: %#v", candidates[0].Validation)
	}
}

func snapshotObject(name, app, created, componentName, image, revision, ready string) *unstructured.Unstructured {
	createdAt, _ := time.Parse(time.RFC3339, created)
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "appstudio.redhat.com/v1alpha1",
			"kind":       "Snapshot",
			"metadata": map[string]any{
				"name":              name,
				"namespace":         "tenant",
				"uid":               string(types.UID(name + "-uid")),
				"creationTimestamp": createdAt.Format(time.RFC3339),
			},
			"spec": map[string]any{
				"application": app,
				"components": []any{
					map[string]any{
						"name":           componentName,
						"containerImage": image,
						"source": map[string]any{
							"git": map[string]any{
								"url":      "https://github.com/example/repo",
								"revision": revision,
							},
						},
					},
				},
			},
			"status": map[string]any{
				"conditions": []any{
					map[string]any{"type": "Ready", "status": ready, "lastTransitionTime": createdAt.Format(time.RFC3339)},
				},
			},
		},
	}
}
