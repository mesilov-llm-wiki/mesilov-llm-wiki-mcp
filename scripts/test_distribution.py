"""Offline distribution checks. No registry or GitHub credentials required."""
import pathlib
import subprocess
import unittest

import yaml

ROOT = pathlib.Path(__file__).resolve().parents[1]


class DistributionTest(unittest.TestCase):
    def tags(self, ref):
        return subprocess.run(
            ["bash", "scripts/release-tags.sh", ref], cwd=ROOT, capture_output=True, text=True
        )

    def test_tags(self):
        for ref, want in [
            ("v0.1.0", ["0.1.0", "latest"]),
            ("v0.2.0-rc.1", ["0.2.0-rc.1"]),
            ("v1.0.0", ["1.0.0", "latest"]),
        ]:
            result = self.tags(ref)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout.splitlines(), want)
        for ref in ["main", "0.1.0", "v0.0.9", "v0.1.0-rc.1", "v01.1.0",
                    "v1.0.0-01", "v1.0.0-rc..1", "v1.0.0/next", "v1.0.0-"]:
            self.assertNotEqual(self.tags(ref).returncode, 0, ref)

    def test_publish_only_on_tag(self):
        path = ROOT / ".github/workflows/release.yml"
        workflow = yaml.load(path.read_text(), Loader=yaml.BaseLoader)
        self.assertEqual(workflow["on"], {"push": {"tags": ["v*"]}})
        self.assertEqual(workflow["jobs"]["release"]["permissions"]["packages"], "write")

    def test_runtime_layer(self):
        data = (ROOT / "Dockerfile").read_text()
        self.assertIn("CGO_ENABLED=0", data)
        runtime = data.split("FROM scratch\n")[1]
        self.assertEqual([line for line in runtime.splitlines() if line.startswith("COPY")],
                         ["COPY --from=build /out/llm-wiki-mcp /llm-wiki-mcp"])
        self.assertNotIn("RUN ", runtime)


if __name__ == "__main__":
    unittest.main()
