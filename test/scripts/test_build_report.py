"""Checks for build_report.py. Run from test/scripts: python3 -m unittest -v"""

import json
import os
import tempfile
import unittest

import build_report as b

JUNIT = """<?xml version="1.0"?>
<testsuites><testsuite name="example.com/mod/pkg/a" time="1.5" tests="3">
  <properties><property name="go.version" value="go1.27"></property></properties>
  <testcase classname="example.com/mod/pkg/a" name="TestOk" time="0.1"></testcase>
  <testcase classname="example.com/mod/pkg/a" name="TestBroken" time="0.2"><failure message="Failed">boom: want 1 got 2</failure></testcase>
  <testcase classname="example.com/mod/pkg/a" name="TestSkipped" time="0"><skipped message="=== RUN   TestSkipped&#xA;    x_test.go:9: needs a database&#xA;--- SKIP: TestSkipped (0.00s)&#xA;"></skipped></testcase>
</testsuite></testsuites>"""

COVER = """mode: atomic
example.com/mod/pkg/a/a.go:1.1,2.2 2 1
example.com/mod/pkg/a/a.go:3.1,4.2 3 0
example.com/mod/pkg/a/a.go:3.1,4.2 3 5
example.com/mod/pkg/b/b.go:1.1,2.2 4 0
"""

SUMMARY = {
    "total": {m: {"total": 10, "covered": 5, "skipped": 0, "pct": 50} for m in b.METRICS},
    "/abs/path/app/src/x/y.ts": {m: {"total": 10, "covered": 5, "skipped": 0, "pct": 50} for m in b.METRICS},
}


def write(directory, name, text):
    path = os.path.join(directory, name)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as fh:
        fh.write(text)
    return path


class ParsingTests(unittest.TestCase):
    def test_junit_statuses_and_messages(self):
        with tempfile.TemporaryDirectory() as d:
            suites = b.parse_junit(write(d, "junit.xml", JUNIT))
        self.assertEqual(len(suites), 1)
        s = suites[0]
        self.assertEqual([c.status for c in s.cases], [b.PASSED, b.FAILED, b.SKIPPED])
        self.assertEqual(s.seconds, 1.5)  # the suite's own time wins over the sum of its tests
        self.assertEqual(s.properties["go.version"], "go1.27")
        self.assertIn("want 1 got 2", s.cases[1].message)
        self.assertEqual(b.short_message(s.cases[2].message), "x_test.go:9: needs a database")

    def test_go_coverage_sums_duplicate_blocks_once(self):
        with tempfile.TemporaryDirectory() as d:
            files = b.parse_go_coverage(write(d, "coverage.out", COVER))
        a = files["example.com/mod/pkg/a/a.go"]
        self.assertEqual((a.covered, a.total), (5, 5))  # the repeated block counts once, as covered
        self.assertEqual(files["example.com/mod/pkg/b/b.go"].covered, 0)

    def test_vitest_coverage_paths_start_at_src(self):
        with tempfile.TemporaryDirectory() as d:
            files, total = b.parse_vitest_coverage(write(d, "s.json", json.dumps(SUMMARY)))
        self.assertEqual(list(files), ["src/x/y.ts"])
        self.assertEqual(total["lines"].pct, 50.0)

    def test_module_prefix(self):
        self.assertEqual(b.common_dir_prefix(["m.com/x/a", "m.com/x/b/c"]), "m.com/x")
        self.assertEqual(b.common_dir_prefix(["m.com/x/a"]), "m.com/x")

    def test_counter_with_nothing_to_cover_has_no_percentage(self):
        self.assertIsNone(b.Counter().pct)


class BuildTests(unittest.TestCase):
    def test_report_shows_failures_and_escapes_html(self):
        with tempfile.TemporaryDirectory() as d:
            write(d, "in/go/junit.xml", JUNIT.replace("boom: want", "&lt;script&gt;boom&lt;/script&gt; want"))
            write(d, "in/go/coverage.out", COVER)
            out = os.path.join(d, "out.html")
            b.main(["--reports", os.path.join(d, "in"), "-o", out, "--commit", "abc123", "--module", "example.com/mod"])
            with open(out, encoding="utf-8") as fh:
                page = fh.read()
        self.assertIn("1 of 3 tests failed", page)
        self.assertIn("TestBroken", page)
        self.assertIn("&lt;script&gt;boom&lt;/script&gt;", page)
        self.assertNotIn("<script>boom", page)
        self.assertIn("abc123", page)
        self.assertIn("pkg/a", page)  # module prefix stripped

    def test_output_defaults_to_the_reports_folder(self):
        with tempfile.TemporaryDirectory() as d:
            write(d, "go/junit.xml", JUNIT)
            b.main(["--reports", d, "--module", "example.com/mod"])
            self.assertTrue(os.path.exists(os.path.join(d, "unit-test-report.html")))

    def test_no_inputs_is_an_error(self):
        with tempfile.TemporaryDirectory() as d:
            with self.assertRaises(SystemExit):
                b.main(["--reports", d, "-o", os.path.join(d, "x.html")])


if __name__ == "__main__":
    unittest.main()
