package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	github "github.com/google/go-github/v61/github"
	"github.com/spf13/cobra"
	"golang.org/x/oauth2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	defaultNamespace = "tekton-ecosystem-tenant"
)

func main() {
	rootCmd := newRootCommand()
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func newRootCommand() *cobra.Command {
	// Work around glog in client-go using flags.
	// Ensure tests/commands don't exit due to unknown flags when running under Cobra.
	_ = flag.CommandLine.Parse([]string{})

	rootCmd := &cobra.Command{
		Use:   "rr",
		Short: "release-ready CLI",
	}

	rootCmd.AddCommand(newCICommand())
	rootCmd.AddCommand(newCheckSHACommand())
	rootCmd.AddCommand(newSnapshotsCommand())
	rootCmd.AddCommand(newImagesCommand())
	rootCmd.AddCommand(newQEGateCommand())
	rootCmd.AddCommand(newQECommand())
	rootCmd.AddCommand(newReleaseCRCommand())
	rootCmd.AddCommand(newCLICommand())

	return rootCmd
}

func newCICommand() *cobra.Command {
	var (
		repoURL       string
		namespace     string
		branch        string
		allNamespaces bool
	)

	cmd := &cobra.Command{
		Use:   "ci",
		Short: "Print PipelineRun names for the latest commit",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(repoURL) == "" {
				return errors.New("--repo is required (e.g. https://github.com/openshift-pipelines/tektoncd-pipeline)")
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			owner, repo, err := parseGitHubRepoURL(repoURL)
			if err != nil {
				return fmt.Errorf("parse repo url: %w", err)
			}

			sha, err := getLatestCommitSHA(ctx, owner, repo, branch)
			if err != nil {
				return fmt.Errorf("get latest commit for branch %s: %w", branch, err)
			}

			var names []string
			// Best-effort cluster query; if it fails, fall back to GitHub check run names.
			if client, err := dynamicKubeClient(); err == nil {
				names, _ = listPipelineRunsForSHA(ctx, client, namespace, sha)
				if allNamespaces && len(names) == 0 {
					names, _ = listPipelineRunsAllNamespacesForSHA(ctx, client, sha)
				}
			}

			if len(names) == 0 {
				// Try to extract real PipelineRun names from GitHub check run Details URL or output.
				ciRunNames, err := findPipelineRunNamesFromChecks(ctx, owner, repo, sha)
				if err != nil {
					return fmt.Errorf("no PipelineRuns found in cluster and failed querying GitHub checks: %w", err)
				}
				ciRunNames = filterPipelineRunNames(ciRunNames)
				if len(ciRunNames) > 0 {
					for _, n := range ciRunNames {
						fmt.Fprintf(cmd.OutOrStdout(), "PipelineRun: %s\n", n)
					}
					return nil
				}

				// As a last resort, print the on-push check run job names.
				ciNames, _ := listOnPushCheckRunNames(ctx, owner, repo, sha)
				for _, n := range ciNames {
					fmt.Fprintf(cmd.OutOrStdout(), "PipelineRun: %s\n", n)
				}
				if len(ciNames) == 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "No PipelineRuns or CI on-push checks found for sha %s\n", sha)
				}
				return nil
			}

			names = filterPipelineRunNames(names)
			for _, n := range names {
				fmt.Fprintf(cmd.OutOrStdout(), "PipelineRun: %s\n", n)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&repoURL, "repo", "", "GitHub repository URL (e.g. https://github.com/org/repo)")
	cmd.Flags().StringVar(&namespace, "namespace", envOr("RR_NAMESPACE", defaultNamespace), "Kubernetes namespace to query")
	cmd.Flags().StringVar(&branch, "branch", envOr("RR_BRANCH", "next"), "Git branch to inspect for latest commit")
	cmd.Flags().BoolVar(&allNamespaces, "all-namespaces", false, "Search PipelineRuns across all namespaces")
	return cmd
}

func newCheckSHACommand() *cobra.Command {
	var (
		repoURL   string
		namespace string
		branch    string
	)

	cmd := &cobra.Command{
		Use:   "check-sha",
		Short: "For the latest commit, print image@digest produced by on-push PipelineRuns after verifying commit",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(repoURL) == "" {
				return errors.New("--repo is required (e.g. https://github.com/openshift-pipelines/tektoncd-pipeline)")
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			owner, repo, err := parseGitHubRepoURL(repoURL)
			if err != nil {
				return fmt.Errorf("parse repo url: %w", err)
			}
			sha, err := getLatestCommitSHA(ctx, owner, repo, branch)
			if err != nil {
				return fmt.Errorf("get latest commit for branch %s: %w", branch, err)
			}
			// Discover PipelineRun names from GitHub checks.
			prNames, err := findPipelineRunNamesFromChecks(ctx, owner, repo, sha)
			if err != nil {
				return fmt.Errorf("query checks: %w", err)
			}
			prNames = filterPipelineRunNames(prNames)
			if len(prNames) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No on-push PipelineRuns discovered from checks")
				return nil
			}
			for _, name := range prNames {
				img, digest, chainsCommit, err := describePipelineRunImageFromResults(ctx, namespace, name)
				if err != nil {
					continue
				}
				if chainsCommit != "" && !strings.HasPrefix(sha, chainsCommit) && !strings.HasPrefix(chainsCommit, sha) {
					// mismatch; skip
					continue
				}
				if img != "" && digest != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "%s\n", joinImageAndDigest(stripTagFromImage(img), digest))
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&repoURL, "repo", "", "GitHub repository URL (e.g. https://github.com/org/repo)")
	cmd.Flags().StringVar(&namespace, "namespace", envOr("RR_NAMESPACE", defaultNamespace), "Kubernetes namespace of builds")
	cmd.Flags().StringVar(&branch, "branch", envOr("RR_BRANCH", "next"), "Git branch to inspect for latest commit")
	return cmd
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func parseGitHubRepoURL(raw string) (owner string, repo string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("repo URL is required")
	}
	if strings.HasPrefix(raw, "git@github.com:") {
		path := strings.TrimPrefix(raw, "git@github.com:")
		parts := strings.Split(strings.Trim(path, "/"), "/")
		if len(parts) < 2 {
			return "", "", fmt.Errorf("unexpected repo URL format: %s", raw)
		}
		return parts[0], strings.TrimSuffix(parts[1], ".git"), nil
	}
	if strings.HasPrefix(raw, "github.com/") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", err
	}
	path := strings.Trim(u.Path, "/")
	if path == "" && u.Scheme == "" {
		path = strings.Trim(raw, "/")
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return "", "", fmt.Errorf("unexpected repo URL format: %s", raw)
	}
	return parts[0], strings.TrimSuffix(parts[1], ".git"), nil
}

func githubClient(ctx context.Context) *github.Client {
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		return github.NewClient(nil)
	}
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
	tc := oauth2.NewClient(ctx, ts)
	return github.NewClient(tc)
}

func getLatestCommitSHA(ctx context.Context, owner, repo, branch string) (string, error) {
	gh := githubClient(ctx)
	commits, _, err := gh.Repositories.ListCommits(ctx, owner, repo, &github.CommitsListOptions{
		SHA:         branch,
		ListOptions: github.ListOptions{PerPage: 1},
	})
	if err != nil {
		return "", err
	}
	if len(commits) == 0 || commits[0].SHA == nil {
		return "", fmt.Errorf("no commits found on branch %s", branch)
	}
	return commits[0].GetSHA(), nil
}

func dynamicKubeClient() (dynamic.Interface, error) {
	// Try in-cluster first
	cfg, err := rest.InClusterConfig()
	if err != nil {
		// Fallback to local kubeconfig
		kubeconfig := os.Getenv("KUBECONFIG")
		if kubeconfig == "" {
			kubeconfig = clientcmd.RecommendedHomeFile
		}
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			return nil, err
		}
	}
	return dynamic.NewForConfig(cfg)
}

func listPipelineRunsForSHA(ctx context.Context, dyn dynamic.Interface, namespace, sha string) ([]string, error) {
	gvr := schema.GroupVersionResource{Group: "tekton.dev", Version: "v1", Resource: "pipelineruns"}
	labelKeys := []string{
		"konflux.openshift.io/git-sha",
		"appstudio.openshift.io/sha",
		"pipelinesascode.tekton.dev/sha",
		// fallbacks used by some systems
		"build.appstudio.redhat.com/sha",
	}

	var names []string
	// Try label selectors first
	for _, key := range labelKeys {
		ls := fmt.Sprintf("%s=%s", key, sha)
		list, err := dyn.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{LabelSelector: ls})
		if err != nil {
			continue
		}
		for _, item := range list.Items {
			names = append(names, item.GetName())
		}
	}

	// If nothing found, try scanning recent PipelineRuns and check annotations
	if len(names) == 0 {
		// Limit to recent by using a field selector is not available; list and trim in-memory
		list, err := dyn.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		// Sort newest first
		sort.Slice(list.Items, func(i, j int) bool {
			return list.Items[i].GetCreationTimestamp().After(list.Items[j].GetCreationTimestamp().Time)
		})
		cutoff := time.Now().Add(-48 * time.Hour)
		for _, item := range list.Items {
			if item.GetCreationTimestamp().Time.Before(cutoff) {
				break
			}
			ann := item.GetAnnotations()
			if ann == nil {
				continue
			}
			for _, k := range append(labelKeys, "tekton.dev/git-commit") {
				if ann[k] == sha {
					names = append(names, item.GetName())
					break
				}
			}
		}
	}

	// De-duplicate and sort for stable output
	if len(names) > 1 {
		dedup := map[string]struct{}{}
		var out []string
		for _, n := range names {
			if _, ok := dedup[n]; ok {
				continue
			}
			dedup[n] = struct{}{}
			out = append(out, n)
		}
		sort.Strings(out)
		names = out
	}
	return names, nil
}

func listPipelineRunsAllNamespacesForSHA(ctx context.Context, dyn dynamic.Interface, sha string) ([]string, error) {
	gvr := schema.GroupVersionResource{Group: "tekton.dev", Version: "v1", Resource: "pipelineruns"}
	labelKeys := []string{
		"konflux.openshift.io/git-sha",
		"appstudio.openshift.io/sha",
		"pipelinesascode.tekton.dev/sha",
		"build.appstudio.redhat.com/sha",
	}
	var names []string
	for _, key := range labelKeys {
		ls := fmt.Sprintf("%s=%s", key, sha)
		list, err := dyn.Resource(gvr).List(ctx, metav1.ListOptions{LabelSelector: ls})
		if err != nil {
			continue
		}
		for _, item := range list.Items {
			names = append(names, fmt.Sprintf("%s/%s", item.GetNamespace(), item.GetName()))
		}
	}
	return names, nil
}

func listOnPushCheckRunNames(ctx context.Context, owner, repo, sha string) ([]string, error) {
	gh := githubClient(ctx)
	// Use Checks API to list check runs for the commit
	checks, _, err := gh.Checks.ListCheckRunsForRef(ctx, owner, repo, sha, &github.ListCheckRunsOptions{})
	if err != nil {
		return nil, err
	}
	var names []string
	for _, cr := range checks.CheckRuns {
		if n := cr.GetName(); strings.Contains(n, "-on-push") || strings.Contains(n, "on-push") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names, nil
}

// findPipelineRunNamesFromChecks inspects GitHub check runs for the commit, parses Details URLs
// and textual output to extract real PipelineRun names.
func findPipelineRunNamesFromChecks(ctx context.Context, owner, repo, sha string) ([]string, error) {
	gh := githubClient(ctx)
	checks, _, err := gh.Checks.ListCheckRunsForRef(ctx, owner, repo, sha, &github.ListCheckRunsOptions{})
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]struct{}{}
	for _, cr := range checks.CheckRuns {
		// Prefer DetailsURL if it includes a PipelineRun path
		if u := cr.GetDetailsURL(); u != "" {
			if pr := extractPipelineRunNameFromURL(u); pr != "" {
				if _, ok := seen[pr]; !ok {
					out = append(out, pr)
					seen[pr] = struct{}{}
				}
			}
		}
		// Try to fetch check run annotations/output (may require proper permissions)
		if cr.GetID() != 0 {
			// Try extracting from the title or summary
			if o := cr.GetOutput(); o != nil {
				for _, cand := range extractPipelineRunNamesFromText(o.GetSummary() + "\n" + o.GetTitle() + "\n" + o.GetText()) {
					if _, ok := seen[cand]; !ok {
						out = append(out, cand)
						seen[cand] = struct{}{}
					}
				}
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func extractPipelineRunNameFromURL(raw string) string {
	// Examples:
	// https://console-openshift-console.apps.example.com/k8s/ns/tekton-ecosystem-tenant/tekton.dev~v1~PipelineRun/tektoncd-pipeline-next-entrypoint-on-push-bwn5m
	// We look for /PipelineRun/<name>
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parts := strings.Split(u.Path, "/")
	for i := 0; i < len(parts)-1; i++ {
		if strings.EqualFold(parts[i], "PipelineRun") && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	// Also support Konflux UI path: /ns/<ns>/pipelinerun/<name>
	for i := 0; i < len(parts)-1; i++ {
		if strings.EqualFold(parts[i], "pipelinerun") && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

func extractPipelineRunNamesFromText(text string) []string {
	var out []string
	// Quick regex to capture tektoncd-pipeline-next-...-on-push-xxxxx like names
	re := regexp.MustCompile(`\b[a-z0-9-]*on-push-[a-z0-9]+\b`)
	for _, m := range re.FindAllString(text, -1) {
		out = append(out, m)
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Look for patterns like:
		// PipelineRun: <name>
		// or tekton.dev~v1~PipelineRun/<name>
		if idx := strings.Index(line, "PipelineRun:"); idx >= 0 {
			name := strings.TrimSpace(line[idx+len("PipelineRun:"):])
			// strip any HTML tags if present
			name = stripHTML(name)
			if name != "" {
				out = append(out, name)
			}
			continue
		}
		if idx := strings.Index(line, "PipelineRun/"); idx >= 0 {
			name := strings.TrimSpace(line[idx+len("PipelineRun/"):])
			name = stripHTML(name)
			if name != "" {
				out = append(out, name)
			}
			continue
		}
	}
	return out
}

func stripHTML(s string) string {
	// Remove simple anchor tags and HTML entities from snippets we saw
	// This is a simple best-effort; not a full HTML sanitizer.
	s = strings.ReplaceAll(s, "</li>", "")
	// Remove anchor tags: <a ...>text</a>
	for {
		start := strings.Index(s, "<a")
		if start < 0 {
			break
		}
		mid := strings.Index(s[start:], ">")
		if mid < 0 {
			break
		}
		end := strings.Index(s[start+mid+1:], "</a>")
		if end < 0 {
			// drop opening tag only
			s = s[:start] + s[start+mid+1:]
			break
		}
		text := s[start+mid+1 : start+mid+1+end]
		s = s[:start] + text + s[start+mid+1+end+4:]
	}
	// Drop any remaining tags
	for {
		i := strings.Index(s, "<")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], ">")
		if j < 0 {
			break
		}
		s = s[:i] + s[i+j+1:]
	}
	return strings.TrimSpace(s)
}

// filterPipelineRunNames removes names we do not want to show (e.g., enterprise contract runs)
func filterPipelineRunNames(in []string) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, n := range in {
		if n == "" {
			continue
		}
		lower := strings.ToLower(n)
		if strings.Contains(lower, "enterprise-contract") || strings.Contains(lower, "enterprise_contract") {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// describePipelineRunImageFromResults shells out to tkn-results to fetch a PipelineRun in JSON
// and extracts IMAGE_URL, IMAGE_DIGEST and CHAINS-GIT_COMMIT from status.pipelineResults.
func describePipelineRunImageFromResults(ctx context.Context, namespace, name string) (imageURL string, imageDigest string, chainsGitCommit string, err error) {
	// We use the CLI here for speed of implementation; can swap to gRPC later.
	// tkn-results pipelinerun describe <name> -n <ns> -o json
	output, cmdErr := runCommand(ctx, "tkn-results", "pipelinerun", "describe", name, "-n", namespace, "-o", "json")
	if cmdErr != nil {
		return "", "", "", cmdErr
	}
	// Minimal JSON parsing without introducing heavy deps: search for keys in a simple way.
	// Expected fields: status.pipelineResults[].name/value
	// We'll do a coarse extraction; robust parsing can be added with encoding/json if preferred.
	// However, we prefer not to define structs for brevity here.
	type kv struct{ name, value string }
	var results []kv
	// Simple scan: split on '"name":' occurrences and extract following '"value":'
	parts := strings.Split(string(output), "\"name\":")
	for _, p := range parts[1:] {
		// extract name
		nStart := strings.Index(p, "\"")
		if nStart < 0 {
			continue
		}
		nEnd := strings.Index(p[nStart+1:], "\"")
		if nEnd < 0 {
			continue
		}
		nameStr := p[nStart+1 : nStart+1+nEnd]
		// find value in the same chunk
		vIdx := strings.Index(p, "\"value\":")
		if vIdx < 0 {
			continue
		}
		vPart := p[vIdx+len("\"value\":"):]
		vStart := strings.Index(vPart, "\"")
		if vStart < 0 {
			continue
		}
		vEnd := strings.Index(vPart[vStart+1:], "\"")
		if vEnd < 0 {
			continue
		}
		valStr := vPart[vStart+1 : vStart+1+vEnd]
		results = append(results, kv{name: nameStr, value: valStr})
	}
	for _, r := range results {
		switch strings.ToUpper(r.name) {
		case "IMAGE_URL":
			imageURL = r.value
		case "IMAGE_DIGEST":
			imageDigest = r.value
		case "CHAINS-GIT_COMMIT":
			chainsGitCommit = r.value
		}
	}
	return
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := execCommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// execCommandContext is a small indirection for easier testing/mocking.
var execCommandContext = func(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}

func stripTagFromImage(image string) string {
	// quay.io/org/repo:tag -> quay.io/org/repo
	// quay.io/org/repo@sha256:... -> leave as is
	if strings.Contains(image, "@sha256:") {
		return image
	}
	// remove tag portion if present
	idx := strings.LastIndex(image, ":")
	if idx > -1 && idx > strings.LastIndex(image, "/") {
		return image[:idx]
	}
	return image
}

func joinImageAndDigest(image, digest string) string {
	if image == "" || digest == "" {
		return ""
	}
	if strings.Contains(image, "@sha256:") {
		return image
	}
	return fmt.Sprintf("%s@%s", image, digest)
}
