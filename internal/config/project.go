package config

import (
	"fmt"
	"os"
	"strings"

	"sigs.k8s.io/yaml"
)

// Project is the release-ready project.yaml schema used by this CLI.
type Project struct {
	Versions ProjectVersions `json:"versions" yaml:"versions"`
	Images   []ImageEntry    `json:"images" yaml:"images"`
}

type ProjectVersions struct {
	Current       string         `json:"current" yaml:"current"`
	Previous      string         `json:"previous" yaml:"previous"`
	PreviousRange string         `json:"previous_range" yaml:"previous_range"`
	Channel       string         `json:"channel" yaml:"channel"`
	OpenShift     map[string]any `json:"openshift,omitempty" yaml:"openshift,omitempty"`
}

type ImageEntry struct {
	Name  string `json:"name" yaml:"name"`
	Value string `json:"value" yaml:"value"`
}

func LoadProject(path string) (*Project, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("project path is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p Project
	if err := yaml.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	if len(p.Images) == 0 {
		return nil, fmt.Errorf("project %s has no images", path)
	}
	return &p, nil
}

func (p *Project) ImageByName(name string) (ImageEntry, bool) {
	for _, img := range p.Images {
		if img.Name == name {
			return img, true
		}
	}
	return ImageEntry{}, false
}
