#!/usr/bin/env python3
"""Build one standalone HTML unit test report from the unit test result and coverage files.

The files come from the commands in docs/testing/unit-test-reports.md. Reads, under the
--reports folder (default: reports):

    go/junit.xml                                  backend test results (gotestsum)
    go/coverage.out                               backend coverage profile (go test -coverprofile)
    portals/<package>/junit.xml                   portal test results (Vitest, JUnit reporter)
    portals/<package>/coverage/coverage-summary.json   portal coverage (Vitest, json-summary)

Writes one HTML file with inline CSS and JS only: it opens offline and prints to PDF.
Standard library only; works on Python 3.9 and later.

Run it from the repo root; it writes reports/unit-test-report.html:

    python3 test/scripts/build_report.py --commit "$(git rev-parse --short HEAD)"
"""

import argparse
import datetime
import html
import json
import os
import sys
import xml.etree.ElementTree as ET
from collections import OrderedDict, defaultdict

PASSED, FAILED, SKIPPED = "passed", "failed", "skipped"

# Coverage at or above GOOD is green, at or above FAIR amber, below that red. Report
# styling only; the repo sets no coverage threshold.
COVERAGE_GOOD = 80.0
COVERAGE_FAIR = 50.0


# --------------------------------------------------------------------------- parsing


class TestCase(object):
    __test__ = False  # not a pytest class

    def __init__(self, name, seconds, status, message=""):
        self.name = name
        self.seconds = seconds
        self.status = status
        self.message = message


class Suite(object):
    """One Go package or one Vitest test file, with its test cases."""

    def __init__(self, name):
        self.name = name
        self.cases = []
        self.properties = {}
        self.reported_seconds = None

    def count(self, status):
        return sum(1 for c in self.cases if c.status == status)

    @property
    def seconds(self):
        """The suite's own time from the JUnit file (it includes setup); else the sum of its tests."""
        if self.reported_seconds is not None:
            return self.reported_seconds
        return sum(c.seconds for c in self.cases)


def _float(value):
    try:
        return float(value)
    except (TypeError, ValueError):
        return 0.0


def parse_junit(path):
    """Return the suites in a JUnit XML file, in file order."""
    suites = []
    root = ET.parse(path).getroot()
    for el in root.iter("testsuite"):
        suite = Suite(el.get("name", ""))
        if el.get("time") is not None:
            suite.reported_seconds = _float(el.get("time"))
        for prop in el.iter("property"):
            suite.properties[prop.get("name", "")] = prop.get("value", "")
        for tc in el.findall("testcase"):
            status, message = PASSED, ""
            failure = tc.find("failure")
            error = tc.find("error")
            skipped = tc.find("skipped")
            if failure is not None or error is not None:
                node = failure if failure is not None else error
                status = FAILED
                message = (node.text or node.get("message") or "").strip()
            elif skipped is not None:
                status = SKIPPED
                message = (skipped.get("message") or skipped.text or "").strip()
            suite.cases.append(TestCase(tc.get("name", ""), _float(tc.get("time")), status, message))
        suites.append(suite)
    return suites


def junit_wall_seconds(path):
    """The whole run's time from the root element. Packages run in parallel, so it is less than the sum of their times."""
    root = ET.parse(path).getroot()
    return _float(root.get("time")) if root.get("time") is not None else None


def junit_root_errors(path):
    """Errors on the root element: failures outside any test, such as `go test` failing before it starts a package."""
    try:
        return int(ET.parse(path).getroot().get("errors", "0") or 0)
    except ValueError:
        return 0


class Counter(object):
    """Statements (Go) or any metric: total and covered."""

    def __init__(self, total=0, covered=0):
        self.total = total
        self.covered = covered

    def add(self, other):
        self.total += other.total
        self.covered += other.covered

    @property
    def pct(self):
        return 100.0 * self.covered / self.total if self.total else None


def parse_go_coverage(path):
    """Return {file: Counter} of statements from a Go coverage profile.

    Each line is `file:startLine.col,endLine.col numStatements hits`. The same block can
    appear more than once, so hits are summed per block before counting it as covered.
    """
    blocks = {}
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if not line or line.startswith("mode:"):
                continue
            try:
                where, num_stmts, hits = line.rsplit(" ", 2)
                filename, span = where.rsplit(":", 1)
                key = (filename, span)
                num = int(num_stmts)
                count = int(hits)
            except ValueError:
                continue
            prev = blocks.get(key)
            blocks[key] = (num, count + (prev[1] if prev else 0))
    files = {}
    for (filename, _span), (num, count) in blocks.items():
        c = files.setdefault(filename, Counter())
        c.total += num
        if count > 0:
            c.covered += num
    return files


METRICS = ("lines", "statements", "functions", "branches")


def parse_vitest_coverage(path):
    """Return ({file: {metric: Counter}}, {metric: Counter}) from coverage-summary.json.

    File keys are absolute paths; they are cut to start at `src/`.
    """
    with open(path, encoding="utf-8") as fh:
        data = json.load(fh)
    files = {}
    for key, value in data.items():
        if key == "total":
            continue
        marker = key.find("/src/")
        rel = key[marker + 1:] if marker >= 0 else key
        files[rel] = {m: Counter(value[m]["total"], value[m]["covered"]) for m in METRICS}
    total = {m: Counter(data["total"][m]["total"], data["total"][m]["covered"]) for m in METRICS}
    return files, total


def module_from_go_mod(path="go.mod"):
    """The module path from a go.mod file, or "" when there is none to read."""
    try:
        with open(path, encoding="utf-8") as fh:
            for line in fh:
                parts = line.split()
                if len(parts) >= 2 and parts[0] == "module":
                    return parts[1].strip('"')
    except OSError:
        pass
    return ""


def common_dir_prefix(names):
    """The longest leading run of path elements shared by all `names` (the Go module path)."""
    parts = [n.split("/") for n in names if n]
    if not parts:
        return ""
    prefix = parts[0][:-1]
    for p in parts[1:]:
        i = 0
        while i < len(prefix) and i < len(p) - 1 and prefix[i] == p[i]:
            i += 1
        prefix = prefix[:i]
    return "/".join(prefix)


# --------------------------------------------------------------------------- loading


class GoReport(object):
    def __init__(self):
        self.suites = []  # [Suite], name relative to the module
        self.coverage = OrderedDict()  # package -> {file: Counter}
        self.module = ""
        self.go_version = ""
        self.coverage_html = None
        self.wall_seconds = None
        self.errors = 0


class PortalReport(object):
    def __init__(self, name):
        self.name = name
        self.suites = []
        self.coverage_files = {}
        self.coverage_total = {}
        self.timestamp = ""
        self.errors = 0


def load_go(reports_dir, module_override):
    junit = os.path.join(reports_dir, "go", "junit.xml")
    if not os.path.exists(junit):
        return None
    report = GoReport()
    suites = parse_junit(junit)
    report.wall_seconds = junit_wall_seconds(junit)
    report.errors = junit_root_errors(junit)
    report.module = module_override or common_dir_prefix([s.name for s in suites])
    prefix = report.module + "/" if report.module else ""

    def rel(name):
        if name == report.module:
            return "."
        return name[len(prefix):] if name.startswith(prefix) else name

    for s in suites:
        report.go_version = report.go_version or s.properties.get("go.version", "")
        s.name = rel(s.name)
    report.suites = suites

    cov_path = os.path.join(reports_dir, "go", "coverage.out")
    if os.path.exists(cov_path):
        by_pkg = defaultdict(dict)
        for filename, counter in parse_go_coverage(cov_path).items():
            pkg_dir, _, base = filename.rpartition("/")
            by_pkg[rel(pkg_dir)][base] = counter
        report.coverage = OrderedDict(sorted(by_pkg.items()))
    html_path = os.path.join(reports_dir, "go", "coverage.html")
    if os.path.exists(html_path):
        report.coverage_html = html_path
    return report


def load_portals(reports_dir):
    reports = []
    base = os.path.join(reports_dir, "portals")
    if not os.path.isdir(base):
        return reports
    for name in sorted(os.listdir(base)):
        junit = os.path.join(base, name, "junit.xml")
        if not os.path.exists(junit):
            continue
        rep = PortalReport(name)
        root = ET.parse(junit).getroot()
        first = root.find("testsuite")
        rep.timestamp = first.get("timestamp", "") if first is not None else ""
        rep.suites = parse_junit(junit)
        rep.errors = junit_root_errors(junit)
        summary = os.path.join(base, name, "coverage", "coverage-summary.json")
        if os.path.exists(summary):
            rep.coverage_files, rep.coverage_total = parse_vitest_coverage(summary)
        reports.append(rep)
    return reports


# --------------------------------------------------------------------------- rendering

esc = html.escape


def plural(n, word):
    return "%d %s%s" % (n, word, "" if n == 1 else "s")


def fmt_pct(pct):
    return "n/a" if pct is None else "%.1f%%" % pct


def fmt_secs(seconds):
    if seconds >= 60:
        return "%dm %02ds" % (seconds // 60, seconds % 60)
    if seconds >= 1:
        return "%.2fs" % seconds
    return "%dms" % round(seconds * 1000)


def coverage_class(pct):
    if pct is None:
        return "none"
    if pct >= COVERAGE_GOOD:
        return "good"
    if pct >= COVERAGE_FAIR:
        return "fair"
    return "poor"


def cov_cell(counter):
    """A table cell with a bar and the number; sorts by the percentage."""
    pct = counter.pct
    if pct is None:
        return '<td class="cov" data-v="-1"><span class="num">n/a</span></td>'
    return (
        '<td class="cov" data-v="%.4f"><span class="bar"><span class="fill %s" style="width:%.1f%%"></span></span>'
        '<span class="num">%s</span> <span class="frac">%d/%d</span></td>'
        % (pct, coverage_class(pct), pct, fmt_pct(pct), counter.covered, counter.total)
    )


def sum_counters(counters):
    total = Counter()
    for c in counters:
        total.add(c)
    return total


def status_pill(failed, skipped):
    if failed:
        return '<span class="pill failed">%d failed</span>' % failed
    if skipped:
        return '<span class="pill skipped">%d skipped</span>' % skipped
    return '<span class="pill passed">passed</span>'


def case_status_label(status):
    return '<span class="pill %s">%s</span>' % (status, status)


def short_message(message, limit=600):
    """Skip and failure messages from Go carry the whole `go test -v` run; trim for display."""
    lines = [ln for ln in message.splitlines() if ln.strip()]
    useful = [ln.strip() for ln in lines if not ln.lstrip().startswith(("=== RUN", "--- SKIP", "--- FAIL", "--- PASS"))]
    text = "\n".join(useful or lines)
    return text if len(text) <= limit else text[:limit] + " ..."


def tests_table(cases):
    rows = []
    for c in cases:
        rows.append(
            '<tr class="%s"><td class="name">%s</td><td>%s</td><td class="r" data-v="%.6f">%s</td></tr>'
            % (c.status, esc(c.name), case_status_label(c.status), c.seconds, fmt_secs(c.seconds))
        )
    return (
        '<table class="sortable tests"><thead><tr><th>Test</th><th>Result</th><th class="r">Time</th></tr></thead>'
        "<tbody>%s</tbody></table>" % "".join(rows)
    )


def suite_row(label, suite, coverage_cell=""):
    passed, failed, skipped = suite.count(PASSED), suite.count(FAILED), suite.count(SKIPPED)
    return (
        '<tr data-name="%s"><td class="name">%s</td><td class="r" data-v="%d">%d</td><td class="r" data-v="%d">%d</td>'
        '<td class="r" data-v="%d">%d</td><td class="r" data-v="%d">%d</td><td class="r" data-v="%.6f">%s</td>%s</tr>'
        % (
            esc(label.lower()), esc(label), len(suite.cases), len(suite.cases), passed, passed, failed, failed,
            skipped, skipped, suite.seconds, fmt_secs(suite.seconds), coverage_cell,
        )
    )


def render_backend(go):
    suites = sorted(go.suites, key=lambda s: s.name)
    cov_pkgs = go.coverage
    all_names = sorted(set([s.name for s in suites]) | set(cov_pkgs.keys()))
    by_name = dict((s.name, s) for s in suites)

    rows, details = [], []
    for name in all_names:
        suite = by_name.get(name) or Suite(name)
        files = cov_pkgs.get(name)
        pkg_cov = sum_counters(files.values()) if files else Counter()
        rows.append(suite_row(name, suite, cov_cell(pkg_cov)))
        if suite.cases or files:
            parts = []
            if files:
                frows = "".join(
                    '<tr><td class="name">%s</td>%s</tr>' % (esc(f), cov_cell(c)) for f, c in sorted(files.items())
                )
                parts.append(
                    '<h4>Coverage by file (statements)</h4><table class="sortable"><thead><tr><th>File</th>'
                    '<th class="r">Statements</th></tr></thead><tbody>%s</tbody></table>' % frows
                )
            if suite.cases:
                parts.append("<h4>Tests</h4>" + tests_table(suite.cases))
            details.append(
                '<details data-name="%s"><summary>%s <span class="muted">%s, %s coverage</span></summary>%s</details>'
                % (esc(name.lower()), esc(name), plural(len(suite.cases), "test"), fmt_pct(pkg_cov.pct), "".join(parts))
            )

    total_cov = sum_counters(sum_counters(f.values()) for f in cov_pkgs.values())
    foot = (
        '<tfoot><tr><td>Total</td><td class="r">%d</td><td class="r">%d</td><td class="r">%d</td><td class="r">%d</td>'
        '<td class="r">%s</td>%s</tr></tfoot>'
        % (
            sum(len(s.cases) for s in suites), sum(s.count(PASSED) for s in suites),
            sum(s.count(FAILED) for s in suites), sum(s.count(SKIPPED) for s in suites),
            fmt_secs(go.wall_seconds if go.wall_seconds is not None else sum(s.seconds for s in suites)),
            cov_cell(total_cov),
        )
    )
    link = ""
    if go.coverage_html:
        link = '<p>Line-by-line coverage: <a href="%s">open the Go coverage browser</a>.</p>' % esc(go.coverage_html_rel)
    return (
        '<section id="backend"><h2>Backend (Go)</h2>'
        "<p>One row per Go package. Coverage is the share of statements run by the tests of that package.</p>%s"
        '<input class="filter" type="search" placeholder="Filter packages" data-filter="backend-table">'
        '<table class="sortable" id="backend-table"><thead><tr><th>Package</th><th class="r">Tests</th>'
        '<th class="r">Passed</th><th class="r">Failed</th><th class="r">Skipped</th><th class="r">Time</th>'
        '<th>Statement coverage</th></tr></thead><tbody>%s</tbody>%s</table>'
        "<h3>Package details</h3>%s</section>" % (link, "".join(rows), foot, "".join(details))
    )


def folder_of(path):
    return path.rpartition("/")[0] or "."


def render_portal(rep):
    suites = sorted(rep.suites, key=lambda s: s.name)
    rows = "".join(suite_row(s.name, s) for s in suites)
    foot = (
        '<tfoot><tr><td>Total</td><td class="r">%d</td><td class="r">%d</td><td class="r">%d</td>'
        '<td class="r">%d</td><td class="r">%s</td></tr></tfoot>'
        % (
            sum(len(s.cases) for s in suites), sum(s.count(PASSED) for s in suites),
            sum(s.count(FAILED) for s in suites), sum(s.count(SKIPPED) for s in suites),
            fmt_secs(sum(s.seconds for s in suites)),
        )
    )
    tests = (
        '<h3>Test files</h3><p>One row per test file.</p>'
        '<input class="filter" type="search" placeholder="Filter test files" data-filter="%(id)s-tests">'
        '<table class="sortable" id="%(id)s-tests"><thead><tr><th>Test file</th><th class="r">Tests</th>'
        '<th class="r">Passed</th><th class="r">Failed</th><th class="r">Skipped</th><th class="r">Time</th>'
        "</tr></thead><tbody>%(rows)s</tbody>%(foot)s</table>" % {"id": esc(rep.name), "rows": rows, "foot": foot}
    )
    case_details = "".join(
        '<details><summary>%s <span class="muted">%s</span></summary>%s</details>'
        % (esc(s.name), plural(len(s.cases), "test"), tests_table(s.cases))
        for s in suites
    )

    coverage = ""
    if rep.coverage_files:
        by_folder = defaultdict(lambda: dict((m, Counter()) for m in METRICS))
        for path, metrics in rep.coverage_files.items():
            for m in METRICS:
                by_folder[folder_of(path)][m].add(metrics[m])
        mhead = "".join('<th>%s</th>' % m.capitalize() for m in METRICS)

        def metric_cells(metrics):
            return "".join(cov_cell(metrics[m]) for m in METRICS)

        frows = "".join(
            '<tr data-name="%s"><td class="name">%s</td>%s</tr>' % (esc(f.lower()), esc(f), metric_cells(m))
            for f, m in sorted(by_folder.items())
        )
        ffoot = '<tfoot><tr><td>Total</td>%s</tr></tfoot>' % metric_cells(rep.coverage_total)
        files_rows = "".join(
            '<tr data-name="%s"><td class="name">%s</td>%s</tr>' % (esc(p.lower()), esc(p), metric_cells(m))
            for p, m in sorted(rep.coverage_files.items())
        )
        untested = sum(1 for m in rep.coverage_files.values() if m["lines"].covered == 0 and m["lines"].total > 0)
        coverage = (
            "<h3>Coverage by folder</h3>"
            "<p>All files under <code>src/</code> count, including files no test imports. "
            "%d of %d files have no covered lines.</p>"
            '<table class="sortable"><thead><tr><th>Folder</th>%s</tr></thead><tbody>%s</tbody>%s</table>'
            "<details><summary>Coverage by file <span class=\"muted\">%d files</span></summary>"
            '<input class="filter" type="search" placeholder="Filter files" data-filter="%s-files">'
            '<table class="sortable" id="%s-files"><thead><tr><th>File</th>%s</tr></thead><tbody>%s</tbody></table>'
            "</details>"
            % (untested, len(rep.coverage_files), mhead, frows, ffoot, len(rep.coverage_files), esc(rep.name),
               esc(rep.name), mhead, files_rows)
        )
    else:
        coverage = "<p>No coverage summary found for this package.</p>"

    return (
        '<section id="portal-%s"><h2>Portal: <code>%s</code></h2>%s%s<details><summary>All tests '
        '<span class="muted">%s</span></summary>%s</details></section>'
        % (esc(rep.name), esc(rep.name), tests, coverage, plural(sum(len(s.cases) for s in suites), "test"), case_details)
    )


def render_attention(groups):
    """Failed and skipped tests across everything, with the reason."""
    failed, skipped = [], []
    for label, suites in groups:
        for s in suites:
            for c in s.cases:
                if c.status == FAILED:
                    failed.append((label, s.name, c))
                elif c.status == SKIPPED:
                    skipped.append((label, s.name, c))

    def block(title, items, css):
        if not items:
            return "<h3>%s</h3><p>None.</p>" % title
        rows = "".join(
            '<tr><td>%s</td><td class="name">%s</td><td class="name">%s</td><td><pre>%s</pre></td></tr>'
            % (esc(label), esc(suite), esc(c.name), esc(short_message(c.message)))
            for label, suite, c in items
        )
        return (
            "<h3>%s <span class=\"pill %s\">%d</span></h3><table><thead><tr><th>Suite</th><th>Package or file</th>"
            "<th>Test</th><th>Reason</th></tr></thead><tbody>%s</tbody></table>" % (title, css, len(items), rows)
        )

    return '<section id="attention"><h2>Failed and skipped tests</h2>%s%s</section>' % (
        block("Failed", failed, FAILED),
        block("Skipped", skipped, SKIPPED),
    )


CSS = """
:root{--bg:#f6f7f9;--card:#fff;--text:#1d2430;--muted:#5d6879;--line:#e1e5eb;--accent:#1f4e8c;
--good:#2e7d32;--fair:#b26a00;--poor:#c62828;--goodbg:#e7f4e8;--fairbg:#fdf1de;--poorbg:#fbe6e6}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif}
main{max-width:1180px;margin:0 auto;padding:24px 20px 60px}
header.top{background:var(--accent);color:#fff;padding:28px 0}
header.top .in{max-width:1180px;margin:0 auto;padding:0 20px}
header.top h1{margin:0 0 4px;font-size:26px}
header.top p{margin:0;opacity:.9}
.meta{display:flex;flex-wrap:wrap;gap:6px 24px;margin-top:14px;font-size:13px;opacity:.95}
.meta b{font-weight:600}
nav{display:flex;flex-wrap:wrap;gap:6px 18px;margin:18px 0 4px;font-size:13px}
nav a{color:var(--accent);text-decoration:none}nav a:hover{text-decoration:underline}
section{overflow-x:auto;background:var(--card);border:1px solid var(--line);border-radius:8px;padding:20px 22px;margin:18px 0}
h2{margin:0 0 10px;font-size:20px}h3{margin:22px 0 6px;font-size:16px}h4{margin:14px 0 4px;font-size:14px}
p{margin:6px 0 10px}
code,pre{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12.5px}
pre{margin:0;white-space:pre-wrap;word-break:break-word;color:var(--muted)}
.banner{border-radius:8px;padding:14px 18px;margin:18px 0;font-weight:600}
.banner.ok{background:var(--goodbg);color:var(--good);border:1px solid #bfdcc1}
.banner.bad{background:var(--poorbg);color:var(--poor);border:1px solid #efbcbc}
.cards{display:grid;grid-template-columns:repeat(auto-fit,minmax(210px,1fr));gap:12px;margin-top:12px}
.card{border:1px solid var(--line);border-radius:8px;padding:14px 16px;background:#fbfcfd}
.card .t{color:var(--muted);font-size:12px;text-transform:uppercase;letter-spacing:.04em}
.card .v{font-size:26px;font-weight:650;margin:2px 0}
.card .s{color:var(--muted);font-size:13px}
table{width:100%;border-collapse:collapse;margin:8px 0 4px;font-size:13px}
th,td{padding:6px 10px;border-bottom:1px solid var(--line);text-align:left;vertical-align:top}
th{background:#f0f3f7;font-weight:600;white-space:nowrap}
th.r,td.r{text-align:right;font-variant-numeric:tabular-nums}
table.sortable th{cursor:pointer;user-select:none}
table.sortable th:hover{background:#e5eaf1}
table.sortable th.asc::after{content:" \\25B2";font-size:10px}
table.sortable th.desc::after{content:" \\25BC";font-size:10px}
tbody tr:hover{background:#f7f9fc}
tfoot td{font-weight:650;background:#f7f9fc;border-top:2px solid var(--line)}
td.name{overflow-wrap:break-word}
td.cov{white-space:nowrap;min-width:165px}
.bar{display:inline-block;width:52px;height:8px;background:#e6eaf0;border-radius:4px;vertical-align:middle;overflow:hidden;margin-right:8px}
.fill{display:block;height:100%}
.fill.good{background:var(--good)}.fill.fair{background:var(--fair)}.fill.poor{background:var(--poor)}.fill.none{background:#c5ccd6}
.num{font-weight:600;font-variant-numeric:tabular-nums}.frac{color:var(--muted);font-size:12px}
.pill{display:inline-block;padding:0 8px;border-radius:10px;font-size:12px;font-weight:600;line-height:20px}
.pill.passed{background:var(--goodbg);color:var(--good)}
.pill.failed{background:var(--poorbg);color:var(--poor)}
.pill.skipped{background:var(--fairbg);color:var(--fair)}
.muted{color:var(--muted);font-weight:400}
details{border:1px solid var(--line);border-radius:6px;margin:8px 0;padding:0 12px;background:#fff}
details>summary{cursor:pointer;padding:8px 0;font-weight:600}
details[open]>summary{border-bottom:1px solid var(--line);margin-bottom:6px}
input.filter{width:100%;max-width:340px;padding:6px 10px;margin:6px 0;border:1px solid var(--line);border-radius:6px;font:inherit}
.notes li{margin:4px 0}
a{color:var(--accent)}
footer{color:var(--muted);font-size:12px;margin-top:20px}
@media print{body{background:#fff}header.top{background:#fff;color:#000;border-bottom:2px solid #000}
section{break-inside:auto;border:none;padding:8px 0}nav,input.filter{display:none}}
"""

JS = """
(function(){
  function val(td){var v=td.getAttribute('data-v');return v===null?td.textContent.trim().toLowerCase():parseFloat(v);}
  document.querySelectorAll('table.sortable').forEach(function(t){
    var heads=t.tHead?t.tHead.rows[0].cells:[];
    Array.prototype.forEach.call(heads,function(th,i){
      th.addEventListener('click',function(){
        var dir=th.classList.contains('asc')?'desc':'asc';
        Array.prototype.forEach.call(heads,function(h){h.classList.remove('asc','desc');});
        th.classList.add(dir);
        var body=t.tBodies[0],rows=Array.prototype.slice.call(body.rows);
        rows.sort(function(a,b){var x=val(a.cells[i]),y=val(b.cells[i]);
          var c=(typeof x==='number'&&typeof y==='number')?x-y:String(x).localeCompare(String(y));
          return dir==='asc'?c:-c;});
        rows.forEach(function(r){body.appendChild(r);});
      });
    });
  });
  document.querySelectorAll('input.filter').forEach(function(inp){
    inp.addEventListener('input',function(){
      var q=inp.value.trim().toLowerCase(),t=document.getElementById(inp.getAttribute('data-filter'));
      if(t){Array.prototype.forEach.call(t.tBodies[0].rows,function(r){
        var n=r.getAttribute('data-name')||r.textContent.toLowerCase();
        r.style.display=n.indexOf(q)>=0?'':'none';});}
      if(inp.getAttribute('data-filter')==='backend-table'){
        document.querySelectorAll('#backend details[data-name]').forEach(function(d){
          d.style.display=d.getAttribute('data-name').indexOf(q)>=0?'':'none';});}
    });
  });
})();
"""


def summarize(suites):
    return {
        "tests": sum(len(s.cases) for s in suites),
        "passed": sum(s.count(PASSED) for s in suites),
        "failed": sum(s.count(FAILED) for s in suites),
        "skipped": sum(s.count(SKIPPED) for s in suites),
        "seconds": sum(s.seconds for s in suites),
    }


def card(title, value, sub):
    return '<div class="card"><div class="t">%s</div><div class="v">%s</div><div class="s">%s</div></div>' % (
        esc(title), value, sub)


def render_page(go, portals, args):
    groups = []
    if go:
        groups.append(("Backend", go.suites))
    for p in portals:
        groups.append(("Portal: " + p.name, p.suites))
    all_suites = [s for _, suites in groups for s in suites]
    total = summarize(all_suites)

    run_errors = (go.errors if go else 0) + sum(p.errors for p in portals)
    problems = []
    if total["failed"]:
        problems.append("%d of %d tests failed." % (total["failed"], total["tests"]))
    if total["tests"] == 0:
        problems.append("No tests ran.")
    elif total["passed"] == 0 and not total["failed"]:
        # Everything was skipped: nothing was shown to work.
        problems.append("No test passed: all %d were skipped." % total["tests"])
    if run_errors:
        problems.append("%s reported outside any test." % plural(run_errors, "error"))
    if args.missing:
        problems.append("No results for: %s." % ", ".join(args.missing))
    if problems:
        banner = '<div class="banner bad">%s</div>' % esc(" ".join(problems))
    else:
        banner = '<div class="banner ok">All %d tests passed%s.</div>' % (
            total["passed"], (", %d skipped" % total["skipped"]) if total["skipped"] else "")

    cards = [card("Tests", str(total["tests"]),
                  "%d passed, %d failed, %d skipped" % (total["passed"], total["failed"], total["skipped"]))]
    if go:
        s = summarize(go.suites)
        cov = sum_counters(sum_counters(f.values()) for f in go.coverage.values())
        cards.append(card("Backend tests", str(s["tests"]), "%d skipped, %s" % (s["skipped"], fmt_secs(go.wall_seconds if go.wall_seconds is not None else s["seconds"]))))
        cards.append(card("Backend coverage", fmt_pct(cov.pct), "statements, %d of %d" % (cov.covered, cov.total)))
    for p in portals:
        s = summarize(p.suites)
        cards.append(card("%s tests" % p.name, str(s["tests"]), "%d skipped, %s" % (s["skipped"], fmt_secs(s["seconds"]))))
        if p.coverage_total:
            ln = p.coverage_total["lines"]
            cards.append(card("%s coverage" % p.name, fmt_pct(ln.pct), "lines, %d of %d" % (ln.covered, ln.total)))

    meta = [("Generated", args.generated)]
    if args.commit:
        meta.append(("Commit", args.commit))
    if args.branch:
        meta.append(("Branch", args.branch))
    if go and go.go_version:
        meta.append(("Go", go.go_version))
    for item in args.meta:
        key, _, value = item.partition("=")
        meta.append((key.strip(), value.strip()))
    meta_html = "".join("<span><b>%s:</b> %s</span>" % (esc(k), esc(v)) for k, v in meta)

    nav = ['<a href="#summary">Summary</a>']
    if go:
        nav.append('<a href="#backend">Backend</a>')
    nav += ['<a href="#portal-%s">Portal: %s</a>' % (esc(p.name), esc(p.name)) for p in portals]
    nav += ['<a href="#attention">Failed and skipped</a>', '<a href="#notes">Notes</a>']

    body = [
        '<section id="summary"><h2>Summary</h2>%s<div class="cards">%s</div></section>' % (banner, "".join(cards)),
    ]
    if go:
        body.append(render_backend(go))
    for p in portals:
        body.append(render_portal(p))
    body.append(render_attention(groups))
    body.append(
        '<section id="notes"><h2>How to read this report</h2><ul class="notes">'
        "<li>This report covers unit tests only. The replay end-to-end tests are not included.</li>"
        "<li>Go lists each subtest and its parent test as separate entries, so the backend test count is higher than the number of <code>Test</code> functions.</li>"
        "<li>Backend coverage counts statements only. Portal coverage also counts lines, functions and branches. Compare portal lines with backend statements only roughly.</li>"
        "<li>Portal coverage includes every file under <code>src/</code>, so a file no test imports shows as 0%%.</li>"
        "<li>Each row's time is that package's or test file's own run time. Backend packages run in parallel, so the backend Total is the whole run's clock time, not the sum of the rows. A portal's Total is the sum of its test files' times.</li>"
        "<li>Coverage colours: green at %d%% or more, amber from %d%%, red below. These are for reading only; the project sets no coverage threshold.</li>"
        "<li>Sources: <code>go/junit.xml</code> and <code>go/coverage.out</code> (Go), and each portal's <code>junit.xml</code> and "
        "<code>coverage-summary.json</code> (Vitest), written by the commands in <code>docs/testing/unit-test-reports.md</code>.</li>"
        "</ul></section>" % (COVERAGE_GOOD, COVERAGE_FAIR)
    )

    return (
        '<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">'
        '<meta name="viewport" content="width=device-width,initial-scale=1">'
        "<title>%s</title><style>%s</style></head><body>"
        '<header class="top"><div class="in"><h1>%s</h1><p>%s</p><div class="meta">%s</div></div></header>'
        "<main><nav>%s</nav>%s<footer>Generated by build_report.py from the files listed under Notes.</footer></main>"
        "<script>%s</script></body></html>"
        % (esc(args.title), CSS, esc(args.title), esc(args.subtitle), meta_html, " ".join(nav), "".join(body), JS)
    )


# --------------------------------------------------------------------------- main


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--reports", default="reports", help="folder holding go/ and portals/ (default: reports)")
    ap.add_argument("-o", "--output", default=None, help="HTML file to write (default: unit-test-report.html in --reports)")
    ap.add_argument("--title", default="NSW Sri Lanka unit test report")
    ap.add_argument("--subtitle", default="Backend (Go) and portal (Vitest) unit tests with code coverage")
    ap.add_argument("--commit", default="", help="commit the tests ran against, shown in the header")
    ap.add_argument("--branch", default="", help="branch name, shown in the header")
    ap.add_argument("--module", default="", help="Go module path to strip from package names (default: from ./go.mod, else guessed)")
    ap.add_argument("--expect", action="append", default=[], metavar="SUITE",
                    help="a suite that must have results: go or portals/<package>; repeatable. A missing one turns the summary red")
    ap.add_argument("--meta", action="append", default=[], metavar="KEY=VALUE", help="extra header item; repeatable")
    args = ap.parse_args(argv)
    args.generated = datetime.datetime.now().strftime("%Y-%m-%d %H:%M")
    if args.output is None:
        args.output = os.path.join(args.reports, "unit-test-report.html")

    go = load_go(args.reports, args.module or module_from_go_mod())
    portals = load_portals(args.reports)
    present = set(["go"] if go else []) | set("portals/" + p.name for p in portals)
    args.missing = [e for e in args.expect if e not in present]
    if go is None and not portals and not args.expect:
        sys.exit("No reports found under %s (expected go/junit.xml or portals/<package>/junit.xml)" % args.reports)

    out_dir = os.path.dirname(os.path.abspath(args.output))
    if go and go.coverage_html:
        go.coverage_html_rel = os.path.relpath(go.coverage_html, out_dir).replace(os.sep, "/")

    with open(args.output, "w", encoding="utf-8") as fh:
        fh.write(render_page(go, portals, args))
    print("Wrote %s (%d KB)" % (args.output, os.path.getsize(args.output) // 1024))


if __name__ == "__main__":
    main()
