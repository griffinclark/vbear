#!/usr/bin/env python3
"""Publish a version of vbear to GitHub and Homebrew, then test a clean install.

status  says what is in the way and what is already out. It only reads.
check   also builds every file of the release. It publishes nothing.
ship    does the same, asks for a yes, then publishes and tests the result.
        Run it again after a failure: it skips whatever is already out.

It uses your own git and gh sign-in. docs/releasing.md has the whole procedure.
"""

import argparse
import hashlib
import json
import platform
import re
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REPO = "griffinclark/vbear"
TAP = "griffinclark/homebrew-tap"
FORMULA = "Formula/vbear.rb"
BOTTLES = {"test-bot (linux)": "bottles_ubuntu", "test-bot (macos-arm)": "bottles_macos"}
RAW = ("-H", "Accept: application/vnd.github.raw+json")


class Stop(Exception):
    """The release can't go on. The message says why."""


def fail(message):
    raise Stop(message)


def say(text):
    print(f"{time.strftime('%H:%M')} {text}", flush=True)


def normalize(text):
    number = r"(?:0|[1-9]\d*)"
    match = re.fullmatch(rf"v?({number}\.{number})(\.{number})?", text)
    if not match:
        fail(f"{text!r} isn't a version such as 1.3 or 1.2.1.")
    return match[1] + (match[2] or ".0")


def parts(version):
    return tuple(map(int, version.split(".")))


def blockers(facts):
    version, found = facts["version"], []
    if not facts["tagged"]:
        if parts(facts["latest"]) >= parts(version):
            found.append(f"Pick a version newer than {facts['latest']}, the last one.")
        if not facts["changes"]:
            found.append(f"Nothing has changed since {facts['latest']}.")
    if not facts["notes"].strip():
        found.append(f"docs/releases/{version}.md is missing or empty on GitHub's main branch.")
    for name, number in facts["numbers"].items():
        if number != version:
            found.append(f"web/{name} says {number or 'nothing'}, not {version}.")
    if facts["checks"] != "success":
        found.append(f"GitHub's checks for {facts['commit'][:7]} haven't passed ({facts['checks'] or 'not started'}).")
    return found


def files(version):
    built = [f"vbear_{version}_{system}_{chip}.{'zip' if system == 'windows' else 'tar.gz'}"
             for system in ("darwin", "linux", "windows") for chip in ("arm64", "amd64")]
    return {f"vbear_{version}_source.tar.gz", *built, "checksums.txt", "vbear.rb"}


def check_files(folder, version):
    found, expected = {path.name for path in folder.iterdir()}, files(version)
    if found != expected:
        fail(f"The release has the wrong files. Missing: {sorted(expected - found)}. Extra: {sorted(found - expected)}.")
    listed = dict(reversed(line.split()) for line in (folder / "checksums.txt").read_text().splitlines())
    actual = {name: hashlib.sha256((folder / name).read_bytes()).hexdigest() for name in expected if name.startswith("vbear_")}
    if listed != actual:
        fail("The release files don't match checksums.txt.")
    source, formula = f"vbear_{version}_source.tar.gz", (folder / "vbear.rb").read_text()
    for line in (f'url "https://github.com/{REPO}/releases/download/v{version}/{source}"', f'sha256 "{actual[source]}"'):
        if line not in formula:
            fail(f"The Homebrew formula doesn't have {line}.")


def execute(*args, cwd=None):
    result = subprocess.run([str(arg) for arg in args], cwd=cwd, text=True, capture_output=True)
    if result.returncode:
        tail = "\n".join((result.stderr + result.stdout).strip().splitlines()[-25:])
        fail(f"{' '.join(map(str, args[:4]))} failed:\n{tail}")
    return result.stdout


class Release:
    def __init__(self, version, work, run=execute, wait=time.sleep):
        self.version, self.tag, self.work, self.run, self.wait = version, f"v{version}", work, run, wait
        self.commit, self.url = None, f"https://github.com/{REPO}.git"
        self.steps = [
            ("tag", self.tag_done, self.push_tag),
            ("GitHub release", self.release_done, self.publish_release),
            ("Homebrew", self.homebrew_done, self.publish_homebrew),
            ("install test", self.install_done, self.test_install),
        ]

    def json(self, *args):
        return json.loads(self.run(*args) or "null")

    def optional(self, *args):
        """The answer to a lookup whose target may not exist yet."""
        try:
            return self.run(*args)
        except Stop as error:
            if re.search(r"not found|HTTP 404", str(error), re.IGNORECASE):
                return ""
            raise

    # What is true right now

    def facts(self):
        refs = dict(reversed(line.split("\t")) for line in
                    self.run("git", "ls-remote", self.url, "refs/heads/main", "refs/tags/v*").splitlines())
        numbers = [match[1] for ref in refs if (match := re.fullmatch(r"refs/tags/v(\d+\.\d+\.\d+)", ref))]
        latest = max(numbers, key=parts)
        tagged = refs.get(f"refs/tags/{self.tag}^{{}}") or refs.get(f"refs/tags/{self.tag}")
        self.commit = tagged or refs["refs/heads/main"]
        changes = [] if tagged else self.json("gh", "api", f"repos/{REPO}/compare/v{latest}...{self.commit}")["commits"]
        runs = self.json("gh", "run", "list", "--repo", REPO, "--workflow", "ci.yml", "--commit", self.commit,
                         "--limit", "1", "--json", "status,conclusion")
        return {"version": self.version, "latest": latest, "tagged": tagged, "commit": self.commit,
                "changes": [f"{item['sha'][:7]} {item['commit']['message'].splitlines()[0]}" for item in changes],
                "notes": self.file(f"docs/releases/{self.version}.md"),
                "numbers": {name: json.loads(self.file(f"web/{name}") or "{}").get("version")
                            for name in ("package.json", "package-lock.json")},
                "checks": (runs[0]["conclusion"] or runs[0]["status"]) if runs else None}

    def file(self, path):
        return self.optional("gh", "api", f"repos/{REPO}/contents/{path}?ref={self.commit}", *RAW)

    # Build everything once before the tag, because a tag can't be taken back

    def prepare(self):
        source, built = self.work / "source", self.work / "built"
        say("Building every file from a fresh copy of GitHub")
        self.run("git", "clone", "--quiet", self.url, source)
        self.run("git", "checkout", "--quiet", "--detach", self.commit, cwd=source)
        self.run("scripts/package.sh", self.version, built, self.commit, cwd=source)
        self.check_build(built)

    def check_build(self, folder):
        check_files(folder, self.version)
        chip = {"aarch64": "arm64", "x86_64": "amd64"}.get(platform.machine(), platform.machine())
        name = f"vbear_{self.version}_{platform.system().lower()}_{chip}"
        self.run("tar", "-xzf", folder / f"{name}.tar.gz", "-C", folder.parent)
        if (shown := self.run(folder.parent / name / "vbear", "version").strip()) != f"vbear {self.version}":
            fail(f"The program says it is {shown!r}, not vbear {self.version}.")

    # GitHub

    def tag_done(self):
        return self.commit in self.run("git", "ls-remote", self.url, f"refs/tags/{self.tag}", f"refs/tags/{self.tag}^{{}}")

    def push_tag(self):
        self.run("git", "push", "--quiet", self.url, f"{self.commit}:refs/tags/{self.tag}", cwd=self.work / "source")

    def release_done(self):
        return json.loads(self.optional("gh", "release", "view", self.tag, "--repo", REPO, "--json", "isDraft")
                          or "{}").get("isDraft") is False

    def publish_release(self):
        run = self.until("the release run to start", 10, lambda: self.json(
            "gh", "run", "list", "--repo", REPO, "--workflow", "release.yml", "--branch", self.tag, "--limit", "1",
            "--json", "databaseId,status,conclusion"))[0]
        if run["status"] == "completed" and run["conclusion"] != "success":
            self.run("gh", "run", "rerun", run["databaseId"], "--repo", REPO, "--failed")
            self.wait(15)
        self.watch(REPO, run["databaseId"])
        self.check_draft()
        self.run("gh", "release", "edit", self.tag, "--repo", REPO, "--draft=false")

    def check_draft(self):
        folder = self.work / "draft" / "files"
        folder.mkdir(parents=True)
        self.run("gh", "release", "download", self.tag, "--repo", REPO, "--dir", folder)
        self.check_build(folder)

    # Homebrew

    def homebrew_done(self):
        formula = self.run("gh", "api", f"repos/{TAP}/contents/{FORMULA}?ref=main", *RAW)
        bottles = self.optional("gh", "release", "view", f"vbear-{self.version}", "--repo", TAP,
                                "--json", "assets", "--jq", ".assets[].name")
        return (f"/download/{self.tag}/" in formula and f"/vbear-{self.version}\"" in formula
                and ".arm64_" in bottles and ".x86_64_linux." in bottles)

    def pull_request(self):
        return self.json("gh", "pr", "list", "--repo", TAP, "--head", f"vbear-{self.version}", "--state", "open",
                         "--json", "number,headRefOid")

    def publish_homebrew(self):
        found = self.pull_request()
        if not found:
            # From this checkout, so that the commit has the name and address you use here.
            self.run("sh", "scripts/update_homebrew.sh", self.version, cwd=ROOT)
            found = self.until("the Homebrew pull request", 5, self.pull_request)
        number = str(found[0]["number"])
        if self.run("gh", "pr", "diff", number, "--repo", TAP, "--name-only").split() != [FORMULA]:
            fail(f"Pull request {number} in {TAP} changes more than the formula.")
        self.until("the Homebrew tests", 40, lambda: self.tested(number))
        self.dispatch(TAP, "publish.yml", pull_request=number, head_sha=found[0]["headRefOid"])

    def tested(self, number):
        try:
            checks = self.json("gh", "pr", "checks", number, "--repo", TAP, "--json", "name,bucket,link")
        except Stop as error:
            if "no checks" in str(error):
                return False
            raise
        if not checks or any(check["bucket"] == "pending" for check in checks):
            return False
        found = {check["name"]: check for check in checks}
        if bad := [name for name in BOTTLES if found.get(name, {}).get("bucket") != "pass"]:
            fail(f"The Homebrew tests didn't pass: {', '.join(bad)}. See pull request {number} in {TAP}.")
        # A test that skipped the formula also passes, but it leaves no bottle.
        for name, bottle in BOTTLES.items():
            run_id = re.search(r"/runs/(\d+)", found[name]["link"])[1]
            made = self.json("gh", "api", f"repos/{TAP}/actions/runs/{run_id}/artifacts")["artifacts"]
            if not any(item["name"].startswith(bottle) for item in made):
                fail(f"{name} passed without building vbear.")
        return True

    # A clean install

    def install_done(self):
        runs = self.json("gh", "run", "list", "--repo", REPO, "--workflow", "install.yml", "--limit", "20",
                         "--json", "displayTitle,conclusion")
        return any((run["displayTitle"], run["conclusion"]) == (f"Install {self.version}", "success") for run in runs)

    def test_install(self):
        self.dispatch(REPO, "install.yml", version=self.version)

    # Waiting for GitHub

    def watch(self, repository, run_id):
        def finished():
            try:
                self.run("gh", "run", "watch", run_id, "--repo", repository, "--exit-status", "--interval", "15")
            except Stop as error:
                # GitHub can name a new run a few seconds before it can look it up.
                if "failed to get run: HTTP 404" in str(error):
                    return False
                raise
            return True
        self.until(f"GitHub to find run {run_id} in {repository}", 2, finished)

    def dispatch(self, repository, workflow, **inputs):
        fields = [part for key, value in inputs.items() for part in ("-f", f"{key}={value}")]
        output = self.run("gh", "workflow", "run", workflow, "--repo", repository, "--ref", "main", *fields)
        match = re.search(r"/actions/runs/(\d+)", output)
        if not match:
            fail(f"{workflow} started in {repository}, but GitHub didn't say which run it is. "
                 "When it finishes there, run this command again.")
        self.watch(repository, match[1])

    def until(self, what, minutes, look):
        for _ in range(minutes * 4):
            if found := look():
                return found
            self.wait(15)
        fail(f"Waited {minutes} minutes for {what}. Run this command again to keep waiting.")

    # Commands

    def status(self):
        facts = self.facts()
        found = blockers(facts)
        print(f"vbear {self.version}, from {self.commit[:7]}")
        self.show_changes(facts)
        print("\nIn the way:" if found else "\nNothing is in the way.")
        for line in found:
            print(f"  - {line}")
        print("\nPublished so far:")
        for name, done, _ in self.steps:
            print(f"  - {name}: {'yes' if done() else 'no'}")
        return found

    def check(self):
        found = self.status()
        print()
        self.prepare()
        say("Everything builds. Nothing was published.")
        return found

    def show_changes(self, facts):
        if facts["changes"]:
            print(f"\nNew since {facts['latest']}:")
            for line in facts["changes"]:
                print(f"  - {line}")

    def ship(self, approved=None, ask=input):
        facts = self.facts()
        if found := blockers(facts):
            fail("Nothing was published. In the way:\n" + "\n".join(f"  - {line}" for line in found))
        self.prepare()
        self.show_changes(facts)
        print(f"\nThis publishes vbear {self.version} on GitHub and Homebrew. A published version can't be changed.")
        if approved != self.version and ask(f"Type {self.version} to publish: ").strip() != self.version:
            fail("Nothing was published.")
        for name, done, act in self.steps:
            if done():
                say(f"{name}: already done")
                continue
            say(f"{name}: started")
            act()
            if not done():
                fail(f"{name}: the step ran, but the result isn't there. Nothing after it was published.")
            say(f"{name}: done")
        say(f"vbear {self.version} is out. To get it on this computer: brew update && brew upgrade vbear")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("command", choices=("status", "check", "ship"))
    parser.add_argument("version", help="for example 1.2.1")
    parser.add_argument("--approved", metavar="VERSION",
                        help="for ship without a terminal: the exact version the owner said yes to")
    args = parser.parse_args()
    try:
        with tempfile.TemporaryDirectory(prefix="vbear-release-") as work:
            release = Release(normalize(args.version), Path(work))
            if args.command == "ship":
                release.ship(args.approved)
                return 0
            return 1 if getattr(release, args.command)() else 0
    except EOFError:
        print("Nothing was published. Without a terminal, ship needs --approved.", file=sys.stderr)
    except Stop as error:
        print(error, file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
