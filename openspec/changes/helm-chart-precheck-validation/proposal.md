## Why

Helm chart changes are not validated at pull-request level. Nothing lints the chart, renders it with realistic
values, or validates the rendered manifests against Kubernetes schemas. Rendering defects therefore reach review
or deployment unnoticed.

Image builds were also defined by two repository-local workflows with their own component configs. The same logic
is maintained in several Qubership repositories. It can be replaced by the shared `platform-ci-toolkit` reusable
workflow.

## What Changes

- Add values profiles `values-minimal.yaml` and `values-max.yaml` under
  `helm-templates/maas-service/value-profiles/`. `values-minimal.yaml` renders the smaller set of chart resources.
  `values-max.yaml` adds monitoring and cluster-wide RBAC resources.
- Add Helm lint and render instructions to `AGENTS.md`.
- Rename `maas---build-on-push.yaml` to `build.yaml` and update the references to it.
- Add a `prechecks` job to `build.yaml` that calls the shared `prechecks.yml` workflow: `helm lint`,
  `helm template` for every profile, `kubeconform`, and validation of the `troubleshoot-maas` skill. The chart is
  linted with `values-minimal.yaml`, because it does not lint without values.
- Build both images with `Netcracker/platform-ci-toolkit/.github/workflows/docker-buildx.yml`, pinned to a full
  commit SHA, from `.qubership/docker-build-config.cfg`. The image build waits for `prechecks`, the Go build, the
  integration tests and the image tags.
- Add an `image-tags` job that produces the same kinds of tags as before.
- Keep publishing images for pull requests, and rebuilding only affected images on pushes to `main`.
- Add `helm-templates/**` and `agent-packages/troubleshoot-maas/**` to the workflow paths.
- Add a root `.actrc` so `act` can run the image build locally.
- Remove `validation-image---build-on-push.yaml`, `maas---docker-dev-config.json` and
  `validation-image---docker-dev-config.json`.

## Compatibility

REST API, chart templates, default values, upgrade and downgrade are unaffected. Image names, Dockerfiles, build
contexts and the platform are unchanged. The release workflow is unchanged.

CI behaviour that changes:

- Images also get the plain branch tag added by the shared workflow.
- Branch names keep their capital letters in the dated, commit ID and `-snapshot` tags.
- The image description files are no longer attached to workflow runs.
- The image build waits for `prechecks`. Pushing a Git tag skips the pre-check and therefore the image build.
- A change to the chart or the skill also runs the Go build and the integration tests.
- A change to the validation image also runs the Go build and the integration tests.
- A manual run builds both images.
- Dependabot branches do not publish images.

## Non-goals

- Changing how releases are built.
- Adding a `values-saas.yaml` profile.

## Capabilities

### New Capabilities

- `helm-chart-validation`: lint, multi-profile rendering and manifest schema validation of the Helm chart.
- `ci-image-build`: image build and publication through the shared reusable workflow, with local execution through
  `act`.

### Modified Capabilities

None.

## Impact

- `helm-templates/maas-service/value-profiles/*.yaml` (new).
- `.github/workflows/build.yaml` (renamed from `maas---build-on-push.yaml` and updated).
- `README.md`, `.github/zizmor.yml`, `.github/linters/zizmor.yaml` and `.lycheeignore`.
- `.github/workflows/validation-image---build-on-push.yaml` and the two `*docker-dev-config.json` files (removed).
- `.qubership/docker-build-config.cfg` and `.actrc` (new).
- `AGENTS.md`.
