"""用本地裸仓和模拟的 gh 检查 git_tag.sh 与 release.sh。用法：python3 .github/scripts/test_release.py"""
import json, os, pathlib, shutil, subprocess, sys, tempfile, unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]

FAKE_GH = r'''#!/usr/bin/env python3
import json, os, subprocess, sys
path = os.environ["FAKE_STATE"]
state = json.load(open(path))
args = sys.argv[1:]
state["log"].append(" ".join(args[:2]))
def done(code=0):
    json.dump(state, open(path, "w")); sys.exit(code)
def option(name): return args[args.index(name) + 1]
def reply(body):
    out = subprocess.run(["jq", "-r", option("--jq")], input=json.dumps(body), text=True, capture_output=True, check=True).stdout
    sys.stdout.write(out); done()
if args[0] == "api" and "/workflows/test.yml/runs?" in args[1]:
    assert "event=push" in args[1] and "branch=main" in args[1]
    runs = state["tests"]
    run = runs.pop(0) if len(runs) > 1 else runs[0]
    state["asked"].append(args[1].split("head_sha=")[1].split("&")[0])
    reply({"workflow_runs": [{"id": 9, "status": run[0], "conclusion": run[1]}] if run else []})
if args[0] == "api" and "/actions/runs/9/jobs" in args[1]:
    reply({"jobs": state["jobs"]})
if args[0] == "api":
    print(state["access"]); done()
if args[:2] == ["workflow", "run"]:
    state["dispatch"] = args[2:]; done()
if args[:2] == ["release", "list"]:
    drafts = {} if "--exclude-drafts" in args else state["drafts"]
    reply([{"tagName": tag, "isDraft": tag in drafts} for tag in [*drafts, *state["releases"]]])
if args[:2] == ["release", "create"]:
    assert "--draft" in args and args[2] not in state["drafts"] and args[2] not in state["releases"]
    state["drafts"][args[2]] = open(option("--notes-file")).read(); done()
if args[:2] == ["release", "edit"] and "--notes-file" in args:
    state["drafts"][args[2]] = open(option("--notes-file")).read(); done()
if args[:2] == ["release", "edit"]:
    if state["publish_failures"]:
        state["publish_failures"] -= 1; done(1)
    assert "--draft=false" in args
    subprocess.run(["git", "-C", os.environ["FAKE_REMOTE"], "rev-parse", "--verify", "-q", "refs/tags/" + args[2]], check=True, stdout=2)
    if args[2] in state["drafts"]:
        state["releases"][args[2]] = state["drafts"].pop(args[2])
    assert args[2] in state["releases"]; done()
if args[:2] == ["release", "delete"] and "--cleanup-tag" not in args:
    del state["drafts"][args[2]]; done()
if args[:2] == ["release", "delete"]:
    del state["releases"][args[2]]
    subprocess.run(["git", "-C", os.environ["FAKE_REMOTE"], "tag", "-d", args[2]], check=True, stdout=2); done()
sys.exit("unexpected gh " + " ".join(args))
'''


class Release(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = pathlib.Path(directory.name)
        self.remote = self.root / "o" / "r.git"
        self.state = self.root / "state.json"
        tools = self.root / "bin"
        tools.mkdir()
        for name, body in {"gh": FAKE_GH, "sleep": "#!/bin/sh\n"}.items():
            (tools / name).write_text(body)
            (tools / name).chmod(0o755)
        self.env = {**os.environ, "PATH": f"{tools}:{os.environ['PATH']}", "FAKE_STATE": str(self.state),
                    "FAKE_REMOTE": str(self.remote), "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
                    "GITHUB_REPOSITORY": "o/r", "GITHUB_ACTOR": "someone", "GITHUB_ACTOR_ID": "7"}
        self.save(releases={}, log=[], access="false true", publish_failures=0, drafts={},
                  tests=[["completed", "success"]], jobs=[], asked=[])
        subprocess.run(["git", "init", "-q", "--bare", "-b", "main", self.remote], check=True, env=self.env)
        self.dev = self.clone("dev")
        for name in ("git_tag.sh", ".github/release.sh"):
            (self.dev / name).parent.mkdir(exist_ok=True)
            shutil.copy(ROOT / name, self.dev / name)
        (self.dev / "config").mkdir()
        self.config = 'package config\n\nconst (\n\tProjectName    = "r"\n\tProjectVersion = "v0.1.2"\n)\n'
        (self.dev / "config/config.go").write_text(self.config)
        self.commit("feat: first")
        self.published = self.head()
        self.git(self.dev, "push", "-q", "origin", "HEAD:refs/tags/v0.1.2", "HEAD:refs/tags/latest")
        self.save(releases={"v0.1.2": "old"})
        self.commit("feat: second")

    def save(self, **values):
        state = json.loads(self.state.read_text()) if self.state.exists() else {}
        self.state.write_text(json.dumps({**state, **values}))

    def load(self, key):
        return json.loads(self.state.read_text())[key]

    def git(self, where, *args):
        return subprocess.run(["git", "-C", str(where), *args], check=True, text=True, capture_output=True, env=self.env).stdout.strip()

    def clone(self, name, *options):
        subprocess.run(["git", "clone", "-q", *options, self.remote.as_uri(), self.root / name], check=True, env=self.env, stderr=subprocess.DEVNULL)
        return self.root / name

    def commit(self, message):
        with open(self.dev / "code.txt", "a") as file:
            file.write(message + "\n")
        self.git(self.dev, "add", ".")
        self.git(self.dev, "-c", "user.name=dev", "-c", "user.email=dev@example.com", "commit", "-q", "-m", message)
        self.git(self.dev, "push", "-q", "origin", "HEAD:main")

    def head(self):
        return self.git(self.dev, "rev-parse", "HEAD")

    def refs(self):
        return dict(reversed(line.split()) for line in self.git(self.remote, "show-ref").splitlines())

    def run_script(self, where, *args, code=0, **env):
        result = subprocess.run(["bash", *args], cwd=where, text=True, capture_output=True, timeout=60, env={**self.env, **env})
        self.assertEqual(result.returncode, code, result.stdout + result.stderr)
        return result.stdout + result.stderr

    def prepare(self, code=0, **env):
        """相当于 Prepare 任务，返回它的输出"""
        job, output = self.clone(f"prepare{len(list(self.root.iterdir()))}"), self.root / "output"
        output.write_text("")
        text = self.run_script(job, ".github/release.sh", "prepare", code=code, GITHUB_OUTPUT=str(output),
                               GITHUB_STEP_SUMMARY=str(self.root / "summary"), **env)
        if code:
            return text
        self.bundle = job / "release.bundle"
        self.outputs = dict(line.split("=", 1) for line in output.read_text().splitlines())
        self.base = self.git(job, "rev-parse", "HEAD^")
        return self.outputs

    def publish(self, code=0, step="publish"):
        """相当于 Release 任务，检出的是触发发版的提交"""
        job = self.clone(f"publish{len(list(self.root.iterdir()))}")
        self.git(job, "checkout", "-q", "--detach", self.base)
        shutil.copy(self.bundle, job)
        return self.run_script(job, ".github/release.sh", step, code=code, GITHUB_SHA=self.base,
                               VERSION=self.outputs["version"], CANDIDATE=self.outputs["sha"])

    def test_release(self):
        before = self.refs()
        outputs = self.prepare()
        self.assertEqual((outputs["version"], outputs["tested"]), ("v0.1.3", "true"))
        self.assertEqual(self.load("asked"), [self.head()], "必须查这个提交自己的测试结果")
        self.assertEqual((self.refs(), self.load("drafts")), (before, {}), "准备阶段不能改动远端")

        # 相当于 Testing 任务：浅克隆里检出升版提交
        tested = self.clone("tested", "--depth", "1")
        shutil.copy(self.bundle, tested)
        self.git(tested, "fetch", "--no-tags", "release.bundle", "refs/heads/release-candidate")
        self.git(tested, "checkout", "-q", "--detach", outputs["sha"])
        self.assertEqual((tested / "config/config.go").read_text(), self.config.replace("v0.1.2", "v0.1.3"))

        self.publish()
        self.assertEqual(self.load("drafts"), {})
        refs = self.refs()
        for name in ("refs/heads/main", "refs/tags/v0.1.3", "refs/tags/latest"):
            self.assertEqual(refs[name], outputs["sha"], name)
        notes = self.load("releases")["v0.1.3"]
        self.assertEqual(notes.splitlines()[0], "## v0.1.3 ChangeLog")
        self.assertIn("feat: second", notes)
        self.assertNotIn("feat: first", notes)
        self.assertEqual(self.git(self.remote, "show", "main:changelog/v0.1.3.md"), notes.strip())
        self.assertEqual(self.git(self.remote, "log", "-1", "--format=%an %ae %cn"), "someone 7+someone@users.noreply.github.com someone")

    def test_waits_for_running_tests(self):
        self.save(tests=[["queued", None], ["in_progress", None], ["completed", "success"]])
        self.assertEqual(self.prepare()["tested"], "true")
        self.assertEqual(len(self.load("asked")), 3)

    def test_waits_when_tests_did_not_get_a_runner(self):
        self.save(tests=[["completed", "failure"], ["queued", None], ["completed", "success"]],
                  jobs=[{"conclusion": "success", "steps": [{}]}, {"conclusion": "cancelled", "steps": []}])
        self.assertEqual(self.prepare()["tested"], "true")

    def test_commit_without_test_run_is_tested_now(self):
        for tests in ([None], [["completed", "skipped"]]):
            self.save(tests=tests)
            self.assertEqual(self.prepare()["tested"], "false")

    def test_gives_up_when_tests_never_finish(self):
        self.save(tests=[["queued", None]])
        self.assertIn("还没有结束", self.prepare(code=1))

    def test_nothing_new_to_release(self):
        self.git(self.dev, "push", "-q", "origin", "HEAD:refs/tags/v0.1.3")
        self.save(releases={"v0.1.3": ""})
        self.assertIn("不需要发版", self.prepare(code=1))

    def test_failed_tests_leave_nothing_and_version_is_reused(self):
        before = self.refs()
        self.save(tests=[["completed", "failure"]], jobs=[{"conclusion": "success", "steps": [{}]}, {"conclusion": "failure", "steps": [{}]}])
        self.assertIn("没有通过", self.prepare(code=1))
        self.assertEqual((self.refs(), list(self.load("releases")), self.load("drafts")), (before, ["v0.1.2"], {}))
        self.save(tests=[["completed", "success"]])
        self.commit("fix: third")
        self.assertEqual(self.prepare()["version"], "v0.1.3")
        self.publish()
        notes = self.load("releases")["v0.1.3"]
        self.assertIn("feat: second", notes)
        self.assertIn("fix: third", notes)

    def test_main_moved(self):
        self.prepare()
        self.commit("feat: late")
        before = self.refs()
        self.assertIn("没有写入任何内容", self.publish(code=1))
        self.assertEqual((self.refs(), list(self.load("releases")), self.load("drafts")), (before, ["v0.1.2"], {}))

    def test_main_moved_between_check_and_push(self):
        self.prepare()
        hook = self.remote / "hooks/pre-receive"
        self.commit("feat: late")
        late = self.head()
        self.git(self.remote, "update-ref", "refs/heads/main", self.base)
        # 推送到达的瞬间 main 变成别的提交
        hook.write_text(f"#!/bin/sh\nunset GIT_QUARANTINE_PATH\ngit update-ref refs/heads/main {late}\n")
        hook.chmod(0o755)
        self.publish(code=1)
        refs = self.refs()
        self.assertEqual(refs["refs/heads/main"], late)
        self.assertNotIn("refs/tags/v0.1.3", refs)
        self.assertEqual(self.load("drafts"), {})

    def test_interrupted_after_push_continues_without_new_version(self):
        outputs = self.prepare()
        self.save(publish_failures=4)
        self.publish(code=1)
        self.assertEqual(self.refs()["refs/heads/main"], outputs["sha"])
        self.assertEqual(self.refs()["refs/tags/latest"], self.published, "没有 Release 时 latest 不能移动")
        self.git(self.dev, "pull", "-q")
        self.commit("feat: after")
        self.publish()
        self.assertEqual(self.refs()["refs/tags/latest"], outputs["sha"])
        self.assertIn("v0.1.3", self.load("releases"))
        self.publish()
        self.assertEqual(self.load("log").count("release create"), 1, "重跑不能重复创建")
        self.assertIn("feat: second", self.load("releases")["v0.1.3"])

    def test_tag_without_release_is_not_lost_from_changelog(self):
        self.git(self.dev, "push", "-q", "origin", "HEAD:refs/tags/v0.1.3", "+HEAD:refs/tags/latest")
        self.commit("fix: third")
        self.assertEqual(self.prepare()["version"], "v0.1.4")
        self.publish()
        self.assertIn("feat: second", self.load("releases")["v0.1.4"])

    def test_candidate_with_other_changes_is_rejected(self):
        self.prepare()
        job = self.clone("tamper")
        self.git(job, "fetch", "-q", str(self.bundle), "refs/heads/release-candidate")
        self.git(job, "checkout", "-q", "FETCH_HEAD")
        (job / "code.txt").write_text("changed")
        self.git(job, "-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "-q", "--amend", "-a", "--no-edit")
        self.git(job, "update-ref", "refs/heads/release-candidate", "HEAD")
        self.git(job, "bundle", "create", "changed.bundle", f"{self.base}..refs/heads/release-candidate")
        shutil.copy(job / "changed.bundle", self.bundle)
        before = self.refs()
        self.assertIn("不一致", self.publish(code=1))
        self.outputs["sha"] = self.git(job, "rev-parse", "HEAD")
        self.assertIn("不是 v0.1.3 的升版提交", self.publish(code=1))
        self.assertEqual(self.refs(), before)

    def test_requested_version_and_commit(self):
        self.assertIn("版本必须高于", self.prepare(code=1, VERSION="v0.1.2"))
        self.assertIn("有新提交", self.prepare(code=1, EXPECT_SHA="0" * 40))
        self.assertEqual(self.prepare(VERSION="v0.2.0", EXPECT_SHA=self.head())["version"], "v0.2.0")

    def test_cleanup_keeps_two(self):
        self.git(self.dev, "push", "-q", "origin", f"{self.published}:refs/tags/v0.1.1")
        self.save(releases={"v0.1.1": "", "v0.1.2": ""})
        self.prepare()
        self.publish()
        self.publish(step="cleanup")
        self.assertEqual(sorted(self.load("releases")), ["v0.1.2", "v0.1.3"])

    def test_git_tag_only_triggers(self):
        before, head = self.refs(), self.head()
        self.run_script(self.dev, "git_tag.sh")
        self.assertEqual(self.load("dispatch"), ["release.yml", "--repo", "o/r", "--ref", "main", "-f", "version=v0.1.3", "-f", f"sha={head}"])
        self.run_script(self.dev, "git_tag.sh", "custom", "0.2.0")
        self.assertIn("version=v0.2.0", self.load("dispatch"))
        self.assertEqual((self.refs(), self.head(), self.git(self.dev, "status", "--porcelain")), (before, head, ""))

    def test_git_tag_refuses(self):
        self.run_script(self.dev, "git_tag.sh", "custom", "abc", code=2)
        for access in ("true true", "false false"):
            self.save(access=access)
            self.assertIn("不能发版", self.run_script(self.dev, "git_tag.sh", code=1))
        self.save(access="false true")
        self.git(self.dev, "reset", "-q", "--hard", "HEAD^")
        self.assertIn("请先同步", self.run_script(self.dev, "git_tag.sh", code=1))
        (self.dev / "code.txt").write_text("dirty")
        self.assertIn("请在干净的", self.run_script(self.dev, "git_tag.sh", code=1))
        self.assertNotIn("workflow run", self.load("log"))


if __name__ == "__main__":
    unittest.main()
