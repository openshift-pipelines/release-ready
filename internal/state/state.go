package state

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"sigs.k8s.io/yaml"
)

const (
	SnapshotStateAPIVersion = "release-ready.openshift-pipelines.dev/v1alpha1"
	SnapshotStateKind       = "SnapshotState"
)

type SnapshotState struct {
	APIVersion  string             `json:"apiVersion" yaml:"apiVersion"`
	Kind        string             `json:"kind" yaml:"kind"`
	Phase       string             `json:"phase,omitempty" yaml:"phase,omitempty"`
	ReleasePlan string             `json:"releasePlan,omitempty" yaml:"releasePlan,omitempty"`
	Application string             `json:"application" yaml:"application"`
	ResolvedAt  time.Time          `json:"resolvedAt" yaml:"resolvedAt"`
	Snapshot    SnapshotSummary    `json:"snapshot" yaml:"snapshot"`
	Validation  []ValidationRecord `json:"validation,omitempty" yaml:"validation,omitempty"`
}

type SnapshotSummary struct {
	Name        string              `json:"name" yaml:"name"`
	Namespace   string              `json:"namespace" yaml:"namespace"`
	UID         string              `json:"uid,omitempty" yaml:"uid,omitempty"`
	Application string              `json:"application" yaml:"application"`
	CreatedAt   time.Time           `json:"createdAt" yaml:"createdAt"`
	Components  []SnapshotComponent `json:"components" yaml:"components"`
	Conditions  []Condition         `json:"conditions,omitempty" yaml:"conditions,omitempty"`
	Labels      map[string]string   `json:"labels,omitempty" yaml:"labels,omitempty"`
	Annotations map[string]string   `json:"annotations,omitempty" yaml:"annotations,omitempty"`
}

type SnapshotComponent struct {
	Name              string `json:"name" yaml:"name"`
	ContainerImage    string `json:"containerImage" yaml:"containerImage"`
	Repository        string `json:"repository,omitempty" yaml:"repository,omitempty"`
	Digest            string `json:"digest,omitempty" yaml:"digest,omitempty"`
	SourceGitURL      string `json:"sourceGitURL,omitempty" yaml:"sourceGitURL,omitempty"`
	SourceGitRevision string `json:"sourceGitRevision,omitempty" yaml:"sourceGitRevision,omitempty"`
}

type Condition struct {
	Type               string    `json:"type" yaml:"type"`
	Status             string    `json:"status" yaml:"status"`
	Reason             string    `json:"reason,omitempty" yaml:"reason,omitempty"`
	Message            string    `json:"message,omitempty" yaml:"message,omitempty"`
	LastTransitionTime time.Time `json:"lastTransitionTime,omitempty" yaml:"lastTransitionTime,omitempty"`
}

type ValidationRecord struct {
	Level   string `json:"level" yaml:"level"`
	Subject string `json:"subject,omitempty" yaml:"subject,omitempty"`
	Message string `json:"message" yaml:"message"`
}

func NewSnapshotState(phase, releasePlan, application string, snapshot SnapshotSummary, validation []ValidationRecord) SnapshotState {
	return SnapshotState{
		APIVersion:  SnapshotStateAPIVersion,
		Kind:        SnapshotStateKind,
		Phase:       phase,
		ReleasePlan: releasePlan,
		Application: application,
		ResolvedAt:  time.Now().UTC(),
		Snapshot:    snapshot,
		Validation:  validation,
	}
}

func LoadSnapshotState(path string) (*SnapshotState, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("snapshot state path is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st SnapshotState
	if err := yaml.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	if st.Snapshot.Name == "" {
		return nil, fmt.Errorf("snapshot state %s does not contain snapshot.name", path)
	}
	return &st, nil
}

func SaveSnapshotState(path string, st SnapshotState) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("snapshot state path is required")
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}
