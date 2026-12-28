package version

// Version defaults to the current release tag when built without ldflags;
// release builds override it via -X github.com/ollamax/ollamax/version.Version=...
var Version string = "0.0.0.1-beta3.2"
