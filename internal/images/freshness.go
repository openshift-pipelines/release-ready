package images

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/openshift-pipelines/release-ready/internal/config"
	"github.com/openshift-pipelines/release-ready/internal/state"
)

type Severity string

const (
	SeverityPass    Severity = "PASS"
	SeverityWarn    Severity = "WARN"
	SeverityFail    Severity = "FAIL"
	SeverityUnknown Severity = "UNKNOWN"
)

type ValidationOptions struct {
	AllowImageNames      map[string]string
	SnapshotState        *state.SnapshotState
	RequireSnapshotMatch bool
	MaxSnapshotAge       time.Duration
	Now                  time.Time
}

type ValidationResult struct {
	Name     string   `json:"name" yaml:"name"`
	Image    string   `json:"image" yaml:"image"`
	Severity Severity `json:"severity" yaml:"severity"`
	Checks   []string `json:"checks" yaml:"checks"`
}

func ValidateProjectImages(project *config.Project, opts ValidationOptions) []ValidationResult {
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}
	snapshotDigests := map[string]state.SnapshotComponent{}
	if opts.SnapshotState != nil {
		for _, c := range opts.SnapshotState.Snapshot.Components {
			if c.Digest != "" {
				snapshotDigests[c.Digest] = c
			}
		}
	}
	results := make([]ValidationResult, 0, len(project.Images))
	for _, img := range project.Images {
		res := ValidationResult{Name: img.Name, Image: img.Value, Severity: SeverityPass}
		if !IsDigestPinned(img.Value) {
			if reason, ok := opts.AllowImageNames[img.Name]; ok {
				res.Severity = maxSeverity(res.Severity, SeverityWarn)
				res.Checks = append(res.Checks, fmt.Sprintf("allowlisted non-digest image: %s", reason))
			} else {
				res.Severity = maxSeverity(res.Severity, SeverityFail)
				res.Checks = append(res.Checks, "image is not digest-pinned")
			}
		} else {
			res.Checks = append(res.Checks, "digest pinned")
		}

		if opts.SnapshotState != nil && IsDigestPinned(img.Value) {
			digest := DigestOnly(img.Value)
			if component, ok := snapshotDigests[digest]; ok {
				res.Checks = append(res.Checks, fmt.Sprintf("matches snapshot component %s", component.Name))
			} else if opts.RequireSnapshotMatch {
				res.Severity = maxSeverity(res.Severity, SeverityFail)
				res.Checks = append(res.Checks, "digest not found in selected snapshot")
			} else {
				res.Severity = maxSeverity(res.Severity, SeverityWarn)
				res.Checks = append(res.Checks, "digest not found in selected snapshot")
			}
		}

		if opts.SnapshotState != nil && opts.MaxSnapshotAge > 0 {
			created := opts.SnapshotState.Snapshot.CreatedAt
			if created.IsZero() {
				res.Severity = maxSeverity(res.Severity, SeverityUnknown)
				res.Checks = append(res.Checks, "snapshot creation time unavailable")
			} else if age := opts.Now.Sub(created); age > opts.MaxSnapshotAge {
				res.Severity = maxSeverity(res.Severity, SeverityFail)
				res.Checks = append(res.Checks, fmt.Sprintf("snapshot age %s exceeds max age %s", age.Round(time.Second), opts.MaxSnapshotAge))
			} else {
				res.Checks = append(res.Checks, fmt.Sprintf("snapshot age %s within max age %s", opts.Now.Sub(created).Round(time.Second), opts.MaxSnapshotAge))
			}
		}
		if len(res.Checks) == 0 {
			res.Checks = append(res.Checks, "no checks evaluated")
		}
		results = append(results, res)
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Name < results[j].Name })
	return results
}

func HasBlockingResults(results []ValidationResult, unknownPolicy string) bool {
	for _, r := range results {
		switch r.Severity {
		case SeverityFail:
			return true
		case SeverityUnknown:
			if strings.EqualFold(unknownPolicy, "fail") {
				return true
			}
		}
	}
	return false
}

func DefaultAllowlist() map[string]string {
	return map[string]string{
		"IMAGE_ADDONS_TKN_CLI_SERVE": "released registry.redhat.io tkn serve image is intentionally managed outside Konflux for now",
	}
}

func maxSeverity(a, b Severity) Severity {
	if severityRank(b) > severityRank(a) {
		return b
	}
	return a
}

func severityRank(s Severity) int {
	switch s {
	case SeverityFail:
		return 4
	case SeverityUnknown:
		return 3
	case SeverityWarn:
		return 2
	case SeverityPass:
		return 1
	default:
		return 0
	}
}
