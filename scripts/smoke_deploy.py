"""Check the deploy/ kit: git-sync delivers new wiki commits to a running MCP container.

Usage: python3 scripts/smoke_deploy.py <mcp-image>

Needs Docker with Compose v2, Git and passwordless sudo (or root) to give the
token file to UID 65533, as an operator would. Publishes MCP on 127.0.0.1 only.
"""
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import uuid
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[1]
DEPLOY = ROOT / "deploy"
ARTICLE = "knowledge/analytics/results-review.md"
SYNC_UID = 65533


def run(*args, env=None, timeout=180):
    result = subprocess.run(args, env=env, capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError(f"{' '.join(map(str, args))}: {result.stderr.strip()}")
    return result.stdout.strip()


def git(repo, *args):
    return run("git", "-C", str(repo), "-c", "user.name=smoke", "-c", "user.email=smoke@example.invalid", *args)


def post(base, body, host=None):
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
               "MCP-Protocol-Version": "2025-11-25"}
    if host:
        headers["Host"] = host
    req = Request(base + "/mcp", json.dumps(body).encode(), headers=headers)
    with urlopen(req, timeout=10) as response:
        return json.load(response)


def call(base, name, arguments, host=None):
    body = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": arguments}}
    return post(base, body, host)


def text(response):
    result = response["result"]
    assert not result.get("isError"), result
    return "\n".join(block.get("text", "") for block in result["content"])


def healthz(base):
    try:
        with urlopen(base + "/healthz", timeout=2) as response:
            return response.status
    except OSError as err:
        return getattr(err, "code", None) or type(err).__name__


def give_to_sync_user(path):
    path.chmod(0o400)
    if os.geteuid() == 0:
        os.chown(path, SYNC_UID, SYNC_UID)
    else:
        run("sudo", "-n", "chown", f"{SYNC_UID}:{SYNC_UID}", str(path))


def prepare(work):
    work.chmod(0o755)
    bare, clone = work / "repo.git", work / "clone"
    run("git", "init", "-q", "--bare", "-b", "main", str(bare))
    shutil.copytree(ROOT / "testdata/wiki", clone)
    git(clone, "init", "-q", "-b", "main")
    git(clone, "add", "-A")
    git(clone, "commit", "-q", "-m", "wiki")
    git(clone, "push", "-q", str(bare), "main")
    for dirpath, dirnames, filenames in os.walk(bare):
        for name in dirnames + filenames:
            p = Path(dirpath, name)
            p.chmod(p.stat().st_mode | 0o044 | (0o011 if p.is_dir() else 0))
    token = work / "git-token"
    token.write_text("not-used-by-file-repos\n")
    give_to_sync_user(token)
    # The bare repository belongs to the runner, not to UID 65533, so git
    # needs safe.directory. An operator's remote repository does not. Git
    # drops GIT_CONFIG_COUNT for the local upload-pack, so use a system file.
    gitconfig = work / "gitconfig"
    gitconfig.write_text("[safe]\n\tdirectory = *\n")
    gitconfig.chmod(0o644)
    (work / "override.yml").write_text(f"""
services:
  git-sync:
    environment:
      GIT_CONFIG_SYSTEM: /etc/smoke-gitconfig
    volumes:
      - {gitconfig}:/etc/smoke-gitconfig:ro
      - {bare}:/repo:ro
secrets:
  git-token:
    file: {token}
""")
    (work / "empty.env").write_text("")
    return bare, clone


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return str(s.getsockname()[1])


def check(image, work):
    bare, clone = prepare(work)
    name, tag = image.rsplit(":", 1)
    env = dict(os.environ, COMPOSE_PROJECT_NAME="smoke-deploy-" + uuid.uuid4().hex[:8],
               WIKI_REPO="file:///repo", WIKI_REF="main", WIKI_SYNC_PERIOD="1s",
               WIKI_GIT_USERNAME="smoke", MCP_IMAGE=name, MCP_VERSION=tag, MCP_PORT=free_port())
    env.pop("COMPOSE_FILE", None)
    compose = ["docker", "compose", "--project-directory", str(DEPLOY), "--env-file", str(work / "empty.env"),
               "-f", str(DEPLOY / "compose.yml"), "-f", str(DEPLOY / "compose.https.yml"),
               "-f", str(work / "override.yml")]
    try:
        started = time.monotonic()
        run(*compose, "up", "-d", env=env)
        base = None
        while time.monotonic() - started < 120:
            try:
                address = run(*compose, "port", "mcp", "8080", env=env)
            except RuntimeError:
                address = ""
            if address:
                assert address.startswith("127.0.0.1:"), address
                base = "http://" + address
                if healthz(base) == 200:
                    break
            time.sleep(0.5)
        else:
            raise RuntimeError("MCP did not become healthy")
        print(f"ready {time.monotonic() - started:.1f}s after up")

        assert "Отчёты и сравнение площадок" in text(call(base, "wiki_read", {"path": ARTICLE}))
        # LiteLLM reaches the container by the host's IP, not by localhost.
        assert "Отчёты" in text(call(base, "wiki_read", {"path": ARTICLE}, host="192.0.2.10:8080"))
        hidden = call(base, "wiki_read", {"path": ".git"})
        assert "error" in hidden or hidden["result"].get("isError"), hidden

        cid = run(*compose, "ps", "-q", "mcp", env=env)
        before = run("docker", "inspect", "-f", "{{.State.StartedAt}} {{.RestartCount}}", cid)
        assert before.endswith(" 0"), f"MCP restarted before the first sync: {before}"
        assert run("docker", "inspect", "-f", "{{.HostConfig.ReadonlyRootfs}}", cid) == "true"

        stop, bad = threading.Event(), []

        def poll():
            while not stop.is_set():
                status = healthz(base)
                if status != 200:
                    bad.append(status)
                time.sleep(0.05)

        poller = threading.Thread(target=poll)
        poller.start()
        word = "smokeword" + uuid.uuid4().hex[:10]
        try:
            page = clone / ARTICLE
            page.write_text(page.read_text() + f"\nНовая проверка доставки: {word}.\n")
            git(clone, "commit", "-q", "-am", "update")
            git(clone, "push", "-q", str(bare), "main")
            pushed = time.monotonic()
            while word not in text(call(base, "wiki_read", {"path": ARTICLE})):
                if time.monotonic() - pushed > 60:
                    raise RuntimeError("new commit did not reach MCP")
                time.sleep(0.5)
            print(f"new commit visible {time.monotonic() - pushed:.1f}s after push")
            # Let at least one more sync pass while the poller watches /healthz.
            time.sleep(3)
        finally:
            stop.set()
            poller.join()
        assert not bad, f"/healthz answered {bad[:5]} during the switch"
        hits = json.dumps(call(base, "wiki_search", {"query": word}), ensure_ascii=False)
        assert ARTICLE in hits, hits
        assert run(*compose, "ps", "-q", "mcp", env=env) == cid
        assert run("docker", "inspect", "-f", "{{.State.StartedAt}} {{.RestartCount}}", cid) == before
    except BaseException:
        print(run(*compose, "logs", "--no-color", "--tail", "80", env=env), file=sys.stderr)
        raise
    finally:
        subprocess.run([*compose, "down", "-v", "--remove-orphans"], env=env, capture_output=True, timeout=120)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        check(sys.argv[1], Path(tmp))
    print("Deploy kit, git-sync delivery, token secret, loopback publish and Host check OK")
