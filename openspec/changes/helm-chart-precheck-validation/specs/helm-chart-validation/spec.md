## ADDED Requirements

### Requirement: Values Profiles

The chart SHALL provide `values-minimal.yaml` and `values-max.yaml` in
`helm-templates/maas-service/value-profiles/`, and each SHALL render with `helm template` without errors. The
resource kinds of the minimal render SHALL be a subset of those of the max render.

#### Scenario: Every profile renders

- **GIVEN** the profiles in `value-profiles/`
- **WHEN** `helm template` is run with each of them
- **THEN** each run exits with status 0

#### Scenario: Max profile adds optional resources

- **GIVEN** `values-max.yaml`
- **WHEN** the chart is rendered
- **THEN** the output includes monitoring and cluster-wide RBAC resources that the minimal render does not have

### Requirement: Pre-check on Pull Request

`.github/workflows/helm-precheck.yaml` SHALL call the `platform-ci-toolkit` `prechecks.yml` workflow, pinned to a
full commit SHA, for pull requests that change `helm-templates/**` or the workflow itself. The check SHALL lint the
chart with `values-minimal.yaml`, render it with every profile, validate the manifests with `kubeconform`, and
validate the `troubleshoot-maas` skill.

#### Scenario: Chart change

- **GIVEN** a pull request that changes the chart
- **WHEN** it is opened or updated
- **THEN** the pre-check runs

#### Scenario: Invalid manifest

- **GIVEN** a template that renders a manifest that does not match its schema
- **WHEN** the pre-check runs
- **THEN** the check fails

#### Scenario: No chart change

- **GIVEN** a pull request that changes neither the chart nor the workflow
- **WHEN** it is opened or updated
- **THEN** the pre-check does not run

### Requirement: Local Chart Checks

`AGENTS.md` SHALL document the commands that lint the chart and render it for every profile.

#### Scenario: Local check

- **GIVEN** a checkout of the repository
- **WHEN** a contributor runs the documented commands
- **THEN** `helm lint` succeeds and every profile prints `PASS`
