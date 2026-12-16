# Instructions for AI coding agents

You are working on aibox, a Go command-line program for Linux that creates isolated development
containers ("boxes") for AI coding agents with rootless podman. This file tells you how to
contribute to it. A person will read and answer for what you write, so make their review easy.

## Read first

- **[docs/CODE_STYLE.md](docs/CODE_STYLE.md), completely, before you write code.** It has ten
  rules and a glossary. They are not suggestions: a change is reviewed against them.
- [docs/MANUAL.md](docs/MANUAL.md#development) for the packages and what each is responsible for.
- [docs/SECURITY.md](docs/SECURITY.md) before you touch anything that decides what a box can
  reach: `internal/container`, `internal/box/validate.go`, the shared folder, the display, the
  graphics card, the ports.

## The rules that matter most

- **Clarity before brevity.** Full-word names, no abbreviations (`sharedFolder`, `arguments`,
  `distribution`). Plain structs and functions; no new interface, generic, goroutine or
  reflection unless nothing simpler works.
- **Comments say why, not what.** Every exported name has a doc comment. Every podman flag has
  a one-line reason.
- **Each fact lives in one place.** Do not write the same text, name or rule a second time;
  use the one that exists.
- **Decisions are pure, side effects are at the edges.** Deciding what podman should do
  (`internal/container`, `internal/containerfile`, `box.Validate`) takes values and returns
  values. Only `internal/podman` runs podman.
- **Do not add a dependency.** Ask the person you work for first.

## Texts shown to the user

- Plain English, short sentences, no jargon, no scare words. The users include people who are
  not developers.
- Use the words of the glossary: "box" (not container or sandbox), "host computer" (not this
  computer or the host), "shared folder", "graphics card", "menu", "AI agent".
- An error says what failed, why, and what the user can do: `what failed: why; what to do`.
  Commands go in backticks, names and paths are quoted with `%q`.
- A command that the user is meant to copy must work when pasted: quote paths with
  `podman.ShellQuoted`.
- The settings menu must fit a terminal of 80 columns and 24 lines. Tests enforce it; a longer
  text there can break them.
- A statement about a desktop or a graphics card that aibox has never been run on is marked
  "untested" (see `UntestedDesktopNote` in `internal/container/exposure.go`). Do not claim more
  than was tested.

## Security

aibox exists to keep programs in a box away from the user's files. Treat every change with
that in mind.

- Never weaken what a box is created with (`internal/container/create_arguments.go`): the
  private namespaces, `--env-host=false`, `--userns=keep-id`, ports on `127.0.0.1` only.
- Text that comes out of a box (what podman or an installer printed) is not trusted. It goes
  through `internal/plaintext` before it is shown or logged.
- A path from a settings file is resolved with `box.Resolve` before it is checked, mounted or
  deleted.
- If a change alters what a box can reach, change `docs/SECURITY.md` and the texts in
  `internal/container/exposure.go` with it, and say so clearly to the person you work for.

aibox prevents accidents; it does not aim for maximum security. Before you work on a security
problem, ask:

1. Could a normal AI agent do this by accident? Then fix it.
2. Does aibox say something about security that is not true? Then correct the text.
3. Does it take a deliberate attack? Then describe it in `docs/SECURITY.md`, and fix it only if
   the fix is small and simple.

This is never a reason to weaken a protection that a box already has.

## Testing

```
make check          # gofmt, go vet and all tests; must pass before a commit
make update-golden  # rewrites the expected Containerfiles and podman arguments
```

- Every change comes with tests. A fix comes with a test that fails without the fix; check
  that it really fails.
- Tests never run the real podman and never touch the real home directory. They use
  `podman.FakeRunner` and `t.TempDir()`. Look at `internal/cli/cli_test.go` for how a command
  is tested from its command line to the podman calls it makes.
- After `make update-golden`, read the diff of the files in `testdata/`. They are the record
  of what aibox gives podman; an unexpected line there is a finding, not noise.
- `scripts/host-test.sh` needs real podman and a desktop session. Do not run it unless the
  person you work for asks you to. If you cannot run something for real, say so; do not
  report it as tested.

## Commits

- One change per commit. The message says what was wrong and why the change fixes it, in plain
  words, so that someone who was not there understands it.
- **Add yourself as co-author to every commit you helped write**, as the last line of the
  message, with the name of your model:

  ```
  Co-authored-by: <name of the AI model> <its no-reply address>
  ```

  For example `Co-authored-by: Claude <noreply@anthropic.com>`. The project asks this of every
  contribution made with an AI.
- Do not push, open pull requests or change the history unless you are asked to.

## When you report back

Say what you changed, what you verified and how, and what you could not verify. A change that
is only covered by unit tests, and has not run on real podman, is reported as exactly that.
