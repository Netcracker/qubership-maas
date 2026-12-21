# Design: Helm chart pre-check and shared image build

## Context

The chart `helm-templates/maas-service` needs values to lint and render. Before this change the repository had no
values profiles and no workflow that checked the chart. The two images were built by separate workflows that used
the `qubership-core-infra` build workflow.

## Decisions

### Run the pre-check inside the build workflow

The `prechecks` job calls `prechecks.yml`, pinned to a full commit SHA, with only `contents: read`, and the image
build depends on it, as in the other Qubership repositories. Rejected: a separate `helm-precheck.yaml`, which
cannot gate the image build.

### One `build.yaml` workflow and the existing job ID

`maas---build-on-push.yaml` is renamed to `build.yaml`, the name the other Qubership repositories use. The README
badge, the `zizmor` settings and `AGENTS.md` point to the new name. The `docker-build` job ID is kept. The Go build
and integration test jobs are unchanged.

### One component config

`.qubership/docker-build-config.cfg` lists both images with their `changeset` paths. The maas image also lists
`maas-integration-tests/`, because a change there rebuilt it before.

### Keep the previous publication behaviour

`publish-pull-request: true` publishes pull request images from branches of this repository.
`select-changed-on-main: true` rebuilds only affected images on pushes to `main`.

### Produce the tags in a separate job

The shared workflow tags an image with the branch name only. The `image-tags` job runs the same `metadata-action`
as before and passes the result through the `tags` input:

- `main`: `latest`, `<branch>-<timestamp>-<run number>`, `<branch>-<short SHA>`
- other branches: `<branch>-<timestamp>-<run number>`, `<branch>-<short SHA>`, `<branch>-snapshot`

Rejected: building the tags with a script, which would copy the formats by hand. Rejected: dropping the extra
tags, because deployments may use them.

### Two values profiles

`values-minimal.yaml` covers a small install and `values-max.yaml` turns on optional resources, so that a template
defect behind a feature flag is caught by at least one of them.

### Local execution with `act`

`.actrc` selects the workflow, the `docker-build` job, `linux/amd64` and a runner image.

## Risks and trade-offs

- `act` also runs the jobs that `docker-build` depends on. `act pull_request` runs the integration tests with
  `verify` instead of `deploy`, so it does not publish Maven packages.
- If a consumer needs the image description files, a step that creates them has to be added.
- The toolkit references the pre-check image as `helm-precheck:main`, not by digest, so it can change without a
  change in this repository.
- The `kubeconform` schemas are those bundled in the pre-check image. Custom resources without a schema are
  skipped, so they are not validated.

## Migration

No action is needed for deployments. Anything that refers to `validation-image---build-on-push.yaml` or reads the
image description files must be updated. The same applies to anything that refers to
`maas---build-on-push.yaml`.
