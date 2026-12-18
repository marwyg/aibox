# Contributing to aibox

Contributions are welcome: bug reports, results of `scripts/host-test.sh` from a computer that
aibox marks as untested, and changes to the code or the documents.

## Reporting

Use the forms under [New issue](https://github.com/marwyg/aibox/issues/new/choose). A security
problem, meaning a way for a program in a box to reach something that
[docs/SECURITY.md](docs/SECURITY.md) says it cannot reach, goes through "Report a security
problem privately" on the same page, not into a public issue.

## Changing code

1. Read [docs/CODE_STYLE.md](docs/CODE_STYLE.md) first. aibox is written to be read, and the
   ten rules and the glossary there are what a change is reviewed against.
2. Make one change per commit, and say in the commit message what was wrong and why the change
   fixes it, in plain words.
3. Add or change tests with the code. A fix comes with a test that fails without it.
4. Run `make check` before you open a pull request against the branch `dev`. It must pass;
   GitHub runs it again.
5. If your change touches what a box can reach, change [docs/SECURITY.md](docs/SECURITY.md)
   and the text that aibox shows for that setting in the same pull request.
6. If you want to make boxes more secure, read the three questions in
   [AGENTS.md](AGENTS.md#security) first. They say which problems aibox wants to fix and which
   it only describes.

[docs/MANUAL.md](docs/MANUAL.md#development) describes the packages and the test commands.

## Using an AI

You may write your contribution with an AI. Two things are asked of you:

- **Name the AI as co-author of the commit.** Add a line like this to the end of every commit
  message the AI helped with, with the name of the model you used:

  ```
  Co-authored-by: Claude <noreply@anthropic.com>
  ```

  It tells readers how the code came about. You remain the author, and you are responsible
  for what you send: read it, run it, and be able to explain it.

- **Let the AI read the rules before it writes.** The file [AGENTS.md](AGENTS.md) in the root
  of the repository is written for AI coding agents. It tells them how aibox is built, how to
  test, how to write texts and commit messages, and it sends them to
  [docs/CODE_STYLE.md](docs/CODE_STYLE.md). Most agents read `AGENTS.md` by themselves; Claude
  Code reads `CLAUDE.md`, which points to the same file. If your tool reads neither, give it
  `AGENTS.md` at the start of the session.

## Licence

aibox is licensed under the [Apache License, Version 2.0](LICENSE). By contributing you agree
that your contribution is licensed under it as well.
