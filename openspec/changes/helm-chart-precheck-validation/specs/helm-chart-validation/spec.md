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

### Requirement: Pre-check on Build

The build workflow SHALL call the `platform-ci-toolkit` `prechecks.yml` workflow, pinned to a full commit SHA.
The check SHALL lint the chart with `values-minimal.yaml`, render it with every profile, validate the manifests
with `kubeconform`, and validate the `troubleshoot-maas` skill. Tag pushes SHALL skip it.

#### Scenario: Chart change

- **GIVEN** a push or pull request that changes the chart
- **WHEN** the build workflow runs
- **THEN** the pre-check runs

#### Scenario: Skill change

- **GIVEN** a push or pull request that changes the `troubleshoot-maas` skill
- **WHEN** the build workflow runs
- **THEN** the skill is validated

### Requirement: Local Chart Checks

`AGENTS.md` SHALL document the commands that lint the chart and render it for every profile.

#### Scenario: Local check

- **GIVEN** a checkout of the repository
- **WHEN** a contributor runs the documented commands
- **THEN** `helm lint` succeeds and every profile prints `PASS`
