# Changelog

## [Unreleased]

## [0.2.6] - 2027-01-01

### Added

- Added the built-in `/copy [n]` command, which copies the last `n` completed
  assistant outputs to the clipboard (oldest first, separated by newlines).
- `/usage` cards now show Pegg's 5-hour, weekly, and monthly request-limit usage
  with progress bars for `pegg-forever` sessions; other providers and `pegg team`
  sessions keep the existing card.
- Added the built-in `/usage` command, which appends an ephemeral usage card to the
  chat transcript with context window usage, input/output/total tokens, cost, and the
  active model.
- Built-in slash commands such as `/rename <title>` now appear above skills in
  the `/` command menu and run directly through the ACP command RPC instead of
  being sent as chat messages or added to the queue.
- `/btw` side questions now automatically open the side agent's transcript when
  the side run starts, and **Back** returns to the main conversation.
- `/btw` exchanges now reload in history as transcript cards, keeping each side
  question and answer available after reopening a session.
- Added deterministic `e2eTest` Gradle test task against the real Pegg binary
  and local mock LLM, covering the ACP client/controller prompt, tool,
  permission, cancel, and session flows.
- Stopping a run before any output, or within 10 seconds after output starts, now
  automatically reverts the last message and restores its text and attachments to
  the composer.
- Queued messages: sending while the agent is running now adds the message to a
  queue above the composer instead of being ignored. Click a queued message to
  **Send now** (injected into the running agent between steps) or **Cancel &
  edit** (returns the message and its attachments to the composer). Press **Alt+Q**
  to open the actions for every queued message from the keyboard, use
  **Left**/**Right** to switch between them, and **Enter** to confirm. Multiple
  queued messages run in order as each run finishes, and the queue stays in sync
  across clients.
- Subagents now stream live progress, surface provider retry warnings on their
  task card and transcript, and stop when their run or session is cancelled.
  Stalled provider requests are detected for both streaming and non-streaming
  calls.
- Active work tracking now shows live shell and subagent counts beside the model
  chip with a blue shimmer effect (`2 subagents · 1 shell`). It stays visible
  whether the main agent is running or idle, includes background work, hides
  finished items, and opens a centered **Active work** modal. Shells show their
  full command and a live streaming terminal view styled like the bash tool;
  subagents show their name and current tool activity and open the existing
  subagent chat. Task rows update their activity from live tool calls.
- Chat history now supports **Compact** (default) and **Detailed** modes,
  configurable under **Settings → Tools → Pegg → Chat history**. Compact groups
  consecutive reasoning and tool calls behind a shimmering activity summary
  such as `Ran 9 commands · read 3 files`; expanding a group shows one-line
  rows, and expanding a row opens the full tool card or reasoning text.
- Reverting a message now lists the rolled-back file changes above the composer
  with git-style green `+` and red `-` line counts. **Undo revert** in the
  panel's top-right restores the removed messages and re-applies the file
  changes. Reverting a message from before a context compaction also detaches
  newer compacted sessions from the chain so the reverted session is the latest
  head again; undo revert restores them.
- Error and warning notifications now use a central dismissible toast stack
  above the composer with kind-specific lifetimes (errors at least 10 seconds),
  deduplication, progress bars, and a close button. Host action failures are
  routed into the same stack instead of showing a persistent error line. Retry
  warnings also stay in the chat transcript as one coalesced notice.

### Changed

- Markdown rendering now uses the shared renderer also used by the desktop app:
  code blocks include a Copy button with language-aware highlighting, markdown
  links open safely with `target="_blank"` and `rel="noreferrer noopener"`, and
  sanitization also strips form controls, inline styles, injected buttons, and
  unsafe link protocols.

### Fixed

- Historical task cards restored from session history no longer stay stuck as
  `running` with `starting subagent…`; restored background subagent starts are
  finalized as `background`, while live background tasks still show as running
  until their subagent attaches or finishes.

## [0.2.5] - 2026-12-02

### Added

- Prompt history: with an empty composer, Up recalls the previous prompt and
  repeated Up/Down walk that session's prompts. Editing or moving the caret ends
  browsing, and Down past the newest entry restores the draft. Mention/skill
  menus keep the arrows.

### Changed

- Todo/plan updates now render as an inline plan card at the latest
  `todowrite` in each message instead of a panel above the composer. Older
  updates in the same message collapse into the last card, a new list in a
  later message appears as a new card, and the plan no longer follows you into
  new messages.

## [0.2.4] - 2026-11-12

### Added

- Write tool cards now render syntax-highlighted code (as in the desktop app)
  instead of a diff; edit tool cards render a syntax-highlighted inline
  GitHub-style diff with line numbers, hunks, and add/remove highlighting,
  themed to the IDE. **View diff** still opens the native editor diff for edits.
- Unified **TASK** card for `task` calls: subagent name/type, prompt, background
  badge, live activity, final response, usage/duration, and an in-place transcript
  while running; fork subagents keep the standalone subagent card.
- Background subagent completions now stream into the chat as a continuation run
  (the orchestrator wakes automatically) instead of appearing only after a reload.
- Restored sessions render the persisted TASK result from the `task` tool message.

- Full ACP v1 client rework: session modes, model and config-option pickers,
  session list, load, resume, delete, and close, plus the standard
  `session/set_model` and `session/set_config_option` methods.
- Session message attachments: dropped files attach, persist, and render in the
  chat history, with a matching `sendfile` tool.
- Skill hub support: browse, search, and install skills from the composer.
- Lazy-loaded long session history with a "load earlier messages" control.
- Bash tool cards stream stdout/stderr live while the command runs and stay
  expanded until it completes.
- Bash tool cards are now terminal-style: traffic-light header, `$ command`
  prompt, live tail while running, exit-code footer, and a copy action.

### Fixed

- Scroll-back through older messages is now anchored: loading a page no longer
  jumps the viewport or forces it back to the bottom while the agent streams.
- Sessions now restore more history up front and load older messages in larger
  batches while scrolling back.
- TASK cards now flip from running to done as soon as their background subagent
  finishes, without reloading the session.
- Restored edit tool cards now show their diff again after reloading a session.
- TASK cards no longer scroll internally: long prompts and results collapse with
  a `…` hint, expanding grows the card and reveals more (still capped, never
  unbounded), like the TUI.
- Empty sessions (no messages yet) are hidden from the sessions tab, so clients
  that open a session eagerly no longer leave blank entries.
- Model and mode pickers now populate from the session `models` field and
  `configOptions`, so they are available immediately after a session starts.

## [0.2.3] - 2026-11-06

### Added

- Session message attachments: dropped files attach, persist, and show in the
  chat history.
- Skill hub support: browse, search, and install skills from the composer.
- Session list changes are pushed to the plugin, so the sessions tab refreshes
  without a manual reload.

### Changed

- Long session history is lazy-loaded, so opening a large session no longer
  blocks the chat.

## [0.2.2] - 2026-10-26

### Added

- Live runs are synced across all clients, so a run started elsewhere appears in
  the plugin in real time.

### Fixed

- Restored compatibility with IntelliJ Platform 2026.2 and later.
- Updated the plugin id.

## [0.2.1] - 2026-10-23

### Added

- IntelliJ Platform plugin with a Pegg tool window, ACP chat, sessions, tools,
  subagents, plans, permissions, attachments, voice input, and editor actions.
- Shared `pkg/chat-ui` renderer used by both the VS Code extension and the
  JetBrains plugin.
- Inline, searchable mode and model pickers anchored above the composer.
- Subagent cards with in-place transcripts; the orchestrator's `task` tool is
  hidden in favour of the subagent card.
- Sessions tab with search, resume, rename, delete, and refresh.
- Editor, project-view, and intention actions for explain, edit, ask, review,
  fix, tests, docs, and diagnostics.
- Checksum-verified CLI discovery and download, including workspace `bin/pegg`,
  PATH/profile directories, and the IDE config cache.
- Status bar widget, settings UI, logging, binary diagnostics, and restart.

### Fixed

- Chat tab blank state when the server state omitted empty collections.
- Theme-aware hover colors, font fallbacks, and scrollbars for JCEF.
- Mode/model pickers no longer open as separate windows or stay above the IDE.

## [0.2.0] - 2026-10-22

- Initial IntelliJ Platform plugin release with chat, sessions, tools,
  subagents, permissions, attachments, voice, editor actions, and binary
  management.

[Unreleased]: https://github.com/peggco/pegg/compare/v0.2.3...HEAD
[0.2.3]: https://github.com/peggco/pegg/compare/v0.2.2...v0.2.3
[0.2.2]: https://github.com/peggco/pegg/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/peggco/pegg/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/peggco/pegg/commits/v0.2.0
