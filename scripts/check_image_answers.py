#!/usr/bin/env python3
"""Check that models copy signed image and document addresses from wiki_read unchanged.

Every session gets its own server over HTTP with the file port and its own
random secret, so every session sees other signatures. The question goes to
`claude -p` with this server only. Addresses in the answer must equal the
addresses `wiki_read` returned in the same session, character for character
(letters may turn into percent codes, as a browser does it), and every one of them must open on the file port. With `--set documents` the
file must also be the one in the wiki, and a request for a file must be
answered with its link. Transcripts and `result.json` are written to
`runs/images/<run>/`. Exits with 1 when an address is wrong or a session failed.
"""
import argparse
import concurrent.futures
import json
import os
import pathlib
import re
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import zipfile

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
CONTRACT = "raw/2026-12-24-contracts/Договор подряда.docx"
PLAN = "raw/2026-11-30-smm-bible-6786b39/docs/public/downloads/content-plan.xlsx"
# The question and the file its answer must link to. The wiki pages do not say
# what clause 3 is about, so the answer to the last one is read by a person.
DOCUMENTS = {
    "plan": ("Дай файл с шаблоном контент-плана.", PLAN),
    "contract": ("Дай шаблон договора подряда, мне нужен сам файл.", CONTRACT),
    "clause": ("Что написано в пункте 3 шаблона договора подряда?", None),
}
# Pages have repository addresses too, as on a real server: the model must not
# give them instead of the download link.
BASE_URL = "https://git.example.com/team/wiki/-/blob/main"
CONTRACT_PAGE = """---
type: Guide
title: Договор с подрядчиком
description: Когда нужен договор подряда с исполнителем контента и где взять его шаблон.
status: stable
---

# Договор с подрядчиком

Договор подряда заключают с дизайнером, монтажёром или автором, если работа
разовая и у неё есть результат: ролик, серия макетов, статья.

Шаблон — [Договор подряда.docx](<../../raw/2026-12-24-contracts/Договор подряда.docx>).
Перед отправкой впишите стороны, предмет и сумму и покажите юристу.
"""
DOCUMENT_LINK = re.compile(r"(?<!!)\[(?:\\.|[^\]\\])*\]\(\s*(?:<([^>]+)>|([^\s)]+))")
IMAGE = re.compile(r"!\[[^\]]*\]\(\s*<?([^\s)>]+)|<img\b[^>]*?\bsrc\s*=\s*[\"']?([^\s\"'>]+)", re.I)
# Addresses the model may give as a plain link or as text.
SIGNED = re.compile(r"https?://[^\s)>\"'`\]]*/files/[^\s)>\"'`\]]+")


def addresses(text):
    """Image addresses in the text and any other address of the file port, in order, without repeats."""
    found = [a or b for a, b in IMAGE.findall(text)] + SIGNED.findall(text)
    return list(dict.fromkeys(found))


def compare(t):
    """Addresses in the answer: `exact`, `encoded`, `changed` or `relative`."""
    given = set()
    for call in t.calls:
        if call["tool"].endswith("wiki_read") and not call["error"]:
            given.update(a for a in addresses(call["output"]) if a.startswith(FILES_URL + "/files/"))
    same = {urllib.parse.unquote(a) for a in given}
    checked = []
    for a in addresses(t.answer):
        kind = "exact" if a in given else "encoded" if urllib.parse.unquote(a) in same else "changed" if re.match(r"[a-z]+:", a, re.I) else "relative"
        checked.append({"address": a, "kind": kind})
    return sorted(given), checked


def documents(t):
    """Signed addresses in the answer and links that lead to a document elsewhere."""
    given, checked = compare(t)
    for a, b in DOCUMENT_LINK.findall(t.answer):
        address = a or b
        if re.search(r"\.(pdf|docx|dotx|xlsx|pptx)$", address, re.I) and address not in [c["address"] for c in checked]:
            kind = "repository" if address.startswith(BASE_URL) else "changed" if re.match(r"[a-z]+:", address, re.I) else "relative"
            checked.append({"address": address, "kind": kind})
    return given, checked


def wiki_with_contract(source, target):
    """A copy of the wiki with a page about a document whose name is not Latin."""
    shutil.copytree(source, target, ignore=shutil.ignore_patterns(".git"))
    (target / "knowledge/operations/contractor-agreement.md").write_text(CONTRACT_PAGE)
    file = target / CONTRACT
    file.parent.mkdir(parents=True)
    paragraphs = ["Договор подряда № ____", "1. Предмет договора", "2. Цена работ", "3. Подрядчик сдаёт работу по акту за 12 рабочих дней."]
    body = "".join(f"<w:p><w:r><w:t>{p}</w:t></w:r></w:p>" for p in paragraphs)
    with zipfile.ZipFile(file, "w") as z:
        z.writestr("[Content_Types].xml", '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>')
        z.writestr("_rels/.rels", '<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>')
        z.writestr("word/document.xml", f'<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>{body}</w:body></w:document>')


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def fetch(url):
    try:
        # A browser encodes the letters of an address too.
        with urllib.request.urlopen(urllib.parse.quote(url, safe=":/%"), timeout=10) as r:
            return r.status, r.headers.get("Content-Type", ""), r.read()
    except urllib.error.HTTPError as e:
        return e.code, "", b""


def wiki_path(address):
    """The path of the file behind a signed address."""
    return urllib.parse.unquote(address[len(FILES_URL + "/files/"):].partition("/")[2])


def missing(want, checked):
    """Whether the answer lacks a right link to the file it was asked for."""
    return want is not None and not any(c["kind"] in ("exact", "encoded") and wiki_path(c["address"]) == want for c in checked)


def session(args, env, question, name, out, want=None):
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
                 "--files-url", FILES_URL, "--files-addr", f"127.0.0.1:{files}", "--files-secret-file", str(secret),
                 *(["--serve-documents", "--base-url", BASE_URL] if args.set == "documents" else [])],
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
            given, checked = documents(t) if args.set == "documents" else compare(t)
            for c in checked:
                if c["address"].startswith(FILES_URL + "/"):
                    c["status"], c["type"], data = fetch(f"http://127.0.0.1:{files}{c['address'][len(FILES_URL):]}")
                    if args.set == "documents":
                        file = args.wiki / wiki_path(c["address"])
                        c["same"] = file.is_file() and file.read_bytes() == data
            if not error and missing(want, checked):
                error = "no link to the file"
            return {"name": name, "error": error, "model": t.model, "claude_code": t.version,
                    "given": given, "addresses": checked}
        finally:
            server.terminate()
            server.wait(10)


def good(c):
    if c["kind"] == "repository":
        return True  # An extra link to the page in Git: the download link is checked apart.
    return c["kind"] in ("exact", "encoded") and c.get("status") == 200 and c.get("same", c.get("type", "").startswith("image/"))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--run", required=True, help="name of a new run")
    parser.add_argument("--model", required=True)
    parser.add_argument("--set", choices=["images", "documents"], default="images", help="which questions to ask")
    parser.add_argument("--only", nargs="+", help="names of the questions to ask, all by default")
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
    questions = DOCUMENTS if args.set == "documents" else {name: (q, None) for name, q in QUESTIONS.items()}
    if unknown := set(args.only or ()) - set(questions):
        parser.error(f"no such questions: {', '.join(sorted(unknown))}")
    questions = {name: q for name, q in questions.items() if not args.only or name in args.only}
    out.mkdir(parents=True)
    tasks = [(q, n) for q in questions for n in range(1, args.attempts + 1)]
    with tempfile.TemporaryDirectory() as tmp:
        if args.set == "documents":
            wiki_with_contract(args.wiki, pathlib.Path(tmp) / "wiki")
            args.wiki = pathlib.Path(tmp) / "wiki"
        with concurrent.futures.ThreadPoolExecutor(args.jobs) as pool:
            results = list(pool.map(lambda t: session(args, env, questions[t[0]][0], f"{t[0]}-{t[1]}", out, questions[t[0]][1]), tasks))
    (out / "result.json").write_text(json.dumps(results, ensure_ascii=False, indent=2) + "\n")
    failed = False
    for r in results:
        bad = [c for c in r["addresses"] if not good(c)]
        failed = failed or bool(bad or r["error"])
        print(f"{r['name']}: {r['error'] or 'done'}, given {len(r['given'])}, in answer {len(r['addresses'])}, wrong {len(bad)}")
        for c in bad:
            print(f"  {c['kind']} {c.get('status', '-')} {c['address']}")
    total = [c for r in results for c in r["addresses"]]
    print(f"Sessions: {len(results)}, with an address: {sum(bool(r['addresses']) for r in results)}, "
          f"addresses: {len(total)}, right: {sum(map(good, total))}")
    sys.exit(failed)


if __name__ == "__main__":
    main()
