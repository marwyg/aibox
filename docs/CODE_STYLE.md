# Code style: write for the reader

aibox is meant to be read. Someone who knows a little Go and a little podman should be able to
open any file and follow it without help. When two versions of a piece of code are both correct,
choose the one a newcomer understands faster.

These rules come from the Google Go Style Guide, John Ousterhout's *A Philosophy of Software
Design*, and empirical studies on identifier names and code comprehension.

## The rules

1. **Clarity first.** The priority order is clarity, then simplicity, then brevity. A few more
   lines are fine when they make the code easier to follow.

2. **Full-word names.** No abbreviations (`sharedFolder`, not `shFld` or `vol`; `arguments`, not
   `args`; `distribution`, not `dist`). Studies show full words are understood faster and lead
   to fewer mistakes. Names use the words the user sees: box, shared folder, forwarded ports.
   The only short names allowed are the Go conventions `err`, `ok`, `i` in a tiny loop, and `t`
   in tests. A receiver is a full word too, normally the name of its type (`store Store`,
   `client Client`); where that word would hide an imported package or the type itself, it is
   the role the value plays (`menu model`, `window screen`).

3. **Deep packages.** A package offers a small set of exported functions and hides the details.
   Generating a Containerfile is one call. If a caller has to know how a package works inside,
   the package is too shallow.

4. **Least mechanism.** Use plain structs, slices, maps and functions first. Add an interface
   only where a test needs a fake (`podman.Runner`) or where there will really be several
   implementations (`distro.Distro`). No generics, reflection, goroutines or clever helpers
   unless there is no simple alternative.

5. **Pure decisions, side effects at the edges.** Deciding what to do is a pure function:
   a box and the host facts go in, a Containerfile or a list of podman arguments comes out.
   Only the `podman`, `host` and `cli` packages talk to the outside world. This is what makes
   the code testable without podman.

6. **One level of abstraction per function.** A function either tells the story (calls other
   functions with good names) or does one detailed thing. Return early on errors and keep
   nesting shallow. There are no line or complexity limits; studies show such metrics alone do
   not predict understandability. The test is: can a newcomer follow it?

7. **Comments explain why.** Every exported name has a doc comment. Inside functions, comment
   what the code cannot say itself: the reason for a podman flag, a security consideration, a
   trap that was hit. Every podman flag gets a one-line reason. Do not repeat the code in words.

8. **Each fact lives in one place.** Setting texts, default packages, and the names of podman
   objects are each defined once and used from there.

9. **Error messages help the user.** Say what failed, why, and what the user can do about it.
   Every message has the same shape, "what failed: why; what to do": the reason is attached
   with a colon and the advice follows after a semicolon. Commands are written in backticks,
   names and paths are quoted with `%q`. A part that has nothing to say is left out.
   Wrap errors with context (`fmt.Errorf("saving box %q: %w", name, err)`).

10. **Golden-file tests for generated text.** Generated Containerfiles and podman arguments are
    compared against files in `testdata/`. These files also document what aibox produces.
    Regenerate them with `make update-golden` and review the diff.

## Glossary

Every text shown to the user (errors, warnings, the settings menu, command help, the output of
`aibox doctor`) uses one word for one thing:

| Write | Not | Remarks |
|---|---|---|
| **box** | sandbox, container | "Container" only for what podman itself has or does: "has settings but no container", "container protections". |
| **host computer**, your host computer | this computer, your computer, the host, the machine | Everything outside the boxes. A box feels like a computer of its own, so "this computer" would be unclear. Each sentence says where something is: "in the box" or "on your host computer". |
| **AI agent**, agent | AI tool, agent CLI, coding assistant | A program such as Claude Code that works on code by itself. |
| **graphics card** | GPU | The setting title "Graphics card (GPU)" is the one exception. |
| **menu**, settings menu | wizard | The package is still called `wizard`. |
| **shared folder** | volume, mount, share | Every other folder is a "folder" as well, never a "directory". |
| **home directory** | home folder, home | The one place where the user reads "directory", because that is its usual name. |

Code and code comments keep the technical words where they are the precise ones: `host.Host`,
"the host", GPU, the `wizard` package.

Values in code are named after what is true of them at that point. A `box.Box` is a `draft`
while its values may be unfinished, then a `resolvedBox`; the commands also speak of a `newBox`,
a `savedBox` and a `changedBox`. A `host.Host` is called `hostFacts`, because `host` alone would
hide the package.

## Practical conventions

- `gofmt` formatting, `go vet` clean; `make check` runs both plus the tests.
- Tests are table-driven where there are several cases, and each case has a name that reads
  as a sentence fragment (`"refuses the home directory as shared folder"`).
- Tests never call the real podman and never read the real home directory; they use the fake
  runner and `t.TempDir()`.
- No global mutable state. Pass what a function needs as parameters.
- Text shown to the user is plain and specific. Security notes say what a program in the box
  can then do, in one or two sentences, without scare words.
- Dependencies are deliberate: cobra (commands), Bubble Tea + Bubbles + Lip Gloss (wizard),
  BurntSushi/toml (config files). Ask before adding another.
