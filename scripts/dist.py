"""Build gws release archives from this checkout without modifying its source."""
import gzip
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
DOCS = ("LICENSE", "README.md", "README.en.md", "CHANGELOG.md")
TARGETS = ("darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64")


def archive(path, binary):
    with path.open("wb") as raw, gzip.GzipFile(fileobj=raw, mode="wb", filename="", mtime=0) as gz:
        with tarfile.open(fileobj=gz, mode="w") as tar:
            for src in [binary, *(ROOT / doc for doc in DOCS)]:
                info = tarfile.TarInfo(src.name)
                info.size = src.stat().st_size
                info.mode = 0o755 if src == binary else 0o644
                with src.open("rb") as content:
                    tar.addfile(info, content)


def main():
    tag = os.environ.get("VERSION", "")
    number = r"(?:0|[1-9][0-9]*)"
    if not re.fullmatch(rf"v{number}\.{number}\.{number}(?:-(?:alpha|beta|rc)\.{number})?", tag):
        raise SystemExit("Set VERSION to a release tag such as v1.2.3 or v1.2.3-rc.1")
    out = ROOT / "dist" / tag
    out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=out) as tmp:
        binary = Path(tmp) / "gws"
        checksums = []
        for target in TARGETS:
            system, arch = target.split("_")
            print(f"Building {tag} for {system}/{arch}", flush=True)
            env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0")
            flags = f"-s -w -X github.com/sanm00/gitworkspace/internal/cli.version={tag}"
            subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags", flags,
                            "-o", binary, "./cmd/gws"], cwd=ROOT, env=env, check=True)
            package = Path(tmp) / f"gws_{tag}_{target}.tar.gz"
            archive(package, binary)
            digest = hashlib.sha256(package.read_bytes()).hexdigest()
            checksums.append(f"{digest}  {package.name}\n")
        for package in Path(tmp).glob("*.tar.gz"):
            package.replace(out / package.name)
        manifest = Path(tmp) / "SHA256SUMS"
        manifest.write_text("".join(checksums), encoding="ascii")
        manifest.replace(out / manifest.name)
    print(out)


if __name__ == "__main__":
    main()
