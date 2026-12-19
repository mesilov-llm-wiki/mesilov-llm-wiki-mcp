"""Refresh the offline Go fixtures from clean sibling checkouts (see testdata/README.md)."""
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
SUITE = ROOT.parent / "llm-wiki-tests"
WIKI = ROOT.parent / "hexlet-smm-bible-llm-wiki-example"
PIN = "46b24c3f304703f2606a3b280cf3ebf6722a6438"
OUT = ROOT / "testdata/golden/okf-scan"

if subprocess.check_output(["git", "-C", SUITE, "rev-parse", "HEAD"], text=True).strip() != PIN:
    sys.exit("Check out llm-wiki-tests at " + PIN)
subprocess.run(["git", "-C", SUITE, "diff", "--exit-code", "HEAD"], check=True)
sys.path.insert(0, str(SUITE / "scripts"))
import suite

fixture, _, _, cases, patches = suite.load()
OUT.mkdir(exist_ok=True)
with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp) / "base"
    suite.export(WIKI, fixture["commit"], base, "index.md", "knowledge", "raw")
    for case in cases:
        name = case["id"]
        root = shutil.copytree(base, Path(tmp) / name)
        suite.apply(root, patches.get(case.get("patch"), []))
        # Only the frontmatter affects trust. Keep paths and duplicates in cases.yaml.
        headers = {}
        for path in case["paths"] + ["knowledge/content/content-plan-and-production.md"]:
            data = suite.target(root, path).read_text(encoding="utf-8")
            headers[path] = data.partition("\n---\n")[0] + "\n---\n" if data.startswith("---\n") else ""
        (OUT / (name + ".input.json")).write_text(json.dumps(headers, ensure_ascii=False, indent=2) + "\n")
        for suffix in [".json", ".md"]:
            shutil.copyfile(suite.GOLD / (name + suffix), OUT / (name + suffix))
    shutil.copyfile(suite.GOLD / "cases.yaml", OUT / "cases.yaml")
    (OUT / "versions.txt").write_text(f"llm-wiki-tests {PIN}\nHexlet {fixture['commit']}\n")
