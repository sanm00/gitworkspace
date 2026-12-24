"""Black-box CLI tests. Run with make test, using only disposable repositories."""
from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import pty
import re
import shutil
import subprocess
import tempfile
import time
import unittest

ROOT = Path(__file__).resolve().parents[1]
CLI = ROOT / "bin/gws"


class Workflow(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.a = self.root / "dirty a"
        self.a.mkdir()
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull,
                        GIT_EDITOR="true", LC_ALL="C")
        self.git("init", "-q", "-b", "a")
        self.git("config", "user.name", "Workflow")
        self.git("config", "user.email", "gws@example.invalid")
        (self.a / ".gitignore").write_text("local.cfg\n")
        (self.a / "base").write_text("original\n")
        self.git("add", ".")
        self.git("commit", "-qm", "initial")
        self.base = self.git("rev-parse", "HEAD")
        self.git("branch", "b")

    def cmd(self, *args, cwd=None):
        return subprocess.run(args, cwd=cwd or self.a, env=self.env, timeout=60,
                              text=True, capture_output=True)

    def git(self, *args, cwd=None):
        p = self.cmd("git", *args, cwd=cwd)
        self.assertEqual(p.returncode, 0, (args, p.stderr))
        return p.stdout.rstrip("\n")

    def cli(self, *args, cwd=None, error=None):
        p = self.cmd(CLI, *args, "--json", cwd=cwd)
        self.assertEqual(p.returncode, int(error is not None), (args, p.stdout, p.stderr))
        result = json.loads(p.stdout)
        self.assertEqual(result["schema_version"], 4)
        if error:
            self.assertEqual(result["error"]["code"], error, result)
            return result["error"].get("details", {})
        self.assertIsNone(result["error"])
        return result["data"]

    def human_error(self, *args, cwd=None):
        p = self.cmd(CLI, *args, cwd=cwd)
        self.assertEqual(p.returncode, 1, (args, p.stdout, p.stderr))
        self.assertEqual(p.stdout, "")
        self.assertTrue(p.stderr.startswith("Error  "), (args, p.stderr))
        self.assertIn("\nNext   ", p.stderr)
        self.assertNotRegex(p.stderr, r"fatal:|exit status|git rev-parse|<nil>|\{\s*\"")
        return p.stderr

    def test_finish_remembers_other_target(self):
        w = self.new("fix")
        self.change(w, "fix")
        self.cli("apply", "fix", "-t", "b")
        before = self.snapshot()
        error = self.cli("finish", "fix", error="target_required")
        self.assertEqual(error["reason"], "different_delivery_target")
        self.assertEqual(before, self.snapshot())
        self.assertTrue(w.exists())
        self.cli("finish", "fix", "-t", "b")
        self.assertFalse(w.exists())

    def test_finish_inside_and_ignored_files(self):
        w = self.new("feature")
        self.change(w, "feature")
        sub = w / "nested"
        sub.mkdir()
        self.assertEqual(self.cli("finish", cwd=sub)["cleanup"], "deferred")
        self.cli("rm", "feature", "--force", cwd=sub, error="workspace_busy")
        self.assertTrue(sub.exists())
        (w/"local.cfg").write_text("preserve")
        self.assertIn("local.cfg", self.cmd(CLI, "st", "feature").stdout)
        self.cli("finish", "feature", error="finish_cleanup_failed")
        self.assertEqual((w/"local.cfg").read_text(), "preserve")

    def test_shell_navigation(self):
        self.env["PATH"] = str(CLI.parent) + os.pathsep + self.env["PATH"]
        for shell in ("bash", "zsh"):
            if not shutil.which(shell):
                continue
            with self.subTest(shell=shell):
                master, slave = pty.openpty()
                script = """
                    eval "$(gws init "$1")" || exit 10
                    start_dir=$PWD
                    gws new "task $1" || exit 11
                    test "$PWD" != "$start_dir" || exit 12
                    task_dir=$PWD
                    gws new "hotfix $1" -b b || exit 16
                    echo fix > "fix-$1.txt"
                    gws commit -am fix || exit 17
                    gws finish || exit 18
                    test "$PWD" = "$task_dir" || exit 19
                    echo change > "$1.txt"
                    gws commit -am work || exit 13
                    gws finish || exit 14
                    test "$PWD" = "$start_dir" || exit 15
                """
                try:
                    result = subprocess.run([shell, "-c", script, "test", shell], cwd=self.a,
                                            env=self.env, stdin=slave, stdout=slave,
                                            stderr=subprocess.PIPE, timeout=60)
                    self.assertEqual(result.returncode, 0, result.stderr)
                finally:
                    os.close(slave)
                    os.close(master)
                self.assertTrue((self.a / (shell + ".txt")).exists())
                self.assertEqual(self.git("show", "b:fix-" + shell + ".txt"), "fix")
                self.assertEqual(self.cli("ls"), [])

    def test_daily_shortcuts(self):
        name = "修复 登录"
        w = Path(self.cli("new", name, "-b", "a", "-n")["worktree_path"])
        self.assertEqual(self.cli("use", name)["worktree_path"], str(w))
        self.cli("use", "missing", error="workspace_not_found")
        self.assertIn("* " + name, self.cmd(CLI, "ls", cwd=w).stdout)
        self.assertIn(name, self.cmd(CLI).stdout)
        self.assertIn(name, self.cmd(CLI, "_complete", "use", "use", "2").stdout)
        self.assertIn("b", self.cmd(CLI, "_complete", "new", "-b", "3").stdout.splitlines())
        self.assertIn(w.name, self.cmd(CLI, "ls", "-v").stdout)
        self.env["GWS_EDITOR"] = "echo"
        self.assertIn(str(w), self.cmd(CLI, "open", name).stderr)
        (w/"extra.txt").write_text("hello")
        self.assertIn("extra.txt", self.cmd(CLI, "diff", "--stat", cwd=w).stdout)
        self.cli("commit", "-am", "new file", cwd=w)
        self.assertEqual(self.cli("apply", name, "-s", "-n")["state"], "dry_run")
        self.cli("apply", name, "-s")
        self.assertEqual(self.cli("verify", name)["verification"], "pending_commit")
        self.git("commit", "-qm", "batch")
        self.assertEqual(self.cli("continue")["state"], "applied")
        self.cli("rm", name)

    def test_shortcuts_are_scoped_to_checkout(self):
        self.change(self.new("login"), "base", b"login")
        (self.a/"base").write_text("target")
        self.git("commit", "-qam", "advance")
        self.change(self.new("payment"), "payment")
        (self.a/"base").write_text("dirty")
        payment = self.cli("apply", "payment", error="target_dirty")
        (self.a/"base").write_text("target")
        before = self.snapshot()
        sync = self.cli("sync", "login", error="merge_conflict")
        sync_path = Path(sync["integration_path"])
        other = self.root/"unmanaged"
        self.git("worktree", "add", "-q", str(other), "b")
        for action in ("continue", "abort", "verify"):
            err = self.cli(action, cwd=sync_path, error="sync_busy")
            self.assertIn("gws sync", err["hint"])
            self.cli(action, cwd=other, error="workspace_required")
        self.assertEqual(before, self.snapshot())
        self.cli("sync", "login", "--abort")
        conflict = self.cli("apply", "login", error="merge_conflict")
        integration = Path(conflict["integration_path"])
        self.cli("continue", cwd=integration, error="merge_conflict")
        self.assertEqual(before, self.snapshot())
        self.cli("apply", "--abort", conflict["job_id"])
        self.assertEqual(self.cli("continue")["job_id"], payment["job_id"])

    def test_resume_ambiguity(self):
        for name in ("one", "two"):
            self.change(self.new(name), name)
        self.dirty()
        for name in ("one", "two"):
            self.cli("apply", name, error="target_dirty")
        self.cli("abort", error="job_ambiguous")
        self.cli("continue", error="job_ambiguous")
        self.assertEqual(self.cli("abort", "one")["state"], "aborted")
        self.assertEqual(self.cli("abort")["state"], "aborted")

    def test_interactive_finish(self):
        w = self.new("external")
        (w/"base").write_text("topic")
        self.git("commit", "-qam", "manual subject", cwd=w)
        self.assertIn("manual subject", self.human_error("finish", "external"))
        self.cli("finish", "external", error="source_review_required")
        for answer, code in [(b"n\n", 1), (b"y\n", 0)]:
            master, slave = pty.openpty()
            try:
                os.write(master, answer)
                result = subprocess.run([CLI, "finish", "external"], cwd=self.a,
                                        env=self.env, stdin=slave, stdout=slave,
                                        stderr=subprocess.PIPE, timeout=60)
                self.assertEqual(result.returncode, code, result.stderr)
            finally:
                os.close(slave)
                os.close(master)
            self.assertEqual(w.exists(), bool(code))
            self.assertEqual((self.a/"base").read_text(), "topic" if not code else "original\n")

    def test_sync_replay_and_recovery(self):
        w = self.new("feat")
        original = self.change(w, "work")
        self.assertEqual(self.cli("sync", cwd=w)["state"], "up_to_date")
        (self.a/"base").write_text("target")
        self.git("commit", "-qam", "advance")
        before = self.snapshot()
        result = self.cli("sync", "feat")
        self.assertEqual(result["state"], "synced")
        self.assertEqual(self.git("rev-parse", result["recovery_ref"]), original)
        self.assertEqual(self.cli("show", "feat")["initial_commit"], self.base)
        self.assertEqual(self.git("rev-parse", "HEAD^", cwd=w), self.git("rev-parse", "HEAD"))
        self.assertEqual(before, self.snapshot())
        self.assertEqual((w/"base").read_text(), "target")
        self.assertNotIn("advance", [c["subject"] for c in self.cli("log", "feat")["commits"]])
        self.cli("finish", "feat")
        self.assertTrue((self.a/"work").exists())

    def test_sync_conflict_isolation(self):
        w = self.new("feat")
        original = self.change(w, "base", b"topic")
        (self.a/"base").write_text("target")
        self.git("commit", "-qam", "advance")
        before = self.snapshot()
        self.cli("sync", "feat", error="merge_conflict")
        self.cli("rm", "feat", "--force", error="sync_busy")
        self.cli("apply", "feat", error="sync_busy")
        self.cli("sync", "feat", "--abort")
        self.assertEqual(self.git("rev-parse", "HEAD", cwd=w), original)
        error = self.cli("sync", "feat", error="merge_conflict")
        work = Path(error["integration_path"])
        (work/"base").write_text("resolved")
        self.git("add", "base", cwd=work)
        self.cli("sync", "feat", "--abort", error="sync_busy")
        self.assertEqual(self.cli("sync", "--continue", cwd=w)["state"], "synced")
        self.assertEqual((w/"base").read_text(), "resolved")
        self.assertEqual(before, self.snapshot())
        self.cli("apply", "feat", error="source_review_required")

    def test_gc_preserves_active_and_kept_sync(self):
        w = self.new("kept")
        self.change(w, "base", b"work")
        (self.a/"base").write_text("upstream")
        self.git("commit", "-qam", "advance")
        result = self.cli("sync", cwd=w, error="merge_conflict")
        path = Path(result["integration_path"])
        self.assertEqual(self.cli("doctor")["jobs"][0]["state"], "conflict")
        self.assertFalse(self.cli("gc")["jobs"])
        self.cli("sync", "--abort", "--keep-integration", cwd=w)
        job = self.cli("doctor")["jobs"][0]
        self.assertTrue(job["integration_kept"])
        self.assertEqual(job["state"], "aborted")
        self.assertFalse(self.cli("gc")["jobs"])
        self.assertTrue(path.exists())

    def test_gc_sync_residue(self):
        w = self.new("locked")
        hook = self.a/".git/hooks/post-checkout"
        hook.write_text("""#!/bin/sh
case "$PWD" in
    */integrations/sync-*/gen-1/worktree) git worktree lock "$PWD" ;;
esac
""")
        hook.chmod(0o755)
        for legacy in (True, False):
            (self.a/"base").write_text(str(legacy))
            self.git("commit", "-qam", "advance")
            result = self.cli("sync", cwd=w)
            self.assertEqual(result["state"], "synced")
            self.assertIn("warning", result)
            path = Path(result["integration_path"])
            state = path.parents[1]/"state.json"
            record = json.loads(state.read_text())
            self.assertEqual(record["State"], "synced")
            if legacy:
                record.update(State="publishing", After="")
                state.write_text(json.dumps(record))
            else:
                self.change(w, "more")
            self.assertIn(str(path), self.cmd(CLI, "doctor").stdout)
            self.assertEqual(self.cli("doctor")["jobs"][0]["state"], "synced")
            self.assertIn("error", self.cli("gc")["jobs"][0])
            self.git("worktree", "unlock", str(path))
            self.assertEqual(self.cli("gc", "--dry-run")["jobs"][0]["integration_path"], str(path))
            (path/"manual").write_text("keep")
            self.assertIn("error", self.cli("gc")["jobs"][0])
            self.assertEqual((path/"manual").read_text(), "keep")
            (path/"manual").unlink()
            self.assertNotIn("error", self.cli("gc")["jobs"][0])
            self.assertFalse(path.exists())
            self.assertFalse(self.cli("doctor")["jobs"])
            self.git("rev-parse", "--verify", result["recovery_ref"])

    def test_sync_retry_after_commit_hook(self):
        w = self.new("retry")
        self.change(w, "topic")
        (self.a/"base").write_text("advanced")
        self.git("commit", "-qam", "advance")
        hook = self.a/".git/hooks/pre-commit"
        hook.write_text("#!/bin/sh\nexit 1\n")
        hook.chmod(0o755)
        first = self.cli("sync", "retry", error="hook_rejected")
        self.assertEqual(first["sync_state"], "prepared")
        self.cli("sync", "retry", "--abort")
        self.assertFalse(Path(first["integration_path"]).exists())
        second = self.cli("sync", "retry", error="hook_rejected")
        hook.unlink()
        extra = Path(second["integration_path"])/"manual"
        extra.write_text("preserve")
        self.cli("sync", "retry", "--continue", error="integration_busy")
        self.cli("sync", "retry", "--abort", error="sync_busy")
        self.assertEqual(extra.read_text(), "preserve")
        extra.unlink()
        self.assertEqual(self.cli("sync", "retry", "--continue")["state"], "synced")
        self.assertEqual(self.git("rev-parse", "HEAD^", cwd=w), self.git("rev-parse", "HEAD"))
        self.assertEqual((w/"topic").read_text(), "change\n")

    def test_sync_rejected_ref_update(self):
        w = self.new("retry")
        original = self.change(w, "work")
        (self.a/"base").write_text("advanced")
        self.git("commit", "-qam", "advance")
        before = self.snapshot()
        hook = self.a/".git/hooks/reference-transaction"
        hook.write_text("""#!/bin/sh
if [ "$1" = prepared ]; then
    while read old new ref; do
        case "$ref" in refs/heads/gws/*) exit 1;; esac
    done
fi
exit 0
""")
        hook.chmod(0o755)
        msg = self.human_error("sync", "retry")
        self.assertIn("gws sync " + w.name + " --continue", msg)
        self.assertEqual(self.git("rev-parse", "HEAD", cwd=w), original)
        self.assertEqual((w/"base").read_text(), "advanced")
        self.cli("sync", "retry", "--abort", error="sync_busy")
        hook.unlink()
        (w/"local-only").write_text("preserve")
        self.cli("sync", "retry", "--continue")
        self.assertEqual((w/"local-only").read_text(), "preserve")
        (w/"local-only").unlink()
        self.assertEqual(self.git("status", "--porcelain", cwd=w), "")
        self.assertEqual(self.git("rev-parse", "HEAD^", cwd=w), self.git("rev-parse", "HEAD"))
        self.assertEqual(before, self.snapshot())

    def test_sync_ignore_change(self):
        w = self.new("clean")
        (w/"local.cfg").write_text("secret")
        (self.a/".gitignore").write_text("*.tmp\n")
        self.git("commit", "-qam", "change ignores")
        error = self.cli("sync", cwd=w, error="workspace_dirty")
        self.assertEqual(error["sync_state"], "ready")
        self.assertEqual(error["path"], "local.cfg")
        self.assertEqual(self.git("rev-parse", "HEAD", cwd=w), self.base)
        self.assertEqual(self.git("status", "--porcelain", cwd=w), "")
        self.assertEqual((w/"local.cfg").read_text(), "secret")
        self.cli("sync", "--abort", cwd=w)
        self.cli("sync", cwd=w, error="workspace_dirty")
        (w/"local.cfg").rename(self.root/"saved.cfg")
        (w/":still ignored.tmp").write_text("keep")
        # This file is untracked under the old rules.
        self.cli("sync", "--continue", cwd=w, error="workspace_dirty")
        (w/":still ignored.tmp").unlink()
        self.assertEqual(self.cli("sync", "--continue", cwd=w)["state"], "synced")
        self.assertEqual((self.root/"saved.cfg").read_text(), "secret")
        (self.a/".gitignore").write_text("*.tmp\n*.bak\n")
        self.git("commit", "-qam", "extend ignores")
        (w/":still ignored.tmp").write_text("keep")
        self.assertEqual(self.cli("sync", cwd=w)["state"], "synced")
        self.assertEqual((w/":still ignored.tmp").read_text(), "keep")

    def test_sync_preserves_current_directory(self):
        (self.a/"sub").mkdir()
        self.git("mv", "base", "sub/file")
        self.git("commit", "-qm", "move into directory")
        w = self.new("nested")
        self.git("mv", "sub/file", "base")
        self.git("commit", "-qm", "move out of directory")
        error = self.cli("sync", cwd=w/"sub", error="sync_busy")
        self.assertEqual(error["reason"], "sync_cwd")
        self.assertEqual(error["sync_state"], "ready")
        self.assertIn("workspace root", error["hint"])
        self.assertEqual((w/"sub/file").read_text(), "original\n")
        self.assertEqual(self.git("status", "--porcelain", cwd=w), "")
        self.assertEqual(self.cli("sync", "--continue", cwd=w)["state"], "synced")
        self.assertFalse((w/"sub").exists())
        self.assertFalse(list((self.a/".git/gws/integrations").glob("sync-*/gen-1/worktree")))

    def test_sync_ignored_collision(self):
        w = self.new("clean")
        (self.a/"local.cfg").write_text("target")
        self.git("add", "-f", "local.cfg")
        self.git("commit", "-qm", "track")
        (w/"local.cfg").write_text("secret")
        self.cli("sync", "clean", error="target_path_collision")
        self.assertEqual((w/"local.cfg").read_text(), "secret")
        self.cli("sync", "clean", "--abort")
        self.assertEqual(self.git("rev-parse", "HEAD", cwd=w), self.base)

    def test_exact_branch_identity(self):
        self.change(self.new("task"), "base", b"changed\n")
        before = self.dirty()
        for target in ("A", "refs/heads/a"):
            self.cli("apply", "task", "--into", target, error="target_ref_invalid")
            self.assertEqual(self.snapshot(), before)
        self.cli("apply", "task", "--into", "a", error="target_dirty")
        self.assertEqual(self.snapshot(), before)
        self.git("pack-refs", "--all")
        self.cli("apply", "task", "--into", "b")
        self.assertEqual(self.snapshot(), before)

    def test_commit_missing_message_is_read_only(self):
        w = self.new("cli")
        (w/"file").write_text("example")
        self.git("add", "file", cwd=w)
        self.cli("commit", "-m", cwd=w, error="invalid_argument")
        self.assertEqual(self.git("rev-parse", "HEAD", cwd=w), self.base)
        self.assertEqual(self.git("diff", "--cached", "--name-only", cwd=w), "file")
        self.cli("commit", "-m=--json", cwd=w)
        self.assertEqual(self.git("log", "-1", "--format=%s", cwd=w), "--json")

    def test_pending_cannot_bypass_uncertain_delivery(self):
        for name in ("one", "two"):
            self.change(self.new(name), name)
        (self.a/"base").write_text("dirty")
        jobs = [self.cli("apply", name, error="target_dirty")["job_id"]
                for name in ("one", "two")]
        (self.a/"base").write_text("original\n")
        before = self.snapshot()
        path = self.a/".git/gws/integrations"/jobs[1]/"state.json"
        record = json.loads(path.read_text())
        record["State"] = "recovery_required"
        path.write_text(json.dumps(record))
        for args in [("apply", "one"), ("apply", "--continue", jobs[0]), ("finish", "one")]:
            self.cli(*args, error="recovery_required")
            self.assertEqual(self.snapshot(), before)

    def test_rejected_publication_can_retry_or_abort(self):
        self.change(self.new("task"), "task")
        before = self.snapshot()
        self.git("config", "merge.verifySignatures", "true")
        self.cli("apply", "task", "--dry-run", error="git_policy_conflict")
        failure = self.cli("apply", "task", error="git_policy_conflict")
        self.assertEqual(failure["state"], "pending")
        self.assertFalse(failure["target_updated"])
        self.assertEqual(self.snapshot(), before)
        self.cli("apply", "--abort", failure["job_id"])
        self.git("config", "merge.verifySignatures", "false")
        lock = self.a/".git/refs/heads/b.lock"
        lock.touch()
        rejected = self.cli("apply", "task", "--into", "b", error="git_failed")
        self.assertEqual(rejected["state"], "pending")
        self.assertTrue(rejected["retryable"])
        self.assertEqual(self.git("rev-parse", "b"), self.base)
        lock.unlink()
        self.assertEqual(self.cli("apply", "--continue", rejected["job_id"])["state"], "applied")
        self.assertEqual(self.snapshot(), before)

    def test_manual_integration_can_be_preserved(self):
        for name in ("one", "two"):
            self.change(self.new(name), "base", name.encode()+b"\n")
        (self.a/"base").write_text("working")
        conflict = self.cli("apply", "one", "two", "--stage", error="merge_conflict")
        path = Path(conflict["integration_path"])
        job = conflict["job_id"]
        (path/"base").write_text("both\n")
        self.git("add", "base", cwd=path)
        self.cli("apply", "--continue", job, error="target_dirty")
        self.git("commit", "-qam", "other work")
        before = self.snapshot()
        self.cli("apply", "--continue", job, error="target_changed")
        self.cli("apply", "--abort", job, error="workspace_unverified")
        saved = self.cli("apply", "--abort", job, "--keep-integration")
        self.assertEqual(saved["state"], "aborted")
        self.assertEqual(Path(saved["integration_path"]), path)
        self.cli("gc")
        self.assertEqual((path/"base").read_text(), "both\n")
        self.assertIn(job, self.git("for-each-ref", "refs/gws"))
        self.assertEqual(self.snapshot(), before)
        self.cli("apply", "one", "--stage", "--dry-run", error="merge_conflict")

    def test_locked_worktree_remains_usable(self):
        w = self.new("locked")
        self.git("worktree", "lock", w)
        for extra in ([], ["--force"]):
            self.cli("rm", "locked", *extra, error="workspace_busy")
            self.assertEqual(self.cli("show", "locked")["state"], "ready")
        self.git("worktree", "unlock", w)
        self.cli("rm", "locked")
        self.assertFalse(w.exists())

    def test_doctor_reads_damaged_records_without_repairing(self):
        self.new("healthy")
        root = self.a/".git/gws"
        broken = root/"integrations/job-broken"
        broken.mkdir()
        bad = root/"workspaces/bad.json"
        bad.write_text('{"state_version":99}')
        d = self.cli("doctor")
        self.assertEqual(len(d["record_issues"]), 2)
        self.assertEqual(d["workspaces"][0]["name"], "healthy")
        self.assertIn("job-broken", self.cmd(CLI, "doctor").stdout)
        self.cli("new", "other", error="state_version_unsupported")
        self.assertEqual(bad.read_text(), '{"state_version":99}')
        self.assertEqual(list(broken.iterdir()), [])

    def test_gc_rejected_hook(self):
        self.change(self.new("one"), "one")
        self.git("commit", "--allow-empty", "-qm", "advance")
        hook = self.a/".git/hooks/pre-commit"
        hook.parent.mkdir(exist_ok=True)
        hook.write_text("#!/bin/sh\nexit 1\n")
        hook.chmod(0o755)
        failed = self.cli("apply", "one", error="hook_rejected")
        path = Path(failed["integration_path"])
        self.assertTrue(path.is_dir())
        self.assertIn(failed["job_id"], self.cmd(CLI, "gc", "--dry-run").stdout)
        (path/"local.cfg").write_text("private")
        self.cli("gc")
        self.assertEqual((path/"local.cfg").read_text(), "private")
        (path/"local.cfg").unlink()
        self.cli("gc")
        self.assertFalse(path.exists())
        self.assertEqual(self.git("for-each-ref", "refs/gws"), "")
        self.assertEqual(self.git("rev-list", "--count", "HEAD"), "2")

    def test_interrupted_workspace_lifecycle(self):
        self.assertFalse((self.a/".git/gws").exists())
        self.cli("doctor")
        self.assertFalse((self.a/".git/gws").exists())
        hook = self.a/".git/hooks/post-checkout"
        hook.parent.mkdir(exist_ok=True)
        hook.write_text("#!/bin/sh\nexit 1\n")
        hook.chmod(0o755)
        err = self.cli("new", "interrupted", error="command_failed")
        self.assertEqual(err["reason"], "checkout_created")
        hook.unlink()
        w = self.cli("show", "interrupted")
        self.assertEqual(w["state"], "ready")
        file = self.a/".git/gws/workspaces"/(w["id"]+".json")
        record = json.loads(file.read_text())
        record["state"] = "removing"
        record["removal_head"] = self.base
        file.write_text(json.dumps(record))
        self.git("worktree", "remove", w["worktree_path"])
        self.cli("rm", w["id"])
        self.assertFalse(file.exists())
        self.assertEqual(self.git("branch", "--list", w["branch"]), "")
        record["state"] = "creating"
        record["git_dir"] = ""
        file.write_text(json.dumps(record))
        self.cli("rm", w["id"])
        self.assertFalse(file.exists())

    def test_post_merge_switch_freezes_both_branches(self):
        self.change(self.new("task"), "task")
        self.change(self.new("other"), "other")
        hook = self.a/".git/hooks/post-merge"
        hook.parent.mkdir(exist_ok=True)
        hook.write_text("#!/bin/sh\ngit symbolic-ref HEAD refs/heads/b\n")
        hook.chmod(0o755)
        result = self.cli("apply", "task", error="recovery_required")
        self.assertIsNone(result["target_updated"])
        self.assertEqual(result["expected_ref"], "refs/heads/a")
        self.assertEqual(result["observed_head_ref"], "refs/heads/b")
        before = self.snapshot()
        self.cli("apply", "other", "--into", "b", error="recovery_required")
        # Simulate losing the post-write observation before it reaches disk.
        state = self.a/".git/gws/integrations"/result["job_id"]/"state.json"
        record = json.loads(state.read_text())
        record.update(ObservedRef="", State="publishing")
        state.write_text(json.dumps(record))
        self.cli("apply", "other", "--into", "b", error="recovery_required")
        self.cli("apply", "--continue", result["job_id"], error="recovery_required")
        self.assertEqual(json.loads(state.read_text())["ObservedRef"], "refs/heads/b")
        self.cli("apply", "--abort", result["job_id"], "--keep-integration", error="recovery_required")
        self.cli("rm", "task", "--force", error="workspace_busy")
        self.assertEqual(self.cli("doctor")["jobs"][0]["publication"], "unknown")
        self.assertEqual(self.snapshot(), before)

    def test_post_merge_failure_and_reused_branch_name(self):
        self.change(self.new("first"), "first")
        hook = self.a/".git/hooks/post-merge"
        hook.parent.mkdir(exist_ok=True)
        hook.write_text("#!/bin/sh\nexit 1\n")
        hook.chmod(0o755)
        self.assertEqual(self.cli("apply", "first")["state"], "applied")
        self.git("revert", "--no-edit", "HEAD")
        self.assertEqual(self.cli("apply", "first")["state"], "already_applied")
        self.assertFalse((self.a/"first").exists())
        self.git("branch", "-m", "a", "archived")
        self.git("switch", "-qc", "a", "b")
        self.cli("apply", "first", error="target_changed")
        self.change(self.new("second"), "second")
        self.assertEqual(self.cli("apply", "second")["state"], "applied")
        self.assertFalse((self.a/"first").exists())

    def test_concurrent_same_name(self):
        with ThreadPoolExecutor(max_workers=2) as pool:
            work = list(pool.map(self.new, ["same", "same"]))
            self.assertNotEqual(work[0], work[1])
            self.cli("path", "same", error="workspace_ambiguous")
            list(pool.map(self.change, work, ["left", "right"]))
        self.cli("apply", work[0].name, work[1].name, "--stage")
        self.assertEqual(self.git("diff", "--cached", "--name-only"), "left\nright")

    def test_stage_special_paths_and_whitespace(self):
        w = self.new("files")
        exe = w/"run file"
        exe.write_bytes(b"keep  \n")
        exe.chmod(0o755)
        (w/"link").symlink_to("run file")
        self.change(w, "line\nbreak", b"hello\x00\n")
        self.git("config", "apply.whitespace", "fix")
        before = self.objects()
        self.cli("apply", "files", "--stage")
        self.assertEqual((self.a/"run file").read_bytes(), b"keep  \n")
        self.assertTrue((self.a/"run file").stat().st_mode & 0o100)
        self.assertEqual(os.readlink(self.a/"link"), "run file")
        self.assertEqual((self.a/"line\nbreak").read_bytes(), b"hello\x00\n")
        self.assertEqual(self.objects(), before)

    def test_first_step_conflict_then_stage(self):
        w = self.new("change")
        self.change(w, "base", b"topic\n")
        self.change(w, "another")
        (self.a/"base").write_text("target\n")
        self.git("commit", "-qam", "target")
        before, objects = self.snapshot(), self.objects()
        d = self.cli("apply", "change", "--stage", error="merge_conflict")
        path = Path(d["integration_path"])
        self.assertEqual(self.snapshot(), before)
        (path/"base").write_text("resolved\n")
        self.git("add", "base", cwd=path)
        self.cli("apply", "--continue", d["job_id"])
        self.assertEqual(self.git("rev-parse", "HEAD"), before[1])
        self.assertEqual(self.git("rev-parse", "HEAD", cwd=path), before[1])
        self.assertEqual((self.a/"base").read_text(), "resolved\n")
        self.assertTrue((self.a/"another").exists())
        self.assertEqual(self.objects(), objects)
        self.git("commit", "-qm", "combined")
        self.assertEqual(self.cli("apply", "--continue", d["job_id"])["state"], "applied")

    def test_no_changes_and_cancelled_batch(self):
        one = self.new("one")
        self.assertEqual(self.cli("apply", "one")["state"], "no_changes")
        self.change(one, "new")
        two = self.new("two", cwd=one)
        self.git("rm", "new", cwd=two)
        self.cli("commit", "-m", "remove", cwd=two)
        args = ["apply", "one", "two", "--into", "a"]
        before, objects = self.snapshot(), self.objects()
        self.assertEqual(self.cli(*args, "--stage")["state"], "no_net_changes")
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(self.objects(), objects)
        self.cli("rm", "one", error="workspace_unpublished")
        self.cli(*args)
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "2")
        self.assertFalse((self.a/"new").exists())

    def test_unknown_history_and_shared_commits(self):
        b = self.root/"b"
        self.git("worktree", "add", b, "b")
        (b/"other").write_text("only on b")
        self.git("add", ".", cwd=b)
        self.git("commit", "-qm", "other", cwd=b)
        one = self.new("one")
        self.git("merge", "--ff-only", "b", cwd=one)
        tip = self.change(one, "one")
        two = self.new("two")
        self.git("merge", "--ff-only", tip, cwd=two)
        self.change(two, "two")
        args = ["apply", "one", "two"]
        plan = self.cli(*args, "--dry-run")
        self.assertEqual(plan["state"], "review_required")
        self.assertEqual(len(plan["commits"]), 3)
        accept = ["--accept-plan", plan["plan_digest"]]
        self.cli(*args, *accept, "--stage", error="plan_changed")
        self.cli(*args, *accept)
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "3")

    def test_busy_source_and_dangling_target(self):
        w = self.new("source")
        self.change(w, "feature")
        self.git("symbolic-ref", "refs/heads/dangling", "refs/heads/missing")
        self.cli("apply", "source", "--into", "dangling", error="target_ref_invalid")
        self.git("commit", "--allow-empty", "-qm", "other")
        self.git("merge", "--no-commit", "--no-ff", "a", cwd=w)
        self.assertEqual(self.git("status", "--porcelain", cwd=w), "")
        self.cli("apply", "source", error="workspace_busy")
        self.cli("rm", "source", "--force", error="workspace_busy")
        self.assertTrue(w.exists())

    def test_switch_before_publication_needs_new_plan(self):
        self.change(self.new("task"), "task")
        (self.a/"base").write_text("dirty")
        job = self.cli("apply", "task", error="target_dirty")["job_id"]
        (self.a/"base").write_text("original\n")
        self.git("switch", "b")
        before = self.snapshot()
        self.cli("apply", "--continue", job, error="target_changed")
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(self.git("rev-parse", "a"), self.base)
        self.cli("apply", "--abort", job)

    def test_interrupted_before_write(self):
        self.change(self.new("task"), "task")
        (self.a/"base").write_text("dirty")
        job = self.cli("apply", "task", error="target_dirty")["job_id"]
        (self.a/"base").write_text("original\n")
        state = self.a/".git/gws/integrations"/job/"state.json"
        record = json.loads(state.read_text())
        record["State"] = "publishing"
        state.write_text(json.dumps(record))
        before = self.snapshot()
        self.assertEqual(self.cli("doctor")["jobs"][0]["publication"], "unchanged")
        d = self.cli("apply", "--continue", job, error="git_failed")
        self.assertEqual(d["state"], "pending")
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(self.cli("apply", "--continue", job)["state"], "applied")

    def test_cross_base_excludes_parent_and_respects_rebase(self):
        b = self.root/"branch b"
        self.git("worktree", "add", b, "b")
        (b/"base").write_text("only b")
        self.git("commit", "-qam", "advance b", cwd=b)
        w = self.new("task", "--base", "b")
        self.change(w, "one")
        self.change(w, "two")
        self.git("config", "merge.ff", "false")
        self.cli("apply", "task", "--into", "a")
        self.assertEqual((self.a/"base").read_text(), "original\n")
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "2")
        (self.a/"base").write_text("only a")
        self.git("commit", "-qam", "advance a")
        self.assertNotEqual(self.cmd("git", "rebase", "a", cwd=b).returncode, 0)
        self.assertEqual(self.git("branch", "--show-current", cwd=b), "")
        self.cli("apply", "task", error="target_busy")
        self.git("rebase", "--abort", cwd=b)
        self.git("config", "merge.ff", "only")
        self.cli("apply", "task", "--ff-only")
        self.assertTrue((b/"two").exists())

    def test_reviewed_preview_does_not_authorize_write(self):
        w = self.new("external")
        (w/"base").write_text("topic")
        self.git("commit", "-qam", "manual", cwd=w)
        (self.a/"base").write_text("main")
        self.git("commit", "-qam", "advance")
        before = self.snapshot()
        args = ["apply", "external", "--stage"]
        plan = self.cli(*args, "--dry-run")
        accept = ["--accept-plan", plan["plan_digest"]]
        self.cli(*args, *accept, "--dry-run", error="merge_conflict")
        self.cli(*args, error="source_review_required")
        self.assertEqual(before, self.snapshot())
        self.change(w, "another")
        self.cli(*args, *accept, error="plan_changed")
        self.assertEqual(before, self.snapshot())

    def test_interactive_review(self):
        w = self.new("external")
        (w/"base").write_text("topic")
        self.git("commit", "-qam", "manual", cwd=w)
        for answer, code in [(b"n\n", 1), (b"y\n", 0)]:
            master, slave = pty.openpty()
            try:
                os.write(master, answer)
                result = subprocess.run([CLI, "apply", "external"], cwd=self.a,
                                        env=self.env, stdin=slave, stdout=slave,
                                        stderr=subprocess.PIPE, timeout=60)
                self.assertEqual(result.returncode, code, result.stderr)
            finally:
                os.close(slave)
                os.close(master)
            self.assertEqual((self.a/"base").read_text(), "topic" if not code else "original\n")

    def test_empty_and_duplicate_changes(self):
        first = self.new("first")
        self.git("commit", "--allow-empty", "-qm", "intentional", cwd=first)
        plan = self.cli("apply", "first", "--dry-run")
        self.cli("apply", "first", "--accept-plan", plan["plan_digest"])
        self.assertEqual(self.git("log", "-1", "--format=%s"), "intentional")
        self.change(self.new("left"), "same")
        right = self.new("right")
        (right/"same").write_bytes(b"change\n")
        self.cli("commit", "-a", "-m", "different message", cwd=right)
        before = self.snapshot()
        self.cli("apply", "left", "right", error="empty_commit")
        self.assertEqual(before, self.snapshot())

    def test_readme_quickstart(self):
        def example(filename):
            markdown = (ROOT / filename).read_text(encoding="utf-8")
            blocks = re.findall(r"^```sh\n(.*?)^```$", markdown, re.M | re.S)
            demos = [block for block in blocks if "demo=$(mktemp -d " in block]
            self.assertEqual(len(demos), 1, filename)
            return demos[0]

        script = example("README.md")
        self.assertEqual(script, example("README.en.md"))
        self.env.update(PATH=str(CLI.parent) + os.pathsep + self.env["PATH"],
                        TMPDIR=str(self.root), GIT_AUTHOR_NAME="Demo", GIT_COMMITTER_NAME="Demo",
                        GIT_AUTHOR_EMAIL="demo@example.invalid", GIT_COMMITTER_EMAIL="demo@example.invalid")
        result = self.cmd("sh", "-c", script, cwd=self.root)
        self.assertEqual(result.returncode, 0, (result.stdout, result.stderr))
        demo = Path(result.stdout.splitlines()[0]).resolve()
        self.assertEqual(demo.parent, self.root)
        self.assertEqual(self.git("rev-list", "--count", "main", cwd=demo), "1")
        self.assertEqual(self.git("diff", "--cached", "--name-only", cwd=demo), "api.txt\ndocs.txt")

    def test_every_command_explains_errors(self):
        commands = "new use path ls show status diff log commit apply finish rm doctor gc capabilities"
        for command in commands.split():
            with self.subTest(command=command):
                msg = self.human_error(command, "--unknown-option")
                self.assertIn("gws help " + command, msg)
                details = self.cli(command, "--unknown-option", error="invalid_argument")
                self.assertIn("gws help " + command, details["hint"])
                if command != "capabilities":
                    extra = {"commit": ["-m", "test"], "rm": ["test"]}.get(command, [])
                    msg = self.human_error(command, *extra, cwd=self.root)
                    self.assertIn("Git repository", msg)
                    self.assertIn("git init", msg)
        self.assertIn("gws --help", self.human_error("nonexistent"))
        self.assertIn("REF", self.human_error("new", "--base", "--no-enter"))
        self.assertIn("review", self.human_error("new", "--type", "unknown"))
        self.assertIn("--ff-only", self.human_error("apply", "--stage", "--ff-only"))
        self.assertIn("gws doctor", self.human_error("apply", "--continue", "job-0"))
        self.assertIn("positive", self.human_error("log", "-n", "bad"))
        self.assertIn("gws new", self.cmd(CLI, "ls").stdout)
        for command in ("show", "use", "path", "diff", "log", "status", "rm", "finish", "apply"):
            self.assertIn("gws ls", self.human_error(command, "missing"))

    def test_new_explains_missing_base(self):
        empty = self.root / "empty"
        empty.mkdir()
        self.git("init", "-q", "-b", "trunk", cwd=empty)
        msg = self.human_error("new", cwd=empty)
        self.assertIn('"trunk" has no commits', msg)
        self.assertIn("git commit --allow-empty", msg)
        (empty/"local").write_text("private")
        msg = self.human_error("new", "demo", cwd=empty)
        self.assertIn("git add -- FILE", msg)
        self.assertIn("git commit -m", msg)
        self.assertEqual(self.git("status", "--porcelain", cwd=empty), "?? local")
        details = self.cli("new", cwd=empty, error="git_ref_not_found")
        self.assertEqual(details["reason"], "unborn_branch")
        self.assertEqual(details["branch"], "trunk")
        msg = self.human_error("new", "--base", "missing")
        self.assertIn("missing", msg)
        self.assertIn("git branch --all", msg)
        self.assertNotIn("git commit", msg)
        self.git("switch", "--detach")
        self.assertIn("--base HEAD", self.human_error("new"))
        self.git("switch", "--orphan", "orphan")
        msg = self.human_error("new")
        self.assertIn("--base REF", msg)
        self.assertNotIn("git commit", msg)

    def test_workspace_error_guidance(self):
        w = self.new("one")
        self.assertIn("gws use", self.human_error("commit", "-m", "test"))
        self.assertIn("git add", self.human_error("commit", "-m", "empty", cwd=w))
        self.change(w, "change")
        self.assertIn("gws log", self.human_error("rm", "one"))
        self.dirty()
        msg = self.human_error("apply", "one")
        self.assertIn("local changes", msg)
        self.assertIn(str(self.a), msg)
        self.assertIn("gws apply --continue job-", msg)
        self.assertIn("gws doctor", self.human_error("rm", "one"))
        self.assertIn("gws apply --continue", self.cmd(CLI, "status", "one").stdout)
        self.assertIn("gws apply --continue", self.cmd(CLI, "doctor").stdout)
        second = self.new("one")
        msg = self.human_error("path", "one")
        self.assertIn(w.name, msg)
        self.assertIn(second.name, msg)

    def new(self, name, *args, cwd=None):
        w = self.cli("new", name, *args, "--no-enter", cwd=cwd)
        return Path(w["worktree_path"])

    def change(self, folder, name, content=b"change\n"):
        (folder / name).write_bytes(content)
        return self.cli("commit", "-a", "-m", name, cwd=folder)["head"]

    def test_skill_install_outside_repository(self):
        self.assertTrue(self.cli("capabilities", cwd=self.root)["skill_install"])
        # A distributed binary needs neither Git nor the source checkout.
        self.env["PATH"] = ""
        directory = self.root / "我的 skills"
        skill = directory / "git-workspace" / "SKILL.md"
        expected = (ROOT / "skills/git-workspace/SKILL.md").read_bytes()
        p = self.cmd(CLI, "skill", "install", directory.name, cwd=self.root)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn(str(skill), p.stdout)
        self.assertEqual(skill.read_bytes(), expected)
        original = skill.stat().st_ino
        args = ("skill", "install", "--dir", str(directory))
        self.assertEqual(self.cli(*args, cwd=self.root), {
            "state": "unchanged", "name": "git-workspace", "path": str(skill)})
        self.assertEqual(skill.stat().st_ino, original)
        other = skill.parent / "notes"
        other.write_text("keep")
        skill.write_text("custom")
        d = self.cli(*args, error="skill_exists", cwd=self.root)
        self.assertIn("--force", d["hint"])
        self.assertEqual(skill.read_text(), "custom")
        self.assertEqual(self.cli(*args, "--force", cwd=self.root)["state"], "updated")
        self.assertEqual(skill.read_bytes(), expected)
        self.assertEqual(other.read_text(), "keep")
        self.assertFalse((self.a / ".git/gws").exists())

    def test_skill_install_invalid_destinations(self):
        for args in [(), ("install",), ("install", ""), ("install", "a", "b"),
                     ("install", "a", "--dir", "b"), ("remove", "a")]:
            self.cli("skill", *args, error="invalid_argument", cwd=self.root)
        dest = self.root / "skills"
        dest.mkdir()
        linked = dest / "git-workspace"
        linked.symlink_to(self.a, target_is_directory=True)
        args = ("skill", "install", str(dest), "--force")
        self.cli(*args, error="skill_install_failed", cwd=self.root)
        self.assertFalse((self.a / "SKILL.md").exists())
        linked.unlink()
        linked.mkdir()
        (linked / "SKILL.md").symlink_to(self.a / "base")
        self.cli(*args, error="skill_install_failed", cwd=self.root)
        self.assertEqual((self.a / "base").read_text(), "original\n")

    def test_json_inspection_contract(self):
        version = self.cli("--version", cwd=self.root)["version"]
        self.assertEqual(self.cmd(CLI, "--version").stdout, f"gws {version}\n")
        self.assertEqual(self.cmd(CLI, "--json", "--version").stdout,
                         self.cmd(CLI, "--version", "--json").stdout)
        caps = self.cli("capabilities", cwd=self.root)
        for flag in ("structured_path", "structured_diff", "structured_log", "version_json"):
            self.assertIs(caps[flag], True)
        w = self.new("inspect")
        for command, key in (("diff", "files"), ("log", "commits")):
            self.assertEqual(self.cli(command, "inspect")[key], [])
        first = self.change(w, "one")
        second = self.change(w, "第二项")
        self.assertEqual(self.cli("path", "inspect")["worktree_path"], str(w))
        stats = self.cli("log", "inspect", "--stat")["commits"]
        self.assertEqual([c["stats"][0]["path"] for c in stats], ["第二项", "one"])
        log = self.cli("log", "inspect")
        self.assertEqual([c["id"] for c in log["commits"]], [second, first])
        self.assertEqual(log["commits"][0]["subject"], "第二项")
        self.assertEqual(log["commits"][0]["author_name"], "Workflow")
        self.assertEqual(self.cli("log", "-n", "1", cwd=w)["commits"],
                         log["commits"][:1])
        new = "目录 空格\t\n新"
        self.git("mv", "base", new, cwd=w)
        (w / "one").write_text("edit")
        (w / "local.cfg").write_text("ignored")
        (w / "new file").touch()
        staged = self.cli("diff", "--staged", cwd=w)
        self.assertEqual(staged["files"], [{"status": "R", "old_path": "base", "path": new}])
        working = self.cli("diff", "--uncommitted", cwd=w)
        self.assertEqual(working["files"], [{"status": "M", "path": "one"},
                                            {"status": "?", "path": "new file"}])
        diff = self.cli("diff", "inspect")
        self.assertEqual((diff["base"], diff["head"]), (self.base, second))
        self.assertCountEqual([f["path"] for f in diff["files"]],
                              ["one", "第二项", new, "new file"])

        self.assertIn("diff --git", self.cmd(CLI, "diff", cwd=w).stdout)
        self.assertIn("第二项", self.cmd(CLI, "log", cwd=w).stdout)
        (w / "binary").write_bytes(b"\x00data")
        self.git("add", "binary", cwd=w)
        stats = self.cli("diff", "--stat", "--staged", cwd=w)["stats"]
        by_path = {f["path"]: f for f in stats}
        self.assertIsNone(by_path["binary"]["added"])
        self.assertEqual(by_path[new]["old_path"], "base")
        self.assertEqual(by_path[new]["deleted"], 0)
        self.cli("diff", "--staged", "--uncommitted", cwd=w, error="invalid_argument")

    def test_json_empty_commit_and_rename(self):
        w = self.new("history")
        self.git("mv", "base", "renamed", cwd=w)
        self.git("commit", "-qm", "rename", cwd=w)
        self.git("commit", "--allow-empty", "--allow-empty-message", "-qm", "", cwd=w)
        commits = self.cli("log", "--stat", cwd=w)["commits"]
        self.assertEqual(len(commits), 2)
        self.assertEqual(commits[0]["subject"], "")
        self.assertEqual(commits[0]["stats"], [])
        self.assertEqual(commits[1]["stats"][0]["old_path"], "base")
        self.assertEqual(commits[1]["stats"][0]["path"], "renamed")
        self.assertEqual(self.cli("diff", "--uncommitted", "--stat", cwd=w)["stats"], [])

    def snapshot(self):
        return (self.git("symbolic-ref", "HEAD"), self.git("rev-parse", "HEAD"),
                self.git("ls-files", "--stage", "-z"),
                {p.name: p.read_bytes() for p in self.a.iterdir() if p.is_file()})

    def dirty(self):
        (self.a / "base").write_text("staged\n")
        self.git("add", "base")
        (self.a / "base").write_text("working\n")
        (self.a / "local.cfg").write_text("private")
        (self.a / "notes").write_text("notes")
        return self.snapshot()

    def objects(self):
        output = self.git("cat-file", "--batch-all-objects", "--batch-check=%(objectname) %(objecttype)")
        return {line for line in output.splitlines() if line.endswith(" commit")}

    def test_cross_branch_pending_finish(self):
        before = self.dirty()
        fix = self.new("fix", "--base", "b")
        feat = self.new("feature")
        for folder in (fix, feat):
            self.assertEqual((folder / "base").read_text(), "original\n")
            self.assertFalse((folder / "notes").exists())
        b1 = self.change(fix, "fix")
        self.change(feat, "feature")
        self.cli("apply", "fix")
        self.assertEqual(self.git("rev-parse", "b"), b1)
        job = self.cli("apply", "feature", error="target_dirty")
        self.assertEqual(job["state"], "pending")
        self.assertEqual(self.snapshot(), before)
        self.git("commit", "-qam", "my work")
        result = self.cli("finish", "feature")
        self.assertEqual(result["job_id"], job["job_id"])
        self.assertEqual(result["generation"], 2)
        self.assertTrue((self.a / "feature").exists())
        self.assertFalse((self.a / "fix").exists())
        self.cli("finish", "fix")
        self.assertFalse(fix.exists() or feat.exists())
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "2")

    def test_linear_batch_incremental(self):
        names = ["api", "docs", "tests"]
        folders = [self.new(k) for k in names]
        for folder, name in zip(folders, names):
            self.change(folder, name)
        self.cli("apply", *names, "--ff-only", error="non_fast_forward")
        self.git("config", "branch.a.mergeOptions", "--squash")
        self.cli("apply", *names)
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "3")
        self.assertEqual(self.git("rev-list", "--merges", self.base+"..a"), "")
        self.assertEqual(self.cli("apply", *names)["state"], "already_applied")
        self.change(folders[1], "update")
        self.cli("apply", "docs")
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "4")

    def test_frozen_stage_overlap_verify(self):
        before = self.dirty()
        names = ["api", "docs", "tests"]
        for name in names:
            folder = self.new(name, "--base", self.base)
            self.assertEqual(self.git("rev-parse", "HEAD", cwd=folder), self.base)
            self.change(folder, name, b"binary\x00data  \n")
            if name == "api":
                self.change(self.new("hotfix", "--base", "b"), "hotfix")
                self.cli("apply", "hotfix")
        args = ["apply", *names, "--stage", "--into", "b"]
        self.cli(*args, error="target_checkout_required")
        b = self.root / "review b"
        self.git("worktree", "add", b, "b")
        self.git("config", "apply.whitespace", "fix")
        commits = self.objects()
        self.assertTrue(self.cli(*args, "--dry-run")["can_apply"])
        self.assertEqual(self.git("status", "--porcelain", cwd=b), "")
        d = self.cli(*args)
        self.assertEqual(d["state"], "staged")
        self.assertEqual(self.objects(), commits)
        self.assertEqual(self.snapshot(), before)
        for name in names:
            self.assertEqual((b/name).read_bytes(), b"binary\x00data  \n")
        self.assertTrue((b/"hotfix").exists())
        job = d["job_id"]
        repeat = self.cli(*args)
        self.assertEqual(repeat["job_id"], job)
        self.assertFalse(repeat["index_updated"])
        self.assertEqual(self.cli("apply", "--verify", job)["verification"], "pending_commit")
        self.git("commit", "-qm", "combined", cwd=b)
        self.cli("apply", "api", "tests", "--into", "b", error="delivery_overlap")
        self.assertEqual(self.cli("apply", "--verify", job)["verification"], "exact")
        self.assertEqual(self.cli("apply", "--continue", job)["state"], "applied")
        self.assertEqual(self.cli(*args)["state"], "already_applied")
        self.assertEqual(len(self.objects()-commits), 1)
        self.assertEqual(self.snapshot(), before)

    def test_stage_conflict_continue(self):
        self.change(self.new("one"), "base", b"one\n")
        other = self.new("two")
        self.change(other, "base", b"two\n")
        self.change(other, "extra")
        before, objects = self.snapshot(), self.objects()
        args = ["apply", "one", "two", "--stage"]
        self.cli(*args, "--dry-run", error="merge_conflict")
        self.assertFalse(list((self.a/".git/gws/integrations").iterdir()))
        result = self.cli(*args, error="merge_conflict")
        self.assertEqual(self.snapshot(), before)
        c = Path(result["integration_path"])
        (c/"base").write_text("resolved\n")
        self.git("add", "base", cwd=c)
        self.cli("apply", "--abort", result["job_id"], error="workspace_unverified")
        d = self.cli("apply", "--continue", result["job_id"])
        self.assertEqual(d["state"], "staged")
        self.assertTrue((self.a/"extra").exists())
        self.assertEqual((self.a/"base").read_text(), "resolved\n")
        self.assertEqual(self.objects(), objects)
        staged = self.snapshot()
        self.cli("apply", "--abort", result["job_id"])
        self.assertEqual(self.snapshot(), staged)
        self.cli("apply", "one", error="source_review_required")

    def test_external_commit_review(self):
        w = self.new("manual")
        (w/"manual").write_text("contents")
        self.git("add", ".", cwd=w)
        self.git("commit", "-qm", "editor", cwd=w)
        self.cli("apply", "manual", error="source_review_required")
        plan = self.cli("apply", "manual", "--dry-run")
        self.assertEqual(plan["state"], "review_required")
        accept = ["--accept-plan", plan["plan_digest"]]
        self.assertTrue(self.cli("apply", "manual", *accept, "--dry-run")["can_apply"])
        self.dirty()
        job = self.cli("apply", "manual", *accept, error="target_dirty")["job_id"]
        self.git("commit", "-qam", "own work")
        proposal = self.cli("apply", "--continue", job, error="plan_changed")
        resume = ["apply", "--continue", job, "--accept-plan", proposal["plan_digest"]]
        self.cli(*resume, "--dry-run")
        self.git("commit", "-qm", "advance again", "--allow-empty")
        changed = self.cli(*resume, error="plan_changed")
        self.assertNotEqual(changed["plan_digest"], resume[-1])
        resume[-1] = changed["plan_digest"]
        self.assertEqual(self.cli(*resume)["state"], "applied")

    def test_protection(self):
        w = self.new("task")
        self.change(w, "visible")
        self.git("symbolic-ref", "refs/heads/alias", "refs/heads/a")
        self.cli("apply", "task", "--into", "alias", error="target_ref_invalid")
        self.git("update-index", "--assume-unchanged", "base", cwd=w)
        (w/"base").write_text("hidden")
        self.cli("apply", "task", error="workspace_dirty")
        self.cli("rm", "task", error="workspace_dirty")
        self.assertEqual((w/"base").read_text(), "hidden")
        self.git("update-index", "--no-assume-unchanged", "base", cwd=w)
        (w/"base").write_text("original\n")
        (w/"local.cfg").write_text("tracked")
        self.git("add", "-f", "local.cfg", cwd=w)
        self.cli("commit", "-m", "add config", cwd=w)
        (self.a/"local.cfg").write_text("private")
        before = self.snapshot()
        blocked = self.cli("apply", "task", error="target_path_collision")
        self.assertEqual(self.snapshot(), before)
        self.cli("apply", "--abort", blocked["job_id"])

    def test_rebase_reserves_b(self):
        topic = self.root/"topic"
        self.git("worktree", "add", "-b", "topic", topic)
        (topic/"base").write_text("topic")
        self.git("commit", "-qam", "change", cwd=topic)
        self.git("branch", "-f", "b", "topic")
        self.git("commit", "--allow-empty", "-qm", "another", cwd=topic)
        self.change(self.new("fix", "--base", "b"), "hotfix")
        (self.a/"base").write_text("a")
        self.git("commit", "-qam", "conflicting")
        old = self.git("rev-parse", "b")
        self.assertNotEqual(self.cmd("git", "rebase", "--update-refs", "a", cwd=topic).returncode, 0)
        details = self.cli("apply", "fix", error="target_busy")
        self.assertIn("refs/heads/b", details["reserved_refs"])
        self.assertEqual(self.git("rev-parse", "b"), old)

    def test_dirty_batch_replan_and_confirm(self):
        before = self.dirty()
        names = ["api", "docs", "tests"]
        for name in names:
            self.change(self.new(name), name)
        commits = self.objects()
        job = self.cli("apply", *names, "--stage", error="target_dirty")["job_id"]
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(commits, self.objects())
        self.git("commit", "-qam", "user work")
        commits = self.objects()
        a1 = self.git("rev-parse", "HEAD")
        d = self.cli("apply", "--continue", job)
        self.assertEqual(d["state"], "staged")
        self.assertEqual(self.git("rev-parse", "HEAD"), a1)
        self.assertEqual(self.objects(), commits)
        self.assertEqual(set(self.git("diff", "--cached", "--name-only").splitlines()), set(names))
        self.git("commit", "-qm", "all tasks")
        self.assertEqual(self.cli("apply", "--continue", job)["state"], "applied")
        self.assertEqual(len(self.objects()-commits), 1)
        self.assertEqual(self.git("for-each-ref", "refs/gws/integrations"), "")

    def test_nested_workspace_and_target(self):
        parent = self.new("parent")
        tip = self.change(parent, "parent")
        (parent/"base").write_text("private")
        sub = self.new("child", cwd=parent)
        self.assertEqual(self.git("rev-parse", "HEAD", cwd=sub), tip)
        self.assertEqual((sub/"base").read_text(), "original\n")
        self.change(sub, "child")
        self.cli("apply", "child", error="target_required")
        branch = self.git("branch", "--show-current", cwd=parent)
        self.cli("apply", "child", "--into", branch, error="target_ref_invalid")
        self.cli("apply", "child", "--into", "a")
        self.assertTrue((self.a/"child").exists())
        self.assertFalse((self.a/"parent").exists())
        self.assertEqual((parent/"base").read_text(), "private")

    def test_linear_conflict_abort_and_continue(self):
        self.change(self.new("first"), "base", b"first\n")
        self.change(self.new("second"), "base", b"second\n")
        args = ["apply", "first", "second"]
        before = self.snapshot()
        reported = self.cli(*args, error="merge_conflict")
        self.assertEqual(self.snapshot(), before)
        self.cli("apply", "--abort", reported["job_id"])
        self.assertFalse(Path(reported["integration_path"]).exists())
        job = self.cli(*args, error="merge_conflict")
        path = Path(job["integration_path"])
        (path/"base").write_text("both\n")
        self.git("add", "base", cwd=path)
        result = self.cli("apply", "--continue", job["job_id"], cwd=path)
        self.assertIn("gws gc", result["warning"])
        self.assertTrue(path.is_dir())
        self.assertEqual((self.a/"base").read_text(), "both\n")
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "2")
        self.assertEqual(self.git("for-each-ref", "refs/gws/integrations"), "")
        self.cli("gc")
        self.assertFalse(path.exists())

    def test_split_stage_does_not_authorize_cleanup(self):
        for name in ("one", "two"):
            self.change(self.new(name), name)
        d = self.cli("apply", "one", "two", "--stage")
        # A same-second commit with the original message could recreate the
        # first source commit, making it an ancestor eligible for cleanup.
        for name in ("one", "two"):
            self.git("commit", "-qm", f"split {name}", "--", name)
        complete = self.snapshot()
        job = d["job_id"]
        self.assertEqual(self.cli("apply", "--verify", job)["verification"], "diverged")
        self.cli("apply", "--continue", job, error="stage_unconfirmed")
        self.cli("rm", "two", "--force", error="workspace_busy")
        self.cli("apply", "--abort", job)
        self.cli("rm", "one", error="workspace_unpublished")
        self.assertEqual(self.snapshot(), complete)

    def test_publication_recovery(self):
        self.change(self.new("repair"), "repair")
        result = self.cli("apply", "repair", "--ff-only")
        job = result["job_id"]
        # Simulate a crash after the fast-forward but before the success record.
        state = self.a/".git/gws/integrations"/job/"state.json"
        record = json.loads(state.read_text())
        record["State"] = "publishing"
        record["After"] = ""
        state.write_text(json.dumps(record))
        (self.a/".git/gws/deliveries"/(job+"-1.json")).unlink()
        before = self.snapshot()
        self.cli("apply", "repair", error="recovery_required")
        recovered = self.cli("apply", "--continue", job)
        self.assertEqual(recovered["state"], "applied")
        self.assertFalse(recovered["target_updated"])
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(self.cli("apply", "repair")["state"], "already_applied")

    def test_hidden_changes_and_history_override(self):
        w = self.new("fix")
        tip = self.change(w, "base", b"changed\n")
        self.git("update-index", "--skip-worktree", "base")
        (self.a/"base").write_text("private")
        before = self.snapshot()
        self.cli("apply", "fix", error="target_dirty")
        self.assertEqual(self.snapshot(), before)
        self.git("replace", tip, self.base)
        self.cli("apply", "fix", error="git_history_override")
        self.cli("rm", "fix", "--force", error="git_history_override")
        self.git("replace", "-d", tip)
        (self.a/".git/info").mkdir(exist_ok=True)
        (self.a/".git/info/grafts").write_text(tip+"\n")
        self.cli("apply", "fix", error="git_history_override")
        self.assertTrue(w.is_dir())

    def test_concurrent_publication(self):
        for name in ("front", "back"):
            self.change(self.new(name), name)
        # Hold the first job inside its own checkout until the second publishes.
        hook = self.a/".git/hooks/post-checkout"
        hook.parent.mkdir(exist_ok=True)
        hook.write_text("""#!/bin/sh
[ -n "$BARRIER" ] || exit 0
touch "$BARRIER/ready"
for i in $(seq 1 400); do
    [ -f "$BARRIER/release" ] && exit 0
    sleep 0.1
done
exit 1
""")
        hook.chmod(0o755)
        first = subprocess.Popen([CLI, "apply", "front", "--json"], cwd=self.a,
                                 env=dict(self.env, BARRIER=str(self.root)),
                                 text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            limit = time.monotonic() + 20
            while not (self.root/"ready").exists():
                self.assertIsNone(first.poll())
                self.assertLess(time.monotonic(), limit)
                time.sleep(0.05)
            self.cli("apply", "front", "back", error="delivery_overlap")
            self.cli("apply", "back")
        finally:
            (self.root/"release").touch()
            out, err = first.communicate(timeout=60)
        self.assertEqual(first.returncode, 0, (out, err))
        self.assertEqual(json.loads(out)["data"]["generation"], 2)
        self.assertEqual(self.git("rev-list", "--count", self.base+"..a"), "2")
        self.assertEqual(self.cli("apply", "front", "back")["state"], "already_applied")


if __name__ == "__main__":
    unittest.main(verbosity=2)
