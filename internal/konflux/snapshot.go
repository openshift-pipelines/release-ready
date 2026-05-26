package konflux

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/openshift-pipelines/release-ready/internal/images"
	"github.com/openshift-pipelines/release-ready/internal/state"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var SnapshotGVR = schema.GroupVersionResource{Group: "appstudio.redhat.com", Version: "v1alpha1", Resource: "snapshots"}

type ResolveOptions struct {
	Namespace             string
	Application           string
	RequiredConditionType string
	RequireSourceRevision bool
	MatchLabels           map[string]string
	Limit                 int
}

type SnapshotCandidate struct {
	Summary    state.SnapshotSummary    `json:"snapshot" yaml:"snapshot"`
	Validation []state.ValidationRecord `json:"validation,omitempty" yaml:"validation,omitempty"`
}

func (c SnapshotCandidate) Valid() bool {
	for _, v := range c.Validation {
		if strings.EqualFold(v.Level, "fail") {
			return false
		}
	}
	return true
}

func ResolveSnapshots(ctx context.Context, dyn dynamic.Interface, opts ResolveOptions) ([]SnapshotCandidate, error) {
	if dyn == nil {
		return nil, fmt.Errorf("dynamic Kubernetes client is required")
	}
	if strings.TrimSpace(opts.Namespace) == "" {
		return nil, fmt.Errorf("namespace is required")
	}
	if strings.TrimSpace(opts.Application) == "" {
		return nil, fmt.Errorf("application is required")
	}
	list, err := dyn.Resource(SnapshotGVR).Namespace(opts.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var candidates []SnapshotCandidate
	for i := range list.Items {
		item := list.Items[i]
		app, _, _ := unstructured.NestedString(item.Object, "spec", "application")
		if app != opts.Application {
			continue
		}
		if !matchesLabels(item.GetLabels(), opts.MatchLabels) {
			continue
		}
		summary := snapshotSummaryFromUnstructured(&item)
		validation := ValidateSnapshot(summary, opts)
		candidates = append(candidates, SnapshotCandidate{Summary: summary, Validation: validation})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].Summary.CreatedAt.After(candidates[j].Summary.CreatedAt)
	})
	if opts.Limit > 0 && len(candidates) > opts.Limit {
		candidates = candidates[:opts.Limit]
	}
	return candidates, nil
}

func ValidateSnapshot(summary state.SnapshotSummary, opts ResolveOptions) []state.ValidationRecord {
	var out []state.ValidationRecord
	if summary.Name == "" {
		out = append(out, state.ValidationRecord{Level: "fail", Message: "snapshot name is missing"})
	}
	if len(summary.Components) == 0 {
		out = append(out, state.ValidationRecord{Level: "fail", Subject: summary.Name, Message: "snapshot has no components"})
	}
	for _, c := range summary.Components {
		if !images.IsDigestPinned(c.ContainerImage) {
			out = append(out, state.ValidationRecord{Level: "fail", Subject: c.Name, Message: fmt.Sprintf("component image is not digest-pinned: %s", c.ContainerImage)})
		}
		if opts.RequireSourceRevision && strings.TrimSpace(c.SourceGitRevision) == "" {
			out = append(out, state.ValidationRecord{Level: "fail", Subject: c.Name, Message: "component source.git.revision is required but missing"})
		}
	}
	if opts.RequiredConditionType != "" {
		matched := false
		for _, cond := range summary.Conditions {
			if cond.Type == opts.RequiredConditionType {
				matched = true
				if !strings.EqualFold(cond.Status, "True") {
					out = append(out, state.ValidationRecord{Level: "fail", Subject: cond.Type, Message: fmt.Sprintf("required condition is %s", cond.Status)})
				}
			}
		}
		if !matched {
			out = append(out, state.ValidationRecord{Level: "fail", Subject: opts.RequiredConditionType, Message: "required condition not found"})
		}
	}
	if len(out) == 0 {
		out = append(out, state.ValidationRecord{Level: "pass", Subject: summary.Name, Message: "snapshot is valid"})
	}
	return out
}

func snapshotSummaryFromUnstructured(item *unstructured.Unstructured) state.SnapshotSummary {
	app, _, _ := unstructured.NestedString(item.Object, "spec", "application")
	components := extractComponents(item)
	return state.SnapshotSummary{
		Name:        item.GetName(),
		Namespace:   item.GetNamespace(),
		UID:         string(item.GetUID()),
		Application: app,
		CreatedAt:   item.GetCreationTimestamp().Time.UTC(),
		Components:  components,
		Conditions:  extractConditions(item),
		Labels:      copyStringMap(item.GetLabels()),
		Annotations: copyStringMap(item.GetAnnotations()),
	}
}

func extractComponents(item *unstructured.Unstructured) []state.SnapshotComponent {
	raw, ok, _ := unstructured.NestedSlice(item.Object, "spec", "components")
	if !ok {
		return nil
	}
	out := make([]state.SnapshotComponent, 0, len(raw))
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		imageRef, _ := m["containerImage"].(string)
		repo, digest, _ := images.SplitDigest(imageRef)
		var gitURL, gitRevision string
		if source, ok := m["source"].(map[string]any); ok {
			if git, ok := source["git"].(map[string]any); ok {
				gitURL, _ = git["url"].(string)
				gitRevision, _ = git["revision"].(string)
			}
		}
		out = append(out, state.SnapshotComponent{
			Name:              name,
			ContainerImage:    imageRef,
			Repository:        repo,
			Digest:            digest,
			SourceGitURL:      gitURL,
			SourceGitRevision: gitRevision,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func extractConditions(item *unstructured.Unstructured) []state.Condition {
	raw, ok, _ := unstructured.NestedSlice(item.Object, "status", "conditions")
	if !ok {
		return nil
	}
	out := make([]state.Condition, 0, len(raw))
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		cond := state.Condition{}
		cond.Type, _ = m["type"].(string)
		cond.Status, _ = m["status"].(string)
		cond.Reason, _ = m["reason"].(string)
		cond.Message, _ = m["message"].(string)
		if rawTime, ok := m["lastTransitionTime"].(string); ok && rawTime != "" {
			if t, err := time.Parse(time.RFC3339, rawTime); err == nil {
				cond.LastTransitionTime = t.UTC()
			}
		}
		out = append(out, cond)
	}
	return out
}

func matchesLabels(labels map[string]string, required map[string]string) bool {
	for k, v := range required {
		if labels[k] != v {
			return false
		}
	}
	return true
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
