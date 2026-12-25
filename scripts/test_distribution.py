"""Offline distribution checks. No registry or GitHub credentials required."""
import pathlib
import re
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
                         ["COPY --from=build /out/llm-wiki-mcp /llm-wiki-mcp",
                          "COPY --from=build --chown=65532:65533 /out/dirs/ /"])
        self.assertNotIn("RUN ", runtime)
        self.assertEqual([line for line in runtime.splitlines() if line.startswith("USER")],
                         ["USER 65532:65532"])

    def compose(self, name):
        return yaml.load((ROOT / "deploy/wiki" / name).read_text(), Loader=yaml.BaseLoader)

    def test_deploy_kit(self):
        base = self.compose("compose.yml")
        sync, mcp = base["services"]["git-sync"], base["services"]["mcp"]
        self.assertRegex(sync["image"], r"^registry\.k8s\.io/git-sync/git-sync:v4\.\d+\.\d+$")
        self.assertRegex(mcp["image"], r":\$\{MCP_VERSION:-\d+\.\d+\.\d+\}$")
        self.assertEqual(sync["volumes"], ["wiki:/git"])
        self.assertEqual(mcp["volumes"], ["wiki:/git:ro"])
        self.assertEqual(mcp["read_only"], "true")
        self.assertEqual(sync["user"], mcp["user"])
        self.assertNotIn("ports", mcp)
        # The name is unique on the host, so two wikis cannot share a path.
        self.assertEqual(mcp["container_name"], "wiki-${WIKI_SLUG:?set WIKI_SLUG in .env}")
        self.assertNotIn("name", base)
        self.assertEqual(base["networks"]["proxy"]["external"], "true")
        self.assertTrue(mcp["environment"]["WIKI_ROOT"].startswith("/git/current"))
        # Page links must follow the branch git-sync pulls, not a second setting.
        self.assertEqual(sync["environment"]["GITSYNC_REF"], "${WIKI_REF:-HEAD}")
        self.assertEqual(mcp["environment"]["WIKI_BASE_URL"],
                         "${WIKI_WEB_URL:+${WIKI_WEB_URL}/${WIKI_REF:-HEAD}${WIKI_SUBDIR:-}/}")
        self.assertEqual(mcp["environment"]["WIKI_RAW_URL"],
                         "${WIKI_GIT_RAW_URL:+${WIKI_GIT_RAW_URL}/${WIKI_REF:-HEAD}${WIKI_SUBDIR:-}/}")
        self.assertNotRegex((ROOT / "deploy/wiki/.env.example").read_text(),
                            r"(?m)^(WIKI_WEB_URL|WIKI_GIT_RAW_URL|WIKI_FILES_ORIGIN|WIKI_SERVE_DOCUMENTS|WIKI_DOCUMENTS_MAX_MB|WIKI_READ_IMAGES)=")
        self.assertEqual(mcp["environment"]["WIKI_READ_IMAGES"], "${WIKI_READ_IMAGES:-false}")
        self.assertNotIn("ports", sync)
        self.assertEqual(mcp["healthcheck"]["test"], ["CMD", "/llm-wiki-mcp", "--healthcheck"])
        env = (ROOT / "deploy/wiki/.env.example").read_text()
        self.assertNotRegex(env, r"(?m)^COMPOSE_FILE=.*(gaps|analytics|files)")
        self.assertFalse([k for k in mcp["environment"] if "GAP" in k or "ANALYTICS" in k or "FILES" in k or "DOCUMENTS" in k])
        self.assertEqual(set(base["volumes"]), {"wiki"})
        gaps = self.compose("compose.gaps.yml")
        self.assertEqual(gaps["services"], {"mcp": {
            "environment": {"WIKI_REPORT_GAPS": "true", "WIKI_GAP_LOG": "/logs/gaps.jsonl"},
            "volumes": ["logs:/logs"]}})
        self.assertEqual(set(gaps["volumes"]), {"logs"})
        analytics = self.compose("compose.analytics.yml")
        self.assertEqual(analytics["services"], {"mcp": {
            "environment": {"WIKI_ANALYTICS": "${WIKI_ANALYTICS:-pages}",
                            "WIKI_ANALYTICS_LOG": "/logs/analytics.jsonl"},
            "volumes": ["logs:/logs"]}})
        self.assertEqual(analytics["volumes"], gaps["volumes"])
        self.assertNotRegex(env, r"(?m)^WIKI_ANALYTICS=")
        # Only mcp gets the secret, and the file port stays inside the proxy network.
        self.assertEqual(self.compose("compose.files.yml"), {
            "services": {"mcp": {
                "environment": {
                    "WIKI_FILES_URL": "${WIKI_FILES_ORIGIN:?set WIKI_FILES_ORIGIN in .env}/${WIKI_SLUG}",
                    "WIKI_FILES_ADDR": "0.0.0.0:8082",
                    "WIKI_FILES_SECRET_FILE": "/run/secrets/files-secret",
                    # Documents need a setting of their own: the file alone gives images.
                    "WIKI_SERVE_DOCUMENTS": "${WIKI_SERVE_DOCUMENTS:-false}",
                    "WIKI_DOCUMENTS_MAX_MB": "${WIKI_DOCUMENTS_MAX_MB:-}"},
                "secrets": ["files-secret"]}},
            "secrets": {"files-secret": {"file": "./secrets/files-secret"}}})
        self.assertRegex(env, r"(?m)^WIKI_SLUG=[a-z0-9][a-z0-9-]*$")
        for name in ["compose.yml", "compose.ssh.yml", "compose.https.yml",
                     "compose.gaps.yml", "compose.analytics.yml"]:
            services = self.compose(name)["services"]
            self.assertEqual(set(services) - {"git-sync", "mcp"}, set(), name)
            mcp = services.get("mcp", {})
            self.assertNotIn("secrets", mcp, name)
            self.assertNotIn("ports", mcp, name)
            self.assertFalse([k for k in mcp.get("environment", {}) if k.startswith("GITSYNC_")], name)

    def test_proxy_kit(self):
        proxy = self.compose("../proxy/compose.yml")
        service = proxy["services"]["proxy"]
        self.assertRegex(service["image"], r"^caddy:2\.\d+\.\d+$")
        self.assertEqual(service["environment"]["PROXY_TOKEN"], "${PROXY_TOKEN:?set PROXY_TOKEN in .env}")
        self.assertEqual(service["ports"], ["${PROXY_PUBLISH:-127.0.0.1}:${PROXY_PORT:-8443}:8080"])
        self.assertEqual(self.compose("../proxy/compose.files.yml"), {"services": {"proxy": {
            "ports": ["${PROXY_FILES_PUBLISH:-127.0.0.1}:${PROXY_FILES_PORT:-8444}:8082"]}}})
        self.assertEqual(proxy["networks"]["wikis"]["name"],
                         self.compose("compose.yml")["networks"]["proxy"]["name"])
        env = (ROOT / "deploy/proxy/.env.example").read_text()
        self.assertRegex(env, r"(?m)^PROXY_TOKEN=$")
        self.assertRegex(env, r"(?m)^COMPOSE_FILE=.*compose\.tls\.yml$")
        self.assertNotRegex(env, r"(?m)^PROXY_(FILES_)?PUBLISH=")
        for path in ["proxy/.env", "wiki/.env", "proxy/secrets/tls.key", "wiki/secrets/git-ssh-key",
                     "wiki/secrets/files-secret"]:
            ignored = subprocess.run(["git", "check-ignore", "-q", "deploy/" + path], cwd=ROOT)
            self.assertEqual(ignored.returncode, 0, path)

    def test_example_versions(self):
        compose = (ROOT / "deploy/wiki/compose.yml").read_text()
        version = re.search(r"\$\{MCP_VERSION:-(\d+\.\d+\.\d+)\}", compose).group(1)
        env = (ROOT / "deploy/wiki/.env.example").read_text()
        self.assertEqual(re.findall(r"(?m)^MCP_VERSION=(.+)$", env), [version])
        deploy = (ROOT / "docs/deploy.md").read_text()
        self.assertEqual(set(re.findall(r"--branch v(\S+)", deploy)), {version})
        docker = (ROOT / "docs/docker.md").read_text()
        self.assertEqual(set(re.findall(r"ghcr\.io/mesilov-llm-wiki/mcp:([\w.-]+)", docker)), {version})


if __name__ == "__main__":
    unittest.main()
