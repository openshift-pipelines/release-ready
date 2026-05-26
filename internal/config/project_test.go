package config

import "testing"

func TestLoadProjectCurrentFile(t *testing.T) {
	project, err := LoadProject("../../project.yaml")
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Versions.Current == "" {
		t.Fatalf("expected current version")
	}
	if len(project.Images) == 0 {
		t.Fatalf("expected images")
	}
	if _, ok := project.ImageByName("IMAGE_PAC_PAC_CLI"); !ok {
		t.Fatalf("expected PAC CLI image")
	}
}
