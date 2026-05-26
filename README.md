# release-ready

`release-ready` is a Go/Cobra CLI for OpenShift Pipelines release captains. It keeps read-only evidence gathering separate from write-capable release actions and defaults external writes to preview-only behavior.

## Existing CI helpers

```bash
rr ci --repo https://github.com/openshift-pipelines/tektoncd-pipeline --branch next
rr check-sha --repo https://github.com/openshift-pipelines/tektoncd-pipeline --branch next
```

## Release-captain helpers

Resolve and save a Konflux Snapshot candidate:

```bash
rr snapshots resolve \
  --phase stage \
  --namespace tekton-ecosystem-tenant \
  --application <konflux-application> \
  --release-plan <release-plan> \
  --state .release-ready/stage-snapshot.json
```

Validate image inputs from `project.yaml`:

```bash
rr images validate --project project.yaml --snapshot-state .release-ready/stage-snapshot.json
```

Check a machine-readable QE gate before prod progression:

```bash
rr qe gate --release 5.0.5-593 --env stage --signal-file qe-gate.json
# or the top-level alias:
rr qe-gate --release 5.0.5-593 --env stage --signal-url https://example.test/qe-gate.json
```

Render a reviewable Konflux Release CR without applying it:

```bash
rr release-cr render \
  --phase stage \
  --namespace tekton-ecosystem-tenant \
  --release-plan <release-plan> \
  --snapshot-state .release-ready/stage-snapshot.json \
  --release 5.0.5-593 \
  --cves cves.yaml \
  --notes release-notes.md \
  --out Release.stage.yaml
```

Resolve and preview a CLI `PAC_BUILDER` update:

```bash
rr cli pac-builder resolve --snapshot-state .release-ready/prod-snapshot.json --component pipelines-as-code-cli
rr cli pac-builder pr \
  --target-repo https://github.com/openshift-pipelines/tektoncd-cli \
  --base-branch <release-branch> \
  --dockerfile .konflux/dockerfiles/tkn.Dockerfile \
  --pac-builder registry.redhat.io/openshift-pipelines/pipelines-pipelines-as-code-cli-rhel9@sha256:<digest> \
  --dry-run
```

Creating a GitHub PR is disabled by default and requires `--create-pr --yes` plus a `GITHUB_TOKEN` with write permissions. The command creates draft PRs only.
