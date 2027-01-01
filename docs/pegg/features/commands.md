---
icon: lucide/square-terminal
---

# Commands

Pegg has two kinds of slash entries, both shown in the `/` picker:

- **Commands** are real actions executed by the client through a shared command
  registry. They are not sent to the model and are never queued or written to
  session history. Every command declares whether it requires an active session,
  can run while the agent is idle, and can run while the agent is busy.
- **Skills** are instructions: typing `/name` makes Pegg issue a `loadskill` tool
  call, so the skill's instructions arrive as a tool result (or run as a
  background subagent for `context: fork` skills). The built-in skill commands
  are `/init`, `/batch`, `/orchestrate`, `/goal`, `/review`, `/rule`, and
  `/skillify` — and you can
  [add your own](../configurations/skills.md#creating-your-own)
  with a `SKILL.md` file.

In the TUI and the [VS Code extension](../usage/vscode.md), type `/` in the input to
open the picker and filter by name. Commands are listed above skills. The same
token works in the CLI (`pegg run "/init"`) and inside subagent task messages.
Plugin commands can opt into the picker by setting `Slash` on their
`CommandSpec`.

In VS Code, the `@pegg` chat participant also exposes `/explain`, `/fix`,
`/review`, `/tests`, `/init`, `/rule`, and `/batch` directly in the Chat view.

## Built-in commands

### `/rename`

Renames the current session:

```
/rename New session title
```

Requires an active session. It works whether the agent is idle or currently
running, and it does not interrupt, queue, or send anything to the model. The
new title is stored on the session and advertised to clients through the normal
session-title update.

### `/usage`

Shows a one-time usage snapshot for the current session:

```
/usage
```

Requires an active session and works whether the agent is idle or running. It does not
call the model, interrupt the current run, or write anything to session history. The
result is a compact usage card appended to the bottom of the live transcript in the TUI,
Desktop, VS Code, and IntelliJ, and printed as text in the CLI:

- Context window usage (used / window tokens and percentage)
- Input, output, and total tokens for the last run
- Cumulative session cost
- Active provider and model
- For `pegg-forever` sessions, the Pegg plan's request limits for the 5-hour,
  weekly, and monthly windows, shown as quota-weighted usage percentages with
  progress bars. Other providers — including `pegg team` — omit this section and
  keep the existing card.

The card is ephemeral UI state: it is not stored in the session database and disappears
when the session is closed, reopened, or switched. Re-running `/usage` while the card is
at the bottom of the transcript refreshes it in place.

If the official `usage` plugin is installed, the builtin `/usage` command takes
precedence over that plugin's `/usage` skill in the `/` picker.

### `/copy`

Copies the last completed assistant outputs from the current session to the system
clipboard:

```
/copy
/copy 3
```

With no argument it copies the most recent assistant output. `/copy N` copies the last
N completed outputs in chronological order (oldest first, newest last), separated by a
single newline. Only
assistant message text is copied; reasoning, tool calls, tool results, attachments, and
subagent or `/btw` child-session messages are excluded. Empty or tool-call-only
assistant messages are skipped. In-progress streaming output is excluded, so the command
works while the agent is running as well as when it is idle.

`N` must be a positive integer; anything else returns a validation error. If fewer than
N outputs exist, the available outputs are copied and the confirmation reports how many
were copied. If there are no assistant outputs yet, the command reports that there is
nothing to copy and leaves the clipboard unchanged.

The clipboard write uses each host's native mechanism: OSC 52 in the TUI, the platform
clipboard tool (`pbcopy`, `clip`, `wl-copy`, `xclip`, or `xsel`) in the CLI, and the
native clipboard API in Desktop, VS Code, and IntelliJ. The command does not call the
model or write anything to session history.

### `/btw`

Asks the agent a side question while it is working:

```
/btw What is the current status?
```

Only available while the current session has an actively running local agent.
The question is sent to a forked side agent that receives the parent's system
prompt and conversation history, does not interrupt or block the main run, and
cannot modify files or spawn work. The answer streams in a separate transcript
view like a subagent screen, and the exchange is stored as a hidden child
session (`is_subagent = 1`, `is_btw = 1`, `parent_id = <parent session id>`),
leaving the main session history and agent context untouched. Reopening the
parent session restores the btw exchange as a display-only history card whose
transcript contains the side question and answer.

## Skills

## `/init`

Instructs Pegg to analyze a codebase and create or improve an `AGENTS.md` file.
Use it on a repository that lacks agent guidance, or to refresh an outdated one.

The generated file follows a fixed structure:

- Project Overview
- Repository Structure
- Build & Development Commands
- Code Style & Conventions
- Architecture Notes
- Testing Strategy
- Security & Compliance
- Agent Guardrails
- Extensibility Hooks
- Further Reading

Rules the init command follows:

- The file must start with the `# AGENTS.md` heading.
- Content is limited to roughly 12k tokens; keep it dense and factual.
- Unresolved details are marked inline with `> TODO:` so you can fill them in.
- Information the codebase doesn't reveal is not invented — it is left as a
  placeholder or omitted.

The result is a file the agent framework reads on every run as
[Project Instructions](../configurations/rules.md#rules-vs-agentsmd).

## `/batch`

Instructs Pegg to orchestrate a large, parallelizable change from exploration to
report, using subagents. This is the orchestrator's working contract for multi-file
work.

The workflow:

1. **Decompose** the task into independent chunks that can be parallelized.
2. **Explore** the codebase to map the affected areas.
3. **Plan** by writing a plan file under `.pegg/plans/<feature-name>.md`.
4. **Delegate** chunks to explorer and developer subagents via the
   `task` tool, running them concurrently.
5. **Verify** the results before accepting them.
6. **Report** the outcome, including what changed and what remains.

Supporting rules the batch command applies:

- Subagent names are unique and task-descriptive; results can be re-used from the
  session's subagent store (`.pegg/subagents/<session-id>.json`).
- The plan file is the source of truth for what is being changed and why.
- Todo items use a hierarchy (`todo-1`, `todo-1.1`, ...), priorities, and
  `dependsOn` links so progress and dependencies stay visible.
- Every subagent either proves its work (tests, checks) or reports a failure.

The lifecycle tools — `task` and `taskstatus` — back the whole flow. See
[Subagents](subagents.md).

## `/orchestrate`

The full orchestration contract for large, multi-step projects: understand, plan,
delegate, verify, and report. Load it when a request spans many files or
subsystems and needs a written plan rather than a quick edit.

The workflow:

1. **Understand** the request and resolve ambiguity with the user.
2. **Explore** the codebase, delegating to `explorer` subagents.
3. **Plan** by writing `.pegg/plans/<feature-name>.md` yourself (use plan mode
   for large work), then create a dependency-aware todo hierarchy.
4. **Delegate** independent tasks to `developer` subagents, in parallel where
   the dependency graph allows.
5. **Verify** each result before marking it done; re-delegate failures to the
   same subagent with specific feedback.
6. **Report** with a summary, key decisions, the execution strategy, the plan
   path, and a todo status table (`Todo ID`, `Title`, `Description`, `Status`,
   `Priority`, `Depends On`, `Parallelizable Tasks`).

Unlike `/batch` (a bulk change decomposed into many independent work units),
`/orchestrate` is the general plan-first contract for any large project. It
replaces the former planner subagent: the orchestrator writes the plan and todo
hierarchy itself.

## `/goal`

Runs a stated goal autonomously from planning through implementation. Use it when
you want Pegg to finish a concrete objective in one run without asking clarifying
questions or stopping for approval.

When the skill loads it:

- Switches the agent to `auto` mode.
- Disables the `askuserquestion` tool for that agent.
- Instructs the model to call `enterplanmode`, research the codebase, write a plan
  under `.pegg/plans/<goal-slug>.md`, call `exitplanmode`, implement, verify, and
  report.

`/goal` does not change permission rules. The plan tools keep their configured
permission behavior (the default is `ask`), so set them to `allow` if you want a
fully unattended run.

## `/review`

Instructs Pegg to review a pull request or changeset and produce structured
feedback. Use it when you want a second pass over a diff before merging.

The review pipeline:

1. **Assess size** — determine whether the review can be done in one pass or must be
   partitioned.
2. **Gather context** — an Explorer subagent collects relevant background from the
   codebase.
3. **Review hunks** — Developer subagents review the diff piece by piece, recording
   findings as:

   ```
   - **[File:Line]** [Severity] - [Issue] - [Fix]
   ```

4. **Verify findings** — a Verifier pass filters the list into `[Confirmed]`,
   `[Plausible]`, and `[Refuted]`, dropping noise and duplicates.
5. **Sweep for gaps** — look for issues the hunk-by-hunk review might have missed
   (security, tests, docs).
6. **Report** — produce inline review comments on the VCS, or a Markdown report.

## `/rule`

Creates or updates a rule file under `<project>/.pegg/rules/` (project scope) or
`~/.pegg/rules/` (global scope). See
[Rules](../configurations/rules.md#creating-rules-with-the-agent) for the full
workflow.

## Other commands

These literal inputs end the CLI `run --chat` loop:

| Input | Effect |
|---|---|
| `exit`, `quit`, `/exit`, `/quit`, `bye` | End the CLI `run --chat` loop |

Anything else starting with `/` that is not a registered command or skill is
left in the message text. There is no hidden command palette — Settings
(++ctrl+p++ in the TUI) and the `/` picker are the full command surface.