# Release process / 发布流程

Keel uses a paired release version for the current standard edition.
The root tag identifies a verified combination, while foundation, platform
and web have their own Git tags. GitHub Actions creates component tags from
the same commit and attaches artifacts to the GitHub Release.

## 1. Prepare a candidate

The current candidate is `v0.1.0-dev.2026120801`; the npm version omits
the leading v. Set all Go requirements, example requirements, Web package
version and its keelCompatibility fields together; keep prior published
versions immutable. Rebuild the local candidate proxy and refresh Go
checksums when the candidate source changes. See scripts/build-local-foundation.py
with --candidate and scripts/check-public-release.sh.

Before committing, install the pinned web dependencies and run:

```sh
(cd apps/web && pnpm install --frozen-lockfile)
scripts/check-public-release.sh
```

The workflow validates the candidate using a temporary local Go proxy
before its remote tags exist. It also runs Govulncheck and pnpm audit, and checks independent frontend and
backend consumers. A failed scan blocks the release. The imported but
uncalled Go findings, if any, must be reviewed before publication. Database and real Nacos integration tests require
separate disposable services. Review third-party notices and runtime
distribution obligations before releasing binaries.

## 2. Publish GitHub release

Enable private vulnerability reporting in repository Settings, Security and
quality, Advanced Security. See [GitHub documentation](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/configure-vulnerability-reporting/configure-for-a-repository).
Keep the private development repository history separate. The initial public
commit should include only the reviewed candidate files; verify `git status`
and the staged file list before pushing. Use [SECURITY.md](../SECURITY.md)
for reporting guidance and [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md)
for unresolved upstream license evidence.

After reviewing the candidate, commit and push the source branch, then
verify the CI workflow passes. Push **one** root tag:

```sh
git tag -a v0.1.0-dev.2026120801 -m "Keel v0.1.0-dev.2026120801"
git push origin v0.1.0-dev.2026120801
```

The Release workflow reruns CI, validates the tag against the version
manifest, creates foundation/v..., platform/v... and web/v... on the same
commit, verifies the actual remote Go Module checksums against the tested
locks, and creates the GitHub Release. A tag with a pre-release suffix
creates a pre-release. Tags are immutable; if an existing component tag
points elsewhere, the workflow stops.

Release assets include the two Go Module ZIP/MOD/INFO files, the Web tgz,
OpenAPI contracts and initialization instructions, license and notice
files, manifest.json and SHA256SUMS. These dependency artifacts do not
contain all third-party packages needed for an air-gapped build.

## 3. Publish to npm (optional separate step)

The Web package manifest uses `@nexxus-io/keel-web`, Apache-2.0, and an
explicit public npm Registry. Ensure you control the npm scope and package
name. The browser-session workspace package is embedded in the Web package.

The first package version `0.1.0-dev.2026120702` has been published manually.
Do not publish it again. OIDC publishing was verified with 0703. Use the next candidate for the configuration assembly release.

Configure the npm trusted publisher for repository `nexxus-io/keel`,
workflow filename `npm-publish.yml`, no environment, and allow `npm publish`.
Do not grant separate dist-tag access or configure a long-lived publish token.
After the GitHub Release succeeds, select **Actions → Publish web package to
npm → Run workflow**, choose the latest workflow revision on the default branch (master
for the current release), and enter `v0.1.0-dev.2026120801` in the tag input.
The workflow downloads the selected release, verifies checksums and package
manifest, and uses OIDC to publish that exact tarball. Pre-releases use the
next dist-tag; stable versions use latest. A new trusted publisher must
complete its first successful publish within two days. Confirm its status
on npm and independently verify registry metadata and the tarball. If a
workflow-only fix is required after a GitHub Release, commit it to the default
branch and dispatch a new workflow run using the existing release tag. Do not
move the tag or rerun the old failed workflow revision. See
[npm trusted publishing](https://docs.npmjs.com/trusted-publishers/).
GitHub and npm publication require the maintainer's credentials and
configuration; the local package build needs neither.

## 4. Consumer verification

In a clean project use the matching published Go Module versions and the
Web release tgz (or its npm version after npm publication). Run go mod verify,
go test, and the frontend frozen-lockfile install and build. Record the
version combination, exercise system and business permissions, and
perform database upgrade/restore rehearsal where needed.
