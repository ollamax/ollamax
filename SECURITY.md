# Security

The Ollamax maintainers take security seriously and will actively work to resolve security issues.

## Reporting a vulnerability

If you discover a security vulnerability, **do not open a public issue**.
Instead, open a private advisory:
<https://github.com/ollamax/ollamax/security/advisories/new>

Please include:

- A description of the vulnerability
- Steps to reproduce the issue
- Your assessment of the potential impact
- Any possible mitigations

We aim to acknowledge reports within 72 hours.

## Supported versions

Security fixes land on the latest release line. The current beta line is
`v0.0.0.1-beta3.2` (and `main`).

## Supply chain

Release artifacts are protected by:

- SHA-256 checksums in `SHA256SUMS.txt`
- Keyless signatures (Sigstore) stored next to each artifact as
  `*.sigstore.json`
- A CycloneDX SBOM (`sbom.cyclonedx.json`) uploaded to every release
- Build provenance attestations (SLSA) for release executables

Verify checksums with:

```sh
sha256sum -c SHA256SUMS.txt
```

**Distribution boundary:** Ollamax is only distributed through
`https://github.com/ollamax/ollamax/releases` (Windows x64 `OllamaxSetup.exe`).
Upstream Ollama install scripts, PyPI `ollamax`, npm `ollamax`, and Docker Hub
images are **not** Ollamax builds.

## Threat model and known limitations

### Cloud endpoints

- `ollama.com` and `registry.ollama.ai` are **upstream Ollama production services**, not operated by this fork.
- Cloud features are **disabled by default in the desktop app**: `app/store` treats an absent `server.json` as `disable_ollamax_cloud: true` and passes `OLLAMAX_NO_CLOUD=1` to the spawned inference daemon. Users must explicitly enable cloud in Settings before cloud prompts or sign-in traffic are sent to an upstream endpoint. Direct CLI `ollamax serve` runs follow `OLLAMAX_NO_CLOUD` and `server.json` as usual.

### API authentication and CORS

- By default the HTTP server binds to loopback (`127.0.0.1:11434`).
- When `OLLAMAX_API_KEY` is set:
  - Non-loopback clients must always present the Bearer key (constant-time comparison).
  - Loopback clients are exempt **only** for direct local connections. Requests carrying `X-Forwarded-For`, `X-Real-IP`, or `Forwarded` headers (e.g. via a reverse proxy on loopback) are **not** exempt and must present the key.
  - Set `OLLAMAX_API_KEY_STRICT=1` to require the key on loopback connections too.
- Listening on a non-loopback address (`0.0.0.0` / `Expose` / non-loopback `listenHost`) **requires** API authentication. If none is configured, the desktop service manager generates and persists a 256-bit `sk-` key automatically. Accepted API key format is `sk-` plus 24–128 characters (`[A-Za-z0-9_-]`).
- Default CORS origins are restricted to `http(s)://localhost`, `http(s)://127.0.0.1` (and ports), plus `app://*`. Non-web wildcard schemes (`file://`, `tauri://`, `vscode-webview://`) are not allowed by default and must be opted into via `OLLAMAX_ORIGINS`.

### Plugins: sandbox vs native execution

- **Marketplace UI plugins** run in an `<iframe sandbox="allow-scripts allow-forms">` without `allow-same-origin` (opaque origin). Host-to-iframe `postMessage` uses targetOrigin `"*"` because an opaque origin cannot be named as a targetOrigin; inbound messages are strictly bound to `event.source === iframe.contentWindow`. Settings writes filter `__proto__` / `constructor` / `prototype` keys and are size-capped.
- **Engine plugins** are native `llama-server` executables running with the user's full permissions. They are **not** sandboxed by the iframe boundary.
- Marketplace bundles enforce: HTTPS-only URLs without credentials/fragments, max 5 redirects with per-hop HTTPS checks, blocking loopback/private/link-local IP targets (and DNS resolution to them), mandatory SHA-256 matching against the index, zip-slip/symlink rejection, and extraction size caps. Extracted regular files are created with `0644` permissions.
- **Publisher signature verification is not enabled by default.** `plugininstall` supports a `Verifier` and `RequireSignature` hook, and `OLLAMAX_REQUIRE_PLUGIN_SIGNATURE=1` rejects bundles lacking a declared signature URL, but full cryptographic publisher verification is not configured in the default desktop host. Only install plugins and engine packs from sources you trust.
- Engine packs default to downloading from official GitHub `ggml-org/llama.cpp` releases first (proxy mirrors only as fallbacks) and verify pinned SHA-256 digests.

### Code review and repository maturity

`main` has GitHub branch protection enabled and requires the aggregated `CI pass` check. The project is young and currently has a single primary maintainer, so external multi-party code-review approval is not yet a separate verification layer. CI exclusions are documented in `CI_EXCLUSIONS.md` with review dates.

### Dependency vulnerability reporting

CI runs `govulncheck` (reachable-symbol analysis) and `npm audit` as gates, in addition to Dependabot and Dependency Review. Raw OSV/Scorecard module-level counts include vulnerabilities in module versions or call paths that Ollamax does not execute; reachable `govulncheck` results are the enforced build gate.

## Repository security controls

- CodeQL static analysis (Go + TypeScript)
- Dependabot updates for Go modules, npm, and GitHub Actions
- Dependency review on every pull request
- Secret scanning (gitleaks) on every push and pull request
- `govulncheck` and `npm audit` vulnerability gates
- OpenSSF Scorecard with published results
- GitHub Actions pinned to full commit SHAs
- Branch protection on `main` requiring the aggregated `CI pass` check

## Security best practices for users

- Keep Ollamax updated to the latest release and verify `SHA256SUMS.txt`.
- Keep `127.0.0.1` binding unless LAN access is genuinely required. When exposing to LAN, configure firewall rules and use the API key.
- Do not run untrusted model files, engine packs, or plugin archives — engine plugins execute native code.
- Monitor the host for unexpected model/plugin activity.

## Contact

Report vulnerabilities through GitHub Security Advisories (link above).
