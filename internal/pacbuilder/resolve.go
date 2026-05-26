package pacbuilder

import (
	"fmt"
	"strings"

	"github.com/openshift-pipelines/release-ready/internal/config"
	"github.com/openshift-pipelines/release-ready/internal/images"
	"github.com/openshift-pipelines/release-ready/internal/state"
)

type ResolveOptions struct {
	OverrideRef   string
	SnapshotState *state.SnapshotState
	Component     string
	Project       *config.Project
	ImageName     string
}

type Resolved struct {
	Image        string `json:"image" yaml:"image"`
	Digest       string `json:"digest" yaml:"digest"`
	Source       string `json:"source" yaml:"source"`
	Component    string `json:"component,omitempty" yaml:"component,omitempty"`
	SnapshotName string `json:"snapshotName,omitempty" yaml:"snapshotName,omitempty"`
	ImageName    string `json:"imageName,omitempty" yaml:"imageName,omitempty"`
}

func Resolve(opts ResolveOptions) (Resolved, error) {
	if strings.TrimSpace(opts.OverrideRef) != "" {
		if err := images.ValidateDigestRef(opts.OverrideRef); err != nil {
			return Resolved{}, err
		}
		return resolvedFromRef(opts.OverrideRef, "override", "", "", ""), nil
	}
	componentQuery := strings.ToLower(strings.TrimSpace(opts.Component))
	if opts.SnapshotState != nil {
		for _, c := range opts.SnapshotState.Snapshot.Components {
			name := strings.ToLower(c.Name)
			if componentQuery == "" || name == componentQuery || strings.Contains(name, componentQuery) {
				if err := images.ValidateDigestRef(c.ContainerImage); err != nil {
					return Resolved{}, fmt.Errorf("snapshot component %s has invalid PAC_BUILDER image: %w", c.Name, err)
				}
				return resolvedFromRef(c.ContainerImage, "snapshot", c.Name, opts.SnapshotState.Snapshot.Name, ""), nil
			}
		}
	}
	imageName := opts.ImageName
	if imageName == "" {
		imageName = "IMAGE_PAC_PAC_CLI"
	}
	if opts.Project != nil {
		if img, ok := opts.Project.ImageByName(imageName); ok {
			if err := images.ValidateDigestRef(img.Value); err != nil {
				return Resolved{}, fmt.Errorf("project image %s has invalid PAC_BUILDER image: %w", imageName, err)
			}
			return resolvedFromRef(img.Value, "project", "", "", imageName), nil
		}
	}
	return Resolved{}, fmt.Errorf("could not resolve PAC_BUILDER from override, snapshot component %q, or project image %q", opts.Component, imageName)
}

func resolvedFromRef(ref, source, component, snapshotName, imageName string) Resolved {
	return Resolved{
		Image:        ref,
		Digest:       images.DigestOnly(ref),
		Source:       source,
		Component:    component,
		SnapshotName: snapshotName,
		ImageName:    imageName,
	}
}
