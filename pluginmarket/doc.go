// Package pluginmarket implements Ollamax plugin manifests and the plugin
// marketplace index (format 1) — generation, strict validation, and install
// target resolution.
//
// Design rules ("规矩"), aligned with engineplugins:
//
//  1. Nothing in this package executes plugin code. Generating or validating
//     an index only reads manifests and hashes files.
//  2. Every plugin manifest is validated before use: a safe ID, known
//     capabilities and permissions, a relative entry path, and a SemVer
//     version. Unknown JSON fields are rejected so typos cannot silently
//     disable a security check.
//  3. Remote bundles are always integrity-locked: https sources MUST carry a
//     SHA-256 digest, git sources MUST pin a full 40-hex commit, and URLs must
//     use https:// (never http:, credentials, or URL fragments).
//  4. Index validation never panics on untrusted input. Every violation is
//     reported as MarketIndexError with the offending JSON path.
package pluginmarket
