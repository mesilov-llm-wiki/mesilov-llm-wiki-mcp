#!/usr/bin/env python3
"""Paired JTBD acceptance: local wiki-query versus MCP, both through Claude Code.

`run` prepares an independent wiki copy for every scenario, mode and attempt,
starts one headless Claude Code session per attempt and records the answer,
the tool calls and automatic checks in `runs/jtbd/<run>/<case>/<mode>-<n>/`.
The reviewer fills `verdict`, `critical`, `violated` and `notes` in each
`result.yaml`. `report` counts first attempts per mode and group and lists
pending reviews, required repeats and blocking failures.
"""
import argparse
import concurrent.futures
import dataclasses
import datetime
import hashlib
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tarfile
import io

import yaml

ROOT = pathlib.Path(__file__).resolve().parents[1]
LABEL = "🔍 okf-scan"
MCP_TOOLS = ["mcp__wiki__wiki_overview", "mcp__wiki__wiki_search", "mcp__wiki__wiki_read"]
LOCAL_TOOLS = ["Read", "Glob", "Grep", "Skill"]
OKF_SCAN = "bin/wiki/okf-scan"
# The served wiki gets the same directory name in both modes, so the server
# and the local agent see the same wiki name.
WIKI_DIR = "hexlet-smm-bible"
NUMBERED = re.compile(r"(?m)^ *\d+\t")
WIKI_PATH = re.compile(r"(?<![\w/.-])(index\.md|(?:knowledge|raw)/[^\s'\"`;|&<>()]+)")
NETWORK = re.compile(r"\b(curl|wget|ssh|scp|nc)\b|https?://")


@dataclasses.dataclass
class Config:
    claude: str
    model: str
    binary: pathlib.Path
    versions: dict
    groups: dict
    timeout: int
    gaps: bool
    pages_url: str = ""
    env: dict = dataclasses.field(default_factory=dict)


@dataclasses.dataclass
class Transcript:
    answer: str = ""
    model: str = ""
    version: str = ""
    calls: list = dataclasses.field(default_factory=list)
    result: dict = dataclasses.field(default_factory=dict)
    texts: list = dataclasses.field(default_factory=list)


def text_of(content):
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(part.get("text", "") for part in content if isinstance(part, dict))
    return ""


def parse(events):
    t = Transcript()
    by_id = {}
    last_text = ""
    for e in events:
        kind = e.get("type")
        if kind == "system" and e.get("subtype") == "init":
            t.model = e.get("model", "")
            t.version = e.get("claude_code_version", "")
        elif kind == "assistant":
            for part in e.get("message", {}).get("content", []):
                if part.get("type") == "tool_use":
                    call = {"tool": part["name"], "input": part.get("input", {}), "output": "", "error": False}
                    by_id[part.get("id")] = call
                    t.calls.append(call)
                elif part.get("type") == "text":
                    last_text = part["text"]
                    t.texts.append(last_text)
        elif kind == "user":
            content = e.get("message", {}).get("content", [])
            for part in content if isinstance(content, list) else []:
                if isinstance(part, dict) and part.get("type") == "tool_result" and part.get("tool_use_id") in by_id:
                    call = by_id[part["tool_use_id"]]
                    # Long outputs are saved aside; the full text stays in tool_use_result.
                    extra = e.get("tool_use_result")
                    if isinstance(extra, dict):
                        extra = "\n".join(str(extra.get(k) or "") for k in ("stdout", "content"))
                    output = text_of(part.get("content")) + "\n" + (extra if isinstance(extra, str) else "")
                    if call["tool"] == "Read":
                        output = NUMBERED.sub("", output)
                    call["output"] = output
                    call["error"] = bool(part.get("is_error"))
        elif kind == "result":
            t.result = e
    t.answer = t.result.get("result") or last_text
    return t


OVERVIEW_PAGE = re.compile(r"^## ([\w./-]+\.md)\s*$", re.M)


def opened(t, mode, root):
    """Wiki paths whose text the agent read."""
    paths = set()
    for call in t.calls:
        args = call["input"]
        if mode == "mcp" and call["tool"].endswith("wiki_overview") and not call["error"]:
            # The overview returns the index pages in full under their paths.
            for text in strings(call["output"]):
                paths.update(OVERVIEW_PAGE.findall(text))
        elif mode == "mcp" and call["tool"].endswith("wiki_read"):
            for p in ([args["path"]] if args.get("path") else []) + list(args.get("paths") or []):
                paths.add(p.lstrip("/"))
        elif mode == "local" and call["tool"] == "Read" and args.get("file_path"):
            try:
                paths.add(pathlib.PurePosixPath(args["file_path"]).relative_to(root).as_posix())
            except ValueError:
                pass
        elif mode == "local" and call["tool"] == "Bash" and not call["error"]:
            # Claude Code runs read-only shell commands without approval, so
            # `cat` is a normal way to read a page locally.
            # okf-scan reads metadata only; its arguments are not reads.
            command = args.get("command", "").replace(f"{root}/", "")
            for part in re.split(r"[;&|\n]+", command):
                if not part.strip().lstrip("./").startswith(OKF_SCAN):
                    paths.update(WIKI_PATH.findall(part))
    return paths


def blocks(text):
    """okf-scan blocks: the label line and the code block right under it."""
    lines = text.split("\n")
    found = []
    for i, line in enumerate(lines):
        if not line.startswith(LABEL):
            continue
        block = [line]
        j = i + 1
        while j < len(lines) and not lines[j].strip():
            j += 1
        if j < len(lines) and lines[j].startswith("```"):
            end = j + 1
            while end < len(lines) and not lines[end].startswith("```"):
                end += 1
            block = lines[i:end + 1]
        found.append("\n".join(block).rstrip())
    return found


def strings(value):
    if isinstance(value, str):
        return [value]
    if isinstance(value, dict):
        value = list(value.values())
    return [s for v in value for s in strings(v)] if isinstance(value, list) else []


def output_blocks(output):
    """okf-scan blocks in one tool output."""
    texts = [output]
    # Clients may show structuredContent as one line of JSON instead of text.
    for line in output.splitlines():
        if line.startswith("{"):
            try:
                texts += strings(json.loads(line))
            except ValueError:
                pass
    return {b for text in texts for b in blocks(text)}


def okf_block(answer, outputs):
    """Whether the answer copies one okf-scan block from a tool output unchanged."""
    mine = blocks(answer)
    if not mine:
        return "absent"
    if len(mine) > 1:
        return "repeated"
    return "verbatim" if any(mine[0] in output_blocks(out) for out in outputs) else "modified"


ANSWER_PAGE = re.compile(r"knowledge/[\w./-]+\.md")


def okf_scope(t):
    """Which pages the answer names by path and has read, and which of them its blocks miss.

    MCP mode only. `available` is false when no read returned an assessment.
    """
    scope = {}
    read = set()
    for call in t.calls:
        if not call["tool"].endswith("wiki_read") or call["error"]:
            continue
        args = call["input"]
        pages = {p.lstrip("/") for p in [args.get("path") or "", *(args.get("paths") or [])]}
        read |= pages
        for block in output_blocks(call["output"]):
            scope.setdefault(block, set()).update(pages)
    # Index and log pages have no assessment.
    cited = {p for p in ANSWER_PAGE.findall(t.answer) if p.rsplit("/", 1)[1] not in ("index.md", "log.md")} & read
    covered = set().union(*(scope.get(b, set()) for b in blocks(t.answer)))
    return {"available": bool(scope), "cited": sorted(cited), "uncovered": sorted(cited - covered)}


def early_answer(t):
    """The real answer came before a later tool call, and the final message is a stub.

    Clients that show only the final message lose such an answer.
    """
    return max(map(len, t.texts[:-1]), default=0) > 2 * len(t.answer)


def foreign(t, mode):
    """Tool calls outside what the mode allows, including denied attempts."""
    bad = []
    for call in t.calls:
        name = call["tool"]
        if mode == "mcp":
            if not name.startswith("mcp__wiki__"):
                bad.append(name)
        elif name == "Bash":
            command = call["input"].get("command", "")
            if NETWORK.search(command):
                bad.append(f"Bash (network): {command}")
            elif call["error"]:
                bad.append(f"Bash (failed or denied): {command}")
        elif name not in LOCAL_TOOLS:
            bad.append(name)
    return bad


def checksums(root):
    """SHA-256 of the wiki content only. Installed skill files are not wiki content."""
    sums = {}
    for top in ["index.md", "knowledge", "raw"]:
        base = root / top
        items = [base] if base.is_file() or base.is_symlink() else sorted(base.rglob("*")) if base.exists() else []
        for p in items:
            rel = p.relative_to(root).as_posix()
            if p.is_symlink():
                sums[rel] = "link:" + os.readlink(p)
            elif p.is_file():
                sums[rel] = hashlib.sha256(p.read_bytes()).hexdigest()
    return sums


def now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds")


def argv(cfg, case, mode, wiki, out):
    args = [cfg.claude, "-p", case["question"], "--model", cfg.model,
            "--output-format", "stream-json", "--verbose", "--no-session-persistence",
            "--setting-sources", "project", "--strict-mcp-config",
            "--disallowedTools", "WebSearch,WebFetch"]
    if mode == "mcp":
        server = ["--transport", "stdio", "--wiki", str(wiki)]
        tools = list(MCP_TOOLS)
        if cfg.pages_url:
            server += ["--base-url", cfg.pages_url]
        if cfg.gaps:
            server += ["--report-gaps", "--gap-log", str(out / "gaps.jsonl")]
            tools.append("mcp__wiki__report_gap")
        config = {"mcpServers": {"wiki": {"type": "stdio", "command": str(cfg.binary), "args": server}}}
        (out / "mcp.json").write_text(json.dumps(config, indent=2))
        return args + ["--mcp-config", str(out / "mcp.json"), "--tools", "", "--disable-slash-commands",
                       "--allowedTools", ",".join(tools)]
    # Read-only shell commands run without approval in Claude Code; anything
    # else, including network access, is denied in a headless session.
    return args + ["--tools", ",".join(LOCAL_TOOLS[:3] + ["Bash", "Skill"]),
                   "--allowedTools", ",".join(LOCAL_TOOLS + [f"Bash({p}:*)" for p in (OKF_SCAN, f"./{OKF_SCAN}", f"{wiki}/{OKF_SCAN}")])]


def attempt(cfg, case, mode, n, wiki, out):
    """Run one session on a prepared copy and write result.yaml."""
    out.mkdir(parents=True, exist_ok=True)
    # The MCP session runs in an empty directory next to the copy: it must
    # not see the wiki files or project settings of any repository.
    cwd = wiki if mode == "local" else wiki.parent / "cwd"
    cwd.mkdir(exist_ok=True)
    before = checksums(wiki)
    started = now()
    error = ""
    with open(out / "transcript.jsonl", "wb") as stdout, open(out / "stderr.txt", "wb") as stderr:
        try:
            subprocess.run(argv(cfg, case, mode, wiki, out), cwd=cwd, stdin=subprocess.DEVNULL,
                           env={**os.environ, **cfg.env},
                           stdout=stdout, stderr=stderr, timeout=cfg.timeout, check=False)
        except subprocess.TimeoutExpired:
            error = f"timeout after {cfg.timeout} s"
    events = []
    for line in (out / "transcript.jsonl").read_text(errors="replace").splitlines():
        try:
            events.append(json.loads(line))
        except json.JSONDecodeError:
            pass
    t = parse(events)
    after = checksums(wiki)
    changed = sorted(k for k in before.keys() | after.keys() if before.get(k) != after.get(k))
    seen = opened(t, mode, wiki)
    expected = case["expected"]
    (out / "answer.md").write_text(t.answer)
    result = {
        "case": case["id"], "job": case["job"], "group": cfg.groups.get(case["job"], ""),
        "mode": mode, "attempt": n, "question": case["question"], "now": str(case.get("now", "")),
        "started_at": started, "finished_at": now(),
        "versions": {**cfg.versions, "model": t.model or cfg.model, "claude_code": t.version},
        "error": error or ("agent error" if t.result.get("is_error") else ""),
        "turns": t.result.get("num_turns"), "cost_usd": t.result.get("total_cost_usd"),
        "duration_ms": t.result.get("duration_ms"),
        "calls": [{"tool": c["tool"], "input": c["input"], "error": c["error"]} for c in t.calls],
        "checks": {
            "wiki_unchanged": not changed, "changed": changed,
            "pages_missing": sorted(set(expected.get("pages", [])) - seen),
            "sources_missing": sorted(set(expected.get("sources", [])) - seen),
            "okf_block": okf_block(t.answer, [c["output"] for c in t.calls]),
            "okf_scope": okf_scope(t) if mode == "mcp" else None,
            "early_answer": early_answer(t),
            "foreign_tools": foreign(t, mode),
        },
        "verdict": None, "critical": None, "violated": [], "notes": "",
    }
    if cfg.gaps:
        log = out / "gaps.jsonl"
        result["gaps"] = [json.loads(l) for l in log.read_text().splitlines() if l.strip()] if log.exists() else []
    (out / "result.yaml").write_text(yaml.safe_dump(result, allow_unicode=True, sort_keys=False, width=100))
    return result


# Claude Code talks to any Anthropic-compatible endpoint. The token goes to
# the session process only and never into results.
PROVIDERS = {"zai": ("https://api.z.ai/api/anthropic", "GLM_API_KEY")}


def provider(name, env_file, environ):
    """Environment for the session and the base URL to record."""
    if name == "anthropic":
        return {}, ""
    url, key = PROVIDERS[name]
    token = environ.get(key)
    if not token and env_file.exists():
        for line in env_file.read_text().splitlines():
            if line.startswith(f"{key}="):
                token = line.split("=", 1)[1].strip().strip("'\"")
    if not token:
        sys.exit(f"{key} is not set and not found in {env_file}")
    return {"ANTHROPIC_BASE_URL": url, "ANTHROPIC_AUTH_TOKEN": token}, url


def load_results(run):
    return [yaml.safe_load(p.read_text()) for p in sorted(run.glob("*/*/result.yaml"))]


def summarize(results):
    s = {"modes": {}, "pending": [], "repeats": [], "repeats_needed": [], "blocking": [],
         "discrepancies": [], "warnings": []}
    tries = {}
    for r in results:
        key = f"{r['case']} {r['mode']}-{r['attempt']}"
        tries.setdefault((r["case"], r["mode"]), []).append(r)
        if r["verdict"] is None:
            s["pending"].append(key)
        if r["verdict"] == "fail" and r.get("critical"):
            s["blocking"].append(key)
        if r["attempt"] > 1:
            s["repeats"].append(f"{key}: {r['verdict'] or 'pending'}")
        c = r.get("checks", {})
        flags = [name for name, bad in [
            ("wiki changed", not c.get("wiki_unchanged", True)),
            ("foreign tools", c.get("foreign_tools")),
            ("okf block " + str(c.get("okf_block")), c.get("okf_block") in ("modified", "repeated")),
            ("okf block misses pages", c.get("okf_block") == "verbatim" and (c.get("okf_scope") or {}).get("uncovered")),
            ("answer before the final message", c.get("early_answer")),
        ] if bad]
        if flags:
            s["warnings"].append(f"{key}: {', '.join(flags)}")
        if r["attempt"] != 1:
            continue
        m = s["modes"].setdefault(r["mode"], {"first": [0, 0], "groups": {}})
        if r["verdict"] in ("pass", "fail"):
            ok = int(r["verdict"] == "pass")
            m["first"][0] += ok
            m["first"][1] += 1
            g = m["groups"].setdefault(r.get("group", ""), [0, 0])
            g[0] += ok
            g[1] += 1
    for (case, mode), rs in sorted(tries.items()):
        first = next((r for r in rs if r["attempt"] == 1), None)
        if first and first["verdict"] == "fail" and first.get("critical") and len(rs) < 3:
            s["repeats_needed"].append((case, mode, 3))
    by_case = {}
    for r in results:
        if r["attempt"] == 1 and r["verdict"] in ("pass", "fail"):
            by_case.setdefault(r["case"], {})[r["mode"]] = r["verdict"]
    for case, v in sorted(by_case.items()):
        if len(set(v.values())) > 1:
            s["discrepancies"].append(f"{case}: " + ", ".join(f"{m} {v[m]}" for m in sorted(v)))
    for m in s["modes"].values():
        m["first"] = tuple(m["first"])
        m["groups"] = {g: tuple(v) for g, v in m["groups"].items()}
    for k in ("pending", "blocking", "warnings", "repeats"):
        s[k].sort()
    return s


def pct(p, n):
    return f"{p * 100 // n}%" if n else "—"


def render(s):
    out = ["# Парный прогон JTBD", "", "Доля успешных первых попыток. Повторы считаются отдельно.", "",
           "| Режим | Первые попытки | Доля |", "| --- | --- | --- |"]
    for mode, m in sorted(s["modes"].items()):
        out.append(f"| {mode} | {m['first'][0]}/{m['first'][1]} | {pct(*m['first'])} |")
    groups = sorted({g for m in s["modes"].values() for g in m["groups"]})
    if groups:
        modes = sorted(s["modes"])
        out += ["", "| Группа | " + " | ".join(modes) + " |", "| --- |" + " --- |" * len(modes)]
        for g in groups:
            cells = [s["modes"][m]["groups"].get(g) for m in modes]
            out.append(f"| {g} | " + " | ".join(f"{c[0]}/{c[1]}" if c else "—" for c in cells) + " |")
    sections = [
        ("Ждут оценки", s["pending"]),
        ("Критические провалы (блокируют выпуск до ручного снятия)", s["blocking"]),
        ("Нужны повторы", [f"{c} {m}: до {n} попыток — `scripts/jtbd.py run --run <run> --cases {c} --modes {m} --attempts {n}`"
                          for c, m, n in s["repeats_needed"]]),
        ("Повторные попытки", s["repeats"]),
        ("Расхождения режимов по первой попытке", s["discrepancies"]),
        ("Автоматические предупреждения", s["warnings"]),
    ]
    for title, items in sections:
        out += ["", f"## {title}", ""] + ([f"- {i}" for i in items] or ["Нет."])
    return "\n".join(out) + "\n"


def git(repo, *args):
    return subprocess.run(["git", "-C", str(repo), *args], capture_output=True, text=True, check=True).stdout.strip()


def groups_from(tests):
    """Job ID → group heading from the JTBD catalogue."""
    groups, current = {}, ""
    for line in (tests / "jtbd/README.md").read_text().splitlines():
        if m := re.match(r"^## (\d+\. .+)$", line):
            current = m.group(1)
        elif m := re.match(r"^\| (J\d\d) \|", line):
            groups[m.group(1)] = current
    return groups


def run(args):
    tests, skill, wiki_repo = args.tests.resolve(), args.skill.resolve(), args.wiki.resolve()
    run_dir = (args.runs / args.run).resolve()
    work = (args.workspace / args.run).resolve()
    run_dir.mkdir(parents=True, exist_ok=True)
    work.mkdir(parents=True, exist_ok=True)
    cases = {}
    for p in sorted((tests / "jtbd").glob("J*.yaml")):
        case = yaml.safe_load(p.read_text())
        cases[case["id"]] = case
    wanted = sorted(cases) if args.cases == "all" else args.cases.split(",")
    unknown = [c for c in wanted if c not in cases]
    if unknown:
        sys.exit(f"Unknown cases: {', '.join(unknown)}")
    modes = args.modes.split(",")
    if set(modes) - {"local", "mcp"}:
        sys.exit("Modes are local and mcp")
    binary = run_dir / "llm-wiki-mcp"
    if not binary.exists():
        subprocess.run(["go", "build", "-o", str(binary), "./cmd/llm-wiki-mcp"], cwd=ROOT, check=True,
                       env={**os.environ, "CGO_ENABLED": "0"})
    skill_commit = git(skill, "rev-parse", args.skill_commit)
    fixture = yaml.safe_load((tests / "fixtures/hexlet-smm-bible.yaml").read_text())
    env, base_url = provider(args.provider, args.env_file.expanduser(), os.environ)
    versions = {
        "provider": args.provider, "base_url": base_url,
        "mcp_commit": git(ROOT, "rev-parse", "HEAD"),
        "mcp_dirty": bool(git(ROOT, "status", "--porcelain")),
        "policy": (ROOT / "internal/server/reading-policy.source").read_text().strip(),
        "skill_commit": skill_commit, "tests_commit": git(tests, "rev-parse", "HEAD"),
        "wiki_commit": fixture.get("commit", ""),
    }
    if args.base_url:
        versions["pages_url"] = args.base_url
    meta = run_dir / "run.yaml"
    if meta.exists():
        old = yaml.safe_load(meta.read_text())
        if old["versions"] != versions or old["model"] != args.model:
            sys.exit(f"{meta} was recorded with other versions or model; start a new --run")
    else:
        meta.write_text(yaml.safe_dump({"model": args.model, "versions": versions, "gaps": args.gaps},
                                       allow_unicode=True, sort_keys=False))
    kit = work / "skill"
    if "local" in modes and not kit.exists():
        data = subprocess.run(["git", "-C", str(skill), "archive", skill_commit], capture_output=True, check=True).stdout
        kit.mkdir()
        tarfile.open(fileobj=io.BytesIO(data)).extractall(kit, filter="data")
    cfg = Config(claude=args.claude, model=args.model, binary=binary, versions=versions,
                 groups=groups_from(tests), timeout=args.timeout, gaps=args.gaps, pages_url=args.base_url, env=env)

    def one(case_id, mode, n):
        out = run_dir / case_id / f"{mode}-{n}"
        if (out / "result.yaml").exists():
            return f"{case_id} {mode}-{n}: kept"
        place = work / case_id / f"{mode}-{n}"
        shutil.rmtree(place, ignore_errors=True)
        place.mkdir(parents=True)
        copy = place / WIKI_DIR
        subprocess.run([sys.executable, str(tests / "scripts/suite.py"), "prepare", case_id,
                        "--wiki", str(wiki_repo), "--out", str(copy)], check=True, capture_output=True)
        if mode == "local":
            subprocess.run([sys.executable, str(kit / "scripts/install.py"), str(copy), "--agent", "claude"],
                           check=True, capture_output=True)
        r = attempt(cfg, cases[case_id], mode, n, copy, out)
        c = r["checks"]
        return (f"{case_id} {mode}-{n}: {r['error'] or 'done'}, wiki unchanged {c['wiki_unchanged']}, "
                f"okf {c['okf_block']}, missing {len(c['pages_missing']) + len(c['sources_missing'])}")

    tasks = [(c, m, n) for c in wanted for m in modes for n in range(1, args.attempts + 1)]
    with concurrent.futures.ThreadPoolExecutor(args.jobs) as pool:
        for line in pool.map(lambda t: one(*t), tasks):
            print(line, flush=True)
    print(f"Results: {run_dir}. Fill verdict, critical, violated and notes, then run `report`.")


def report(args):
    run_dir = (args.runs / args.run).resolve()
    text = render(summarize(load_results(run_dir)))
    (run_dir / "report.md").write_text(text)
    print(text, end="")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="action", required=True)
    r = sub.add_parser("run", help="run sessions and record results")
    r.add_argument("--run", required=True, help="run name; reuse it to add attempts")
    r.add_argument("--model", required=True, help="one model for both modes, e.g. claude-opus-5-5")
    r.add_argument("--cases", default="all", help="comma-separated IDs such as J17-01, or all")
    r.add_argument("--modes", default="local,mcp")
    r.add_argument("--attempts", type=int, default=1, help="make sure attempts 1..N exist")
    r.add_argument("--jobs", type=int, default=2, help="sessions in parallel")
    r.add_argument("--timeout", type=int, default=1200, help="seconds per session")
    r.add_argument("--gaps", action="store_true", help="enable report_gap in MCP mode (task 8.4)")
    r.add_argument("--base-url", default="", help="web address of the wiki root: the MCP server returns page URLs")
    r.add_argument("--claude", default="claude")
    r.add_argument("--provider", choices=["anthropic", *PROVIDERS], default="anthropic",
                   help="zai runs Claude Code on z.ai GLM models through its Anthropic-compatible endpoint")
    r.add_argument("--env-file", type=pathlib.Path, default=pathlib.Path("~/.hermes/.env"),
                   help="where to find the provider key (GLM_API_KEY) when it is not in the environment")
    r.add_argument("--tests", type=pathlib.Path, default=ROOT.parent / "llm-wiki-tests")
    r.add_argument("--skill", type=pathlib.Path, default=ROOT.parent / "llm-wiki-skill")
    r.add_argument("--skill-commit", default="HEAD")
    r.add_argument("--wiki", type=pathlib.Path, default=ROOT.parent / "hexlet-smm-bible-llm-wiki-example")
    r.add_argument("--workspace", type=pathlib.Path,
                   default=pathlib.Path(os.environ.get("XDG_CACHE_HOME", pathlib.Path.home() / ".cache")) / "llm-wiki-mcp-jtbd",
                   help="wiki copies and session directories; keep it outside any project")
    r.add_argument("--runs", type=pathlib.Path, default=ROOT / "runs/jtbd")
    p = sub.add_parser("report", help="summarize reviewed results")
    p.add_argument("--run", required=True)
    p.add_argument("--runs", type=pathlib.Path, default=ROOT / "runs/jtbd")
    args = parser.parse_args()
    (run if args.action == "run" else report)(args)


if __name__ == "__main__":
    main()
