// Package pluginhost connects the plugin marketplace index, the installer and
// per-plugin state (enabled flag, settings) for the desktop UI server.
//
// Host never executes plugin code itself: UI contributions (pages, styles,
// settings sections) are static files served from the installed plugin
// directory and rendered by the frontend inside a sandboxed frame that talks
// to the host through a postMessage bridge.
//
// Rules ("规矩"):
//
//  1. Only installed plugins can be enabled, configured or served. Every
//     mutation validates the plugin id with pluginmarket.ValidatePluginID.
//  2. Settings are a JSON object per plugin, capped at 64 KiB, stored in
//     <root>/plugins.state.json written atomically (temp + rename).
//  3. Static assets are read-only, must stay inside the plugin directory, must
//     be regular files, and are served only while the plugin is enabled.
//  4. Catalog failures fall back to the last known good index (marked stale)
//     when one exists, so the marketplace UI still renders offline.
package pluginhost
