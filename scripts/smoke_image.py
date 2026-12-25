"""Check a local Docker image on the pinned Hexlet snapshot and a second wiki."""
from contextlib import contextmanager
import base64
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import time
import uuid
from urllib.request import Request, urlopen


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True, timeout=60).strip()


def snapshot(root):
    return {p.relative_to(root): hashlib.sha256(p.read_bytes()).digest()
            for p in root.rglob("*") if p.is_file()}


@contextmanager
def serve(image, root, logs=None, user=f"{os.getuid()}:{os.getgid()}", env=()):
    mounts = ["-v", f"{root}:/wiki:ro"]
    args = ["--wiki", "/wiki", "--addr", "0.0.0.0:8080"]
    if logs:
        mounts += ["-v", f"{logs}:/logs"]
        args += ["--report-gaps", "--gap-log", "/logs/gaps.jsonl"]
    cid = docker("run", "-d", "--read-only", *(["--user", user] if user else []),
                 "-p", "127.0.0.1::8080", *(f"-e{e}" for e in env), *mounts, image, *args)
    try:
        base = "http://" + docker("port", cid, "8080/tcp")
        for _ in range(50):
            try:
                with urlopen(base + "/healthz", timeout=2) as response:
                    assert response.status == 200
                break
            except OSError:
                time.sleep(0.1)
        else:
            raise RuntimeError(docker("logs", cid))
        yield base
    finally:
        docker("rm", "-f", cid)


def rpc(url, method, **params):
    body = {"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
    req = Request(url + "/mcp", json.dumps(body).encode(), headers={
        "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
        "MCP-Protocol-Version": "2025-11-25",
    })
    with urlopen(req, timeout=10) as response:
        result = json.load(response)["result"]
    assert not result.get("isError"), result
    return result


def check_layer(image, work):
    cid = docker("create", image)
    try:
        archive = work / "root.tar"
        docker("export", "-o", archive, cid)
        with tarfile.open(archive) as tar:
            entries = tar.getmembers()
        files = {f.name for f in entries if f.isfile()}
        logs = [(f.isdir(), f.uid, f.gid, f.mode & 0o7777) for f in entries if f.name.rstrip("/") == "logs"]
        assert logs == [(True, 65532, 65533, 0o770)], logs
        # docker export also includes the runtime's console and network files.
        files -= {".dockerenv", "dev/console", "etc/hosts", "etc/hostname", "etc/resolv.conf"}
        assert files == {"llm-wiki-mcp"}, files
    finally:
        docker("rm", cid)


def check_volume(image, wiki):
    """A new named volume at /logs is writable without preparing its owner."""
    for user in ["65532:65532", "65533:65533"]:
        volume = "smoke-logs-" + uuid.uuid4().hex[:8]
        try:
            with serve(image, wiki, volume, user=user) as url:
                rpc(url, "tools/call", name="report_gap",
                    arguments={"question": f"From {user}", "reason": "not_found"})
        finally:
            docker("volume", "rm", "-f", volume)


def check(image, root, work):
    check_layer(image, work)
    assert docker("inspect", "--format", "{{.Config.User}}", image) == "65532:65532"
    missing = subprocess.run(["docker", "run", "--rm", image, "--wiki", "/wiki"],
                             capture_output=True, timeout=20)
    assert missing.returncode == 1 and b"cannot open wiki" in missing.stderr, missing
    before = snapshot(root)
    with serve(image, root) as url:
        tools = rpc(url, "tools/list")["tools"]
        assert {t["name"] for t in tools} == {"wiki_overview", "wiki_read", "wiki_search"}
        overview = rpc(url, "tools/call", name="wiki_overview", arguments={})
        assert (root / "knowledge/index.md").read_text() in overview["content"][0]["text"]
        page = rpc(url, "tools/call", name="wiki_read",
                   arguments={"path": "knowledge/analytics/results-review.md"})
        assert page["structuredContent"]["okf_scan"]["pages"]
    assert snapshot(root) == before
    other = work / "other"
    logs = work / "logs"
    logs.mkdir()
    (other / "knowledge").mkdir(parents=True)
    (other / "index.md").write_text('---\nokf_version: "0.3"\n---\n# Other wiki\n')
    (other / "knowledge/note.md").write_text("# Note\n\nReadable without --user.\n")
    picture = b"\x89PNG\r\n\x1a\n\x00smoke"
    (other / "knowledge/scheme.png").write_bytes(picture)
    # Without --user the image runs as 65532, so the wiki must be readable by others.
    for path in [other, *other.rglob("*")]:
        path.chmod(0o755 if path.is_dir() else 0o644)
    before = snapshot(other)
    with serve(image, other, user=None) as url:
        overview = rpc(url, "tools/call", name="wiki_overview", arguments={})
        assert "# Other wiki" in overview["content"][0]["text"]
        page = rpc(url, "tools/call", name="wiki_read", arguments={"path": "knowledge/note.md"})
        assert any("Readable without --user." in c["text"] for c in page["content"])
        page = rpc(url, "tools/call", name="wiki_read", arguments={"path": "knowledge/scheme.png"})
        assert [c["type"] for c in page["content"]] == ["text"], page
    with serve(image, other, env=["WIKI_READ_IMAGES=true"]) as url:
        page = rpc(url, "tools/call", name="wiki_read", arguments={"path": "knowledge/scheme.png"})
        assert page["content"][1:] == [{"type": "image", "mimeType": "image/png",
                                        "data": base64.b64encode(picture).decode()}], page
    check_volume(image, other)
    with serve(image, other, logs) as url:
        overview = rpc(url, "tools/call", name="wiki_overview", arguments={})
        assert "# Other wiki" in overview["content"][0]["text"]
        rpc(url, "tools/call", name="report_gap",
            arguments={"question": "Missing topic", "reason": "not_found"})
    assert snapshot(other) == before
    assert json.loads((logs / "gaps.jsonl").read_text())["reason"] == "not_found"


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        check(sys.argv[1], Path(sys.argv[2]).resolve(strict=True), Path(tmp))
    print("Image, non-root user, startup, MCP, read-only mounts, gap storage and log volume OK")
