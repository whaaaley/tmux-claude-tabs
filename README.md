# tmux-claude-tabs

**See which Claude is working, and which one waits for you.**

Tmux-claude-tabs shows what each [Claude Code](https://claude.com/claude-code) session is doing on its tmux window tab. The tab turns orange while Claude works, blinks while Claude asks you a question with its AskUserQuestion prompt, and goes back to plain when Claude is done or idle. Claude Code's hooks run it; you install those hooks once.

![A tmux bar where the api and docs tabs turn orange, the tests tab blinks, and each goes plain when it finishes](docs/demo.gif)

<sub>The demo drives the tabs with the real binary on a throwaway tmux server, the way Claude Code's hooks would; [scripts/demo](scripts/demo) records it again.</sub>

The program starts in `main.go`.

## Background

With several Claude Code sessions open in tmux windows, the tab bar shows only their names. To see which sessions are working and which are waiting on you, you have to switch to each window.

Claude Code can run a command on events such as a prompt being sent, a tool starting or a turn ending. Tmux-claude-tabs is that command: each event sets the style of the tab holding the session, so the tab bar shows every session's state at once.

## Install

Tmux-claude-tabs needs:

- **Go 1.21 or later**, to build it. If your Go is older than the version `go.mod` names, Go downloads that version itself, as long as `GOTOOLCHAIN` is left at its default, `auto`.
- **Tmux**, with Claude Code running inside it.

To install it:

1. Run `go install github.com/whaaaley/tmux-claude-tabs@latest`. Go puts the program in `$GOBIN`, or in `$GOPATH/bin` when that is unset, which is `~/go/bin` by default.
2. Pick a moment when no Claude Code session is saving its settings, as [Install and uninstall](#install-and-uninstall) explains, then run `tmux-claude-tabs install`. It adds its hooks to `~/.claude/settings.json`.
3. In each Claude Code session already open, type `/hooks` once and close the menu, or restart the session. A session reads its hooks when it starts, so an open session keeps its old ones until then. New sessions pick them up on their own.

To build from a clone instead, run `go install .` from the clone's root.

## Usage

Once installed, there is nothing to run: Claude Code runs tmux-claude-tabs. Your tabs show:

- **Orange** while the session is working: from the moment you send a prompt, and on every tool it runs, which also covers a turn a background task started without a prompt.
- **Blinking**, between orange and plain about once a second, while an AskUserQuestion prompt waits for your answer.
- **Plain** once the turn ends, or when Claude Code reports the session idle.

The tab you are looking at keeps tmux's own style for the current window, `window-status-current-style`, so the bar still shows which window you are in.

The orange comes from the tmux option `@claude-tabs-working-bg`, `#6d4336` when it is unset. To match your theme, set it in `~/.tmux.conf`:

```text
set-option -g @claude-tabs-working-bg "#6d4336"
```

### Commands

- `tmux-claude-tabs on` sets the tab to the working style.
- `tmux-claude-tabs ask` makes the tab blink until another command runs for it.
- `tmux-claude-tabs off` stops any blink and returns the tab to plain.
- `tmux-claude-tabs install` adds the hooks to `~/.claude/settings.json`.
- `tmux-claude-tabs uninstall` removes them.

`on`, `ask` and `off` act on the window holding the pane in `$TMUX_PANE`, which tmux sets for every program in a pane. Run outside tmux, they do nothing. They read and ignore anything on standard input, where Claude Code passes the event, and they accept and ignore a trailing `--installed` flag, which install adds to mark its own hooks.

Tmux-claude-tabs exits with one of these codes:

- 0 on success, and from `on`, `ask` and `off` in every case, including outside tmux and when tmux itself fails, so a hook never interrupts a Claude Code session.
- 1 when install or uninstall cannot finish, such as a settings file that is not valid JSON or keeps changing while it writes. It prints the reason on standard error and leaves the file as it was.
- 2 on bad usage, such as a missing or unknown command. It prints the usage on standard error.

## What it does

### Install and uninstall

Install adds these hooks to `~/.claude/settings.json`, each running this binary by its absolute path:

| Event | Matcher | Command |
| --- | --- | --- |
| `UserPromptSubmit` | | `on` |
| `PreToolUse` | every tool but `AskUserQuestion` | `on` |
| `PreToolUse` | `AskUserQuestion` | `ask` |
| `PostToolUse` | every tool | `on` |
| `Stop` | | `off` |
| `Notification` | `idle_prompt` | `off` |

The path is single-quoted, so a path with spaces or quotes runs as written. Each command ends with the `--installed` flag, and each hook sits in a matcher group of its own. A hook belongs to tmux-claude-tabs only when its program is named `tmux-claude-tabs` and its command ends with `--installed`.

Install first removes every hook it owns, then adds the current set, so running it again changes nothing, and running it after the binary moves replaces the old paths instead of adding a second set. Uninstall removes only the hooks it owns, and any matcher group or event left empty. A hook you wrote yourself, even one that runs tmux-claude-tabs, has no `--installed` flag, so both leave it exactly as it is, and every other setting too.

Both write through a temporary file in the same folder and a rename, so the file is never half written. Just before the rename they read the file again; if it changed since they first read it, such as Claude Code saving a setting, they merge again from the new contents, up to three times, then stop with exit code 1. A change made in the instant between that last read and the rename can still be lost, because Claude Code takes no lock on the file for a writer to share, so run install while no Claude Code session is saving its settings.

A settings file that is not valid JSON is refused with exit code 1 and left alone. A missing file is created.

### The blink

A hook has to return at once, so `ask` starts the blink in a separate process and returns. That process swaps the tab between the working style and plain every half second. Its process id is kept in the tmux window option `@claude-tabs-blink`.

`on`, `ask` and `off` each stop a running blink first, by that recorded id, but only after checking that the process is still a tmux-claude-tabs blink, so a reused process id is never killed. The blink also stops on its own once its window or tmux server is gone.

Hooks can fire close together, such as the end of one tool and the start of the next. `on`, `ask` and `off` each hold a lock for their window while they stop and set the style, so they run one at a time and at most one blink ever runs per window, even with the window split into several panes. The lock is a file in `$XDG_RUNTIME_DIR`, or when that is unset, in a folder only you can open inside the system's temporary folder. A lock file or folder another user owns is refused, and a command that cannot take the lock within three seconds gives up rather than hold up Claude Code.

## Prior art

- The Claude Code [hooks reference](https://docs.claude.com/en/docs/claude-code/hooks) defines the events and the settings format install writes.

## Project structure

- `main.go`: the entry point. It passes its arguments, environment and standard streams to `tabs.Run` and exits with the code it returns.
- `go.mod`: the module, `github.com/whaaaley/tmux-claude-tabs`, and the Go version it builds with.
- `tabs/`: the code and its tests: the commands, the blink, the lock, the settings merge, and the tmux calls behind an interface the unit tests replace.
- `scripts/check`: runs the lint and test checks in [Testing instructions](#testing-instructions).
- `scripts/demo` and `docs/demo.gif`: the script records the GIF at the top of this README on sway, in a floating Alacritty window with a tmux server of its own, and writes it to `docs/demo.gif`.
- `.github/workflows/check.yaml`: runs those checks, with tmux installed for the integration tests, on every pull request and before each release.
- `.github/workflows/release.yaml`, `scripts/ci/build-binaries.sh` and `scripts/ci/create-release.sh`: on every push to `main`, run the checks, build binaries for Linux and macOS on amd64 and arm64 with a checksums file, and publish them as a GitHub release tagged `v0.1.<run>`, where `<run>` is the workflow's run number. The build runs without a write token; a separate job with a fresh checkout publishes the files.
- `decisions.toml`: the project's decision log, checked with [decide](https://github.com/whaaaley/decide).
- `canon.toml` and `.canon-shared/`: the rules `canon check` holds the project to, the shared ones word for word as in the sibling projects.
- `AGENTS.md` and `CLAUDE.md`: links to this README, for coding agents that look for those file names.

## Testing instructions

Run the checks from the repository's root:

- `scripts/check lint` fails if `gofmt` would reformat any file, then runs `go vet ./...` and `canon check`, which needs [canon](https://github.com/whaaaley/canon) installed and does not run in CI.
- `scripts/check test` runs `go test ./...`.

The unit tests drive every command against a stand-in for tmux, and install and uninstall against settings files they write into a temporary folder. The integration tests, whose names start with `TestIntegration`, start a fresh tmux server of their own for each test with tmux's `-L` socket flag, so they never touch your tmux, and kill it when they finish. They need `tmux` on your `PATH`, and they skip when it is missing.

## Code style

Tmux-claude-tabs is standard Go with no dependencies outside the standard library. CI fails when `gofmt` would change a file or `go vet` reports a problem.

Keep tmux calls behind the package's tmux interface and file paths as arguments, so the logic stays testable without a tmux server.

Coding agents load the `go` skill for Go changes and the `write-docs` skill for this README.

## Unsupported

Nothing has been proposed and declined yet.

## Common issues

**A tab never changes color.** The session started before the hooks were installed. Type `/hooks` in it once and close the menu, or restart it.

**The tab you are on stays its usual color.** Tmux draws the current window with `window-status-current-style`, which tmux-claude-tabs leaves alone, so only the tabs of other windows show a session's state.

## Contributing

1. Clone the repository. On the first build, Go downloads the version `go.mod` names if yours is older.
2. Make your change, and run both checks in [Testing instructions](#testing-instructions) before each commit.
3. Write each commit message as a [Conventional Commits](https://www.conventionalcommits.org/) subject, such as `fix: stop the blink when the window closes`.
4. Run `git config core.hooksPath .hooks` once in your clone, so git refuses a message in another form.

## License

Tmux-claude-tabs is released under the [MIT license](LICENSE), copyright 2026 Dustin Dowell.
