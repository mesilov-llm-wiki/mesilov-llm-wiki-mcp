"""Check deploy/proxy: several wikis behind one port, one token, TLS and the file port.

Usage: python3 scripts/smoke_proxy.py <mcp-image>

Needs Docker with Compose v2, Git, OpenSSL and passwordless sudo (or root).
Publishes the proxy on 127.0.0.1 only.
"""
import json
import os
from pathlib import Path
import shutil
import ssl
import subprocess
import sys
import tempfile
import time
import uuid
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import Request, urlopen

from smoke_deploy import (AUTH, DOCUMENT, IMAGE, PROXY, ROOT, WIKI, add_document, add_image, document_path,
                          download, fetch, git, give_to_sync_user, image_path, proxy_kit, run)

SERVER_NAME = "wiki.example.internal"


def status(url, headers=AUTH, context=None):
    try:
        with urlopen(Request(url, headers=headers), timeout=10, context=context) as response:
            return response.status
    except HTTPError as err:
        return err.code


def overview(url, context=None):
    body = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "wiki_overview", "arguments": {}}}
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
               "MCP-Protocol-Version": "2025-11-25", **AUTH}
    with urlopen(Request(url + "/mcp", json.dumps(body).encode(), headers), timeout=10, context=context) as response:
        return json.load(response)["result"]["content"][0]["text"]


def bare_wiki(work, name):
    """A repository whose index names the wiki, so an answer shows where it came from."""
    bare, clone = work / f"{name}.git", work / f"{name}-clone"
    run("git", "init", "-q", "--bare", "-b", "main", str(bare))
    shutil.copytree(ROOT / "testdata/wiki", clone)
    index = clone / "index.md"
    index.write_text(index.read_text() + f"\nmarker-{name}\n")
    # Unlike in the other wikis, and long enough to break off a download.
    picture = add_image(clone, os.urandom(32 << 20) if name.startswith("hr-") else name.encode())
    document = add_document(clone, 32 << 20 if name.startswith("hr-") else 1000)
    git(clone, "init", "-q", "-b", "main")
    git(clone, "add", "-A")
    git(clone, "commit", "-q", "-m", "wiki")
    git(clone, "push", "-q", str(bare), "main")
    run("chmod", "-R", "a+rX", str(bare))
    return bare, picture, document


class Wiki:
    """One wiki in its own directory, as docs/deploy.md tells to install it."""

    def __init__(self, work, image, proxy_env, name, slug=None):
        self.slug = slug or f"{name}-{uuid.uuid4().hex[:8]}"
        self.dir = work / f"{name}-{uuid.uuid4().hex[:8]}"
        self.dir.mkdir()
        for path in WIKI.glob("compose*.yml"):
            shutil.copy(path, self.dir)
        secret = self.dir / "secrets/files-secret"
        secret.parent.mkdir()
        secret.write_text(uuid.uuid4().hex + "\n")
        give_to_sync_user(secret)
        self.origin = f"https://{SERVER_NAME}:{proxy_env['PROXY_FILES_PORT']}"
        bare, self.picture, self.document = bare_wiki(work, self.dir.name)
        (self.dir / "override.yml").write_text(f"""
services:
  git-sync:
    environment:
      GITSYNC_GIT_CONFIG: "safe.directory:*"
    volumes:
      - {bare}:/repo:ro
""")
        repository, tag = image.rsplit(":", 1)
        (self.dir / ".env").write_text(f"""
COMPOSE_FILE=compose.yml:compose.gaps.yml:compose.files.yml:override.yml
WIKI_SLUG={self.slug}
WIKI_REPO=file:///repo
WIKI_REF=main
MCP_IMAGE={repository}
MCP_VERSION={tag}
PROXY_NETWORK={proxy_env["PROXY_NETWORK"]}
WIKI_FILES_ORIGIN={self.origin}
WIKI_SERVE_DOCUMENTS=true
""")
        self.env = {k: v for k, v in os.environ.items()
                    if not k.startswith(("WIKI_", "MCP_", "COMPOSE_", "PROXY_"))}

    def compose(self, *args):
        return run("docker", "compose", *args, env=self.env, cwd=self.dir)

    def up(self, *args):
        self.compose("up", "-d", "--wait", *args)

    def down(self):
        subprocess.run(["docker", "compose", "down", "-v"], env=self.env, cwd=self.dir,
                       capture_output=True, timeout=120)

    def started(self):
        return run("docker", "inspect", "-f", "{{.State.StartedAt}}", self.compose("ps", "-q", "mcp"))


def certificate(work):
    """A private CA and a certificate for the proxy, readable by its user."""
    ca, key, csr, crt = work / "ca.crt", work / "tls.key", work / "tls.csr", work / "tls.crt"
    run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2", "-subj", "/CN=smoke-ca",
        "-addext", "keyUsage=critical,keyCertSign", "-keyout", str(work / "ca.key"), "-out", str(ca))
    run("openssl", "req", "-newkey", "rsa:2048", "-nodes", "-subj", "/CN=smoke", "-keyout", str(key), "-out", str(csr))
    extensions = work / "tls.ext"
    extensions.write_text(f"subjectAltName=DNS:{SERVER_NAME},IP:127.0.0.1\nauthorityKeyIdentifier=keyid\n")
    run("openssl", "x509", "-req", "-in", str(csr), "-CA", str(ca), "-CAkey", str(work / "ca.key"),
        "-CAcreateserial", "-days", "2", "-extfile", str(extensions), "-out", str(crt))
    give_to_sync_user(key)
    give_to_sync_user(crt)
    # Python sends no server name to an IP address, like LiteLLM does.
    return ssl.create_default_context(cafile=str(ca))


def check_no_token(proxy, env):
    for token in (None, ""):
        bad = {k: v for k, v in env.items() if k != "PROXY_TOKEN"}
        if token is not None:
            bad["PROXY_TOKEN"] = token
        result = subprocess.run([*proxy, "up", "-d"], env=bad, capture_output=True, text=True, timeout=60)
        assert result.returncode and "PROXY_TOKEN" in result.stderr, result


def check_files(base, files, hr, sales):
    """The file port gives files by signature only. Returns the paths of the image and the document of hr."""
    paths = {wiki: image_path(f"{base}/{wiki.slug}", wiki.origin) for wiki in (hr, sales)}
    for wiki, path in paths.items():
        assert fetch(files + path) == (200, "image/png", wiki.picture), path
    signed = paths[hr]
    assert fetch(files + signed, method="HEAD") == (200, "image/png", b"")
    signature = signed.split("/")[3]
    # Every wiki has its own secret, so a signature opens nothing in another one.
    for path in [paths[sales].replace(sales.slug, hr.slug), signed.replace(signature, "0" * 32),
                 signed.replace(signature, signature.upper()), signed.replace(signature, signature[:-1]),
                 "/", f"/{hr.slug}/mcp", f"/{hr.slug}/healthz", f"/{hr.slug}/files/../mcp",
                 f"/{hr.slug}/files/{signature}/../../healthz", f"/{hr.slug}/files/{signature}/%2e%2e/%2e%2e/healthz"]:
        for headers in [{}, AUTH]:
            assert fetch(files + path, headers)[0] == 404, (path, headers)
    assert fetch(files + signed, method="POST")[0] == 404
    assert status(base + signed, {}) == 401
    assert status(base + signed) == 404

    documents = {wiki: document_path(f"{base}/{wiki.slug}", wiki.origin) for wiki in (hr, sales)}
    for wiki, path in documents.items():
        assert download(files + path) == (200, Path(DOCUMENT).name, wiki.document), path
    document = documents[hr]
    assert download(files + document, {"Range": "bytes=1000-"}) == (206, Path(DOCUMENT).name, hr.document[1000:])
    for path in [documents[sales].replace(sales.slug, hr.slug), document.replace(document.split("/")[3], signature)]:
        assert fetch(files + path)[0] == 404, path
    assert status(base + document, {}) == 401
    return signed, document


def check_files_log(proxy, env, files, signed, document, hr, context):
    """TLS on the file port, and no signature in the log when something fails."""
    files = files.replace("http:", "https:")
    assert fetch(files + signed, context=context) == (200, "image/png", hr.picture)
    assert fetch(files.replace("https:", "http:") + signed)[0] == 400
    for path in (signed, document):
        with urlopen(files + path, timeout=10, context=context) as response:
            response.read(1000)
    hr.compose("stop", "mcp")
    assert fetch(files + signed, context=context)[0] == 502 and fetch(files + document, context=context)[0] == 502
    want = ["aborting with incomplete response", f"/{hr.slug}/files/REDACTED"]
    deadline = time.monotonic() + 20
    while not all(line in (log := run(*proxy, "logs", "--no-color", "proxy", env=env)) for line in want):
        assert time.monotonic() < deadline, log
        time.sleep(0.5)
    aborted = [line for line in log.splitlines() if want[0] in line]
    assert all(f'"X-Forwarded-Prefix":["/{hr.slug}"]' in line for line in aborted), aborted
    for secret in [signed.split("/")[3], Path(IMAGE).stem, signed.rsplit("/", 1)[1],
                   document.split("/")[3], Path(DOCUMENT).stem, quote("Договор")]:
        assert secret not in log, log


def check(image, work):
    work.chmod(0o755)
    proxy, env, port = proxy_kit(work)
    base = f"http://127.0.0.1:{port}"
    files = f"http://127.0.0.1:{env['PROXY_FILES_PORT']}"
    hr, sales, late = (Wiki(work, image, env, name) for name in ("hr", "sales", "late"))
    twin = Wiki(work, image, env, "twin", slug=hr.slug)
    wikis = [hr, sales, late, twin]
    try:
        check_no_token(proxy, env)
        run(*proxy, "up", "-d", "--wait", env=env)
        hr.up()
        sales.up()

        for path in [f"/{hr.slug}/mcp", f"/{hr.slug}/healthz", f"/{sales.slug}/healthz", "/none/healthz", "/", "/x"]:
            for headers in [{}, {"Authorization": "Bearer wrong"}, {"Authorization": "Bearer "},
                            {"Authorization": AUTH["Authorization"].removeprefix("Bearer ")}]:
                assert status(base + path, headers) == 401, (path, headers)
        for path in ["/", f"/{hr.slug}", f"/{hr.slug}/other", f"/{hr.slug}/mcp/x", f"/{hr.slug.upper()}/healthz",
                     f"/{hr.slug}.example/healthz"]:
            assert status(base + path) == 404, path
        assert status(base + "/none/healthz") == 502

        def routed(context=None, base=base):
            for wiki in (hr, sales):
                assert status(f"{base}/{wiki.slug}/healthz", context=context) == 200, wiki.slug
                answer = overview(f"{base}/{wiki.slug}", context)
                assert f"marker-{wiki.dir.name}" in answer, answer[:300]

        routed()

        # The kit without compose.files.yml publishes the MCP port only.
        try:
            fetch(files)
        except OSError:
            pass
        else:
            raise AssertionError("the file port is open without compose.files.yml")
        proxy += ["-f", str(PROXY / "compose.files.yml")]
        run(*proxy, "up", "-d", "--wait", env=env)
        address = run(*proxy, "port", "proxy", "8082", env=env)
        assert address == f"127.0.0.1:{env['PROXY_FILES_PORT']}", address
        routed()
        signed, document = check_files(base, files, hr, sales)

        # A second wiki must not answer for a name that is already taken.
        try:
            twin.up()
        except RuntimeError as err:
            assert "already in use" in str(err), err
        else:
            raise AssertionError("two wikis started under one name")
        routed()

        before = hr.started(), sales.started(), run(*proxy, "ps", "-q", "proxy", env=env)
        late.up()
        assert f"marker-{late.dir.name}" in overview(f"{base}/{late.slug}")
        late.up("--force-recreate", "mcp")
        assert status(f"{base}/{late.slug}/healthz") == 200
        late.down()
        assert status(f"{base}/{late.slug}/healthz") == 502
        routed()
        assert before == (hr.started(), sales.started(), run(*proxy, "ps", "-q", "proxy", env=env))

        volumes = run("docker", "volume", "ls", "-q").split()
        assert {hr.dir.name + "_logs", sales.dir.name + "_logs"} <= set(volumes), volumes

        context = certificate(work)
        (work / "certificate.yml").write_text(f"""
secrets:
  tls-crt:
    file: {work / "tls.crt"}
  tls-key:
    file: {work / "tls.key"}
""")
        proxy += ["-f", str(PROXY / "compose.tls.yml"), "-f", str(work / "certificate.yml")]
        env["PROXY_SERVER_NAME"] = SERVER_NAME
        run(*proxy, "up", "-d", "--wait", env=env)
        secure = f"https://127.0.0.1:{port}"
        routed(context, secure)
        assert status(f"{secure}/{hr.slug}/healthz", {}, context) == 401
        assert status(f"{base}/{hr.slug}/healthz") == 400
        check_files_log(proxy, env, files, signed, document, hr, context)
    except BaseException:
        print(run(*proxy, "logs", "--no-color", "--tail", "40", env=env), file=sys.stderr)
        raise
    finally:
        for wiki in wikis:
            wiki.down()
        subprocess.run([*proxy, "down", "-v"], env=env, capture_output=True, timeout=60)


if __name__ == "__main__":
    started = time.monotonic()
    with tempfile.TemporaryDirectory() as tmp:
        check(sys.argv[1], Path(tmp).resolve())
    print(f"Proxy token, routing, unique names, independent wikis, TLS and the file port OK in {time.monotonic() - started:.0f}s")
