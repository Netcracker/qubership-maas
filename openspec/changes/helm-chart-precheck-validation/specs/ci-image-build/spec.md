## ADDED Requirements

### Requirement: Shared Build Workflow

`build.yaml` SHALL build the images by calling the `platform-ci-toolkit` `docker-buildx.yml`
workflow, pinned to a full commit SHA. The `docker-build` job SHALL start only after `prechecks`, the Go build,
the integration tests and `image-tags` succeed.

#### Scenario: Order of jobs

- **GIVEN** a push that changes an image
- **WHEN** the workflow runs
- **THEN** `docker-build` starts after the four jobs it depends on succeed

### Requirement: Component Configuration

`.qubership/docker-build-config.cfg` SHALL define `qubership-maas` and `qubership-maas-validation-image` for
`linux/amd64`. Image names, Dockerfiles and build contexts SHALL stay the same as before.

#### Scenario: Only the affected image is built

- **GIVEN** a push to `main` that changes only `validation-image/`
- **WHEN** the workflow runs
- **THEN** only `qubership-maas-validation-image` is built

#### Scenario: Manual run

- **WHEN** the workflow is run manually
- **THEN** both images are built

### Requirement: Image Tags

A published image SHALL have a plain branch tag, a `<branch>-<timestamp>-<run number>` tag and a
`<branch>-<short SHA>` tag. Images from `main` SHALL also have `latest`. Images from other branches SHALL also
have `<branch>-snapshot`.

#### Scenario: Build from main

- **WHEN** an image is published from `main`
- **THEN** it has `latest` and no `-snapshot` tag

#### Scenario: Build from another branch

- **WHEN** an image is published from another branch
- **THEN** it has a `-snapshot` tag and no `latest` tag

### Requirement: Publication

Pushes SHALL publish images, except from Dependabot branches. Pull requests from branches of this repository SHALL
publish images, except those of Dependabot. A manual run SHALL publish only when `publish_docker` is true and
`dry-run` is false.

#### Scenario: Pull request from this repository

- **WHEN** a pull request from a branch of this repository changes an image
- **THEN** the image is published

#### Scenario: Manual dry run

- **WHEN** a manual run has `dry-run` set to true
- **THEN** nothing is published

### Requirement: Local Build with act

The repository SHALL have a root `.actrc` that selects the `docker-build` job of `build.yaml`.
Local builds SHALL NOT publish images.

#### Scenario: Listing with act

- **WHEN** `act --list` is run from the repository root
- **THEN** it selects the `docker-build` job
