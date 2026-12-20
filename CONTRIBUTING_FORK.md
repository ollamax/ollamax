# Contributing to Ollamax

Ollamax is a community fork of [Ollama](https://github.com/ollama/ollama).
Contributions are welcome — bug reports, fixes, engine plugins, and model-store
improvements are especially useful.

## Ground rules

1. **Upstream compatibility.** Keep the HTTP API (`/api/*`) and the Modelfile
   format compatible with upstream Ollama. Do not rename endpoints or fields.
2. **Terminology is not translated.** In the UI, tokens stay `tokens`, API stays
   `API`, and technical identifiers stay as-is. Only prose is localized.
3. **Engine plugins stay out-of-process.** Never load an engine binary into the
   main Go process. See `docs/ENGINE_PLUGINS.md`.
4. **No secrets.** Do not commit credentials, signing keys, or tokens. CI
   secrets are referenced by name only.

## Development

```sh
# Pure Go iteration against an existing native payload
go run . serve

# Full build (native payload + Go binary)
cmake -S . -B build -G Ninja
cmake --build build --parallel 8

# Frontend
cd app/ui/app && npm install && npm run build

# Tests
go test ./...
```

## Rebranding convention

The fork uses `ollamax` for display names, environment variables (`OLLAMAX_*`),
the Go module path (`github.com/ollamax/ollamax`), and the config directory
(`~/.ollamax`). The npm package `ollama` and the `Ollama` type it exports are
upstream identifiers and must keep their original names.

## License

By contributing you agree that your contribution is licensed under the MIT
License, the same license that covers this project and upstream Ollama.
