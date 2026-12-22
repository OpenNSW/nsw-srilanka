# Unit test reports

This page shows how to run the backend (Go) and portal (Vitest) unit tests so that their results and coverage are written to files under `reports/`, and how to turn those files into one HTML report. The `reports/` folder is gitignored.

The reports cover unit tests only. The replay end-to-end tests under `test/e2e/replay` are not part of them; run those with `make test-e2e`.

## Before you run

| For               | You need                                                                                           |
| ----------------- | -------------------------------------------------------------------------------------------------- |
| Backend           | Go (the version in `go.mod`) and `gotestsum`: `go install gotest.tools/gotestsum@v1.13.0`          |
| Portals           | Node and pnpm at the versions in `portals/package.json`, and `pnpm install` run once in `portals/` |
| HTML report       | Python 3.9 or later. The script uses only the standard library                                     |
| Running the tests | Nothing else. The unit tests need no database or running stack                                     |

If `gotestsum` is not found after installing it, add Go's bin folder to your `PATH`: `export PATH="$PATH:$(go env GOPATH)/bin"`.

Run every command below from the repo root unless it says otherwise.

## 1. Backend

```sh
mkdir -p reports/go
GOWORK=off gotestsum --junitfile reports/go/junit.xml --format pkgname -- -race -count=1 -covermode=atomic -coverprofile=reports/go/coverage.out ./...
go tool cover -html=reports/go/coverage.out -o reports/go/coverage.html
```

On Windows `cmd.exe`, use `mkdir reports\go` and set `GOWORK=off` with `set GOWORK=off` on its own line first.

## 2. Portals

Run both from `portals/`. The paths are relative to each package's folder.

```sh
cd portals
pnpm --filter trader-app exec vitest run --reporter=default --reporter=junit --outputFile.junit=../../../reports/portals/trader-app/junit.xml --coverage --coverage.reporter=json-summary --coverage.reporter=text-summary --coverage.reportsDirectory=../../../reports/portals/trader-app/coverage
pnpm --filter @portals/platform exec vitest run --reporter=default --reporter=junit --outputFile.junit=../../../reports/portals/platform/junit.xml --coverage --coverage.reporter=json-summary --coverage.reporter=text-summary --coverage.reportsDirectory=../../../reports/portals/platform/coverage
cd ..
```

Run these from inside `portals/` rather than with `pnpm -C portals`. With `-C`, Corepack does not see the pnpm version pinned in `portals/package.json`.

## 3. HTML report

```sh
python3 test/scripts/build_report.py --commit "$(git rev-parse --short HEAD)"
```

It reads `reports/` and writes `reports/unit-test-report.html`: one standalone file with inline CSS and JS, so it opens offline and prints to PDF. It shows a summary, a table per Go package, the portal test files, coverage by folder and by file, and every failed and skipped test with its reason. Click a table header to sort it, and use the filter boxes to narrow it.

| Option                  | Meaning                                                                                                                                              |
| ----------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `--reports DIR`         | Folder holding `go/` and `portals/` (default `reports`)                                                                                              |
| `-o`, `--output FILE`   | HTML file to write (default `unit-test-report.html` in `--reports`)                                                                                  |
| `--commit`, `--branch`  | Shown in the header, so the report says which code it covers                                                                                         |
| `--meta KEY=VALUE`      | Extra header item, repeatable                                                                                                                        |
| `--title`, `--subtitle` | Page title and the line under it                                                                                                                     |
| `--module PATH`         | Go module path to cut from package names. Default: the `module` line of `./go.mod`, else a guess from the package names                              |
| `--expect SUITE`        | A suite that must have results (`go` or `portals/<package>`), repeatable. If one is missing, the summary turns red and names it. CI passes all three |

A part with no files is left out, so the script also works with only the backend or only the portals. To check the script itself, run `python3 -m unittest -v` in `test/scripts/`.

## CI

The [Unit Test Report](../../.github/workflows/unit-test-report.yml) workflow runs the same commands and uploads the whole `reports/` folder as the `unit-test-report` artifact. It runs on every push to `main` and by hand from the Actions tab (**Run workflow**).

- **Where to find it:** open the run on the Actions page and download `unit-test-report`. Unzip it and open `unit-test-report.html`; keep the folder together, because the report links to `go/coverage.html`.
- **How long it is kept:** GitHub deletes workflow artifacts after the repository's retention period (90 days unless the settings say otherwise). To keep a report longer, download it.
- **Failing tests:** every suite still runs and the report is still built and uploaded. The job fails at the end, and the report lists the failures.
- **Keeping it in step:** the workflow repeats the commands above, so change both together.

## Files written

```text
reports/
  go/
    junit.xml                 test results
    coverage.out              raw coverage data
    coverage.html             coverage by source line, open it in a browser
  portals/
    trader-app/
      junit.xml               test results
      coverage/
        coverage-summary.json coverage per file
    platform/
      junit.xml
      coverage/
        coverage-summary.json
  unit-test-report.html       the combined report
```

- **`junit.xml`** is the standard JUnit XML format, which most CI systems and test report tools read. It holds each test's name, result and time, plus the output of failures and the reason for skips. It holds no coverage.
- **`coverage.out`** is Go's coverage profile. Each line is `file:start,end statements hits`. Read it with `go tool cover -func=reports/go/coverage.out` for a per-function table, or open `coverage.html`.
- **`coverage-summary.json`** gives lines, statements, functions and branches for each file, and a `total` entry.

## Reading the coverage numbers

- Go counts statements only. Vitest also counts branches and functions. Compare lines in the portals with statements in the backend only roughly.
- Portal coverage includes every file under `src/`, so a file no test imports shows as 0%. The Vitest configs (`vite.config.ts` in `trader-app`, `vitest.config.ts` in `platform`) set which files count.
- Go lists each subtest and its parent test as separate entries, so the backend test count is higher than the number of `Test` functions.
- There is no minimum coverage threshold, and nothing fails on a low number.
