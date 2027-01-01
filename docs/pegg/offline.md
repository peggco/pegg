---
icon: lucide/wifi-off
---

# Offline mode

Pegg can be built as an offline variant (`pegg-offline`) for air-gapped and
privacy-sensitive environments where the binary must run without internet access,
for example with local model providers such as Ollama, LM Studio, or vLLM.

## Build

```bash
make build-offline
./bin/pegg-offline version
# pegg-offline version 0.2.5
```

`make build-offline` downloads `https://cdn.pegg.dev/models-v2.json` at build
time into `internal/llm/models-v2.json`, compiles with `-tags offline`, and embeds
the catalog into the binary. The generated file is gitignored.

- Override the catalog URL with `MODELS_V2_URL`.
- Use a local catalog for air-gapped build pipelines with `MODELS_V2_FILE`:

```bash
MODELS_V2_FILE=/path/to/models-v2.json make build-offline
```

At runtime the offline build never requests the models catalog. Provider model
discovery still talks to the provider `base_url` you configure, so local providers
work normally while cloud providers simply fail as expected without connectivity.

## Updates

Automatic update checks at startup are disabled in offline builds:

- TUI, CLI diagnostics (`pegg doctor`), and Connect do not check for updates on
  their own.
- Desktop skips its automatic startup update check when the selected agent binary
  is `pegg-offline`.
- Only `models-v2` is embedded; user-triggered network features such as catalog,
  hub, login, and team flows remain available when connectivity exists.

Manual updates remain available when connectivity is provided:

- CLI: `pegg-offline update`
- TUI: **Settings → System → Check for updates**
- Desktop: **Settings → System → Check for updates** (when `pegg-offline` is the
  selected binary)
- Connect: `settings.system.update.check` / `settings.system.update.apply`

Manual updates resolve the `pegg-offline_<os>_<arch>` release archive from the
same GitHub release and replace the running `pegg-offline` binary. Keep the binary
named `pegg-offline` for in-place updates.

Release builds publish both `pegg_<os>_<arch>` and `pegg-offline_<os>_<arch>`
archives in the same GitHub release, covered by `checksums.txt`.

## Desktop

Desktop can use the offline agent without a separate desktop build. In
**Settings → System**, use **Locate** to select a `pegg-offline` binary (or set
`pegg.binaryPath` in `~/.pegg/bin/desktop.json`). The binary row shows `offline`.

With `pegg-offline` selected:

- Automatic desktop/agent update checks are skipped at startup.
- Manual **Settings → System** checks still work: the desktop app updates as
  `pegg-desktop`, while the agent updates as `pegg-offline` at the selected target
  path when that directory is writable.
- **Update agent** downloads the `pegg-offline` asset next to the current offline
  binary and keeps the custom binary preference instead of falling back to plain
  `pegg`.
