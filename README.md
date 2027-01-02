<p align="center">
  <a href="https://github.com/ollamax/ollamax">
    <img src="docs/ollamax-trademark.svg" alt="ollamax" width="200"/>
  </a>
</p>

# Ollamax

Ollamax is a community Windows desktop fork of [Ollama](https://github.com/ollama/ollama) with pluggable inference engines, an in-app GGUF model store, a multi-mirror Hugging Face downloader, and a built-in GGUF conversion pipeline.

> **Scope and trademark notice**
>
> - Ollamax is an independent community fork. It is **not** affiliated with, endorsed by, or maintained by the upstream Ollama project. `ollama.com` and `registry.ollama.ai` belong to upstream Ollama — they are **not** reserved for Ollamax and are live services.
> - Ollamax currently ships **Windows x64** prebuilt installers only (prerelease beta). macOS, Linux, Docker, PyPI, npm, Homebrew, and Arch packages are **not** published by Ollamax.
> - This fork is early-stage: the vast majority of the code is inherited from upstream Ollama. Review [SECURITY.md](SECURITY.md) for the threat model and limitations before relying on it.

## What works today

- **Preinstalled acceleration engines** — four official `llama.cpp` b13494 Windows builds bundled into the installer: **Vulkan** (recommended; Intel Arc / AMD / NVIDIA), **CUDA 12.4 + cudart/cublas**, **CUDA 13.5 + cudart/cublas**, and **CPU** fallback. No engine download is required on first launch. Measured sizes (compressed download archive vs unpacked folder on disk):

  | Engine | Compressed archive(s) | Unpacked on disk |
  |---|---|---|
  | Vulkan | 29.6 MiB (31,021,038 B) | ~77 MB |
  | CUDA 12.4 + cudart | 762.0 MiB total (388.7 + 373.3 MiB) | ~1.4 GB |
  | CUDA 13.5 + cudart | 635.6 MiB total (229.0 + 406.5 MiB) | ~817 MB |
  | CPU | 26.4 MiB (27,699,250 B) | ~70 MB |

- **Hugging Face mirror downloader** (`/hf`) — paste a `huggingface.co` model URL, probe mirrors (`hf-mirror.net`, `hf-mirror.com`, `huggingface.co`) by latency and throughput, and download with bundled **aria2 1.37.0** using multiple mirror URIs, parallel connections, stall retries, resume, and SHA-256 verification. The destination folder can be chosen per download or in Settings.
- **GGUF conversion** (`/convert`) — convert Hugging Face weight directories (FP16/BF16) or re-quantize existing GGUF files using a bundled Unsloth / `unsloth_zoo` runtime (Python 3.12.10) or `llama.cpp` scripts + `llama-quantize`. Includes native folder/file browse buttons, custom output directory, and one-click model import.
- **ModelScope model store, GGUF import, pluggable engine plugins, and bilingual UI** (中文 / English).

## Download (Windows x64 only)

Download from **this repository's GitHub Releases**:

- All releases: <https://github.com/ollamax/ollamax/releases>
- Current beta: `v0.0.0.1-beta3.2` → `OllamaxSetup.exe` (prerelease)

`OllamaxSetup.exe` is approximately **1.7 GB** because it embeds the converter runtime and four acceleration backends; installed footprint is approximately **3.7 GB**. You can choose the install drive and model directory.

Verify integrity before running:

```powershell
(Get-FileHash .\OllamaxSetup.exe -Algorithm SHA256).Hash.ToLower()
```

Compare with the asset digest on the release page and the published `SHA256SUMS.txt` (`sha256sum -c SHA256SUMS.txt` on systems with GNU coreutils). Releases also include a Sigstore bundle (`OllamaxSetup.exe.sigstore.json`), a CycloneDX SBOM, and build provenance attestations.

> **Do not use upstream install scripts for Ollamax**
>
> `curl https://ollama.com/install.sh | sh` and `irm https://ollama.com/install.ps1 | iex` install **upstream Ollama**, not Ollamax. Likewise, the `ollamax` package on PyPI is unrelated to this repository, and there is no `ollamax` npm package or `ollamax/ollama` Docker Hub image.

### macOS / Linux

No prebuilt Ollamax binaries are published for macOS or Linux. Advanced users can build from source using [docs/development.md](docs/development.md); desktop GUI features are tested primarily on Windows.

## Cloud and privacy

- **Cloud features are disabled by default in the desktop app** (its spawned service receives `OLLAMAX_NO_CLOUD=1` until you enable cloud in Settings). Local inference, local GGUF import, the model store, and the REST API work without any cloud connection. When running `ollamax serve` directly from a terminal, set `OLLAMAX_NO_CLOUD=1` or `"disable_ollamax_cloud": true` in `~/.ollamax/server.json` to disable cloud calls.
- When you explicitly enable cloud in Settings (or configure `~/.ollamax/server.json` with `"disable_ollamax_cloud": false`), cloud model requests, web search, and sign-in go to **upstream Ollama (`ollama.com`)**. Enabling cloud sends your prompts and authentication to that service — it is not a private Ollamax-run backend.

## REST API

The local REST API listens on `127.0.0.1:11434` by default (loopback only). Compatible clients built for Ollama's HTTP API can point at it (Python's official `ollama` package or JavaScript's `ollama` package work against the HTTP endpoint; there is no separate `ollamax` PyPI/npm client).

```sh
curl http://127.0.0.1:11434/api/tags
```

## CLI and GUI feature parity

Every desktop capability is also a CLI command, and every CLI command can be run inside the desktop GUI from the built-in **CLI Terminal** page (`/cli` in the sidebar) with live output, cancellation, command history and a form-based quick panel. Both sides share the same backend packages and on-disk state (see [docs/CLI_GUI_PARITY.md](docs/CLI_GUI_PARITY.md) for the full matrix).

New GUI-derived CLI groups:

- `ollamax hf resolve|files|download` — Hugging Face mirror probing, file listing and aria2 multi-mirror downloads (`--gguf`, `--files`, `--dest`, `--import` for one-step download-and-register).
- `ollamax convert status|inspect|run` — GGUF conversion environment check, input inspection and conversion/quantization with `--import`.
- `ollamax store search|files|download` — ModelScope model store search, variants and verified GGUF downloads that register locally.
- `ollamax import FILE.gguf` — import a local GGUF into the model library (`--author`, `--name`, `--tag`, `--replace`).
- `ollamax engines list|packs|install-pack|install-zip|enable|disable|remove|reset|refresh` — engine plugins and official llama.cpp packs.
- `ollamax plugins market|installed|install|uninstall|enable|disable|settings-get|settings-set|runtime` — marketplace plugins.
- `ollamax models migrate` and `ollamax config ...` (`show`/`set`/`paths`/`runtime`/`cloud`) and `ollamax chats list|show|rename|delete` — desktop settings, directories, runtime tuning and conversation history from the terminal.

## Plugins: trust and sandbox boundaries

Ollamax distinguishes two mechanisms that both use the word "plugin":

- **Marketplace UI plugins** render inside an `<iframe sandbox="allow-scripts allow-forms">` (no `allow-same-origin`) and communicate with the host only via validated `postMessage` events. They do not execute host code directly.
- **Engine plugins** are native `llama-server` binaries executed as processes with the current user's permissions. They are **not** sandboxed.

Marketplace archives are restricted to HTTPS URLs, block private/loopback IP targets and unsafe redirects, enforce SHA-256 checksums pinned in the marketplace index, reject zip-slip/symlinks, and cap archive sizes. Cryptographic publisher signatures are **not** verified by default today; only install plugin bundles from sources you trust. Set `OLLAMAX_REQUIRE_PLUGIN_SIGNATURE=1` (or a custom host config) to reject bundles without a declared signature.

## Performance honesty

Published performance numbers so far cover non-inference paths: cached manifest listing (`/api/tags` 621 ms → 7.2 ms on a local warm-cache benchmark) and multi-connection download throughput. Ollamax makes **no** inference speed (tok/s, time-to-first-token, or VRAM) superiority claim over upstream Ollama, llama.cpp server, or LM Studio without same-hardware, same-model benchmarks.

## Building from source

Prerequisites and platform notes: [docs/development.md](docs/development.md).

```sh
cmake -B build .
cmake --build build --parallel 8
./ollamax serve
```

For a full Windows desktop package including preinstalled engines, bundled aria2c, and the converter runtime, see `scripts/build_windows.ps1` (requires Inno Setup 6, Vulkan SDK for Vulkan builds, and Python 3.12 for staging scripts).

## License and acknowledgements

- Based on [Ollama](https://github.com/ollama/ollama) (MIT), [llama.cpp](https://github.com/ggml-org/llama.cpp) (MIT, founded by Georgi Gerganov), and [Unsloth](https://github.com/unslothai/unsloth) / `unsloth_zoo`.
- Bundled `aria2` is GPL-2.0-or-later; its license text is included in the installed payload (`lib/ollamax/aria2/COPYING`).
