# aibox

Isolated development containers for AI coding agents, created in seconds.

An AI agent works best when it can run commands freely. On your own computer that means it can
also read your SSH keys, your browser profile and every document you have. aibox gives the
agent its own Linux system instead: a rootless [podman](https://podman.io) container, called a
box, that feels like a normal installation but sees none of your private files. You share
exactly one folder with it.

```
$ aibox create webshop
$ aibox enter webshop
[anna@webshop (aibox) ~]$ ls
host-share
```

Linux only. Fedora is the first supported distribution inside a box; the host can be any Linux
with podman 5 or newer (aibox is tested with podman 5.8). `aibox doctor` tells you when your
podman is too old.

## What you get

- **A settings menu with sensible defaults.** `aibox create` shows one menu with every setting
  and its current value. Change what you want, or just confirm.
- **Every setting explains itself.** Each one says what it does and, where it matters, what a
  program in the box can do once you switch it on. The notes fit your host computer: sharing your
  desktop means something different on GNOME, on KDE and on Sway.
- **Your own defaults.** The first time you run aibox, you choose your defaults once. After
  that, creating a box is a single confirmation.
- **A normal Linux system.** systemd, manual pages, an editor, git, a compiler and the usual
  command-line tools are installed. Your user in the box has your name and passwordless sudo.
- **One shared folder per box.** `~/aibox/<box>/` on your host computer is `~/host-share` in the box.
- **Windows and GPU, if you want them.** Programs in the box can open windows on your desktop
  and use your graphics card.
- **Forwarded ports.** Each box gets its own free ports, picked automatically from 20000 upward
  (for example 20000-20002). Use them for your apps in the box: a development server on one of
  them opens in the browser on your host computer at `localhost` and the same port number.
- **AI agents, installed for you.** Tick Claude Code, Antigravity CLI or OpenCode in the menu,
  and aibox installs them in the box the first time it starts. They update themselves.
- **Rebuildable boxes.** The home directory lives in its own volume. Change a box's settings or
  update its image without losing your work.

## Install

```
git clone <this repository>
cd aibox
make build
install -D bin/aibox ~/.local/bin/aibox
```

Then check that your host computer has everything aibox needs:

```
aibox doctor
```

To complete commands and box names with the tab key (`aibox enter we<Tab>` becomes
`aibox enter webshop`), turn on completion for your shell once, then open a new terminal:

```
# bash (on Fedora, bash-completion is installed by default)
mkdir -p ~/.local/share/bash-completion/completions
aibox completion bash > ~/.local/share/bash-completion/completions/aibox

# zsh and fish: see `aibox completion zsh --help` and `aibox completion fish --help`
```

## Commands

| Command | What it does |
|---|---|
| `aibox create [name]` | Create a box. Opens the settings menu. `--yes` skips it and uses your defaults; `--from box.toml` takes the settings of another box. |
| `aibox enter [name]` | Open a shell in the box. Starts the box if it is not running. |
| `aibox list` | Show all boxes, whether they are running, their ports and shared folders. |
| `aibox start [name]` / `aibox stop [name]` | Start or stop a box without entering it. `aibox stop --all` stops every running box. |
| `aibox edit [name]` | Change the settings of a box in the menu, then rebuild it. |
| `aibox rebuild [name]` | Build the box again from its settings, for example to get updated packages. |
| `aibox delete [name]` | Delete a box and its home directory. The shared folder is kept. |
| `aibox setup` | Change your defaults for new boxes. |
| `aibox doctor` | Check that podman, your desktop session and your GPU are ready for aibox. |

Without a name, `enter`, `start`, `stop`, `edit`, `rebuild` and `delete` show your boxes with
their state, and you choose one with the arrow keys and enter.

### Creating a box without the menu

`aibox create <name> --yes` creates a box with your defaults. To change some settings for this
one box, put them in a file and add `--from <file>`. The file has the format of a box's
`box.toml`; settings it leaves out come from your defaults. For example, a box without systemd
and without windows:

```
# no-desktop.toml
systemd = false
display = "off"
```

```
aibox create worker --yes --from no-desktop.toml
```

The settings are `distribution`, `release`, `systemd`, `packages`, `agents` (the names from
`agents.toml`, for example `["claude-code"]`), `user`, `display` (`"off"`, `"wayland"`,
`"wayland+x11"` or `"x11"`), `gpu` and `port_count`. A `name` in the file is used when you give
none on the command line. A file with a setting that aibox does not know, such as a misspelled
one, is refused, so that a typo never gives you a more open box than you asked for. The shared
folder and the ports are never taken from the file: every box gets its own. `packages` replaces the whole list of
your defaults, so a file that adds one package must list the others too; copying the list from
your `defaults.toml` is the easiest way. The `box.toml` of an existing box (see below) is a
complete example.

## What survives what

| | Shared folder | Home directory in the box | AI agents and your logins to them | Packages installed by hand |
|---|---|---|---|---|
| `aibox stop` / restart of your host computer | kept | kept | kept | kept |
| `aibox edit` / `aibox rebuild` | kept | kept | kept | **lost** |
| `aibox delete` | kept | **lost** | **lost** | **lost** |

Packages you want to keep across rebuilds belong in the box's package list (`aibox edit`).

## AI agents

The setting "AI agents" in the menu offers these agents. None is ticked unless you tick it.

| Agent | Command in the box |
|---|---|
| [Antigravity CLI](https://antigravity.google) (Google, the successor of Gemini CLI) | `agy` |
| [Claude Code](https://code.claude.com) (Anthropic) | `claude` |
| [OpenCode](https://opencode.ai) | `opencode` |

The first time you start or enter a box after choosing an agent, aibox runs the agent's
official installer inside the box. The agent goes into the box's home directory, so it survives
rebuilds and keeps itself up to date; aibox only checks that it is still there. Log in to each
agent once per box, inside the box. Your logins on your host computer are not shared with boxes,
on purpose: a login in a box can be used by every program in that box.

If an installer fails, for example because its maker changed it, the box still opens. aibox
says how to install the agent by hand and tries again the next time.

The install commands are not built into the code. They are listed in
[internal/agents/agents.toml](internal/agents/agents.toml), and you can change one or add your
own agent in `~/.config/aibox/agents.toml`, in the same format. An entry there changes only the
fields it names:

```toml
# ~/.config/aibox/agents.toml
[claude-code]
install = "curl -fsSL https://claude.ai/install.sh | bash -s stable"

[aider]
title = "Aider"
description = "An AI pair programmer for the terminal (command: aider)."
website = "https://aider.chat"
install = "python3 -m pip install --user aider-install && aider-install"
check = "aider --version"
path = [".local/bin"]
packages = { fedora = ["python3-pip"] }
```

## Security

aibox aims for sensible isolation, not maximum security. Programs in a box cannot see your
home directory or the programs running on your host computer. They can reach the shared folder, the
internet, your local network, servers on your host computer that listen on all network interfaces,
and whatever the settings you chose open up. After building a box, aibox prints what that box
can reach. [docs/SECURITY.md](docs/SECURITY.md) lists exactly what each setting means.

How much a box that may open windows can see of your desktop depends on the desktop: GNOME
keeps programs apart, KDE Plasma shares the clipboard, and Sway, Hyprland and similar desktops
let programs capture the screen. aibox recommends the setting only where it is safe, and
`aibox doctor` tells you what applies to your host computer.

Two habits that matter:

- Do not copy your personal SSH key into a box. Create a separate key or an access token that
  is limited to what the box needs.
- Treat the shared folder like a download from a stranger. What the box writes there acts
  with your full rights once your host computer runs it, and git or an editor can run it just
  by opening the folder. Use git inside the box.

## Where aibox keeps its files

| Path | Content |
|---|---|
| `~/.config/aibox/defaults.toml` | Your defaults for new boxes. |
| `~/.config/aibox/agents.toml` | Your changes to the AI agents aibox can install (optional, see above). |
| `~/.local/share/aibox/boxes/<name>/box.toml` | The settings of one box. |
| `~/.local/share/aibox/boxes/<name>/Containerfile` | The generated Containerfile, so you can read exactly what the box is built from. |
| `~/.local/share/aibox/boxes/<name>/build.log` | Everything podman printed during the last build of the box. |
| `~/.local/share/aibox/aibox.log` | The activity log (see below). |
| `~/aibox/<name>/` | The shared folder (the location can be changed in the menu). |

In podman, a box is the container `aibox-<name>`, the image `localhost/aibox-<name>` and the
volume `aibox-<name>-home`.

## The activity log

Every aibox command adds a record of what it did to `~/.local/share/aibox/aibox.log`:

- the command line
- what aibox found out about your host computer
- whether the menu was confirmed or cancelled
- the settings it saved (all of them for a new box, only the changes for an edited one)
- each question and your answer
- every podman command with its result and how long it took
- how the command ended.

Each line starts with the time and the process number, so commands that ran at the same time
can be told apart.

Use it to find out what led to a problem, or attach the part about it to a bug report. Almost
all of the isolation of a box is decided by the podman commands, so the log also shows exactly
what a box was given.

The log names your user name, folders and boxes, so only you can read it. Read it before you
share it. It never holds file contents or the key of your X server: aibox passes that key
through podman's input, and the log only says how many bytes it passed. When the log grows
beyond 1 MB, it is moved to `aibox.log.1` and a new one is started.

To see the podman commands as they run, add `--verbose` to any command, for example
`aibox start webshop --verbose`.

## Known limits

- Display and GPU settings are fixed when the box is created. After logging out of your desktop
  and in again, restart the box (`aibox stop`, then `aibox enter`) so that it picks up the new
  display socket.
- Browsers in a box may need to be started with `--no-sandbox`, because their own sandbox
  cannot be set up inside a container.
- Not built yet: audio, forwarding ports from a box to servers that listen on `localhost` of
  your host computer, running containers inside a box, network restrictions, CPU and memory limits,
  distributions other than Fedora.
- aibox has been tested with real containers on Fedora 44 with GNOME on Wayland only. NVIDIA
  cards, KDE Plasma, other Wayland desktops and X11 desktops have not been tested yet.
  `scripts/host-test.sh` checks the real behaviour on your host computer; please run it and report
  what fails.

## Development

```
make check          # format check, go vet, all tests
make update-golden  # rewrite the expected Containerfiles and podman arguments after a change
scripts/host-test.sh  # end-to-end test with real podman, on a real desktop
```

The tests never start a container; they check the generated Containerfiles and podman
arguments against files in `testdata/`. `scripts/host-test.sh` covers what only a real host can
show.

The code is written to be read. [docs/CODE_STYLE.md](docs/CODE_STYLE.md) has the rules. The
packages, from the inside out:

| Package | Responsibility |
|---|---|
| `internal/box` | What a box is: its settings, their validation, and the files they are stored in. |
| `internal/host` | Facts about the host computer: user, desktop session, GPU, SELinux. |
| `internal/distro` | What aibox knows about each distribution a box can be based on. |
| `internal/containerfile` | Turns a box into the text of its Containerfile. |
| `internal/container` | Decides how the container of a box is created: the arguments for `podman create`, the warnings, and what the box can reach. |
| `internal/ports` | Finds free ports for a new box. |
| `internal/podman` | The only place that runs podman. |
| `internal/agents` | The AI agents aibox can install, read from `agents.toml` and the user's own file. |
| `internal/xauthority` | Copies the key of the X server into a box that shares X11. |
| `internal/plaintext` | Makes text that came out of a box safe to show on the terminal and to record in the log. |
| `internal/activitylog` | The activity log in `~/.local/share/aibox/aibox.log`. |
| `internal/wizard` | The settings menu, shown by `create`, `edit` and `setup`. |
| `internal/picker` | The list of boxes to choose from, shown by commands that were given no box name. |
| `internal/cli` | The commands, which connect everything above. |

## License

MIT
