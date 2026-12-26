#!/usr/bin/env python3
"""Download the official llama.cpp acceleration packs and stage them into the
installer payload so they ship pre-installed (no download at first run).

Usage:
  python scripts/fetch_engine_packs.py
  python scripts/fetch_engine_packs.py --only vulkan,cpu
  python scripts/fetch_engine_packs.py --dest dist/windows-amd64/lib/ollamax/plugins/engines

Each pack is extracted to lib/ollamax/plugins/engines/<engine-id>/ together with
a manifest.json understood by the Ollamax engine plugin loader (InstallRoot),
so the app lists them as built-in engines out of the box.

The pack list must stay in sync with engineplugins/pack.go (PackRelease and the
asset names / sizes / sha256 values).
"""

import argparse
import concurrent.futures
import hashlib
import json
import math
import os
import posixpath
import shutil
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request
import zipfile
from datetime import datetime, timezone

PACK_RELEASE = "b13494"

# (pack id, display name, backend, main asset, size, sha256, runtime asset, runtime size, runtime sha256)
PACKS = [
    (
        "vulkan", "Vulkan 通用加速", "vulkan",
        "llama-b13494-bin-win-vulkan-x64.zip", 31021038,
        "8f818781ad7e71cd4456761a57a8dde9b070dc4ec925d8aa76fc5ba84985452f",
        "", 0, "",
    ),
    (
        "cuda12", "NVIDIA CUDA 12.4", "cuda",
        "llama-b13494-bin-win-cuda-12.4-x64.zip", 407531181,
        "cd37e242e9178fedc64b9f8adf44efa64ff1ff1d6956834aa794ef4afc8d99c8",
        "cudart-llama-bin-win-cuda-12.4-x64.zip", 391443627,
        "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6",
    ),
    (
        "cuda13", "NVIDIA CUDA 13.5", "cuda",
        "llama-b13494-bin-win-cuda-13.5-x64.zip", 240125803,
        "6021d84d70431d4be9ab5690adf2e79644d9a91ca5f5a4c01edc8565607cbc8b",
        "cudart-llama-bin-win-cuda-13.5-x64.zip", 426314199,
        "c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba",
    ),
    (
        "rocm", "AMD ROCm 10.0", "rocm",
        "llama-b13494-bin-win-rocm-10.0-x64.zip", 459649077,
        "e045edf10a3ea5c164d053541a40f9eb3c2a57ea7cf238cb7cf9759178037b11",
        "", 0, "",
    ),
    (
        "sycl", "Intel SYCL", "sycl",
        "llama-b13494-bin-win-sycl-x64.zip", 179465445,
        "18e0afcc16e651dbb120a2b56a175c72e144e690af10f5c351c652cfe8988396",
        "", 0, "",
    ),
    (
        "cpu", "CPU 通用兜底", "cpu",
        "llama-b13494-bin-win-cpu-x64.zip", 27699250,
        "60d3182c9ef369847771545e47a28904823e3309ca5c36044f1ab503c00acf9f",
        "", 0, "",
    ),
]

GH_RELEASE = (
    "https://github.com/ggml-org/llama.cpp/releases/download/" + PACK_RELEASE + "/"
)
DEFAULT_MIRRORS = [
    "https://gh-proxy.org/" + GH_RELEASE,
    "https://gh-proxy.com/" + GH_RELEASE,
    "https://www.modelscope.cn/datasets/jfjijiogkijijg/ollamax-engines/resolve/master/",
    GH_RELEASE,
]

USER_AGENT = "Ollamax-EnginePacks/1.0"
CHUNK_MIN = 1 << 20  # 1 MiB minimum range size


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as fh:
        for block in iter(lambda: fh.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


class Progress:
    def __init__(self, label, total):
        self.label = label
        self.total = total
        self.done = 0
        self.lock = threading.Lock()
        self.last = time.time()

    def add(self, n):
        with self.lock:
            self.done += n
            now = time.time()
            if now - self.last >= 2.0 or self.done >= self.total:
                self.last = now
                pct = 100.0 * self.done / self.total if self.total else 0.0
                print(
                    "  %s: %.1f%% (%.1f/%.1f MB)" % (
                        self.label, pct, self.done / 1e6, self.total / 1e6
                    ),
                    flush=True,
                )


def fetch_range(url, start, end, path, progress, timeout=25):
    """Download one small byte range; short-lived connections are rotated so
    proxies cannot throttle long-lived streams."""
    last_err = None
    for attempt in range(5):
        got = 0
        try:
            req = urllib.request.Request(url)
            req.add_header("User-Agent", USER_AGENT)
            req.add_header("Range", "bytes=%d-%d" % (start, end))
            began = time.time()
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                if resp.status not in (200, 206):
                    raise RuntimeError("HTTP %d" % resp.status)
                if resp.status == 200 and start != 0:
                    raise RuntimeError("server ignored Range header")
                with open(path, "r+b") as out:
                    out.seek(start)
                    pos = start
                    while pos <= end:
                        data = resp.read(min(1 << 18, end - pos + 1))
                        if not data:
                            break
                        out.write(data)
                        pos += len(data)
                        got += len(data)
                        progress.add(len(data))
                        # Stall watchdog: abort slow streams and reconnect.
                        if time.time() - began > 12 and got < 256 * 1024:
                            raise TimeoutError("stream too slow (%d bytes in %.0fs)" % (got, time.time() - began))
                    if pos - 1 != end:
                        raise RuntimeError("short read (%d/%d)" % (pos - start, end - start + 1))
            return
        except Exception as err:  # noqa: BLE001 - retry any transport error
            last_err = err
            with progress.lock:
                progress.done -= got
            time.sleep(0.8 * (attempt + 1))
    raise RuntimeError("range %d-%d failed: %s" % (start, end, last_err))


def download_parallel(url, dest, size, sha, connections=16, piece_mb=4):
    """Download url to dest with parallel range requests; verify sha256."""
    if os.path.exists(dest) and sha256_file(dest) == sha:
        print("  cached %s" % os.path.basename(dest), flush=True)
        return
    tmp = dest + ".part"
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    piece = max(256 * 1024, int(piece_mb * 1024 * 1024))
    ranges = []
    start = 0
    while start < size:
        end = min(size - 1, start + piece - 1)
        ranges.append((start, end))
        start = end + 1

    with open(tmp, "wb") as fh:
        fh.truncate(size)
    progress = Progress(os.path.basename(dest), size)
    print(
        "  downloading %s (%.1f MB, %d connections, %d MiB pieces)"
        % (os.path.basename(dest), size / 1e6, connections, piece // (1 << 20)),
        flush=True,
    )
    with concurrent.futures.ThreadPoolExecutor(max_workers=connections) as pool:
        futures = [
            pool.submit(fetch_range, url, s, e, tmp, progress) for s, e in ranges
        ]
        for fut in concurrent.futures.as_completed(futures):
            fut.result()

    got = sha256_file(tmp)
    if got != sha:
        os.remove(tmp)
        raise RuntimeError("sha256 mismatch: got %s want %s" % (got, sha))
    os.replace(tmp, dest)
    print("  verified %s" % os.path.basename(dest), flush=True)


def download_with_mirrors(asset, size, sha, cache_dir, mirrors, connections):
    dest = os.path.join(cache_dir, asset)
    last_err = None
    for base in mirrors:
        url = base.rstrip("/") + "/" + asset
        try:
            download_parallel(url, dest, size, sha, connections)
            return dest
        except Exception as err:  # noqa: BLE001 - try next mirror
            last_err = err
            print("  mirror failed (%s): %s" % (base.split("/")[2], err), flush=True)
    raise RuntimeError("all mirrors failed for %s: %s" % (asset, last_err))


def safe_name(name):
    norm = posixpath.normpath(name.replace("\\", "/"))
    if norm.startswith("/") or norm == ".." or norm.startswith("../") or ":" in norm:
        raise RuntimeError("unsafe zip entry %r" % name)
    return norm


def extract_zip(zip_path, target_dir):
    os.makedirs(target_dir, exist_ok=True)
    with zipfile.ZipFile(zip_path) as zf:
        for info in zf.infolist():
            name = safe_name(info.filename)
            if name == ".":
                continue
            out_path = os.path.join(target_dir, *name.split("/"))
            if info.is_dir():
                os.makedirs(out_path, exist_ok=True)
                continue
            os.makedirs(os.path.dirname(out_path), exist_ok=True)
            with zf.open(info) as src, open(out_path, "wb") as dst:
                shutil.copyfileobj(src, dst, 1 << 20)


def find_server_exe(engine_dir):
    for root, _dirs, files in os.walk(engine_dir):
        if "llama-server.exe" in files:
            rel = os.path.relpath(os.path.join(root, "llama-server.exe"), engine_dir)
            return rel.replace("\\", "/")
    return ""


def install_pack(spec, cache_dir, dest_root, mirrors, connections, force):
    pack_id, name, backend, asset, size, sha, rt_asset, rt_size, rt_sha = spec
    engine_id = os.path.splitext(asset)[0].lower()
    engine_dir = os.path.join(dest_root, engine_id)
    manifest_path = os.path.join(engine_dir, "manifest.json")
    if not force and os.path.exists(manifest_path):
        if find_server_exe(engine_dir):
            print("[%s] already staged at %s" % (pack_id, engine_dir), flush=True)
            return
    if os.path.isdir(engine_dir):
        shutil.rmtree(engine_dir)

    print("[%s] fetching %s" % (pack_id, asset), flush=True)
    main_zip = download_with_mirrors(asset, size, sha, cache_dir, mirrors, connections)
    runtime_zip = ""
    if rt_asset:
        print("[%s] fetching runtime %s" % (pack_id, rt_asset), flush=True)
        runtime_zip = download_with_mirrors(rt_asset, rt_size, rt_sha, cache_dir, mirrors, connections)

    print("[%s] extracting to %s" % (pack_id, engine_dir), flush=True)
    extract_zip(main_zip, engine_dir)
    if runtime_zip:
        extract_zip(runtime_zip, engine_dir)
    exe_rel = find_server_exe(engine_dir)
    if not exe_rel:
        raise RuntimeError("no llama-server.exe in %s" % asset)
    manifest = {
        "id": engine_id,
        "name": name,
        "version": PACK_RELEASE,
        "backend": backend,
        "source": asset,
        "release": PACK_RELEASE,
        "binary": exe_rel,
        "updated_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    }
    with open(manifest_path, "w", encoding="utf-8") as fh:
        json.dump(manifest, fh, indent=2)
    print("[%s] ready: %s" % (pack_id, exe_rel), flush=True)


def main():
    root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--dest",
        default=os.path.join(root, "dist", "windows-amd64", "lib", "ollamax", "plugins", "engines"),
        help="engine plugin root that ships inside the installer",
    )
    parser.add_argument(
        "--cache",
        default=os.path.join(tempfile.gettempdir(), "ollamax-engine-packs"),
        help="directory for downloaded zip archives",
    )
    parser.add_argument("--only", default="", help="comma separated pack ids")
    parser.add_argument("--connections", type=int, default=16)
    parser.add_argument(
        "--mirror",
        action="append",
        default=[],
        help="mirror base URL prefix (repeatable); overrides the built-in list",
    )
    parser.add_argument("--force", action="store_true", help="re-extract even if staged")
    args = parser.parse_args()

    mirrors = args.mirror if args.mirror else DEFAULT_MIRRORS
    only = {x.strip() for x in args.only.split(",") if x.strip()}
    os.makedirs(args.dest, exist_ok=True)
    for spec in PACKS:
        if only and spec[0] not in only:
            continue
        install_pack(spec, args.cache, args.dest, mirrors, args.connections, args.force)
    print("All requested engine packs are staged in %s" % args.dest)


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit(130)
