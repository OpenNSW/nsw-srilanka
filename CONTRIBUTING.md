# Contributing to nsw-srilanka

## Prerequisites

- Go 1.27+ (see `go.mod` for the exact version)
- Docker with BuildKit — required, not just recommended: the Dockerfiles use
  `FROM --platform=$BUILDPLATFORM`, which the legacy builder cannot parse. Docker
  23 or later and Compose v2 default to BuildKit, so this only bites if you have
  exported `DOCKER_BUILDKIT=0`.
- pnpm 12.16+ (for frontend work only; see `packageManager` in `portals/package.json`)
- Node.js 24.15.0+ (pnpm runs the portals' scripts on the version pinned in
  `devEngines.runtime` in `portals/package.json`)

## First-time setup

Run `make setup` from the repo root. This installs the Go quality tools and configures git hooks so quality checks run automatically before every commit and push.

```bash
make setup
```

## Available make targets

| Target                       | Description                                                             |
| ---------------------------- | ----------------------------------------------------------------------- |
| `make setup`                 | Install Go tools and configure git hooks                                |
| `make tools`                 | Install Go quality tools only (golangci-lint, gosec, etc.)              |
| `make fmt`                   | Format all Go source files with gofmt                                   |
| `make lint`                  | Run golangci-lint                                                       |
| `make tidy`                  | Run go mod tidy                                                         |
| `make test`                  | Run all tests with the race detector                                    |
| `make vuln`                  | Run govulncheck against the Go vulnerability database                   |
| `make secrets`               | Run gitleaks secret scan on the repository                              |
| `make check`                 | Run all quality checks in sequence (tidy → fmt → lint → test)           |
| `make mdlint`                | Lint Markdown files with markdownlint                                   |
| `make mdlint-fix`            | Apply markdownlint's automatic fixes and align tables with Prettier     |
| `make linkcheck`             | Check links and `#anchors` in Markdown files with lychee (needs Docker) |
| `make prose`                 | Check Markdown spelling and term casing with Vale (needs Docker)        |
| `make docs-check`            | Run all docs checks (mdlint → linkcheck → prose)                        |
| `make dev`                   | Start the full docker-compose stack with hot reload                     |
| `make deps`                  | Start dependencies only (run Go API natively via go.work)               |
| `make preview`               | Build and run the real images locally                                   |
| `make migration name=<desc>` | Scaffold a new SQL migration file                                       |

For frontend-specific targets, see `portals/Makefile`.

To write unit test results and coverage to files and build an HTML report, see [docs/testing/unit-test-reports.md](docs/testing/unit-test-reports.md).

## Local quality workflow

The pre-commit hook runs automatically on `git commit`. It checks:

1. **gitleaks** — scans staged files for accidentally committed secrets
2. **gofmt** — verifies staged Go files are formatted
3. **golangci-lint** — lints the packages containing staged files
4. **go build** — verifies the module compiles
5. **go mod tidy** — fails if go.mod/go.sum would change
6. **markdownlint** — lints staged Markdown files (needs Node.js; `make mdlint-fix` fixes most findings)

The pre-push hook runs `go test -race ./...` before every push.

To skip an individual check in an emergency:

```bash
SKIP_LINT=1 git commit -m "..."     # skip lint only
SKIP_MDLINT=1 git commit -m "..."   # skip markdownlint only
SKIP_TESTS=1 git push                # skip tests only
```

## CI pipeline

Pull requests to `main` and to maintenance branches (`release/X.Y.x`, see
[Patch releases](#patch-releases)) run these pipelines. The code pipelines run only when
their files change, and otherwise skip their jobs; a skipped check counts as
passed.

### Backend CI (`backend-ci.yml`)

Runs when `.go` files, `go.mod`, `go.sum`, `Dockerfile`, `migrations/**` or `Makefile` change.

1. **Quality Gate** — go mod tidy check + golangci-lint
2. **Test & Security** — go test -race + gosec (findings uploaded to GitHub Security)
3. **Go Vulnerability Check** — govulncheck (advisory, PRs only)

### Portals CI (`portals-ci.yml`)

Runs when `portals/**` changes.

1. **Quality Check & Build** — TypeScript type-check + ESLint + Prettier + build
2. **Security Scan** — dependency review + pnpm audit (advisory, PRs only)

### Docker Validation (`docker-validation.yml`)

Runs when `portals/**`, `Dockerfile`, Go source, `go.mod`/`go.sum`, `migrations/**`,
`configs/**`, `.dockerignore`, `.trivyignore` or `.github/scripts/trivy-image.sh`
change. Builds all three images (tnsw-web, tnsw-api, tnsw-migrate) without pushing
and scans each with Trivy; **Docker images** reports the result, and fails on a
fixable CRITICAL CVE (see [Image CVEs](#image-cves)).

### Chart Validation (`chart-validation.yml`)

Runs when `deployments/helm/**` changes. **Lint, Render & Package Helm Chart**
packages the chart the way a release does, then lints and renders it.

### Docs CI (`docs-ci.yml`)

Runs when a Markdown file or a docs check setting (`.markdownlint-cli2.jsonc`,
`lychee.toml`, `.vale.ini`, `.github/styles/**`, `Makefile`) changes. Each job
runs the matching make target:

1. **Markdown Lint** — `make mdlint`, rules in `.markdownlint-cli2.jsonc`
2. **Link Check** — `make linkcheck`, settings in `lychee.toml`. Links to
   GitHub pull requests, issues and commits are skipped; **Release version**
   checks the ones a release adds.
3. **Prose Check** — `make prose` (advisory). When Vale flags a correct project
   word, add it to `.github/styles/config/vocabularies/TNSW/accept.txt`.

### Migration Check (`migrations.yml`)

Runs when `migrations/**`, the migrator pin in `Dockerfile` or the check's scripts
change. **Migrations** checks that files are named and numbered in order and
that migrations already on `main` are unchanged, then applies them to
PostgreSQL 16 with the pinned migrator: a fresh install, and an upgrade from
`main` in which each new migration is applied, rolled back and compared with the
schema from before it, then applied again. A new migration therefore needs a
`@DOWN` that undoes every schema change its `@UP` makes. A PR to a maintenance
branch may add no migration. To run it locally
against a PostgreSQL, with the migrator installed (see Database migrations in
the README):

```bash
BASE=$(git merge-base origin/main HEAD)
.github/scripts/check-migrations.sh "$BASE"
DB_HOST=localhost DB_PORT=5432 DB_USER=postgres DB_PASSWORD=... DB_SSLMODE=disable \
  .github/scripts/test-migrations.sh "$BASE"
```

### Secret Scan (`secret-scan.yml`)

Runs on every PR. **Secret Scan** checks the PR's commits for credentials with
gitleaks.

### PR Title (`pr-title.yml`)

Runs on every PR. **Conventional Commit Title** checks the title follows
Conventional Commits.

### PR Labels (`pr-labels.yml`)

Runs on every PR. Labels it from its title and author, then fails the
**Release notes label** check until it carries a release-notes label (see
[Releasing](#releasing)). A fork's PR runs with a read-only token, so the check
names the labels its title calls for and a maintainer adds them.

### Version Check (`version-check.yml`)

Runs on every PR. When the PR changes `version.txt`, it runs the checks the
release will run, so a bad release PR fails in review; otherwise it passes at
once. A release PR into a maintenance branch `release/X.Y.x` may only release
a patch of that line, `vX.Y.Z`. [CHANGELOG.md](CHANGELOG.md) is written only by a release PR, together
with `version.txt`, so a PR that changes it without `version.txt` fails. Put the
note for deployers in the PR's Deployment Notes instead; the release's
CHANGELOG section is written from them. The section's links to GitHub pull
requests, issues and commits are looked up through the GitHub API
(`.github/scripts/check-changelog-links.sh`): each pull request must be merged,
and each issue and commit must exist.

### Required checks and the merge queue

`main` merges through a merge queue, and these checks must pass (on a
maintenance branch too, without the queue):
**Conventional Commit Title**, **Release notes label**, **Release version**,
**Secret Scan**, **Quality Gate**, **Test & Security**, **Quality Check & Build**,
**Docker images**, **Lint, Render & Package Helm Chart**, **Migrations** and
**Markdown Lint**.

The queue tests each PR on top of `main` and the PRs queued ahead of it. The
code checks, **Markdown Lint** and **Release version** run again there, when the
combined change touches their files, so PRs that pass on their own but break
together don't reach `main`. **Conventional Commit Title**, **Release notes label** and
**Secret Scan** check the PR itself and skip in the queue.

## Releasing

[`version.txt`](version.txt) holds the released version as its tag name (`v0.2.0`); CHANGELOG headings use the number alone (`## [0.2.0]`). Merging a PR that changes it, into `main` or a maintenance branch, releases that version: [`auto-tag.yml`](.github/workflows/auto-tag.yml) tags the merge commit and starts [`release.yml`](.github/workflows/release.yml), which builds and publishes the tnsw-api, tnsw-web and tnsw-migrate images, then creates the GitHub Release. The release opens with the version's section of [CHANGELOG.md](CHANGELOG.md), then the image digests, then GitHub's list of the PRs merged since the previous release in its history. Nobody tags by hand.

### Release-notes labels

Every PR needs a label that places it in that list. PRs titled `feat` or `fix`, or marked breaking with `!`, are labelled for you; PRs opened by bots and agents get `skip-changelog`, which a maintainer can remove to list one.

| Label              | Section of the release notes                                                                                 |
| ------------------ | ------------------------------------------------------------------------------------------------------------ |
| `breaking change`  | Breaking changes. Add it next to another label whenever deployers must act.                                  |
| `Type/New Feature` | New features                                                                                                 |
| `Type/Improvement` | Improvements                                                                                                 |
| `Type/Bug`         | Bug fixes                                                                                                    |
| `Type/Task`        | Other changes                                                                                                |
| `skip-changelog`   | Left out: CI, tests, refactors and anything else deployers won't notice. Not allowed with `breaking change`. |

Fill in the PR template's **Deployment Notes** whenever a deployer has to do something — run a migration, set a new or changed env var or config file, change the IdP. The CHANGELOG is written from them.

### Cutting a release

1. **Open a release PR** from `main`, or from a maintenance branch for a [patch release](#patch-releases), that does two things:
   - sets `version.txt` to the new version, e.g. `v0.2.0`;
   - moves `## [Unreleased]` under `## [X.Y.Z] - YYYY-MM-DD` in CHANGELOG.md, written for the people who deploy TNSW: upgrade notes first, then what was added, changed and fixed. In Claude Code, the `draft-changelog` skill drafts it from the merged PRs and their Deployment Notes. Use absolute links; the section is copied into the GitHub Release.
   - dates that heading **the day the PR will merge, in Sri Lanka time** (UTC+05:30): `TZ=Asia/Colombo date +%F`.

   The **Release version** check confirms the version is valid, higher than the base branch's and not yet released, that the PR writes its CHANGELOG section, and that the section links only merged pull requests and existing issues and commits.

2. **Merge it.** That is the release: the merge commit is tagged and released. Merge it only when you mean to ship, and if the PR has waited, update the heading's date to today first. The release run warns when the date and the merge day differ.
3. **If the release fails at "Release Notes"**, nothing was built. Fix the cause in a new release PR; the tag is only created once the checks pass. To retry a release that failed later on, re-run the failed jobs of its `release.yml` run. Once **Tag Images** has run, re-running all jobs builds new images, and **Tag Images** then refuses to move the version tags.

   A failure at **Gate on image CVEs** means that image has a fixable CRITICAL CVE. No image gets the version or `latest` tag, and no chart or GitHub Release is created; the images are in the registry under their `sha-` tags only. See [Image CVEs](#image-cves) for the fix.

A tag pushed by hand still starts `release.yml`, but only releases if `version.txt` and CHANGELOG.md at that commit agree with it. Never use `git push --tags`.

### Version numbers

TNSW runs as a single deployment, so a version tells its deployers what an upgrade asks of them:

- **Patch (X.Y.Z):** drop-in fixes. No migration, no new required configuration, no breaking change.
- **Minor (X.Y.0):** features and planned upgrades. It may contain breaking changes or need downtime, always listed under **Upgrade notes**, and stays backward compatible with released [workflow artifacts](#workflow-artifacts).
- **Major (X.0.0):** major milestones, and any release that drops compatibility with released workflow artifacts.

Contracts that are released apart from TNSW, the workflow artifacts and external integrations, stay backward compatible. For anything else, a change that is easy to accept the old way, such as ignoring an old config key, warns for one minor release first; otherwise it fails fast with a clear error and is described under **Upgrade notes**.

The Helm chart is released with the app, in lockstep: `release.yml` publishes `lk-tnsw` at the same version, with `appVersion` set to it, so chart X.Y.Z deploys the X.Y.Z images by default. [`Chart.yaml`](deployments/helm/lk-tnsw/Chart.yaml) holds only placeholders — don't bump it. A chart-only change ships in the next release.

### Patch releases

A patch release ships fixes to the version in production while `main` holds work for the next minor or major release.

1. **Fix `main` first.** The fix merges to `main` through a normal PR. If everything on `main` since the last release is a fix, release the patch from `main` as above and stop here.
2. **Cut the maintenance branch**, once per line: a maintainer creates `release/X.Y.x` from the line's newest tag, e.g. `release/1.2.x` from `v1.2.0`. Its protection matches `main`'s, without the merge queue.
3. **Backport each fix.** Branch from `release/X.Y.x` as `<type>/<issue>-<short-slug>-X.Y.x`, cherry-pick the fix's squash commit with `git cherry-pick -x <sha>`, and open a PR into `release/X.Y.x` with the fix's title and label and "Backport of #N" under Related Issues. A patch carries fixes and security updates only: no migration (the **Migrations** check refuses one) and no new required configuration.
4. **Release it.** Open a release PR into `release/X.Y.x` that sets `version.txt` to the next patch, `vX.Y.Z`, and adds its CHANGELOG section. Merging it tags and releases the patch, as on `main`.
5. **Bring the notes to `main`.** The next release PR on `main` copies in the CHANGELOG sections of the patches released since, and leaves the fixes they shipped out of its own section.

A patch to an older line, such as 1.2.1 after 1.3.0, is tagged `1.2.1` and `1.2`. The major version tag, `latest` and GitHub's latest release stay with the highest release. Patch only the line production runs; once it moves to a newer minor version, the old line gets no more patches.

### Workflow artifacts

A TNSW release doesn't ship workflow artifacts. TNSW stays backward compatible with the artifacts already released from [`OpenNSW/one-trade-artifacts`](https://github.com/OpenNSW/one-trade-artifacts/releases), so its release notes don't pin them or list their changes. Each artifacts release names the oldest TNSW release it works with.

## Code style

**Go:** Standard `gofmt` formatting. Linter rules are in [`.golangci.yml`](.golangci.yml). Run `make lint` to check locally.

**TypeScript/React:** ESLint (`tseslint.configs.recommendedTypeChecked`) + Prettier. Run `pnpm run format` from `portals/` to auto-fix formatting.

## Security

The pre-commit hook and CI both run gitleaks. Do not commit real credentials — use the `.env.example` pattern for documenting required environment variables.

Report vulnerabilities privately via GitHub's Security tab (see [SECURITY.md](SECURITY.md)).

### Image CVEs

Trivy checks the images in three places, all through [`.github/scripts/trivy-image.sh`](.github/scripts/trivy-image.sh):

- **Pull requests:** Docker Validation scans each image it builds.
- **Releases:** `release.yml` pushes each image under its `sha-` tag only, scans that digest, and adds the version and `latest` tags once every image has passed. A version tag never moves.
- **Weekly:** [`image-scan.yml`](.github/workflows/image-scan.yml) scans the published `latest` images, so a CVE published after a release still shows up. It blocks nothing; the run fails.

Only findings with a fix available count. A fixable CRITICAL fails the check, and so does a platform Trivy cannot scan. Fixable HIGH findings are reported in the job summary, and in Security → Code scanning for releases and the weekly scan, without failing anything.

To fix a failure, update the image. The final stage of each image is built without its layer cache, and `tnsw-web` runs `apk upgrade`, so a rebuild takes the Alpine fixes published since the base image was built. For a CVE that cannot be fixed that way, list it in [`.trivyignore`](.trivyignore) in a PR, with the reason on the line above and an expiry date (`CVE-2026-12345 exp:2026-12-31`); it counts again from that date.

## License headers

License policy is pending team discussion. Do not add license headers to source files.
