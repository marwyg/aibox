# aibox manual

Everything about aibox that does not fit into the [quick start](../README.md): every command
and setting, what survives what, AI agents, where the files are, updating and removing aibox,
its limits, and how the code is organised. What a box can reach is explained in
[SECURITY.md](SECURITY.md).

Contents: [What is tested](#what-is-tested) · [What you get](#what-you-get) ·
[Install](#install) · [Commands](#commands) · [What survives what](#what-survives-what) ·
[AI agents](#ai-agents) · [Security](#security) ·
[Where aibox keeps its files](#where-aibox-keeps-its-files) ·
[Updating aibox](#updating-aibox) · [Removing aibox](#removing-aibox) ·
[The activity log](#the-activity-log) · [Known limits](#known-limits) ·
[Development](#development)

## What is tested

**aibox is an alpha version.** It works, but it has run with real containers on four computers
only:

- Fedora 44 with GNOME on Wayland, podman 5.8 and the virtual graphics card of a virtual
  machine.
- Kubuntu 26.04 with KDE Plasma on Wayland (windows through Wayland and through X11) and podman
  5.7, in a virtual machine without a graphics card that boxes can use.
- Fedora 45 with Hyprland on Wayland (windows through Wayland and through X11), podman 6.2,
  an AMD Radeon 780M and an NVIDIA RTX 5070 Ti in the same computer. PyTorch (computing and
  training on the NVIDIA card), CUDA, Vulkan and OpenGL were used in boxes there.
- Fedora 45 with Hyprland on Wayland (windows through Wayland and through X11), podman 6.2 and
  the Intel card of an Arrow Lake processor (driver "i915"). Vulkan was used in a box there,
  also for a window.

Most of the boxes there were based on Fedora. Boxes with Ubuntu 26.04 and Debian 13 passed
`scripts/host-test.sh` on the computers with GNOME, with KDE Plasma and with the Intel card; windows
through X11 were tried with Ubuntu on GNOME and with both on KDE Plasma. A box with Debian 12 was
tried by hand. Ubuntu and Debian boxes were not tried with AMD or NVIDIA cards, and no older release
of Ubuntu was tried.

Settings and file formats may still change, and some things are not built yet (see
[Known limits](#known-limits)).

What aibox says about anything else was never checked on a real computer: Sway and
other Wayland desktops, X11 desktops, Intel cards on the newer driver "xe", NVIDIA cards on the
community driver "nouveau", and other distributions on the host. Wherever aibox tells you about one of these, in the
settings menu, in `aibox doctor` or in [docs/SECURITY.md](SECURITY.md), it marks the
statement with the word **untested**. If you have such a computer, run
`scripts/host-test.sh` and report what it says; that is how a mark goes away.

Linux only. A box can be based on Fedora, Ubuntu or Debian; the host can be any Linux
with podman 5 or newer (aibox is tested with podman 5.7, 5.8 and 6.2). `aibox doctor` tells you when your
podman is too old.

## What you get

- **A settings menu that starts closed.** `aibox create` shows one menu that sums up every setting;
  related ones are grouped in a submenu. Out of the box, nothing that opens a box up is switched on: no windows on
  your desktop, no graphics card, no forwarded ports, no AI agent. Switch on what you need, or
  just confirm. A box can get more later: `aibox edit` changes its settings and builds it
  again, and its home directory is kept.
- **Every setting explains itself.** Each one says what it does and, where it matters, what a
  program in the box can do once you switch it on. The notes fit your host computer: sharing your
  desktop means something different on GNOME, on KDE and on Sway.
- **Your own defaults.** The first time you run aibox, you choose your defaults once. After
  that, creating a box is a single confirmation.
- **A normal Linux system.** systemd, manual pages, an editor, git, a compiler and the usual
  command-line tools are installed. Your user in the box has your name and passwordless sudo.
- **One shared folder per box.** `~/aibox/<box>/` on your host computer is `~/host-share` in the box.
  Both can be changed under "Shared folder" in the menu.
- **Windows and the graphics card, if you want them.** Switched on, programs in the box can
  open windows on your desktop and use your graphics card.
- **Forwarded ports, if you want them.** Say how many ports a box should get, and aibox picks
  free ones from 20000 upward (for example 20000-20002). Use them for your apps in the box: a
  development server on one of them opens in the browser on your host computer at `localhost`
  and the same port number. Only these ports are forwarded. A server on any other port, such
  as 3000 or 8080, cannot be reached from your host computer, so start it on one of the box's
  ports. Inside the box, `$AIBOX_PORTS` holds them (for example `20000-20002`).
- **A memory limit.** Programs in a box can use at most half of your memory, unless you choose
  another limit. A build that goes wrong then ends in the box and does not freeze your host
  computer. If a program in a box stops with "Killed" or "out of memory", raise the limit with
  `aibox edit`. Java reads the limit too: without `-Xmx` it uses a quarter of it.
- **AI agents, installed for you.** Tick Claude Code, Antigravity CLI or OpenCode in the menu,
  and aibox installs them in the box the first time it starts. They update themselves.
- **Rebuildable boxes.** The home directory lives in its own volume. Change a box's settings or
  update its image without losing your work.

## Install

### With a package

The packages are for computers with an Intel or AMD processor (x86_64). They install podman too
if it is missing, and set up the tab key for bash, zsh and fish.

On Fedora 44 and 45, add the repository of aibox on
[COPR](https://copr.fedorainfracloud.org/coprs/marwyg/aibox/), Fedora's service for personal
package repositories. COPR builds and signs the package, and new versions come with your normal
updates:

```
sudo dnf copr enable marwyg/aibox
sudo dnf install aibox
```

On Ubuntu 26.04 and its variants, such as Kubuntu, download the `.deb` from the
[releases page](https://github.com/marwyg/aibox/releases/latest). Then, in the folder you saved
it in:

```
sudo apt install ./aibox_*_linux_amd64.deb
```

The releases page has an RPM too, for those who do not want to add a repository. The packages
there are not signed; `checksums.txt` on the same page lets you check that a download is
complete (`sha256sum --check --ignore-missing checksums.txt`).

If you built aibox yourself before, remove that copy and its completion file. Your shell would
keep using them in place of the package:

```
rm -f ~/.local/bin/aibox ~/.local/share/bash-completion/completions/aibox
```

For other distributions there is an archive (`.tar.gz`) with the program and the completion
files. Install podman 5 or newer first, then put the program into `~/.local/bin`.

### From the source code

You need podman, git, make and Go 1.26.10 or newer. On Fedora:

```
sudo dnf install podman git make golang
```

On Ubuntu 26.04 and its variants:

```
sudo apt install podman git make golang-go
```

Ubuntu's Go can be a little older than that. It then downloads the version aibox needs by
itself during the build.

Then:

```
git clone https://github.com/marwyg/aibox.git
cd aibox
make build
install -D bin/aibox ~/.local/bin/aibox
```

`make build` downloads the Go libraries that aibox uses; Go keeps them in `~/go` and its build
cache in `~/.cache/go-build`. The last line puts the program into `~/.local/bin`. If your shell
answers "command not found" to `aibox`, that folder is not on your `PATH` yet; on most
distributions it is after you log in again.

To complete commands and box names with the tab key (`aibox enter we<Tab>` becomes
`aibox enter webshop`), turn on completion for your shell once, then open a new terminal:

```
# bash (on Fedora, bash-completion is installed by default)
mkdir -p ~/.local/share/bash-completion/completions
aibox completion bash > ~/.local/share/bash-completion/completions/aibox

# zsh and fish: see `aibox completion zsh --help` and `aibox completion fish --help`
```

### After installing

Check that your host computer has everything aibox needs:

```
aibox doctor
```

## Commands

| Command | What it does |
|---|---|
| `aibox create [name]` | Create a box. Opens the settings menu. `--yes` skips it and uses your defaults; `--from box.toml` takes the settings of another box. |
| `aibox enter [name]` | Open a shell in the box. Starts the box if it is not running. Leaving the shell leaves the box running. |
| `aibox list` | Show all boxes, whether they are running, their ports and shared folders. |
| `aibox start [name]` / `aibox stop [name]` | Start or stop a box without entering it. `aibox stop --all` stops every running box. |
| `aibox edit [name]` | Change the settings of a box in the menu, then rebuild it. Only the name and the user of a box cannot be changed. |
| `aibox rebuild [name]` | Build the box again from its settings, for example to get updated packages. Asks first when the box is running; `--yes` skips the question. |
| `aibox delete [name]` | Delete a box and its home directory. Asks first; `--yes` skips the question. The shared folder is kept unless you add `--delete-shared-folder`. |
| `aibox setup` | Change your defaults for new boxes. |
| `aibox doctor` | Check that podman, your desktop session and your graphics card are ready for aibox. |

Without a name, `enter`, `start`, `stop`, `edit`, `rebuild` and `delete` show your boxes with
their state, and you choose one with the arrow keys and enter.

A box keeps running after you leave its shell, with the programs you started in it and its
forwarded ports, until you stop it with `aibox stop` or shut down your host computer.
`aibox list` shows which boxes are running.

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
`agents.toml`, for example `["claude-code"]`), `user`, `shared_folder_name` (the name of the
shared folder in the box), `display` (`"off"`, `"wayland"`, `"wayland+x11"` or `"x11"`), `gpu`,
`port_count` and `memory_limit_gb` (0 for no limit). A `name` in the file is used when you give
none on the command line. A file with a setting that aibox does not know, such as a misspelled
one, is refused, so that a typo never gives you a more open box than you asked for. The shared
folder on your host computer and the ports are never taken from the file: every box gets its own.

A file that changes only the `distribution` gets the usual release and packages of that
distribution. `packages` replaces the whole list of your defaults, so a file that adds one package must list
the others too; copying the list from your `defaults.toml` is the easiest way. The `box.toml`
of an existing box (see below) shows the format; give the new box a name on the command line
when you use one.

## Fedora, Ubuntu or Debian in the box

Choose the distribution under "System" in the menu. It does not have to be the one of your host
computer. All boxes come with about the same programs; these are the differences:

- `latest` is the newest release of Fedora. For Ubuntu it is the newest release with long-term
  support, at the moment 26.04, and for Debian the stable release, at the moment 13. You can enter
  another number, such as `24.04`.
- An Ubuntu or Debian box has no list of available packages when it is new. Run `sudo apt update` once
  before your first `sudo apt install`.
- Ubuntu and Debian call the program `fd` `fdfind`.
- On Ubuntu, `add-apt-repository`, which adds a PPA, is not installed. Its package
  `software-properties-common` brings a service that cannot run in a box, and every `apt`
  command then waits for it and ends with "Error: Timeout was reached". The packages are
  installed all the same. If you need it, `sudo rm /etc/apt/apt.conf.d/20packagekit` after
  installing it stops the waiting.
- If you add an agent of your own in `agents.toml`, name its packages for each distribution you
  use: `packages = { fedora = ["pipx"], ubuntu = ["pipx"], debian = ["pipx"] }`.

You can change the distribution of an existing box with `aibox edit`. The home directory is kept,
but programs in it that were built for the old distribution may no longer run. A new box is the
safer way.

## What survives what

| | Shared folder | Home directory in the box | AI agents and your logins to them | Everything else in the box |
|---|---|---|---|---|
| `aibox stop` / restart of your host computer | kept | kept | kept | kept |
| `aibox edit` / `aibox rebuild` | kept | kept | kept | **lost** |
| `aibox delete` | kept | **lost** | **lost** | **lost** |

"Everything else" is all that lies outside the home directory and the shared folder: packages
installed by hand with `sudo dnf install` or `sudo apt install`, changed files in `/etc`, services you enabled, and
the data of services, for example of a database in `/var/lib`. `aibox edit` and `aibox rebuild`
replace the box with a newly built one, and only the home directory and the shared folder are
carried over. Both also stop a running box, which ends every program in it.

- Packages you want to keep across rebuilds belong in the box's package list (`aibox edit`).
- What you install into your home directory is kept, for example Python packages installed with
  `pip install --user`, or tools that install themselves into `~/.local`.
- Keep data that matters, such as a database, in the home directory or in the shared folder.

If you give the shared folder another name in an existing box, your files are in the folder with
the new name. An empty folder with the old name stays behind in the home directory of the box.
It is no longer shared: files that a program still writes there do not reach your host computer.
Remove it with `sudo rmdir ~/host-share`.

## AI agents

The setting "AI agents" in the menu offers these agents. None is ticked unless you tick it.

| Agent | Command in the box |
|---|---|
| [Antigravity CLI](https://antigravity.google) (Google, the successor of Gemini CLI) | `agy` |
| [Claude Code](https://code.claude.com) (Anthropic) | `claude` |
| [OpenCode](https://opencode.ai) | `opencode` |

The first time you start or enter a box after choosing an agent, aibox runs the agent's
official installer inside the box. The agent goes into the box's home directory, so it survives
rebuilds and keeps itself up to date; aibox only checks that it is still there.

To work with an agent, enter the box, go to the shared folder and start it there, so that the
files it works on are the ones you see on your host computer:

```
$ aibox enter webshop
[anna@webshop (aibox) ~]$ cd ~/host-share
[anna@webshop (aibox) host-share]$ claude
```

Log in to each agent once per box, inside the box. A box has no browser of its own, so an agent
that logs in through a web page prints a link instead of opening it. Open that link in the
browser on your host computer and follow what the agent says; usually you copy a code from the
web page back into the terminal. Your logins on your host computer are not shared with boxes,
on purpose: a login in a box can be used by every program in that box.

Unticking an agent in `aibox edit` stops aibox from installing it again. It does not remove the
agent or its login from the box's home directory.

If an installer fails, for example because its maker changed it, the box still opens. aibox
says how to install the agent by hand and tries again the next time.

The install commands are not built into the code. They are listed in
[internal/agents/agents.toml](../internal/agents/agents.toml), and you can change one or add your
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
can reach. [docs/SECURITY.md](SECURITY.md) lists exactly what each setting means.

How much a box that may open windows can see of your desktop depends on the desktop: GNOME
keeps programs apart, KDE Plasma lets a box read the clipboard and type into other programs, and
Sway, Hyprland and similar desktops also let it capture the screen. Windows are switched off unless you switch them on; the menu
and `aibox doctor` tell you what applies to your host computer.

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
| `~/.local/share/aibox/devices/nvidia.json`, `nvidia-windows.json` | The NVIDIA graphics card as boxes get it: for boxes without windows without the devices that control monitors, for boxes that may open windows with them (see [SECURITY.md](SECURITY.md#graphics-card-gpu)). Written anew before a box with the card is created or started. |
| `~/aibox/<name>/` | The shared folder (the location can be changed in the menu). |

In podman, a box is the container `aibox-<name>`, the image `localhost/aibox-<name>` and the
volume `aibox-<name>-home`.

If `XDG_CONFIG_HOME` or `XDG_DATA_HOME` is set, aibox uses those folders in place of
`~/.config` and `~/.local/share`.

## Updating aibox

From COPR, new versions come with `sudo dnf upgrade`. If you installed the RPM of the releases
page, you can change to COPR at any time: `sudo dnf copr enable marwyg/aibox`, then
`sudo dnf upgrade --refresh aibox`.

With a package from the releases page: download the new one and install it the same way as the
first. aibox does not look for new versions by itself. GitHub can tell you about them: choose
"Watch", "Custom" and "Releases" on the [page of aibox](https://github.com/marwyg/aibox).

From the source code:

```
cd aibox
git pull
make build
install -D bin/aibox ~/.local/bin/aibox
```

Your boxes keep working as they are. When a new version changes how boxes are built, an
existing box gets that change the next time you run `aibox rebuild` for it.

## Removing aibox

1. Delete your boxes. `aibox list` shows them; for each one:

   ```
   aibox delete <name>
   ```

   The shared folder of a box is kept unless you add `--delete-shared-folder`.

2. Remove the program: `sudo dnf remove aibox` on Fedora, `sudo apt remove aibox` on Ubuntu. If
   you added the repository on COPR, `sudo dnf copr remove marwyg/aibox` removes that. If you
   built aibox yourself, remove it and its completion file:

   ```
   rm ~/.local/bin/aibox ~/.local/share/bash-completion/completions/aibox
   ```

   Then remove its settings and its log:

   ```
   rm -r ~/.config/aibox ~/.local/share/aibox
   ```

3. Remove what is left of your shared folders, if you no longer need it: `~/aibox/` unless you
   chose another place. Files that were created as root inside a box cannot be deleted by your
   user directly; `podman unshare rm -rf <folder>` removes them.

4. Give back the disk space that podman still holds. aibox does not remove the images of Fedora,
   Ubuntu and Debian that boxes are built from, because other containers of yours may use them:

   ```
   podman rmi registry.fedoraproject.org/fedora:latest docker.io/library/ubuntu:latest docker.io/library/debian:latest
   podman image prune
   ```

   If you chose another release for a box, the image ends with that release in place
   of `latest`; `podman images` lists what is there.

   If podman answers that an image is still in use, a build that was stopped with ctrl+c has
   left something behind. `podman ps --all --external` shows it, `podman rm --force <container
   id>` removes it, and then both commands above have to be run again: `podman rmi` and
   `podman image prune`. Before that, `podman image prune` finds nothing to remove, because
   the leftovers still use the images.

Two things stay that aibox cannot take back by itself:

- On a host computer with SELinux, a folder that was shared with a box keeps the SELinux label
  it got for that. `restorecon -R <folder>` restores the usual label.
- If you built aibox yourself, `make build` left Go's libraries in `~/go` and its build cache
  in `~/.cache/go-build`. If you do not use Go for anything else, both can be deleted.

## The activity log

Every aibox command adds a record of what it did to `~/.local/share/aibox/aibox.log`:

- the command line
- what aibox found out about your host computer
- whether the menu was confirmed or cancelled
- the settings it saved (all of them for a new box, only the changes for an edited one)
- each question and your answer
- every podman command with its result and how long it took
- what podman or an installer said when something failed; these lines start with `|`, to tell
  them from what aibox wrote itself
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

- The connection to your desktop is made when a box is built. After logging out of your desktop
  and in again, restart the box (`aibox stop`, then `aibox enter`) so that it picks up the new
  display socket. If windows still do not open, the socket has another name now: run
  `aibox rebuild`. Whether a box may open windows or use the graphics card can be changed at
  any time with `aibox edit`.
- Browsers in a box may need to be started with `--no-sandbox`, because their own sandbox
  cannot be set up inside a container.
- Not built yet: audio, forwarding ports from a box to servers that listen on `localhost` of
  your host computer, running containers inside a box, network restrictions, CPU limits,
  distributions other than Fedora, Ubuntu and Debian.
- aibox has been tested with real containers on four computers only, one with GNOME, one
  with KDE Plasma and two with Hyprland (see [What is tested](#what-is-tested)). `scripts/host-test.sh` checks the real behaviour on your host computer;
  please run it and report what fails.

## Development

```
make check          # format check, go vet, all tests
make update-golden  # rewrite the expected Containerfiles and podman arguments after a change
scripts/host-test.sh  # end-to-end test with real podman, on a real desktop
```

On GitHub, every push to `main` or `dev` and every pull request runs `make check`, checks that `go.mod` is tidy,
and looks for known vulnerabilities in the libraries aibox uses. It also creates a real box, and
builds the packages and installs them on Fedora and Ubuntu
([.github/workflows/check.yml](../.github/workflows/check.yml)).

New work is collected on the branch `dev`. `main` is what was released last, so that the README
on GitHub describes the aibox that people can install.

To release a version, merge `dev` into `main` with a pull request and wait until the checks have
passed for `main`. Then tag that commit and push the tag:

```
git tag v0.1.0
git push origin v0.1.0
```

GitHub builds the packages with [GoReleaser](https://goreleaser.com) and puts them into a draft
on the releases page ([.goreleaser.yaml](../.goreleaser.yaml)). Then let COPR build the RPM: on
its website, set "Committish" of the package to the tag and click "Rebuild"
([.copr/](../.copr)). When that is done, write in the draft what is new, and publish it.
`aibox --version` shows the number of the tag; it is written down nowhere else.

The tests never start a container; they check the generated Containerfiles and podman
arguments against files in `testdata/`. `scripts/host-test.sh` covers what only a real host can
show.

The code is written to be read. [docs/CODE_STYLE.md](CODE_STYLE.md) has the rules,
[CONTRIBUTING.md](../CONTRIBUTING.md) says how to contribute, and [AGENTS.md](../AGENTS.md)
is the same for AI coding agents. The packages, from the inside out:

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
