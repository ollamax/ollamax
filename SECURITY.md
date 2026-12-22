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
`v0.0.0.1-beta1`.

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

## Repository security controls

- CodeQL static analysis (Go + TypeScript), `security-extended` query pack
- Dependabot updates for Go modules, npm, and GitHub Actions
- Dependency review on every pull request (fails on high severity)
- Secret scanning (gitleaks) on every push and pull request
- `govulncheck` and `npm audit` vulnerability gates
- OpenSSF Scorecard with published results
- All GitHub Actions pinned to full commit SHAs
- Branch protection on `main` requiring the aggregated `CI pass` check

## Security best practices for users

- Keep Ollamax updated to the latest release
- Bind the server to loopback (`127.0.0.1`) — it is the default; do not expose
  `OLLAMAX_HOST=0.0.0.0` to untrusted networks without a reverse proxy and
  authentication
- Do not run untrusted model files or engine plugin archives
- Monitor the host for unexpected model/plugin activity

## Contact

Report vulnerabilities through GitHub Security Advisories (link above).
