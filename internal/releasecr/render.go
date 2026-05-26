package releasecr

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/openshift-pipelines/release-ready/internal/state"
	"sigs.k8s.io/yaml"
)

type Input struct {
	Namespace       string
	ReleasePlan     string
	Phase           string
	ReleaseVersion  string
	Author          string
	SnapshotState   *state.SnapshotState
	CVEs            []string
	FixedIssues     []string
	ReleaseNotes    string
	AdditionalData  map[string]any
	GracePeriodDays *int
	GeneratedAt     time.Time
}

type Release struct {
	APIVersion string      `json:"apiVersion" yaml:"apiVersion"`
	Kind       string      `json:"kind" yaml:"kind"`
	Metadata   ReleaseMeta `json:"metadata" yaml:"metadata"`
	Spec       ReleaseSpec `json:"spec" yaml:"spec"`
}

type ReleaseMeta struct {
	GenerateName string            `json:"generateName" yaml:"generateName"`
	Namespace    string            `json:"namespace" yaml:"namespace"`
	Labels       map[string]string `json:"labels" yaml:"labels"`
	Annotations  map[string]string `json:"annotations,omitempty" yaml:"annotations,omitempty"`
}

type ReleaseSpec struct {
	ReleasePlan     string         `json:"releasePlan" yaml:"releasePlan"`
	Snapshot        string         `json:"snapshot" yaml:"snapshot"`
	Data            map[string]any `json:"data,omitempty" yaml:"data,omitempty"`
	GracePeriodDays *int           `json:"gracePeriodDays,omitempty" yaml:"gracePeriodDays,omitempty"`
}

func Render(input Input) ([]byte, error) {
	if input.SnapshotState == nil {
		return nil, fmt.Errorf("snapshot state is required")
	}
	if strings.TrimSpace(input.Namespace) == "" {
		return nil, fmt.Errorf("namespace is required")
	}
	if strings.TrimSpace(input.ReleasePlan) == "" {
		return nil, fmt.Errorf("release plan is required")
	}
	if strings.TrimSpace(input.Author) == "" {
		return nil, fmt.Errorf("author is required")
	}
	if input.GeneratedAt.IsZero() {
		input.GeneratedAt = time.Now().UTC()
	}
	data := map[string]any{}
	for k, v := range input.AdditionalData {
		data[k] = v
	}
	if strings.TrimSpace(input.ReleaseVersion) != "" {
		data["releaseVersion"] = input.ReleaseVersion
	}
	if input.SnapshotState.Phase != "" || input.Phase != "" {
		data["phase"] = firstNonEmpty(input.Phase, input.SnapshotState.Phase)
	}
	data["snapshot"] = map[string]any{
		"name":        input.SnapshotState.Snapshot.Name,
		"namespace":   input.SnapshotState.Snapshot.Namespace,
		"uid":         input.SnapshotState.Snapshot.UID,
		"application": input.SnapshotState.Snapshot.Application,
		"components":  input.SnapshotState.Snapshot.Components,
	}
	data["cves"] = nonNilStrings(input.CVEs)
	data["fixedIssues"] = nonNilStrings(input.FixedIssues)
	data["releaseNotes"] = input.ReleaseNotes
	data["generatedAt"] = input.GeneratedAt.Format(time.RFC3339)

	phase := firstNonEmpty(input.Phase, input.SnapshotState.Phase, "release")
	rel := Release{
		APIVersion: "appstudio.redhat.com/v1alpha1",
		Kind:       "Release",
		Metadata: ReleaseMeta{
			GenerateName: fmt.Sprintf("%s-%s-", sanitizeName(phase), sanitizeName(input.SnapshotState.Snapshot.Name)),
			Namespace:    input.Namespace,
			Labels: map[string]string{
				"release.appstudio.openshift.io/automated": "false",
				"release.appstudio.openshift.io/author":    input.Author,
			},
			Annotations: map[string]string{
				"release-ready.openshift-pipelines.dev/phase":        phase,
				"release-ready.openshift-pipelines.dev/snapshot-uid": input.SnapshotState.Snapshot.UID,
			},
		},
		Spec: ReleaseSpec{
			ReleasePlan:     input.ReleasePlan,
			Snapshot:        input.SnapshotState.Snapshot.Name,
			Data:            data,
			GracePeriodDays: input.GracePeriodDays,
		},
	}
	return yaml.Marshal(rel)
}

func LoadDataFile(path string) (map[string]any, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := yaml.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func LoadListFile(path string) ([]string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var wrapped struct {
		CVEs        []string `json:"cves" yaml:"cves"`
		FixedIssues []string `json:"fixedIssues" yaml:"fixedIssues"`
		Issues      []string `json:"issues" yaml:"issues"`
	}
	if err := yaml.Unmarshal(b, &wrapped); err == nil {
		if len(wrapped.CVEs) > 0 {
			return wrapped.CVEs, nil
		}
		if len(wrapped.FixedIssues) > 0 {
			return wrapped.FixedIssues, nil
		}
		if len(wrapped.Issues) > 0 {
			return wrapped.Issues, nil
		}
	}
	var items []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		items = append(items, strings.TrimPrefix(line, "- "))
	}
	return items, nil
}

func LoadNotesFile(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func sanitizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
