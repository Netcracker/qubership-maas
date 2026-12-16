## 1. Helm chart validation

- [x] 1.1 Add `value-profiles/values-minimal.yaml` and `values-max.yaml` for `maas-service`
- [x] 1.2 Add the Helm lint and per-profile render commands to `AGENTS.md`
- [x] 1.3 Add `helm-precheck.yaml`, calling the pinned `prechecks.yml` with `helm-lint-extra-args` and `skill-paths`

> Covers: Values Profiles, Pre-check on Pull Request, Local Chart Checks

---

## 2. Verification

- [x] 2.1 `helm lint` with the minimal profile and `helm template` for every profile succeed
- [x] 2.2 The pre-check passes in CI for the pull request

> Covers: Pre-check on Pull Request
