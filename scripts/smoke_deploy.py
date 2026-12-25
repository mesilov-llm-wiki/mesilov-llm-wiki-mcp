"""Check the deploy/ kit: git-sync delivers new wiki commits to a running MCP container.

Usage: python3 scripts/smoke_deploy.py <mcp-image>

Needs Docker with Compose v2, Git and passwordless sudo (or root) to give the
token file to UID 65533, as an operator would. Publishes the proxy on 127.0.0.1 only.
"""
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import uuid
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[1]
WIKI = ROOT / "deploy/wiki"
PROXY = ROOT / "deploy/proxy"
ARTICLE = "knowledge/analytics/results-review.md"
IMAGE = "raw/Рост (1).png"
DOCUMENT = "raw/Договор [1].docx"
FILES_ORIGIN = "https://wiki.example.internal:8444"
SYNC_UID = 65533
TOKEN = "smoke-" + uuid.uuid4().hex
AUTH = {"Authorization": "Bearer " + TOKEN}


def run(*args, env=None, cwd=None, timeout=180):
    result = subprocess.run(args, env=env, cwd=cwd, capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError(f"{' '.join(map(str, args))}: {result.stderr.strip()}")
    return result.stdout.strip()


def proxy_kit(work):
    """The proxy project on its own network and port, next to any real installation."""
    name = "smoke-proxy-" + uuid.uuid4().hex[:8]
    port = free_port()
    env = dict(os.environ, PROXY_PROJECT=name, PROXY_NETWORK=name, PROXY_TOKEN=TOKEN, PROXY_PORT=port,
               PROXY_FILES_PORT=free_port())
    for key in ("COMPOSE_FILE", "COMPOSE_PROJECT_NAME", "PROXY_PUBLISH", "PROXY_FILES_PUBLISH", "PROXY_TLS",
                "PROXY_SERVER_NAME"):
        env.pop(key, None)
    compose = ["docker", "compose", "--project-directory", str(PROXY), "--env-file", os.devnull,
               "-f", str(PROXY / "compose.yml")]
    return compose, env, port


def git(repo, *args):
    return run("git", "-C", str(repo), "-c", "user.name=smoke", "-c", "user.email=smoke@example.invalid", *args)


def post(base, body, host=None):
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
               "MCP-Protocol-Version": "2025-11-25", **AUTH}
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


def readable(path):
    """The path in a file address: letters stay as they are, a model would distort their codes."""
    return "".join(c if ord(c) > 127 and c.isalpha() else quote(c) for c in path)


def add_image(clone, data=b"smoke"):
    """Put an image into the wiki and show it in the article."""
    image = clone / IMAGE
    image.write_bytes(b"\x89PNG\r\n\x1a\n" + data)
    with open(clone / ARTICLE, "a") as page:
        page.write("\n![Рост](<../../" + IMAGE + ">)\n")
    return image.read_bytes()


def add_document(clone, size):
    """Put a document into the wiki and link to it from the article."""
    document = clone / DOCUMENT
    document.write_bytes(b"PK\x03\x04" + os.urandom(size))
    with open(clone / ARTICLE, "a") as page:
        page.write("\n[Договор](<../../" + DOCUMENT + ">)\n")
    return document.read_bytes()


def document_path(base, origin):
    """Path of the document on the file port, as wiki_read gives it."""
    page = text(call(base, "wiki_read", {"path": ARTICLE}))
    slug, name = base.rsplit("/", 1)[1], re.escape(r"Договор \[1\].docx")
    found = re.search(rf"Download: \[{name}\]\({re.escape(origin)}(/{slug}/files/[0-9a-f]{{32}}/{re.escape(readable(DOCUMENT))})\)", page)
    assert found, page[-900:]
    return quote(found[1], safe="/%")  # As a browser sends it.


def download(url, headers=None, context=None):
    """Status, the name the browser saves the file under, and body."""
    with urlopen(Request(url, headers=headers or {}), timeout=30, context=context) as response:
        return response.status, response.headers.get_filename(), response.read()


def image_path(base, origin):
    """Path of the image on the file port, as wiki_read gives it."""
    page = text(call(base, "wiki_read", {"path": ARTICLE}))
    slug = base.rsplit("/", 1)[1]
    found = re.search(rf"!\[Рост\]\({re.escape(origin)}(/{slug}/files/[0-9a-f]{{32}}/{re.escape(readable(IMAGE))})\)", page)
    assert found, page[-500:]
    return quote(found[1], safe="/%")


def fetch(url, headers=None, context=None, method="GET"):
    """Status, content type and body, whatever the status is."""
    request = Request(url, headers=headers or {}, method=method)
    try:
        with urlopen(request, timeout=10, context=context) as response:
            return response.status, response.headers.get("Content-Type"), response.read()
    except HTTPError as err:
        return err.code, err.headers.get("Content-Type"), err.read()


def healthz(base):
    try:
        with urlopen(Request(base + "/healthz", headers=AUTH), timeout=2) as response:
            return response.status
    except OSError as err:
        return getattr(err, "code", None) or type(err).__name__


def wait_health(cid, want, timeout=90):
    started = time.monotonic()
    while (status := run("docker", "inspect", "-f", "{{.State.Health.Status}}", cid)) != want:
        if time.monotonic() - started > timeout:
            raise RuntimeError(f"mcp is {status}, expected {want}")
        time.sleep(0.5)
    print(f"{want} {time.monotonic() - started:.1f}s after push")


def check_config():
    """What Compose makes of the smallest .env an operator can write."""
    env = {k: v for k, v in os.environ.items() if not k.startswith(("WIKI_", "MCP_", "COMPOSE_", "PROXY_"))}

    def config(*files, **settings):
        chosen = [arg for name in ("compose.yml", *files) for arg in ("-f", str(WIKI / name))]
        return json.loads(run("docker", "compose", "--project-directory", str(WIKI), "--env-file", os.devnull,
                              *chosen, "config", "--format", "json", env=dict(env, **settings)))

    got = config(WIKI_REPO="https://git.example.invalid/wiki.git", WIKI_SLUG="hr")
    mcp = got["services"]["mcp"]
    assert not mcp.get("ports"), mcp["ports"]
    assert mcp["container_name"] == "wiki-hr", mcp
    assert mcp["environment"]["WIKI_NAME"] == "hr", mcp["environment"]
    assert mcp["environment"]["WIKI_BASE_URL"] == "", mcp["environment"]
    assert mcp["environment"]["WIKI_RAW_URL"] == "", mcp["environment"]
    assert mcp["environment"]["WIKI_READ_IMAGES"] == "false", mcp["environment"]
    assert "WIKI_FILES_URL" not in mcp["environment"] and not mcp.get("secrets"), mcp

    wiki = {"WIKI_REPO": "https://git.example.invalid/wiki.git", "WIKI_SLUG": "hr"}
    got = config(**wiki, WIKI_GIT_RAW_URL="https://raw.example.invalid/team/wiki", WIKI_REF="main", WIKI_SUBDIR="/docs")
    raw = got["services"]["mcp"]["environment"]["WIKI_RAW_URL"]
    assert raw == "https://raw.example.invalid/team/wiki/main/docs/", raw
    got = config(**wiki, WIKI_READ_IMAGES="true")
    assert got["services"]["mcp"]["environment"]["WIKI_READ_IMAGES"] == "true", got["services"]["mcp"]
    got = config(**wiki, WIKI_SERVE_DOCUMENTS="true")
    assert "WIKI_SERVE_DOCUMENTS" not in got["services"]["mcp"]["environment"], got["services"]["mcp"]
    got = config("compose.files.yml", **wiki, WIKI_FILES_ORIGIN=FILES_ORIGIN)
    mcp = got["services"]["mcp"]
    assert mcp["environment"]["WIKI_SERVE_DOCUMENTS"] == "false", mcp["environment"]
    assert mcp["environment"]["WIKI_FILES_URL"] == FILES_ORIGIN + "/hr", mcp["environment"]
    assert not mcp.get("ports") and not got["services"]["git-sync"].get("secrets"), got["services"]
    try:
        config("compose.files.yml", **wiki)
    except RuntimeError as err:
        assert "WIKI_FILES_ORIGIN" in str(err), err
    else:
        raise AssertionError("images are turned on without WIKI_FILES_ORIGIN")
    try:
        config(WIKI_REPO="https://git.example.invalid/wiki.git")
    except RuntimeError as err:
        assert "WIKI_SLUG" in str(err), err
    else:
        raise AssertionError("a wiki without WIKI_SLUG is accepted")


def check_gaps(compose, env, base):
    """Turn on the gap log, then read, keep and clear it as docs/deploy.md says."""
    compose = [*compose, "-f", str(WIKI / "compose.gaps.yml")]

    def report(question):
        text(call(base, "report_gap", {"question": question, "reason": "not_found"}))

    def questions():
        # The image has no shell: the log leaves the container as a tar stream.
        out = run("bash", "-o", "pipefail", "-c", '"$@" cp mcp:/logs/gaps.jsonl - | tar -xO', "bash", *compose, env=env)
        return [json.loads(line)["question"] for line in out.splitlines()]

    run(*compose, "up", "-d", "--wait", env=env)
    report("first")
    assert questions() == ["first"]
    run(*compose, "up", "-d", "--wait", "--force-recreate", "mcp", env=env)
    report("second")
    assert questions() == ["first", "second"]

    run(*compose, "stop", "mcp", env=env)
    assert questions() == ["first", "second"]
    run(*compose, "rm", "-f", "mcp", env=env)
    run("docker", "volume", "rm", env["COMPOSE_PROJECT_NAME"] + "_logs")
    run(*compose, "up", "-d", "--wait", env=env)
    report("third")
    assert questions() == ["third"]


def check_analytics(compose, env, base):
    """Turn on analytics next to the gap log, then clear it as docs/analytics.md says."""
    # The level alone does nothing: the kit passes it on only with the file.
    run(*compose, "-f", str(WIKI / "compose.gaps.yml"), "up", "-d", "--wait",
        env=dict(env, WIKI_ANALYTICS="queries"))
    call(base, "wiki_search", {"query": "zzyzx"})
    gaps = [*compose, "-f", str(WIKI / "compose.gaps.yml")]
    compose = [*gaps, "-f", str(WIKI / "compose.analytics.yml")]

    def log(name="analytics"):
        out = run("bash", "-o", "pipefail", "-c", f'"$@" cp mcp:/logs/{name}.jsonl - | tar -xO', "bash", *compose, env=env)
        return [json.loads(line) for line in out.splitlines()]

    try:
        log()
    except RuntimeError:
        pass
    else:
        raise AssertionError("analytics log exists without compose.analytics.yml")

    run(*compose, "up", "-d", "--wait", env=env)
    text(call(base, "wiki_search", {"query": "zzyzx"}))
    text(call(base, "wiki_read", {"path": ARTICLE}))
    search, read = log()
    assert search["matches"] == 0 and "query" not in search, search
    assert read["read"] == [ARTICLE], read

    run(*compose, "up", "-d", "--wait", env=dict(env, WIKI_ANALYTICS="queries"))
    text(call(base, "wiki_search", {"query": "zzyzx"}))
    records = log()
    assert len(records) == 3 and records[2]["query"] == "zzyzx", records

    cid = run(*compose, "ps", "-q", "mcp", env=env)
    before = run("docker", "inspect", "-f", "{{.State.StartedAt}}", cid)
    reported = log("gaps")
    assert reported, "the gap log is empty"
    run("docker", "run", "--rm", "--network", "none", "-v", env["COMPOSE_PROJECT_NAME"] + "_logs:/logs",
        "busybox:1.37", "truncate", "-s", "0", "/logs/analytics.jsonl")
    text(call(base, "wiki_read", {"path": ARTICLE}))
    assert [r["tool"] for r in log()] == ["wiki_read"], log()
    assert log("gaps") == reported
    assert run("docker", "inspect", "-f", "{{.State.StartedAt}}", cid) == before


def check_files(compose, env, base, proxy, proxy_env, work, image, document):
    """Turn on images, then documents, and change the secret as docs/deploy.md says."""
    files = "http://127.0.0.1:" + proxy_env["PROXY_FILES_PORT"]
    try:
        fetch(files)
    except OSError:
        pass
    else:
        raise AssertionError("the file port is open without compose.files.yml")
    assert "/files/" not in text(call(base, "wiki_read", {"path": ARTICLE}))

    # The kit reads ./secrets/files-secret; the smoke keeps it out of the tree.
    secret = work / "files-secret"
    (work / "files.yml").write_text(f"secrets:\n  files-secret:\n    file: {secret}\n")
    sudo = "" if os.geteuid() == 0 else "sudo -n "

    def new_secret():
        run("bash", "-ec", f"""
            (umask 077 && openssl rand -hex 32 > files-secret.new)
            {sudo}install -o {SYNC_UID} -g {SYNC_UID} -m 0400 files-secret.new {secret}
            rm files-secret.new
        """, cwd=work)

    new_secret()
    run(*proxy, "-f", str(PROXY / "compose.files.yml"), "up", "-d", "--wait", env=proxy_env)
    compose = [*compose, "-f", str(WIKI / "compose.files.yml"), "-f", str(work / "files.yml")]
    env = dict(env, WIKI_FILES_ORIGIN=FILES_ORIGIN)
    run(*compose, "up", "-d", "--wait", env=env)
    old = image_path(base, FILES_ORIGIN)
    assert fetch(files + old) == (200, "image/png", image)
    assert "Download:" not in text(call(base, "wiki_read", {"path": ARTICLE}))

    env["WIKI_SERVE_DOCUMENTS"] = "true"
    run(*compose, "up", "-d", "--wait", env=env)
    old_document = document_path(base, FILES_ORIGIN)
    assert download(files + old_document) == (200, Path(DOCUMENT).name, document)
    assert fetch(files + old) == (200, "image/png", image)
    # The document is larger than 1 MB. The limit does not concern images.
    run(*compose, "up", "-d", "--wait", env=dict(env, WIKI_DOCUMENTS_MAX_MB="1"))
    page = text(call(base, "wiki_read", {"path": ARTICLE}))
    assert "Download: [report.xlsx]" in page and readable(DOCUMENT) not in page, page[-900:]
    assert fetch(files + old_document)[0] == 404
    # Turning documents off closes the links already given, images stay.
    run(*compose, "up", "-d", "--wait", env=dict(env, WIKI_SERVE_DOCUMENTS="false"))
    assert fetch(files + old_document)[0] == 404
    assert fetch(files + old) == (200, "image/png", image)

    new_secret()
    run(*compose, "up", "-d", "--force-recreate", "--wait", "mcp", env=env)
    assert fetch(files + old)[0] == 404 and fetch(files + old_document)[0] == 404
    new, new_document = image_path(base, FILES_ORIGIN), document_path(base, FILES_ORIGIN)
    assert new != old and fetch(files + new) == (200, "image/png", image)
    assert new_document != old_document and download(files + new_document)[2] == document

    logs = run(*compose, "logs", "--no-color", "mcp", env=env)
    assert not [p for p in (old, new, old_document, new_document) if p.split("/")[3] in logs], logs


def give_to_sync_user(path):
    path.chmod(0o400)
    if os.geteuid() == 0:
        os.chown(path, SYNC_UID, SYNC_UID)
    else:
        run("sudo", "-n", "chown", f"{SYNC_UID}:{SYNC_UID}", str(path))


def prepare(work, image):
    work.chmod(0o755)
    bare, clone = work / "repo.git", work / "clone"
    run("git", "init", "-q", "--bare", "-b", "main", str(bare))
    shutil.copytree(ROOT / "testdata/wiki", clone)
    picture, document = add_image(clone), add_document(clone, 1 << 20)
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
    # needs safe.directory. An operator's remote repository does not.
    # git-sync writes GITSYNC_GIT_CONFIG into its private global config,
    # which the local upload-pack also reads.
    (work / "override.yml").write_text(f"""
services:
  git-sync:
    environment:
      GITSYNC_GIT_CONFIG: "safe.directory:*"
    volumes:
      - {bare}:/repo:ro
  dependent:
    image: {image}
    profiles: [dependent]
    command: ["--healthcheck", "--addr", "mcp:8080"]
    depends_on:
      mcp:
        condition: service_healthy
secrets:
  git-token:
    file: {token}
""")
    return bare, clone, picture, document


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return str(s.getsockname()[1])


def check(image, work):
    bare, clone, picture, document = prepare(work, image)
    name, tag = image.rsplit(":", 1)
    proxy, proxy_env, port = proxy_kit(work)
    slug = "smoke-" + uuid.uuid4().hex[:8]
    base = f"http://127.0.0.1:{port}/{slug}"
    env = dict(os.environ, COMPOSE_PROJECT_NAME="smoke-deploy-" + uuid.uuid4().hex[:8],
               WIKI_REPO="file:///repo", WIKI_REF="main", WIKI_SYNC_PERIOD="1s",
               WIKI_WEB_URL="https://git.example.invalid/wiki/blob",
               WIKI_SLUG=slug, PROXY_NETWORK=proxy_env["PROXY_NETWORK"],
               WIKI_GIT_USERNAME="smoke", MCP_IMAGE=name, MCP_VERSION=tag)
    env.pop("COMPOSE_FILE", None)
    for key in ("WIKI_ANALYTICS", "WIKI_SERVE_DOCUMENTS", "WIKI_DOCUMENTS_MAX_MB"):
        env.pop(key, None)
    compose = ["docker", "compose", "--project-directory", str(WIKI), "--env-file", os.devnull,
               "-f", str(WIKI / "compose.yml"), "-f", str(WIKI / "compose.https.yml"),
               "-f", str(work / "override.yml")]
    check_config()
    try:
        # The proxy goes first: it creates the network.
        run(*proxy, "up", "-d", "--wait", env=proxy_env)
        address = run(*proxy, "port", "proxy", "8080", env=proxy_env)
        assert address == f"127.0.0.1:{port}", address
        started = time.monotonic()
        # The dependent service asks once, so it succeeds only if Compose
        # started it after mcp was ready.
        run(*compose, "run", "--rm", "dependent", env=env)
        run(*compose, "up", "-d", "--wait", env=env)
        cid = run(*compose, "ps", "-q", "mcp", env=env)
        ports = json.loads(run("docker", "inspect", "-f", "{{json .NetworkSettings.Ports}}", cid))
        assert not any(ports.values()), f"MCP port is published: {ports}"
        tools = run(*compose, "exec", "-T", "git-sync", "curl", "-fsS", "http://mcp:8080/mcp",
                    "-H", "Content-Type: application/json", "-H", "Accept: application/json, text/event-stream",
                    "-H", "MCP-Protocol-Version: 2025-11-25",
                    "-d", '{"jsonrpc":"2.0","id":1,"method":"tools/list"}', env=env)
        assert {"wiki_overview", "wiki_read", "wiki_search"} == {
            tool["name"] for tool in json.loads(tools)["result"]["tools"]}, tools

        assert healthz(base) == 200
        print(f"ready {time.monotonic() - started:.1f}s after up")

        assert "Отчёты и сравнение площадок" in text(call(base, "wiki_read", {"path": ARTICLE}))
        # WIKI_REF names the branch both for git-sync and for page links.
        link = f"URL: https://git.example.invalid/wiki/blob/main/{ARTICLE}\n"
        assert link in text(call(base, "wiki_read", {"path": ARTICLE}))
        # LiteLLM reaches the container by the host's IP, not by localhost.
        assert "Отчёты" in text(call(base, "wiki_read", {"path": ARTICLE}, host="192.0.2.10:8080"))
        hidden = call(base, "wiki_read", {"path": ".git"})
        assert "error" in hidden or hidden["result"].get("isError"), hidden

        cid = run(*compose, "ps", "-q", "mcp", env=env)
        assert run("docker", "inspect", "-f", "{{.State.Health.Status}}", cid) == "healthy"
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

        index = clone / "index.md"
        good = index.read_text()
        assert "okf_version" in good
        index.write_text(good.replace("okf_version", "no_version"))
        git(clone, "commit", "-q", "-am", "break OKF")
        git(clone, "push", "-q", str(bare), "main")
        wait_health(cid, "unhealthy")
        assert healthz(base) == 503
        try:
            run(*compose, "run", "--rm", "dependent", env=env)
        except RuntimeError as err:
            assert "unhealthy" in str(err), err
        else:
            raise AssertionError("dependent service started while mcp was unhealthy")
        index.write_text(good)
        git(clone, "commit", "-q", "-am", "restore OKF")
        git(clone, "push", "-q", str(bare), "main")
        wait_health(cid, "healthy")

        assert run(*compose, "ps", "-q", "mcp", env=env) == cid
        assert run("docker", "inspect", "-f", "{{.State.StartedAt}} {{.RestartCount}}", cid) == before

        volumes = run("docker", "volume", "ls", "-q", "--filter",
                      "label=com.docker.compose.project=" + env["COMPOSE_PROJECT_NAME"]).split()
        assert volumes == [env["COMPOSE_PROJECT_NAME"] + "_wiki"], volumes
        check_gaps(compose, env, base)
        check_analytics(compose, env, base)
        check_files(compose, env, base, proxy, proxy_env, work, picture, document)
    except BaseException:
        print(run(*compose, "logs", "--no-color", "--tail", "80", env=env), file=sys.stderr)
        raise
    finally:
        # With the gap log file, so that down also removes its volume.
        compose += ["-f", str(WIKI / "compose.gaps.yml")]
        subprocess.run([*compose, "down", "-v", "--remove-orphans"], env=env, capture_output=True, timeout=120)
        subprocess.run([*proxy, "down", "-v"], env=proxy_env, capture_output=True, timeout=60)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        check(sys.argv[1], Path(tmp))
    print("Deploy kit, git-sync delivery, health states, closed port, gap log, analytics log, signed images and documents, token secret, proxy and Host check OK")
