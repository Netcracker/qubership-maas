## Why

Helm chart changes are not validated at pull-request level. Nothing lints the chart, renders it with realistic
values, or validates the rendered manifests against Kubernetes schemas. Rendering defects therefore reach review
or deployment unnoticed.

## What Changes

- Add values profiles `values-minimal.yaml` and `values-max.yaml` under
  `helm-templates/maas-service/value-profiles/`. `values-minimal.yaml` renders the smaller set of chart resources.
  `values-max.yaml` adds monitoring and cluster-wide RBAC resources.
- Run a Helm pre-check on pull requests that change the chart: `helm lint`, and `helm template` for every profile,
  validated with `kubeconform`. It runs as the `helm-precheck` job inside the reusable `prechecks` workflow, called
  from `helm-precheck.yaml` with
  `helm-lint-extra-args: "-f helm-templates/maas-service/value-profiles/values-minimal.yaml"`, because the chart
  does not lint without values. No `helm-template-extra-args` are needed, because the chart templates do not test
  API versions.
- Validate the `troubleshoot-maas` skill in the same run, with
  `skill-paths: agent-packages/troubleshoot-maas/.apm/skills`.
- Add Helm lint and render instructions to `AGENTS.md`.

## Compatibility

REST API, chart templates, default values, upgrade and downgrade are unaffected. Image build and release workflows
are unchanged. The only CI change is the new check on pull requests.

## Non-goals

- Changing how images are built or released.
- Adding a `values-saas.yaml` profile.
- Running the check on branch pushes, or on changes that only touch skill files.

## Capabilities

### New Capabilities

- `helm-chart-validation`: lint, multi-profile rendering and manifest schema validation of the Helm chart.

### Modified Capabilities

None.

## Impact

- `helm-templates/maas-service/value-profiles/*.yaml` (new).
- `.github/workflows/helm-precheck.yaml` (new).
- `AGENTS.md`.
