"""Points the Homebrew formula and Scoop manifest at a release.

Usage: python3 .github/update_packages.py TAG CHECKSUMS_FILE
"""
import pathlib
import re
import sys

tag, checksums = sys.argv[1:]
if not re.fullmatch(r"v\d+\.\d+\.\d+", tag):
    sys.exit(f"not a release tag: {tag}")
sums = {}
for line in pathlib.Path(checksums).read_text().splitlines():
    digest, name = line.split()
    sums[name] = digest


def update(path, archives):
    text = path.read_text()
    text, found = re.subn(
        r'(/releases/download/)[^/]+/nbcli-v[\d.]+-([^"]+)(".*?")[0-9a-f]{64}"',
        lambda m: f'{m[1]}{tag}/nbcli-{tag}-{m[2]}{m[3]}{sums[f"nbcli-{tag}-{m[2]}"]}"',
        text,
        flags=re.DOTALL,
    )
    if found != archives:
        sys.exit(f"{path}: expected {archives} archives, found {found}")
    # version "1.2.3" in the formula, "version": "1.2.3" in the manifest
    text = re.sub(r'(\bversion"?:? ")[^"]+', rf"\g<1>{tag[1:]}", text)
    text = re.sub(r'("extract_dir": "nbcli-)v[\d.]+', rf"\g<1>{tag}", text)
    path.write_text(text)


root = pathlib.Path(__file__).resolve().parent.parent
update(root / "Formula/nbcli.rb", 2)
update(root / "bucket/nbcli.json", 1)
