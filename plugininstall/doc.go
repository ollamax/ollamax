// Package plugininstall downloads, verifies, and atomically installs Ollamax
// plugin bundles from a validated marketplace index.
//
// Rules ("规矩"), matching engineplugins and pluginmarket:
//
//  1. Plugins are never loaded into the host process; installing a plugin
//     only writes files into <root>/<safe-id>/<version>/.
//  2. Bundles are downloaded over https:// (loopback http is never used in
//     production), with hard byte and time budgets, and MUST match the
//     SHA-256 declared in the index. Optional signature verification is run
//     when a verifier is configured.
//  3. Archives are unpacked defensively: no absolute paths, no ".." segments,
//     no backslashes/drive letters, no symlinks or special files, and strict
//     per-file and total extraction size caps (zip-bomb protection).
//  4. The extracted ollamax.plugin.json is re-validated and its id/version
//     must match what was requested.
//  5. Installation is atomic: everything happens in a staging directory on
//     the same volume and is swapped into place with rename. On failure the
//     previous installation and lock file are left untouched.
//  6. plugins.lock.json is updated atomically (write temp + rename) under a
//     process mutex.
package plugininstall
