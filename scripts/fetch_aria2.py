#!/usr/bin/env python3
"""Stage the official aria2c Windows binary into the installer payload.

aria2 is used as the bundled Hugging Face acceleration engine (multi-mirror
URIs, parallel split connections, stall retries, resume control files and
SHA-256 verification). The archive digest is pinned for supply-chain safety.
"""

import argparse
import hashlib
import os
import sys
import urllib.error
import urllib.request
import zipfile

VERSION = "1.37.0"
ASSET = "aria2-1.37.0-win-64bit-build1.zip"
ZIP_SHA256 = "67d015301eef0b612191212d564c5bb0a14b5b9c4796b76454276a4d28d9b288"
EXE_SHA256 = "be2099c214f63a3cb4954b09a0becd6e2e34660b886d4c898d260febfe9d70c2"
UPSTREAM = f"https://github.com/aria2/aria2/releases/download/release-{VERSION}/{ASSET}"
MIRRORS = [
    f"https://gh-proxy.org/{UPSTREAM}",
    f"https://gh-proxy.com/{UPSTREAM}",
    UPSTREAM,
]


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def fetch(cache: str) -> bytes:
    path = os.path.join(cache, ASSET)
    if os.path.isfile(path):
        data = open(path, "rb").read()
        if sha256(data) == ZIP_SHA256:
            return data
    last = None
    for url in MIRRORS:
        try:
            req = urllib.request.Request(url, headers={"User-Agent": "OllamaxBuild/1.0"})
            with urllib.request.urlopen(req, timeout=90) as resp:
                data = resp.read()
            if sha256(data) != ZIP_SHA256:
                raise ValueError(f"SHA-256 mismatch for {url}: {sha256(data)}")
            os.makedirs(cache, exist_ok=True)
            with open(path, "wb") as f:
                f.write(data)
            return data
        except (urllib.error.URLError, ValueError, OSError) as exc:
            print(f"  mirror failed: {url} ({exc})", file=sys.stderr)
            last = exc
    raise RuntimeError(f"unable to fetch {ASSET}: {last}")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--dest",
        default=os.path.join("dist", "windows-amd64", "lib", "ollamax", "aria2"),
    )
    parser.add_argument("--cache", default=os.path.join(os.environ.get("TEMP", "/tmp"), "ollamax-aria2"))
    args = parser.parse_args()

    exe = os.path.join(args.dest, "aria2c.exe")
    if os.path.isfile(exe) and sha256(open(exe, "rb").read()) == EXE_SHA256:
        print(f"aria2c {VERSION} already staged at {exe}")
        return 0

    data = fetch(args.cache)
    with zipfile.ZipFile(os.path.join(args.cache, ASSET)) as z:
        prefix = f"aria2-{VERSION}-win-64bit-build1/"
        os.makedirs(args.dest, exist_ok=True)
        for name in ("aria2c.exe", "COPYING"):
            content = z.read(prefix + name)
            if name == "aria2c.exe" and sha256(content) != EXE_SHA256:
                raise ValueError("aria2c.exe SHA-256 mismatch")
            out = os.path.join(args.dest, name)
            with open(out, "wb") as f:
                f.write(content)
            print(f"staged {out} ({len(content)} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
