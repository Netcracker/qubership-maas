## 1. Helm chart validation

- [x] 1.1 Add `value-profiles/values-minimal.yaml` and `values-max.yaml` for `maas-service`
- [x] 1.2 Add the Helm lint and per-profile render commands to `AGENTS.md`
- [x] 1.3 Add the `prechecks` job to `build.yaml` with `helm-lint-extra-args` and `skill-paths`,
      and remove `helm-precheck.yaml`

> Covers: Values Profiles, Pre-check on Build, Local Chart Checks

---

## 2. Image build

- [x] 2.1 Add `.qubership/docker-build-config.cfg` with both images
- [x] 2.2 Call the pinned `docker-buildx.yml` from the `docker-build` job
- [x] 2.3 Add the `image-tags` job
- [x] 2.4 Remove the validation image workflow and the two old component configs
- [x] 2.5 Add the root `.actrc`
- [x] 2.6 Rename `maas---build-on-push.yaml` to `build.yaml` and update the references

> Covers: Shared Build Workflow, Component Configuration, Image Tags, Publication, Local Build with act

---

## 3. Verification

- [x] 3.1 `helm lint` with the minimal profile and `helm template` for every profile succeed
- [x] 3.2 `actionlint` passes for `build.yaml`
- [x] 3.3 The workflow passes in CI for the pull request
- [x] 3.4 The published tags match the Image Tags requirement
- [x] 3.5 Run `act --list` and one local image build
- [ ] 3.6 Confirm that nothing reads the image description files
