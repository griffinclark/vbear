#!/usr/bin/env python3
"""Check the release command's decisions without contacting any service."""

import contextlib
import hashlib
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.dont_write_bytecode = True
import release
from release import Release, Stop

COMMIT = "a" * 40
NOWHERE = Path("/nonexistent")


def ready(**changes):
    facts = {"version": "1.2.1", "latest": "1.2.0", "tagged": None, "commit": COMMIT, "changes": ["b1 Fix a bug"],
             "notes": "What changed.", "numbers": {"package.json": "1.2.1", "package-lock.json": "1.2.1"},
             "checks": "success"}
    return {**facts, **changes}


def quietly(act):
    """Run something that may stop, and return why it did."""
    with contextlib.redirect_stdout(io.StringIO()):
        try:
            act()
        except Stop as stop:
            return str(stop)
    return None


class Versions(unittest.TestCase):
    def test_accepts_a_full_or_short_number(self):
        self.assertEqual(release.normalize("1.3"), "1.3.0")
        self.assertEqual(release.normalize("v1.2.1"), "1.2.1")

    def test_anything_else_is_refused(self):
        for text in ("1", "1.2.1-rc.1", "1.2.1.0", "01.2.1", "latest", "1.2.1\n"):
            with self.subTest(text), self.assertRaises(Stop):
                release.normalize(text)


class Blockers(unittest.TestCase):
    def assert_blocked(self, words, **changes):
        found = release.blockers(ready(**changes))
        self.assertEqual(len(found), 1, found)
        self.assertRegex(found[0], words)

    def test_a_ready_release_has_none(self):
        self.assertEqual(release.blockers(ready()), [])

    def test_each_problem_blocks_by_itself(self):
        self.assert_blocked("newer than 1.2.1", latest="1.2.1")
        self.assert_blocked("newer than 1.10.0", latest="1.10.0")
        self.assert_blocked("Nothing has changed since 1.2.0", changes=[])
        self.assert_blocked(r"docs/releases/1\.2\.1\.md", notes="")
        self.assert_blocked(r"web/package\.json says 1\.2\.0", numbers={"package.json": "1.2.0", "package-lock.json": "1.2.1"})
        self.assert_blocked("package-lock", numbers={"package.json": "1.2.1", "package-lock.json": None})
        self.assert_blocked("checks", checks="failure")
        self.assert_blocked("checks", checks=None)

    def test_a_release_already_under_way_may_continue(self):
        self.assertEqual(release.blockers(ready(latest="1.2.1", tagged=COMMIT, changes=[])), [])


class Shipping(unittest.TestCase):
    """The order, the approval and the resume rule, with every step replaced by a recorder."""

    def ship(self, *, done=(), broken=(), answer="1.2.1", facts=None, approved=None):
        log, finished = [], set(done)

        class Fake(Release):
            def facts(self):
                return facts or ready()

            def prepare(self):
                log.append("prepare")

        rel = Fake("1.2.1", work=NOWHERE)

        def step(name):
            def act():
                log.append(name)
                if name not in broken:
                    finished.add(name)
            return name, (lambda: name in finished), act

        rel.steps = [step(name) for name in ("tag", "github", "homebrew")]
        return log, quietly(lambda: rel.ship(approved=approved, ask=lambda prompt: answer))

    def test_publishes_in_order_after_the_build_and_the_yes(self):
        self.assertEqual(self.ship(), (["prepare", "tag", "github", "homebrew"], None))

    def test_publishes_nothing_without_the_exact_version(self):
        for answer in ("", "y", "yes", "1.2"):
            with self.subTest(answer):
                log, error = self.ship(answer=answer)
                self.assertEqual(log, ["prepare"])
                self.assertIn("Nothing was published", error)

    def test_an_approval_for_another_version_does_not_count(self):
        self.assertEqual(self.ship(approved="1.2.0", answer="")[0], ["prepare"])
        self.assertIn("tag", self.ship(approved="1.2.1", answer="")[0])

    def test_a_blocker_stops_it_before_building(self):
        log, error = self.ship(facts=ready(checks="failure"))
        self.assertEqual(log, [])
        self.assertIn("checks", error)

    def test_a_second_run_skips_what_is_already_out(self):
        self.assertEqual(self.ship(done=("tag", "github"))[0], ["prepare", "homebrew"])

    def test_a_step_that_did_not_take_effect_stops_the_rest(self):
        log, error = self.ship(broken=("github",))
        self.assertEqual(log, ["prepare", "tag", "github"])
        self.assertIn("github", error)


class Draft(unittest.TestCase):
    """The files on the draft must be complete, undamaged and this version."""

    def folder(self, temp, **changes):
        folder = Path(temp)
        files = {name: name.encode() for name in release.files("1.2.1") if name.startswith("vbear_")}
        sums = {name: hashlib.sha256(body).hexdigest() for name, body in files.items()}
        source = sums["vbear_1.2.1_source.tar.gz"]
        files["checksums.txt"] = "".join(f"{digest}  {name}\n" for name, digest in sums.items()).encode()
        files["vbear.rb"] = (f'  url "https://github.com/griffinclark/vbear/releases/download/v1.2.1/'
                             f'vbear_1.2.1_source.tar.gz"\n  sha256 "{source}"\n').encode()
        for name, body in {**files, **changes}.items():
            if body is not None:
                (folder / name).write_bytes(body)
        return folder

    def test_accepts_a_complete_release(self):
        with tempfile.TemporaryDirectory() as temp:
            release.check_files(self.folder(temp), "1.2.1")

    def test_refuses_a_missing_extra_damaged_or_mismatched_file(self):
        linux = "vbear_1.2.1_linux_amd64.tar.gz"
        for changes in ({linux: None}, {"notes.txt": b"x"}, {linux: b"damaged"}, {"checksums.txt": b""},
                        {"vbear.rb": b'  url "https://example.test/v1.2.0/x"\n  sha256 "0"\n'}):
            with self.subTest(list(changes)), tempfile.TemporaryDirectory() as temp, self.assertRaises(Stop):
                release.check_files(self.folder(temp, **changes), "1.2.1")


class GitHub(unittest.TestCase):
    """Follow the release from the tag to the clean install against scripted gh answers."""

    PASSED = [{"name": "test-bot (linux)", "bucket": "pass", "link": "https://x/actions/runs/9/job/1"},
              {"name": "test-bot (macos-arm)", "bucket": "pass", "link": "https://x/actions/runs/9/job/2"}]

    def release(self, **changes):
        answers = {
            "run list": [{"databaseId": 7, "status": "in_progress", "conclusion": ""}],
            "pr list": [{"number": 21, "headRefOid": COMMIT}],
            "pr diff": "Formula/vbear.rb\n",
            "pr checks": self.PASSED,
            "api": {"artifacts": [{"name": "bottles_macos-26"}, {"name": "bottles_ubuntu-latest"}]},
            "workflow run": "https://github.com/griffinclark/homebrew-tap/actions/runs/11\n", **changes}
        calls = []

        def run(*args, **_):
            calls.append(tuple(map(str, args)))
            answer = answers.get(" ".join(calls[-1][1:3]), answers.get(calls[-1][1], ""))
            return answer if isinstance(answer, str) else json.dumps(answer)

        rel = Release("1.2.1", work=NOWHERE, run=run, wait=lambda seconds: None)
        rel.commit = COMMIT
        return rel, calls

    def called(self, calls, *words):
        return [call for call in calls if call[:len(words)] == words]

    def test_publishes_the_draft_only_after_checking_its_files(self):
        for good in (True, False):
            with self.subTest(good):
                rel, calls = self.release()
                rel.check_draft = lambda: None if good else release.fail("damaged")
                self.assertEqual(quietly(rel.publish_release), None if good else "damaged")
                self.assertEqual(len(self.called(calls, "gh", "release", "edit")), int(good))
                self.assertTrue(self.called(calls, "gh", "run", "watch", "7"))

    def test_a_failed_run_is_retried_on_the_next_try(self):
        rel, calls = self.release(**{"run list": [{"databaseId": 7, "status": "completed", "conclusion": "failure"}]})
        rel.check_draft = lambda: None
        quietly(rel.publish_release)
        self.assertTrue(self.called(calls, "gh", "run", "rerun", "7"))

    def follow(self, *errors):
        """Watch run 11 while gh gives these errors, one per try. Return why it stopped, the tries and the waits."""
        rel, calls = self.release()
        errors, waits, real = list(errors), [], rel.run

        def run(*args, **options):
            real(*args, **options)
            if errors:
                release.fail(f"gh run watch 11 failed:\n{errors.pop(0)}")

        rel.run, rel.wait = run, waits.append
        return quietly(lambda: rel.watch(release.TAP, "11")), len(self.called(calls, "gh", "run", "watch", "11")), len(waits)

    def test_waits_for_a_new_run_that_github_cannot_find_yet(self):
        missing = ("failed to get run: HTTP 404: Not Found "
                   "(https://api.github.com/repos/griffinclark/homebrew-tap/actions/runs/11?exclude_pull_requests=true)")
        self.assertEqual(self.follow(missing, missing), (None, 3, 2))
        error, tries, _ = self.follow(*[missing] * 100)
        self.assertIn("run 11 in griffinclark/homebrew-tap", error)
        self.assertLess(tries, 10)

    def test_a_run_that_fails_stops_at_once(self):
        for problem in ("X main publish \u00b7 11\nHTTP 404: Not Found\nProcess completed with exit code 1.",
                        "failed to get run: HTTP 401: Bad credentials"):
            with self.subTest(problem):
                error, tries, waits = self.follow(problem)
                self.assertIn(problem, error)
                self.assertEqual((tries, waits), (1, 0))

    def test_publishes_the_exact_tested_formula(self):
        rel, calls = self.release()
        self.assertIsNone(quietly(rel.publish_homebrew))
        dispatched = self.called(calls, "gh", "workflow", "run")
        self.assertEqual(len(dispatched), 1)
        self.assertIn("pull_request=21", dispatched[0])
        self.assertIn("head_sha=" + COMMIT, dispatched[0])
        self.assertTrue(self.called(calls, "gh", "run", "watch", "11"))
        self.assertFalse(self.called(calls, "sh"), "an open pull request is reused")

    def test_opens_the_formula_pull_request_when_there_is_none(self):
        rel, calls = self.release()
        real, seen = rel.run, []

        def run(*args, **options):
            if args[1:3] == ("pr", "list") and not seen:
                seen.append(True)
                return "[]"
            return real(*args, **options)

        rel.run = run
        self.assertIsNone(quietly(rel.publish_homebrew))
        self.assertTrue(self.called(calls, "sh", "scripts/update_homebrew.sh", "1.2.1"))

    def test_stops_before_homebrew_when_something_is_off(self):
        failed = [self.PASSED[0], {**self.PASSED[1], "bucket": "fail"}]
        for changes in ({"pr diff": "Formula/vbear.rb\n.github/workflows/tests.yml\n"}, {"pr checks": failed},
                        {"pr checks": self.PASSED[:1]}, {"api": {"artifacts": [{"name": "bottles_macos-26"}]}}):
            with self.subTest(changes):
                rel, calls = self.release(**changes)
                self.assertIsNotNone(quietly(rel.publish_homebrew))
                self.assertFalse(self.called(calls, "gh", "workflow", "run"))

    def test_waits_for_tests_that_have_not_started(self):
        self.assertFalse(self.release(**{"pr checks": []})[0].tested("21"))
        pending = [self.PASSED[0], {**self.PASSED[1], "bucket": "pending"}]
        self.assertFalse(self.release(**{"pr checks": pending})[0].tested("21"))

    def test_only_a_passed_install_of_this_version_counts(self):
        for title, conclusion, passed in (("Install 1.2.1", "success", True), ("Install 1.2.1", "failure", False),
                                          ("Install 1.2.0", "success", False)):
            with self.subTest((title, conclusion)):
                rel, _ = self.release(**{"run list": [{"displayTitle": title, "conclusion": conclusion}]})
                self.assertEqual(rel.install_done(), passed)


class FormulaPullRequest(unittest.TestCase):
    """Run update_homebrew.sh against a local tap and a stand-in for gh."""

    GH = """#!/bin/sh
case "$1 $2" in
  'release view') echo false ;;
  'release download') for folder; do :; done; echo "new formula" > "$folder/vbear.rb" ;;
  'repo clone') git clone --quiet "$TAP" "$4" ;;
  'pr create') echo opened >> "$OPENED" ;;
esac
"""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        for name in ("bin", "home", "checkout/scripts", "seed/Formula"):
            (self.root / name).mkdir(parents=True)
        (self.root / "bin/gh").write_text(self.GH)
        (self.root / "bin/gh").chmod(0o755)
        shutil.copy(Path(release.__file__).with_name("update_homebrew.sh"), self.root / "checkout/scripts")
        self.env = {"PATH": f"{self.root / 'bin'}:{os.environ['PATH']}", "HOME": str(self.root / "home"),
                    "TAP": str(self.root / "tap"), "OPENED": str(self.root / "opened")}
        self.git("config", "--global", "user.name", "Someone")
        self.git("config", "--global", "user.email", "private@example.test")
        self.git("init", "--quiet", "checkout")
        self.git("-C", "checkout", "config", "user.email", "public@example.test")
        (self.root / "seed/Formula/vbear.rb").write_text("old formula\n")
        self.git("init", "--quiet", "-b", "main", "seed")
        self.git("-C", "seed", "add", ".")
        self.git("-C", "seed", "commit", "--quiet", "-m", "seed")
        self.git("clone", "--quiet", "--bare", "seed", "tap")

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.root, env=self.env, text=True).strip()

    def update(self):
        subprocess.run(["sh", "checkout/scripts/update_homebrew.sh", "1.2.1"], cwd=self.root, env=self.env, check=True)

    def test_uses_the_address_of_this_checkout(self):
        self.update()
        self.assertEqual(self.git("-C", "tap", "log", "-1", "--format=%ae %ce %s", "vbear-1.2.1"),
                         "public@example.test public@example.test vbear 1.2.1")
        self.assertEqual(self.git("-C", "tap", "show", "vbear-1.2.1:Formula/vbear.rb"), "new formula")

    def test_a_second_try_uses_the_branch_the_first_one_pushed(self):
        self.update()
        pushed = self.git("-C", "tap", "rev-parse", "vbear-1.2.1")
        self.env["GIT_COMMITTER_DATE"] = "2030-01-01T00:00:00Z"
        self.update()
        self.assertEqual(self.git("-C", "tap", "rev-parse", "vbear-1.2.1"), pushed)
        self.assertEqual((self.root / "opened").read_text(), "opened\nopened\n")


if __name__ == "__main__":
    unittest.main()
