"""Export just the pinned wiki content into a new directory."""
import argparse
from pathlib import Path
import subprocess
import tarfile
import tempfile
import yaml

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("out", type=Path)
parser.add_argument("--wiki", type=Path, help="existing local Git checkout")
args = parser.parse_args()
root = Path(__file__).resolve().parents[1]
pin = yaml.safe_load((root / "testdata/golden/hexlet-smm-bible.yaml").read_bytes())["wiki"]
with tempfile.TemporaryDirectory() as temp:
    repo = args.wiki or Path(temp) / "wiki"
    if not args.wiki:
        subprocess.run(["git", "clone", "--no-checkout", pin["repository"], repo], check=True)
    file = Path(temp) / "wiki.tar"
    subprocess.run(["git", "-C", repo, "archive", "-o", file, pin["commit"],
                    "--", "index.md", "knowledge", "raw"], check=True)
    with tarfile.open(file) as archive:
        if not all(m.isdir() or m.isfile() for m in archive):
            raise ValueError("unexpected link or device in wiki")
        args.out.mkdir(parents=True)
        archive.extractall(args.out, filter="data")
print(pin["commit"])
