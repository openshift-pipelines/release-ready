package qe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Signal struct {
	Release              string    `json:"release" yaml:"release"`
	Environment          string    `json:"environment" yaml:"environment"`
	Status               string    `json:"status" yaml:"status"`
	CheckedAt            time.Time `json:"checkedAt" yaml:"checkedAt"`
	ApprovedBy           string    `json:"approvedBy,omitempty" yaml:"approvedBy,omitempty"`
	Evidence             []string  `json:"evidence" yaml:"evidence"`
	MissingPrerequisites []string  `json:"missingPrerequisites,omitempty" yaml:"missingPrerequisites,omitempty"`
}

type Result struct {
	Release              string    `json:"release" yaml:"release"`
	Environment          string    `json:"environment" yaml:"environment"`
	Source               string    `json:"source" yaml:"source"`
	Status               string    `json:"status" yaml:"status"`
	Cleared              bool      `json:"cleared" yaml:"cleared"`
	Reason               string    `json:"reason" yaml:"reason"`
	CheckedAt            time.Time `json:"checkedAt,omitempty" yaml:"checkedAt,omitempty"`
	ApprovedBy           string    `json:"approvedBy,omitempty" yaml:"approvedBy,omitempty"`
	Evidence             []string  `json:"evidence,omitempty" yaml:"evidence,omitempty"`
	MissingPrerequisites []string  `json:"missingPrerequisites,omitempty" yaml:"missingPrerequisites,omitempty"`
}

type EvaluateOptions struct {
	Release     string
	Environment string
	Source      string
	MaxAge      time.Duration
	Now         time.Time
}

func LoadSignalFile(path string) (*Signal, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return DecodeSignal(b)
}

func LoadSignalURL(ctx context.Context, rawURL string, client *http.Client) (*Signal, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("GET %s returned %s", rawURL, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return DecodeSignal(b)
}

func DecodeSignal(b []byte) (*Signal, error) {
	var signal Signal
	if err := json.Unmarshal(b, &signal); err != nil {
		return nil, err
	}
	return &signal, nil
}

func Evaluate(signal Signal, opts EvaluateOptions) Result {
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}
	status := strings.ToLower(strings.TrimSpace(signal.Status))
	res := Result{
		Release:              signal.Release,
		Environment:          signal.Environment,
		Source:               opts.Source,
		Status:               status,
		CheckedAt:            signal.CheckedAt,
		ApprovedBy:           signal.ApprovedBy,
		Evidence:             append([]string(nil), signal.Evidence...),
		MissingPrerequisites: append([]string(nil), signal.MissingPrerequisites...),
	}
	if strings.TrimSpace(opts.Release) == "" {
		res.Reason = "requested release is required"
		return res
	}
	if strings.TrimSpace(opts.Environment) == "" {
		res.Reason = "requested environment is required"
		return res
	}
	if signal.Release != opts.Release {
		res.Reason = fmt.Sprintf("signal release %q does not match requested release %q", signal.Release, opts.Release)
		return res
	}
	if !strings.EqualFold(signal.Environment, opts.Environment) {
		res.Reason = fmt.Sprintf("signal environment %q does not match requested environment %q", signal.Environment, opts.Environment)
		return res
	}
	if status == "" {
		res.Reason = "QE status is missing"
		return res
	}
	if signal.CheckedAt.IsZero() {
		res.Reason = "QE checkedAt timestamp is missing"
		return res
	}
	if opts.MaxAge > 0 && opts.Now.Sub(signal.CheckedAt) > opts.MaxAge {
		res.Reason = fmt.Sprintf("QE signal is stale: age %s exceeds max age %s", opts.Now.Sub(signal.CheckedAt).Round(time.Second), opts.MaxAge)
		return res
	}
	if isClearedStatus(status) {
		if len(signal.Evidence) == 0 {
			res.Reason = "QE signal is cleared but has no evidence links"
			return res
		}
		res.Cleared = true
		res.Reason = "QE gate cleared"
		return res
	}
	if len(signal.MissingPrerequisites) > 0 {
		res.Reason = "QE gate is blocked by missing prerequisites"
		return res
	}
	res.Reason = fmt.Sprintf("QE gate is not cleared: status=%s", status)
	return res
}

func isClearedStatus(status string) bool {
	switch status {
	case "passed", "pass", "approved", "cleared":
		return true
	default:
		return false
	}
}
