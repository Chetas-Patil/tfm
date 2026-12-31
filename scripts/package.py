#!/usr/bin/env python3
"""Build the four release archives, checksums, and Homebrew formula locally."""

import gzip
import hashlib
import io
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
PLATFORMS = {"darwin": "macos", "linux": "linux"}
ARCHES = {"arm64": "arm", "amd64": "intel"}


def licenses():
    """Include the Go runtime and dependency licenses alongside tfm's MIT license."""
    goroot = subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()
    # Homebrew places the license next to libexec instead of inside it.
    runtime = Path(goroot)
    if runtime.name == "libexec" and not (runtime / "LICENSE").exists():
        runtime = runtime.parent
    modules = {"Go": runtime}
    template = "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Dir}}{{end}}{{end}}"
    deps = subprocess.check_output(["go", "list", "-deps", "-f", template, "."], text=True)
    for line in deps.splitlines():
        name, path = line.split("\t", 1)
        modules[name] = Path(path)
    notices = [f"{name}\n\n{(path / 'LICENSE').read_text()}" for name, path in sorted(modules.items())]
    return "\n\n".join(notices).encode()


def archive(dest, contents):
    # Stable timestamps, ownership and paths across build machines.
    with gzip.GzipFile(str(dest), mode="wb", mtime=0) as compressed:
        with tarfile.open(fileobj=compressed, mode="w") as tar:
            for name, data in contents.items():
                info = tarfile.TarInfo(name)
                info.size = len(data)
                info.mode = 0o755 if name == "tfm" else 0o644
                tar.addfile(info, io.BytesIO(data))
    return hashlib.sha256(dest.read_bytes()).hexdigest()


def build(tag, out):
    notices = licenses()
    checksums = {}
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "tfm"
        for system in PLATFORMS:
            for arch in ARCHES:
                name = f"tfm_{tag[1:]}_{system}_{arch}.tar.gz"
                print(f"Building {name}", flush=True)
                subprocess.run(
                    ["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                     "-ldflags", f"-s -w -X main.version={tag}", "-o", binary, "."],
                    env=dict(os.environ, CGO_ENABLED="0", GOOS=system, GOARCH=arch),
                    check=True,
                )
                checksums[name] = archive(out / name, {
                    "tfm": binary.read_bytes(),
                    "LICENSE": Path("LICENSE").read_bytes(),
                    "THIRD_PARTY_NOTICES": notices,
                })
    (out / "checksums.txt").write_text("".join(
        f"{digest}  {name}\n" for name, digest in sorted(checksums.items())
    ))
    return checksums


def formula(tag, checksums):
    url = "https://github.com/Chetas-Patil/tfm/releases/download"
    lines = [
        "class Tfm < Formula",
        '  desc "Terminal multiplexer with saved workspaces and per-session shell history"',
        '  homepage "https://github.com/Chetas-Patil/tfm"',
        f'  version "{tag[1:]}"',
        '  license "MIT"',
    ]
    for system, platform in PLATFORMS.items():
        lines.extend(["", f"  on_{platform} do"])
        for arch, cpu in ARCHES.items():
            name = f"tfm_{tag[1:]}_{system}_{arch}.tar.gz"
            lines.extend([
                f"    on_{cpu} do",
                f'      url "{url}/{tag}/{name}"',
                f'      sha256 "{checksums[name]}"',
                "    end",
                "",
            ])
        lines[-1] = "  end"
    return "\n".join(lines) + """

  def install
    bin.install "tfm"
    doc.install "THIRD_PARTY_NOTICES"
  end

  test do
    assert_equal "tfm v#{version}", shell_output("#{bin}/tfm --version").strip
    assert_match "new -s NAME", shell_output("#{bin}/tfm help")
  end
end
"""


if __name__ == "__main__":
    if len(sys.argv) != 2 or not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", sys.argv[1]):
        sys.exit("Usage: python3 scripts/package.py vX.Y.Z")
    os.chdir(ROOT)
    tag = sys.argv[1]
    out = ROOT / "dist" / tag
    out.mkdir(parents=True, exist_ok=True)
    (out / "tfm.rb").write_text(formula(tag, build(tag, out)))
    print(f"Packages and Homebrew formula ready in {out}")
