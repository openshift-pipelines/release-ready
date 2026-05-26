package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	github "github.com/google/go-github/v61/github"
	"github.com/openshift-pipelines/release-ready/internal/config"
	"github.com/openshift-pipelines/release-ready/internal/pacbuilder"
	"github.com/openshift-pipelines/release-ready/internal/state"
	"github.com/spf13/cobra"
)

func newCLICommand() *cobra.Command {
	cmd := &cobra.Command{Use: "cli", Short: "CLI release automation helpers"}
	pac := &cobra.Command{Use: "pac-builder", Short: "Resolve PAC_BUILDER digest and preview CLI PR updates"}
	pac.AddCommand(newPACBuilderResolveCommand())
	pac.AddCommand(newPACBuilderPRCommand())
	cmd.AddCommand(pac)
	return cmd
}

func newPACBuilderResolveCommand() *cobra.Command {
	var opts struct {
		snapshotStatePath string
		component         string
		projectPath       string
		imageName         string
		pacBuilder        string
		output            string
	}
	cmd := &cobra.Command{
		Use:   "resolve",
		Short: "Resolve the PAC_BUILDER image digest from snapshot state, project.yaml, or explicit override",
		RunE: func(cmd *cobra.Command, args []string) error {
			var st *state.SnapshotState
			var project *config.Project
			var err error
			if opts.snapshotStatePath != "" {
				st, err = state.LoadSnapshotState(opts.snapshotStatePath)
				if err != nil {
					return fmt.Errorf("load snapshot state: %w", err)
				}
			}
			if opts.projectPath != "" {
				project, err = config.LoadProject(opts.projectPath)
				if err != nil {
					return fmt.Errorf("load project: %w", err)
				}
			}
			resolved, err := pacbuilder.Resolve(pacbuilder.ResolveOptions{
				OverrideRef:   opts.pacBuilder,
				SnapshotState: st,
				Component:     opts.component,
				Project:       project,
				ImageName:     opts.imageName,
			})
			if err != nil {
				return err
			}
			switch strings.ToLower(opts.output) {
			case "json":
				b, err := json.MarshalIndent(resolved, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), string(b))
			case "text", "", "table":
				fmt.Fprintln(cmd.OutOrStdout(), resolved.Image)
			default:
				return fmt.Errorf("unsupported output format %q", opts.output)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.snapshotStatePath, "snapshot-state", "", "Snapshot state from rr snapshots resolve")
	cmd.Flags().StringVar(&opts.component, "component", "pipelines-as-code-cli", "Snapshot component name or substring to use")
	cmd.Flags().StringVar(&opts.projectPath, "project", "project.yaml", "Project file fallback for PAC CLI image")
	cmd.Flags().StringVar(&opts.imageName, "image-name", "IMAGE_PAC_PAC_CLI", "Project image name fallback")
	cmd.Flags().StringVar(&opts.pacBuilder, "pac-builder", "", "Explicit PAC_BUILDER image@sha256 override")
	cmd.Flags().StringVarP(&opts.output, "output", "o", "text", "Output format: text or json")
	return cmd
}

func newPACBuilderPRCommand() *cobra.Command {
	var opts struct {
		targetRepo string
		baseBranch string
		dockerfile string
		pacBuilder string
		version    string
		branch     string
		title      string
		body       string
		createPR   bool
		yes        bool
		dryRun     bool
	}
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "Preview or create a draft PR updating ARG PAC_BUILDER in the CLI Dockerfile",
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.targetRepo == "" {
				return fmt.Errorf("--target-repo is required")
			}
			if opts.baseBranch == "" {
				return fmt.Errorf("--base-branch is required")
			}
			if opts.dockerfile == "" {
				return fmt.Errorf("--dockerfile is required")
			}
			if opts.pacBuilder == "" {
				return fmt.Errorf("--pac-builder is required")
			}
			owner, repo, err := parseGitHubRepoURL(opts.targetRepo)
			if err != nil {
				return err
			}
			content, sha, err := readDockerfileContent(cmd, owner, repo, opts.baseBranch, opts.dockerfile, opts.createPR && !opts.dryRun)
			if err != nil {
				return err
			}
			updated, err := pacbuilder.UpdateDockerfile(content, opts.pacBuilder)
			if err != nil {
				return err
			}
			branch := opts.branch
			if branch == "" {
				branch = defaultPACBuilderBranch(opts.version, opts.pacBuilder)
			}
			title := opts.title
			if title == "" {
				title = defaultPACBuilderTitle(opts.version)
			}
			body := opts.body
			if body == "" {
				body = defaultPACBuilderBody(opts.version, opts.pacBuilder, opts.baseBranch)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "PAC_BUILDER PR plan\n")
			fmt.Fprintf(cmd.OutOrStdout(), "Repository: %s/%s\nBase branch: %s\nHead branch: %s\nDockerfile: %s\nTitle: %s\n\n", owner, repo, opts.baseBranch, branch, opts.dockerfile, title)
			fmt.Fprintln(cmd.OutOrStdout(), pacbuilder.BuildUnifiedDiff(opts.dockerfile, content, updated))
			if !opts.createPR || opts.dryRun {
				fmt.Fprintln(cmd.OutOrStdout(), "Dry-run only: no GitHub branch, commit, or PR was created.")
				return nil
			}
			if !opts.yes {
				return fmt.Errorf("refusing GitHub write without --yes")
			}
			url, err := createPACBuilderDraftPR(cmd, owner, repo, opts.baseBranch, branch, opts.dockerfile, content, updated, sha, title, body)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Created draft PR: %s\n", url)
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.targetRepo, "target-repo", "", "GitHub repository URL for openshift-pipelines/tektoncd-cli")
	cmd.Flags().StringVar(&opts.baseBranch, "base-branch", "", "Target release branch")
	cmd.Flags().StringVar(&opts.dockerfile, "dockerfile", ".konflux/dockerfiles/tkn.Dockerfile", "Dockerfile path containing ARG PAC_BUILDER")
	cmd.Flags().StringVar(&opts.pacBuilder, "pac-builder", "", "Resolved PAC_BUILDER image@sha256 reference")
	cmd.Flags().StringVar(&opts.version, "version", "", "OpenShift Pipelines version for branch/title/body context")
	cmd.Flags().StringVar(&opts.branch, "branch", "", "GitHub branch to create for actual PR; default derived from version or digest")
	cmd.Flags().StringVar(&opts.title, "title", "", "PR title override")
	cmd.Flags().StringVar(&opts.body, "body", "", "PR body override")
	cmd.Flags().BoolVar(&opts.createPR, "create-pr", false, "Create a GitHub branch, commit, and draft PR (requires --yes and GITHUB_TOKEN)")
	cmd.Flags().BoolVar(&opts.yes, "yes", false, "Confirm GitHub write operations")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "Force preview-only behavior even when --create-pr is set")
	return cmd
}

func readDockerfileContent(cmd *cobra.Command, owner, repo, baseBranch, path string, forceGitHub bool) (content string, sha string, err error) {
	if !forceGitHub {
		if b, err := os.ReadFile(path); err == nil {
			return string(b), "", nil
		}
		if abs, err := filepath.Abs(path); err == nil {
			if b, err := os.ReadFile(abs); err == nil {
				return string(b), "", nil
			}
		}
	}
	gh := githubClient(cmd.Context())
	file, _, resp, err := gh.Repositories.GetContents(cmd.Context(), owner, repo, path, &github.RepositoryContentGetOptions{Ref: baseBranch})
	if err != nil {
		if resp != nil && resp.Response != nil && resp.StatusCode == http.StatusNotFound {
			return "", "", fmt.Errorf("dockerfile %s not found on %s/%s branch %s", path, owner, repo, baseBranch)
		}
		return "", "", err
	}
	if file == nil {
		return "", "", fmt.Errorf("%s is not a file", path)
	}
	content, err = file.GetContent()
	if err != nil {
		return "", "", err
	}
	return content, file.GetSHA(), nil
}

func createPACBuilderDraftPR(cmd *cobra.Command, owner, repo, baseBranch, branch, path, before, after, sha, title, body string) (string, error) {
	if before == after {
		return "", fmt.Errorf("dockerfile already contains requested PAC_BUILDER value")
	}
	if sha == "" {
		return "", fmt.Errorf("file SHA is required for GitHub update; fetch the Dockerfile from GitHub instead of a local-only path")
	}
	ctx := cmd.Context()
	gh := githubClient(ctx)
	baseRef, _, err := gh.Git.GetRef(ctx, owner, repo, "refs/heads/"+baseBranch)
	if err != nil {
		return "", fmt.Errorf("get base ref: %w", err)
	}
	newRef := &github.Reference{Ref: github.String("refs/heads/" + branch), Object: &github.GitObject{SHA: baseRef.Object.SHA}}
	if _, resp, err := gh.Git.CreateRef(ctx, owner, repo, newRef); err != nil {
		if resp == nil || resp.StatusCode != http.StatusUnprocessableEntity {
			return "", fmt.Errorf("create branch: %w", err)
		}
	}
	message := "Update PAC_BUILDER"
	_, _, err = gh.Repositories.UpdateFile(ctx, owner, repo, path, &github.RepositoryContentFileOptions{
		Message: github.String(message),
		Content: []byte(after),
		SHA:     github.String(sha),
		Branch:  github.String(branch),
	})
	if err != nil {
		return "", fmt.Errorf("update dockerfile: %w", err)
	}
	pr, _, err := gh.PullRequests.Create(ctx, owner, repo, &github.NewPullRequest{
		Title: github.String(title),
		Head:  github.String(branch),
		Base:  github.String(baseBranch),
		Body:  github.String(body),
		Draft: github.Bool(true),
	})
	if err != nil {
		return "", fmt.Errorf("create draft PR: %w", err)
	}
	return pr.GetHTMLURL(), nil
}

func defaultPACBuilderBranch(version, ref string) string {
	if version != "" {
		return "release-ready/pac-builder-" + sanitizeBranchPart(version)
	}
	digest := ref
	if idx := strings.LastIndex(ref, "sha256:"); idx >= 0 {
		digest = ref[idx+len("sha256:"):]
	}
	if len(digest) > 12 {
		digest = digest[:12]
	}
	return "release-ready/pac-builder-" + sanitizeBranchPart(digest)
}

func defaultPACBuilderTitle(version string) string {
	if version != "" {
		return "Update PAC_BUILDER for OpenShift Pipelines " + version
	}
	return "Update PAC_BUILDER for OpenShift Pipelines release"
}

func defaultPACBuilderBody(version, ref, baseBranch string) string {
	var b strings.Builder
	fmt.Fprintln(&b, "Updates `ARG PAC_BUILDER` to the resolved release image digest.")
	fmt.Fprintln(&b)
	if version != "" {
		fmt.Fprintf(&b, "- OpenShift Pipelines version: `%s`\n", version)
	}
	fmt.Fprintf(&b, "- Base branch: `%s`\n", baseBranch)
	fmt.Fprintf(&b, "- PAC_BUILDER: `%s`\n", ref)
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "This PR was generated in draft mode for release-captain review.")
	return b.String()
}

func sanitizeBranchPart(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '/' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-/.")
}
