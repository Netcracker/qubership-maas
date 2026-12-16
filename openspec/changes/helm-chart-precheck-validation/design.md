# Design: Helm chart pre-check

## Context

The chart `helm-templates/maas-service` needs values to lint and render. Before this change the repository had no
values profiles and no workflow that checked the chart.

## Decisions

### Call the shared prechecks workflow

`helm-precheck.yaml` calls `Netcracker/platform-ci-toolkit/.github/workflows/prechecks.yml`, pinned to a full
commit SHA, and grants only `contents: read`. This keeps one definition of the check across repositories.
Rejected: running the `helm-precheck` container image directly in this repository, which duplicates toolkit logic.

### A separate workflow

The check stays in its own workflow with a path filter, so the existing image build workflows are not touched.
Rejected: gating the image builds on the check, because a chart error does not make an image wrong.

### Two values profiles

`values-minimal.yaml` covers a small install and `values-max.yaml` turns on optional resources, so that a template
defect behind a feature flag is caught by at least one of them.

## Risks and trade-offs

- The workflow is filtered to chart and workflow paths, so a change to skill files alone is not checked.
- The toolkit references the pre-check image as `helm-precheck:main`, not by digest, so it can change without a
  change in this repository.
- The `kubeconform` schemas are those bundled in the pre-check image. Custom resources without a schema are
  skipped, so they are not validated.

## Migration

No action is needed.
