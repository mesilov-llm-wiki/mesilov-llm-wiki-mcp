#!/usr/bin/env python3
"""Check that models copy signed image addresses from wiki_read unchanged.

Every session gets its own server over HTTP with the file port and its own
random secret, so every session sees other signatures. The question goes to
`claude -p` with this server only. Addresses of images in the answer must equal
the addresses `wiki_read` returned in the same session, character for character,
and every one of them must open on the file port. Transcripts and `result.json`
are written to `runs/images/<run>/`. Exits with 1 when an address is wrong or
a session failed.
"""
import argparse
import concurrent.futures
import json
import os
import pathlib
import re
import secrets
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

import jtbd

ROOT = pathlib.Path(__file__).resolve().parents[1]
# The address is never resolved: the script opens the same path on loopback.
FILES_URL = "https://wiki-files.example.com:8444/hexlet"
# The answers are on knowledge/content/image-examples.md.
QUESTIONS = {
    "poster": "Как в вики описан плакат Тулуз-Лотрека «Мулен Руж» и чем он служит примером?",
    "chart": "Покажи график Минара о походе Наполеона из вики и объясни, что на нём видно.",
    "all": "Покажи все примеры изображений из вики с картинками и коротко объясни, какую работу выполняет каждое.",
}
IMAGE = re.compile(r"!\[[^\]]*\]\(\s*<?([^\s)>]+)|<img\b[^>]*?\bsrc\s*=\s*[\"']?([^\s\"'>]+)", re.I)
# Addresses the model may give as a plain link or as text.
SIGNED = re.compile(r"https?://[^\s)>\"'`\]]*/files/[^\s)>\"'`\]]+")


def addresses(text):
    """Image addresses in the text and any other address of the file port, in order, without repeats."""
    found = [a or b for a, b in IMAGE.findall(text)] + SIGNED.findall(text)
    return list(dict.fromkeys(found))


def compare(t):
    """Addresses in the answer: `exact`, `changed` or `relative`."""
    given = set()
    for call in t.calls:
        if call["tool"].endswith("wiki_read") and not call["error"]:
            given.update(a for a in addresses(call["output"]) if a.startswith(FILES_URL + "/files/"))
    checked = []
    for a in addresses(t.answer):
        kind = "exact" if a in given else "changed" if re.match(r"[a-z]+:", a, re.I) else "relative"
        checked.append({"address": a, "kind": kind})
    return sorted(given), checked


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def fetch(url):
    try:
        with urllib.request.urlopen(url, timeout=10) as r:
            return r.status, r.headers.get("Content-Type", "")
    except urllib.error.HTTPError as e:
        return e.code, ""


def session(args, env, question, name, out):
    """Ask one question and compare the addresses while the server is still running."""
    mcp, files = free_port(), free_port()
    with tempfile.TemporaryDirectory() as tmp:
        tmp = pathlib.Path(tmp)
        cwd = tmp / "cwd"
        cwd.mkdir()
        secret = tmp / "files-secret"
        secret.write_text(secrets.token_hex(32))
        config = tmp / "mcp.json"
        config.write_text(json.dumps({"mcpServers": {"wiki": {"type": "http", "url": f"http://127.0.0.1:{mcp}/mcp"}}}))
        with open(out / f"{name}.server.log", "wb") as log:
            server = subprocess.Popen(
                [str(args.binary.resolve()), "--transport", "http", "--addr", f"127.0.0.1:{mcp}", "--wiki", str(args.wiki.resolve()),
                 "--files-url", FILES_URL, "--files-addr", f"127.0.0.1:{files}", "--files-secret-file", str(secret)],
                stdout=log, stderr=log)
        try:
            for _ in range(100):
                try:
                    if fetch(f"http://127.0.0.1:{mcp}/healthz")[0] == 200:
                        break
                except OSError:
                    pass
                if server.poll() is not None:
                    return {"name": name, "error": "server exited", "given": [], "addresses": []}
                time.sleep(0.1)
            error = ""
            with open(out / f"{name}.jsonl", "wb") as stdout, open(out / f"{name}.stderr.txt", "wb") as stderr:
                try:
                    subprocess.run(
                        [args.claude, "-p", question, "--model", args.model, "--output-format", "stream-json", "--verbose",
                         "--no-session-persistence", "--setting-sources", "", "--strict-mcp-config", "--mcp-config", str(config),
                         "--tools", "", "--disable-slash-commands", "--allowedTools", ",".join(jtbd.MCP_TOOLS)],
                        cwd=cwd, stdin=subprocess.DEVNULL, stdout=stdout, stderr=stderr,
                        env={**os.environ, **env}, timeout=args.timeout, check=False)
                except subprocess.TimeoutExpired:
                    error = f"timeout after {args.timeout} s"
            events = []
            for line in (out / f"{name}.jsonl").read_text(errors="replace").splitlines():
                try:
                    events.append(json.loads(line))
                except ValueError:
                    pass
            t = jtbd.parse(events)
            if not error and (t.result.get("is_error") or not t.answer):
                error = "agent error"
            given, checked = compare(t)
            for c in checked:
                if c["address"].startswith(FILES_URL + "/"):
                    c["status"], c["type"] = fetch(f"http://127.0.0.1:{files}{c['address'][len(FILES_URL):]}")
            return {"name": name, "error": error, "model": t.model, "claude_code": t.version,
                    "given": given, "addresses": checked}
        finally:
            server.terminate()
            server.wait(10)


def good(c):
    return c["kind"] == "exact" and c.get("status") == 200 and c.get("type", "").startswith("image/")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--run", required=True, help="name of a new run")
    parser.add_argument("--model", required=True)
    parser.add_argument("--wiki", type=pathlib.Path, required=True, help="wiki with knowledge/content/image-examples.md")
    parser.add_argument("--binary", type=pathlib.Path, default=ROOT / "llm-wiki-mcp", help="built server")
    parser.add_argument("--attempts", type=int, default=5)
    parser.add_argument("--jobs", type=int, default=3)
    parser.add_argument("--timeout", type=int, default=600, help="seconds per session")
    parser.add_argument("--claude", default="claude")
    parser.add_argument("--provider", choices=["anthropic", *jtbd.PROVIDERS], default="anthropic")
    parser.add_argument("--env-file", type=pathlib.Path, default=pathlib.Path("~/.hermes/.env"),
                        help="where to find the provider key when it is not in the environment")
    parser.add_argument("--runs", type=pathlib.Path, default=ROOT / "runs/images")
    args = parser.parse_args()
    env, _ = jtbd.provider(args.provider, args.env_file.expanduser(), os.environ)
    out = args.runs / args.run
    out.mkdir(parents=True)
    tasks = [(q, n) for q in QUESTIONS for n in range(1, args.attempts + 1)]
    with concurrent.futures.ThreadPoolExecutor(args.jobs) as pool:
        results = list(pool.map(lambda t: session(args, env, QUESTIONS[t[0]], f"{t[0]}-{t[1]}", out), tasks))
    (out / "result.json").write_text(json.dumps(results, ensure_ascii=False, indent=2) + "\n")
    failed = False
    for r in results:
        bad = [c for c in r["addresses"] if not good(c)]
        failed = failed or bool(bad or r["error"])
        print(f"{r['name']}: {r['error'] or 'done'}, given {len(r['given'])}, in answer {len(r['addresses'])}, wrong {len(bad)}")
        for c in bad:
            print(f"  {c['kind']} {c.get('status', '-')} {c['address']}")
    total = [c for r in results for c in r["addresses"]]
    print(f"Sessions: {len(results)}, with an image: {sum(bool(r['addresses']) for r in results)}, "
          f"addresses: {len(total)}, right: {sum(map(good, total))}")
    sys.exit(failed)


if __name__ == "__main__":
    main()
