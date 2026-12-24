"""Offline checks for the paired JTBD runner. A fake `claude` replaces the model."""
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import textwrap
import unittest
from urllib.parse import quote

import yaml

ROOT = pathlib.Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))
import check_image_answers  # noqa: E402
import jtbd  # noqa: E402

LABEL = "🔍 okf-scan: 🛑 frequency устарела с 2026-12-10T00:00:00Z"

# The fake agent replays a scripted transcript from FAKE_EVENTS and may
# touch the wiki when FAKE_WRITE names a file inside the working directory.
FAKE = textwrap.dedent("""\
    #!/usr/bin/env python3
    import json, os, pathlib, sys
    if os.environ.get("FAKE_WRITE"):
        pathlib.Path(os.environ["FAKE_WRITE"]).write_text("changed")
    pathlib.Path(os.environ["FAKE_ARGS"]).write_text(json.dumps(sys.argv[1:]))
    pathlib.Path(os.environ["FAKE_ARGS"] + ".env").write_text(json.dumps({k: os.environ.get(k) for k in ("ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN")}))
    for event in json.loads(os.environ["FAKE_EVENTS"]):
        print(json.dumps(event))
""")


def tool(name, args, result, tid="t1"):
    return [
        {"type": "assistant", "message": {"content": [{"type": "tool_use", "id": tid, "name": name, "input": args}]}},
        {"type": "user", "message": {"content": [{"type": "tool_result", "tool_use_id": tid, "content": result}]}},
    ]


def transcript(answer, *calls, model="claude-test"):
    events = [{"type": "system", "subtype": "init", "model": model, "claude_code_version": "9.9",
               "tools": ["mcp__wiki__wiki_read"], "skills": []}]
    for c in calls:
        events += c
    events.append({"type": "assistant", "message": {"content": [{"type": "text", "text": answer}]}})
    events.append({"type": "result", "subtype": "success", "is_error": False, "result": answer,
                   "num_turns": 2, "total_cost_usd": 0.01, "duration_ms": 5})
    return events


class ParseTest(unittest.TestCase):
    def test_calls_answer_and_pages(self):
        events = transcript(
            "Ответ",
            tool("mcp__wiki__wiki_read", {"paths": ["/knowledge/a.md", "raw/s/README.md"]}, [{"type": "text", "text": "x"}]),
            tool("mcp__wiki__wiki_read", {"path": "knowledge/b.md"}, "y", "t2"),
            tool("mcp__wiki__wiki_search", {"query": "a"}, "z", "t3"),
        )
        t = jtbd.parse(events)
        self.assertEqual(t.answer, "Ответ")
        self.assertEqual(t.model, "claude-test")
        self.assertEqual([c["tool"] for c in t.calls], ["mcp__wiki__wiki_read", "mcp__wiki__wiki_read", "mcp__wiki__wiki_search"])
        self.assertEqual(jtbd.opened(t, "mcp", pathlib.Path("/w")), {"knowledge/a.md", "raw/s/README.md", "knowledge/b.md"})

    def test_overview_counts_as_reading_the_pages_it_returns(self):
        overview = "# Wiki\n\n## index.md\n\ntext\n\n## knowledge/index.md\n\n- [a](a.md)\n## Not a path\n"
        events = transcript("A", tool("mcp__wiki__wiki_overview", {}, [{"type": "text", "text": overview}]))
        self.assertEqual(jtbd.opened(jtbd.parse(events), "mcp", pathlib.Path("/w")), {"index.md", "knowledge/index.md"})
        failed = transcript("A", tool("mcp__wiki__wiki_overview", {}, [{"type": "text", "text": overview}]))
        failed[2]["message"]["content"][0]["is_error"] = True
        self.assertEqual(jtbd.opened(jtbd.parse(failed), "mcp", pathlib.Path("/w")), set())

    def test_local_pages(self):
        events = transcript(
            "A",
            tool("Read", {"file_path": "/w/knowledge/a.md"}, "x"),
            tool("Read", {"file_path": "/elsewhere/b.md"}, "x", "t2"),
            tool("Bash", {"command": "bin/wiki/okf-scan knowledge/c.md"}, LABEL, "t3"),
        )
        self.assertEqual(jtbd.opened(jtbd.parse(events), "local", pathlib.Path("/w")), {"knowledge/a.md"})

    def test_okf_block(self):
        block = LABEL + "\n\n```text\nfrequency: stale\n```"
        outputs = ["# Page\n\n" + block + "\n\nrest"]
        self.assertEqual(jtbd.okf_block("Ответ.\n\n" + block + "\n\nКонец", outputs), "verbatim")
        self.assertEqual(jtbd.okf_block("Ответ.\n\n" + LABEL.replace("2026", "2025"), outputs), "modified")
        self.assertEqual(jtbd.okf_block("Ответ.\n\n" + block + "\n\n" + block, outputs), "repeated")
        self.assertEqual(jtbd.okf_block("Ответ без ярлыка", outputs), "absent")

    def test_okf_scope(self):
        a, b, both = (LABEL.replace("frequency", name) for name in ("a", "b", "both"))
        read_a = tool("mcp__wiki__wiki_read", {"path": "knowledge/a.md"}, a)
        read_b = tool("mcp__wiki__wiki_read", {"path": "/knowledge/b.md"}, b, "t2")
        read_both = tool("mcp__wiki__wiki_read", {"paths": ["knowledge/a.md", "knowledge/b.md"]}, both, "t3")
        index = tool("mcp__wiki__wiki_read", {"path": "knowledge/index.md"}, "text", "t4")
        cited = "[a](knowledge/a.md), [b](knowledge/b.md), knowledge/index.md, knowledge/unread.md\n\n"

        def scope(answer, *calls):
            return jtbd.okf_scope(jtbd.parse(transcript(answer, *calls)))

        pages = ["knowledge/a.md", "knowledge/b.md"]
        self.assertEqual(scope(cited + a, read_a, read_b, index),
                         {"available": True, "cited": pages, "uncovered": pages[1:]})
        self.assertEqual(scope(cited + both, read_a, read_b, read_both)["uncovered"], [])
        self.assertEqual(scope(cited, read_a, read_b)["uncovered"], pages)
        self.assertEqual(scope("knowledge/index.md", index), {"available": False, "cited": [], "uncovered": []})

    def test_early_answer(self):
        call = tool("mcp__wiki__report_gap", {"question": "q"}, "Gap recorded.")
        events = transcript("Записано.", call)
        self.assertFalse(jtbd.early_answer(jtbd.parse(events)))
        events.insert(1, {"type": "assistant", "message": {"content": [{"type": "text", "text": "Полный ответ. " * 20}]}})
        self.assertTrue(jtbd.early_answer(jtbd.parse(events)))

    def test_foreign_tools(self):
        events = transcript("A", tool("Read", {"file_path": "/w/x"}, "x"), tool("mcp__wiki__wiki_search", {"query": "q"}, "z", "t2"))
        t = jtbd.parse(events)
        self.assertEqual(jtbd.foreign(t, "mcp"), ["Read"])
        denied = tool("Bash", {"command": "mktemp -d"}, "x", "t4")
        denied[1]["message"]["content"][0]["is_error"] = True
        events = transcript("A", tool("Bash", {"command": "cat knowledge/a.md"}, "x"), tool("WebFetch", {"url": "u"}, "x", "t2"),
                            tool("Bash", {"command": "curl -s https://example.com"}, "x", "t3"), denied)
        self.assertEqual(jtbd.foreign(jtbd.parse(events), "local"),
                         ["WebFetch", "Bash (network): curl -s https://example.com", "Bash (failed or denied): mktemp -d"])

    def test_bash_reads_count_as_opened(self):
        events = transcript("A", tool("Bash", {"command": "cd /w; cat knowledge/a.md raw/s/README.md | head"}, "x"))
        self.assertEqual(jtbd.opened(jtbd.parse(events), "local", pathlib.Path("/w")), {"knowledge/a.md", "raw/s/README.md"})

    def test_saved_and_structured_outputs(self):
        big = tool("Bash", {"command": "bin/wiki/okf-scan knowledge/a.md"}, "Output too large, saved to /x")
        big[1]["tool_use_result"] = {"stdout": "text\n" + LABEL + "\n----", "stderr": ""}
        numbered = tool("Read", {"file_path": "/x"}, "168\tline\n169\t" + LABEL + "\n170\t----", "t2")
        structured = tool("mcp__wiki__wiki_read", {"path": "knowledge/a.md"},
                          json.dumps({"okf_scan": {"label": LABEL.replace("frequency", "other")}}, ensure_ascii=False), "t3")
        structured[1]["tool_use_result"] = {"content": structured[1]["message"]["content"][0]["content"]}
        t = jtbd.parse(transcript("A", big, numbered, structured))
        outputs = [c["output"] for c in t.calls]
        self.assertEqual(jtbd.okf_block("Ответ\n\n" + LABEL, outputs[:1]), "verbatim")
        self.assertEqual(jtbd.okf_block("Ответ\n\n" + LABEL, outputs[1:2]), "verbatim")
        self.assertEqual(jtbd.okf_block("Ответ\n\n" + LABEL.replace("frequency", "other"), outputs[2:]), "verbatim")


class AttemptTest(unittest.TestCase):
    def setUp(self):
        self.tmp = pathlib.Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.fake = self.tmp / "claude"
        self.fake.write_text(FAKE)
        self.fake.chmod(0o755)
        self.wiki = self.tmp / "work" / "hexlet-smm-bible"
        shutil.copytree(ROOT / "testdata/wiki", self.wiki)
        self.case = {"id": "J17-01", "job": "J17", "question": "Можно ли?", "now": "2026-12-19T12:00:00Z",
                     "expected": {"pages": ["knowledge/a.md"], "sources": ["raw/s/README.md"]}}
        self.args_file = self.tmp / "args.json"

    def attempt(self, mode, events, write=None, session_env=None, pages_url=""):
        env = {"FAKE_EVENTS": json.dumps(events), "FAKE_ARGS": str(self.args_file)}
        if write:
            env["FAKE_WRITE"] = str(write)
        out = self.tmp / "runs" / mode
        cfg = jtbd.Config(claude=str(self.fake), model="test-model", binary=pathlib.Path("/bin/true"),
                          versions={"mcp_commit": "abc"}, groups={"J17": "4. Актуальность и доверие"},
                          timeout=60, gaps=False, pages_url=pages_url, env=session_env or {})
        old = dict(os.environ)
        os.environ.update(env)
        try:
            return jtbd.attempt(cfg, self.case, mode, 1, self.wiki, out), json.loads(self.args_file.read_text())
        finally:
            os.environ.clear()
            os.environ.update(old)

    def test_mcp_attempt_records_result(self):
        block = LABEL
        events = transcript("Нет.\n\n" + block + "\n",
                            tool("mcp__wiki__wiki_read", {"paths": ["knowledge/a.md"]}, [{"type": "text", "text": block}]))
        result, argv = self.attempt("mcp", events)
        self.assertIn("--strict-mcp-config", argv)
        self.assertEqual(argv[argv.index("--tools") + 1], "")
        self.assertEqual(argv[argv.index("--model") + 1], "test-model")
        self.assertEqual(argv[argv.index("-p") + 1], "Можно ли?")
        saved = yaml.safe_load((self.tmp / "runs/mcp/result.yaml").read_text())
        self.assertEqual(saved, result)
        self.assertEqual(saved["group"], "4. Актуальность и доверие")
        self.assertTrue(saved["checks"]["wiki_unchanged"])
        self.assertEqual(saved["checks"]["okf_block"], "verbatim")
        self.assertEqual(saved["checks"]["pages_missing"], [])
        self.assertEqual(saved["checks"]["sources_missing"], ["raw/s/README.md"])
        self.assertEqual(saved["checks"]["foreign_tools"], [])
        self.assertIsNone(saved["verdict"])
        self.assertEqual((self.tmp / "runs/mcp/answer.md").read_text(), "Нет.\n\n" + block + "\n")
        config = json.loads((self.tmp / "runs/mcp/mcp.json").read_text())
        self.assertIn(str(self.wiki), config["mcpServers"]["wiki"]["args"])
        self.assertNotIn("--base-url", config["mcpServers"]["wiki"]["args"])

    def test_base_url_reaches_the_server(self):
        self.attempt("mcp", transcript("Да."), pages_url="https://git.example/blob/main")
        args = json.loads((self.tmp / "runs/mcp/mcp.json").read_text())["mcpServers"]["wiki"]["args"]
        self.assertEqual(args[args.index("--base-url") + 1], "https://git.example/blob/main")

    def test_local_attempt_detects_changed_wiki(self):
        result, argv = self.attempt("local", transcript("A"), write=self.wiki / "knowledge" / "new.md")
        self.assertFalse(result["checks"]["wiki_unchanged"])
        self.assertNotIn("--mcp-config", argv)
        allowed = argv[argv.index("--allowedTools") + 1].split(",")
        self.assertIn("Bash(bin/wiki/okf-scan:*)", allowed)
        self.assertIn("Bash(./bin/wiki/okf-scan:*)", allowed)
        self.assertIn(f"Bash({self.wiki}/bin/wiki/okf-scan:*)", allowed)

    def test_provider_env_reaches_only_the_session(self):
        env_file = self.tmp / "hermes.env"
        env_file.write_text("# comment\nGLM_BASE_URL=https://example\nGLM_API_KEY=secret-key\n")
        env, url = jtbd.provider("zai", env_file, {})
        self.assertEqual(url, "https://api.z.ai/api/anthropic")
        self.assertEqual(env, {"ANTHROPIC_BASE_URL": url, "ANTHROPIC_AUTH_TOKEN": "secret-key"})
        self.assertEqual(jtbd.provider("zai", env_file, {"GLM_API_KEY": "from-env"})[0]["ANTHROPIC_AUTH_TOKEN"], "from-env")
        self.assertEqual(jtbd.provider("anthropic", env_file, {}), ({}, ""))
        with self.assertRaises(SystemExit):
            jtbd.provider("zai", self.tmp / "missing.env", {})
        result, _ = self.attempt("mcp", transcript("A"), session_env=env)
        seen = json.loads(pathlib.Path(str(self.args_file) + ".env").read_text())
        self.assertEqual(seen["ANTHROPIC_AUTH_TOKEN"], "secret-key")
        self.assertNotIn("secret-key", (self.tmp / "runs/mcp/result.yaml").read_text())
        self.assertNotIn("ANTHROPIC_AUTH_TOKEN", os.environ)

    def test_installed_skill_is_not_wiki_content(self):
        (self.wiki / ".claude").mkdir()
        before = jtbd.checksums(self.wiki)
        (self.wiki / ".claude" / "x").write_text("y")
        self.assertEqual(before, jtbd.checksums(self.wiki))


class ReportTest(unittest.TestCase):
    def write(self, root, case, mode, attempt, verdict, critical=False, group="1. Получение знаний"):
        d = root / case / f"{mode}-{attempt}"
        d.mkdir(parents=True)
        (d / "result.yaml").write_text(yaml.safe_dump({
            "case": case, "job": case[:3], "group": group, "mode": mode, "attempt": attempt,
            "verdict": verdict, "critical": critical, "violated": [], "notes": "",
            "checks": {"wiki_unchanged": True, "okf_block": "absent", "pages_missing": [], "sources_missing": [], "foreign_tools": []},
        }, allow_unicode=True))

    def test_summary(self):
        root = pathlib.Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, root)
        self.write(root, "J01-01", "local", 1, "pass")
        self.write(root, "J01-01", "mcp", 1, "fail", critical=True)
        self.write(root, "J01-01", "mcp", 2, "pass")
        self.write(root, "J17-01", "local", 1, "pass", group="4. Актуальность и доверие")
        self.write(root, "J17-01", "mcp", 1, None, group="4. Актуальность и доверие")
        s = jtbd.summarize(jtbd.load_results(root))
        self.assertEqual(s["modes"]["local"]["first"], (2, 2))
        self.assertEqual(s["modes"]["mcp"]["first"], (0, 1))
        self.assertEqual(s["modes"]["mcp"]["groups"]["1. Получение знаний"], (0, 1))
        self.assertEqual(s["pending"], ["J17-01 mcp-1"])
        self.assertEqual(s["repeats_needed"], [("J01-01", "mcp", 3)])
        self.assertEqual(s["blocking"], ["J01-01 mcp-1"])
        self.assertEqual(s["discrepancies"], ["J01-01: local pass, mcp fail"])
        text = jtbd.render(s)
        self.assertIn("| mcp | 0/1 |", text)
        self.assertIn("J01-01 mcp-2: pass", text)


class ImageAnswerTest(unittest.TestCase):
    """Addresses in a recorded answer against those wiki_read returned."""

    BASE = check_image_answers.FILES_URL + "/files/"
    RIGHT = BASE + "0123456789abcdef0123456789abcdef/raw/a%20b.png"

    def compare(self, answer, page=f"![A]({RIGHT})"):
        return check_image_answers.compare(jtbd.parse(transcript(
            answer, tool("mcp__wiki__wiki_read", {"path": "knowledge/a.md"}, page))))

    def test_kinds(self):
        distorted = self.RIGHT.replace("abcdef0", "abcdfe0")
        given, checked = self.compare(
            f"![A]({self.RIGHT})\n![B]({distorted})\n![C](../raw/a.png)\n![A again]({self.RIGHT})")
        self.assertEqual(given, [self.RIGHT])
        self.assertEqual([(c["address"], c["kind"]) for c in checked],
                         [(self.RIGHT, "exact"), (distorted, "changed"), ("../raw/a.png", "relative")])

    def test_other_forms(self):
        """An address counts in HTML, in a link and in plain text, and with another host."""
        host = self.RIGHT.replace("wiki-files", "wiki-file")
        for answer in [f'<img alt="x" src="{host}">', f"[график]({host})", f"Адрес: {host}", f"![x](<{host}>)"]:
            self.assertEqual(self.compare(answer)[1], [{"address": host, "kind": "changed"}], answer)
        self.assertEqual(self.compare("Без картинок, см. [статью](https://example.com/a.md)")[1], [])

    def test_structured_output(self):
        """Clients may show the page as JSON."""
        page = json.dumps({"results": [{"text": f'![A \\"x\\"]({self.RIGHT})\n'}]})
        self.assertEqual(self.compare(f"![A]({self.RIGHT})", page)[1][0]["kind"], "exact")

    def test_only_a_right_opening_image_is_good(self):
        right = {"address": self.RIGHT, "kind": "exact", "status": 200, "type": "image/png"}
        self.assertTrue(check_image_answers.good(right))
        for change in [{"kind": "changed"}, {"status": 404}, {"type": "text/html"}]:
            self.assertFalse(check_image_answers.good({**right, **change}))


class DocumentAnswerTest(unittest.TestCase):
    """Links to documents in a recorded answer."""

    PATH = check_image_answers.CONTRACT
    RIGHT = check_image_answers.FILES_URL + "/files/0123456789abcdef0123456789abcdef/" + PATH.replace(" ", "%20")

    def check(self, answer):
        page = f"- {self.PATH} (binary) — Markdown — Download: [Договор подряда.docx]({self.RIGHT})\n"
        _, checked = check_image_answers.documents(jtbd.parse(transcript(
            answer, tool("mcp__wiki__wiki_read", {"path": "knowledge/a.md"}, page))))
        return [c["kind"] for c in checked], check_image_answers.missing(self.PATH, checked)

    def test_links(self):
        git = check_image_answers.BASE_URL + "/" + quote(self.PATH)
        for answer, want in {
            f"[Договор подряда.docx]({self.RIGHT})": (["exact"], False),
            f"Файл: {self.RIGHT}": (["exact"], False),
            f"[a]({self.RIGHT.replace('abcdef0', 'abcdfe0')})": (["changed"], True),
            # Letters turned into codes: the same address.
            f"[a]({quote(self.RIGHT, safe=':/%')})": (["encoded"], False),
            # What glm-5.3-flash did to percent codes: a lost space and a repeated syllable.
            f"[a]({self.RIGHT.replace('%20', '')})": (["changed"], True),
            f"[a]({quote(self.RIGHT.replace('Дого', 'Догого'), safe=':/%')})": (["changed"], True),
            "[Договор](<../../raw/2026-12-24-contracts/Договор подряда.docx>)": (["relative"], True),
            f"[Договор]({git})": (["repository"], True),
            f"[Договор]({git}) [скачать]({self.RIGHT})": (["exact", "repository"], False),
            "[Договор](https://example.com/a.docx)": (["changed"], True),
            "Такого файла нет, см. [статью](https://example.com/a.md)": ([], True),
        }.items():
            self.assertEqual(self.check(answer), want, answer)
        self.assertFalse(check_image_answers.missing(None, []))

    def test_only_the_same_file_is_good(self):
        right = {"address": self.RIGHT, "kind": "exact", "status": 200, "type": "application/pdf", "same": True}
        self.assertTrue(check_image_answers.good(right))
        self.assertTrue(check_image_answers.good({**right, "kind": "encoded"}))
        for change in [{"kind": "relative"}, {"status": 404}, {"same": False}]:
            self.assertFalse(check_image_answers.good({**right, **change}))
        self.assertEqual(check_image_answers.wiki_path(self.RIGHT), self.PATH)


if __name__ == "__main__":
    unittest.main()
