# Changelog

## Unreleased

## 0.2.6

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
- Added deterministic end-to-end tests against the real Pegg binary and local
  mock LLM, covering the chat controller prompt/tool/permission/cancel flows and
  the webview host contract.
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
- Chat history now supports **Compact** (default) and **Detailed** modes via
  `pegg.chat.historyMode`. Compact groups consecutive reasoning and tool calls
  behind a shimmering activity summary such as `Ran 9 commands · read 3 files`;
  expanding a group shows one-line rows, and expanding a row opens the full
  tool card or reasoning text.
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
- Historical task cards restored from session history no longer stay stuck as
  `running` with `starting subagent…`; restored background subagent starts are
  finalized as `background`, while live background tasks still show as running
  until their subagent attaches or finishes.
- Markdown rendering now uses the shared renderer also used by the desktop app:
  code blocks include a Copy button with language-aware highlighting, markdown
  links open safely with `target="_blank"` and `rel="noreferrer noopener"`, and
  sanitization also strips form controls, inline styles, injected buttons, and
  unsafe link protocols.

## 0.2.5

- Todo/plan updates now render as an inline plan card at the latest
  `todowrite` in each message instead of a persistent panel above the
  composer. Older updates in the same message collapse into the last card, a
  new list in a later message appears as a new card, and the plan no longer
  follows you into new messages.
- Prompt history: with an empty composer, Up recalls the previous prompt and
  repeated Up/Down walk that session's prompts. Editing or moving the caret ends
  browsing, and Down past the newest entry restores the draft. Mention/skill
  menus keep the arrows.

## 0.2.4

- Scrolling back through a long session is now smooth and anchored: loading an
  older page no longer jumps the viewport or snaps it back to the bottom, and
  streamed replies only follow while you are already at the bottom.
- Sessions now restore more history up front and load older messages in larger
  batches while scrolling back.
- Write tool cards now render syntax-highlighted code (as in the desktop app)
  instead of a diff; edit tool cards render a syntax-highlighted inline
  GitHub-style diff with line numbers, hunks, and add/remove highlighting,
  themed to VS Code. **View diff** still opens the native editor diff for edits.
- Unified **TASK** card for `task` calls: subagent name/type, prompt, background
  badge, live activity, final response, usage/duration, and live **History**;
  fork subagents keep the standalone subagent card.
- Background subagent completions now stream into the chat as a continuation run
  (the orchestrator wakes automatically) instead of appearing only after a reload.
- Restored sessions render the persisted TASK result from the `task` tool message.
- TASK cards now flip from running to done as soon as their background subagent
  finishes, without reloading the session.
- TASK cards no longer scroll internally: long prompts and results collapse with
  a `…` hint, expanding grows the card and reveals more (still capped, never
  unbounded), like the TUI.
- Empty sessions (no messages yet) are hidden from the sessions tree and resume
  picker, so clients that open a session eagerly no longer leave blank entries.
- Full ACP v1 client rework: session modes, model and config-option pickers,
  session list, load, resume, delete, and close, plus the standard
  `session/set_model` and `session/set_config_option` methods.
- Model and mode pickers now populate from the session `models` field and
  `configOptions`, so they are available immediately after a session starts.
- Session message attachments: dropped files attach, persist, and render in the
  chat history, with a matching `sendfile` tool.
- Skill hub support: browse, search, and install skills from the composer.
- Lazy-loaded long session history with a "load earlier messages" control.
- Bash tool cards stream stdout/stderr live while the command runs and stay
  expanded until it completes.
- Bash tool cards are now terminal-style: traffic-light header, `$ command`
  prompt, live tail while running, exit-code footer, and a copy action.
- Restored edit tool cards now show their diff again after reloading a session.

## 0.2.3

- Session message attachments: dropped files attach, persist, and show in the
  chat history.
- Skill hub support: browse, search, and install skills from the composer.
- Session list changes are pushed to the extension, so the sessions tree
  refreshes without a manual reload.
- Long session history is lazy-loaded, so opening a large session no longer
  blocks the chat.

## 0.2.2

- Live runs are synced across all clients, so a run started elsewhere appears in
  the extension in real time.

## 0.2.1

- The binary version check now reports why a candidate was rejected instead of
  a generic "failed its version check" message.
- The version probe runs inside the workspace instead of the extension host
  working directory, which can be `/` or the application bundle.
- Binary discovery also searches the well known install directories and the
  `PATH` declared in the shell profiles, so VS Code started from the Dock or
  the Finder finds an existing installation.
- `pegg.binary.version` set to `latest` now uses the release download endpoint
  instead of a tag that does not exist.
- New `Pegg: Diagnose Binary` command that lists every probed location, the
  detected version and the failure reasons.
- The Pegg process inherits the augmented `PATH`, so shell tools keep working
  in GUI launches.
- Tool cards follow the TUI: simple tools (`read`, `glob`, `grep`, `fetch`, …)
  collapse to one status line and stay collapsed unless they fail; raw JSON
  arguments are no longer shown, `bash` keeps its output and `edit`/`write`
  keep the diff button.
- Subagents render as their own card with the task and status. Clicking it
  opens the subagent chat (only that agent's messages) with a Back button.
  Internals of a subagent no longer leak into the main transcript. Requires the
  `pegg` CLI from this version (`toolName` and `subagent` updates).
- Click a user message to open a small menu with **Copy**, **Fork from here** and
  **Revert to here**, matching the TUI. Forking switches to a new session with
  the messages before that point; reverting removes the message and everything
  after it and puts the text back into the composer. Requires the
  `pegg.history` CLI capability.

## 0.2.0

- Initial VS Code extension release.
- Streaming ACP chat, sessions, modes, models, permissions, questions, plans,
  subagents, diffs, attachments, voice input, and slash commands.
- `@pegg` chat participant and editor, diagnostics, SCM, and status bar
  integrations.
- Automatic checksum-verified binary download with PATH and workspace overrides.
- Inline composer design with an autocomplete `@` file picker and `/` skill picker.
- Stable streaming message grouping, merged reasoning/content blocks, and visible command output in tool cards.
- Server-side voice recording through Pegg (no browser microphone permission).
- New `Pegg: Connect Team` command.
- New chats start a fresh session instead of resuming the last one automatically.
- Fixed the engine exiting after a prompt, so follow-up messages stay in the same session.
- Current sessions are marked in the sessions tree and resume picker.
- Editor right-click Pegg submenu, editor-title AI actions, selection/file quick picks, and new Ask/Edit/Document/Optimize/Security actions.
