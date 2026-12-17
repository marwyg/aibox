# aibox

Isolated development containers for AI coding agents, created quickly and comfortably.

You create a box with one command:

```
aibox create webshop
```

A small menu opens, where you set up the box to your liking. Then you enter it:

```console
$ aibox enter webshop
[anna@webshop (aibox) ~]$ ls
host-share
```

`host-share` is the one folder that the box shares with your host computer.

aibox uses [podman](https://podman.io) in the background and simply creates a container. It
takes care of the complicated flags and settings for you. Unlike a plain container, a box does
not leave you without the things you are used to: aibox installs tab completion, manual pages,
an editor, systemd and the usual command-line tools. A box should feel like a complete
operating system.

For every setting, aibox explains what it means for security before you switch it on. aibox
is not made for maximum security, though. Its goal is an isolated environment in which an AI
cannot read or change your private files by accident. A box can still reach the internet and
your local network. What aibox protects against, and what it does not, is described in
[docs/SECURITY.md](docs/SECURITY.md).

This is the menu, with the settings a box has today:

![The settings menu of aibox: one row for each group of settings with its value, an explanation of the highlighted row "Desktop, devices and ports" with a security note, and the actions "Create box" and "Cancel".](docs/images/menu.png)

> **aibox is an alpha version.** It has run with real containers on four computers only:
> one with Fedora 44, GNOME on Wayland and podman 5.8, one with Kubuntu 26.04, KDE Plasma on
> Wayland and podman 5.7, and two with Fedora 45, Hyprland, podman
> 6.2 and AMD, NVIDIA and Intel graphics cards. Whatever it says about other desktops and graphics cards is
> marked as **untested**. [What that means](docs/MANUAL.md#what-is-tested)

## Quick start

**1. Install aibox.**

You need Linux with podman 5 or newer, on a computer with an Intel or AMD processor (x86_64).

On Fedora 44 and 45, from [COPR](https://copr.fedorainfracloud.org/coprs/marwyg/aibox/). New
versions then come with your normal updates:

```console
sudo dnf copr enable marwyg/aibox
sudo dnf install aibox
```

On Ubuntu 26.04 and its variants, such as Kubuntu, download the `.deb` from the
[releases page](https://github.com/marwyg/aibox/releases/latest). Then, in the folder you saved
it in:

```console
sudo apt install ./aibox_*_linux_amd64.deb
```

This installs podman too if it is missing, and the tab key completes commands and box names in
every new terminal. For other distributions, or to build aibox yourself, see
[Install](docs/MANUAL.md#install) in the manual.

**2. Check your host computer.**

```console
aibox doctor
```

**3. Create a box.**

```console
aibox create webshop
aibox create machine-learning-tests
aibox create untangle-git-spaghetti
aibox create crack-rsa-crypthography
```

A menu sums up the settings of the box, and each one explains itself. The first time, aibox
asks for your defaults first. Everything that makes a box less isolated is switched off at
first. To get an AI agent installed, tick Claude Code, Antigravity CLI or OpenCode under "AI
agents". Then confirm.

**4. Enter the box and start working.**

```console
$ aibox enter webshop
[anna@webshop (aibox) ~]$ cd ~/host-share
[anna@webshop (aibox) host-share]$ claude
```

`~/host-share` in the box is the folder `~/aibox/webshop` on your host computer.
It is the one place where the box and your host computer exchange files.

**5. When you are done.**

Leave the shell as you would leave any other shell, with `exit` or ctrl+d. The box keeps
running after that.

```
aibox stop webshop      # stop it; your files stay
aibox delete webshop    # remove it; the shared folder is kept
```

## Commands

| Command | What it does |
|---|---|
| `aibox create [name]` | Create a box in the settings menu. `--yes` skips the menu and uses your defaults. |
| `aibox enter [name]` | Open a shell in a box, starting it if needed. |
| `aibox list` | Show all boxes, whether they are running, their ports and shared folders. |
| `aibox start [name]` / `aibox stop [name]` | Start or stop a box. `aibox stop --all` stops every running box. |
| `aibox edit [name]` | Change the settings of a box, then build it again. |
| `aibox rebuild [name]` | Build a box again, for example to get updated packages. |
| `aibox delete [name]` | Delete a box and its home directory. The shared folder is kept. |
| `aibox setup` | Change your defaults for new boxes. |
| `aibox doctor` | Check that your host computer is ready for aibox. |

Without a name, a command shows your boxes and you choose one. Every command explains itself
with `--help`.

## What a box can reach

aibox aims for sensible isolation, not maximum security.

- **Your files: no.** A box does not see your home directory or the programs running on your
  host computer.
- **The shared folder: yes.** Programs in the box can read, change and delete everything in it.
- **The network: yes.** A box can reach the internet and your local network. aibox cannot
  restrict that yet.
- **Windows on your desktop, the graphics card, forwarded ports: only if you switch them on.**
  Each setting says in the menu what it opens up.

Two habits that matter:

- Treat the shared folder like a download from a stranger. What the box writes there acts with
  your full rights once your host computer runs it, and git or an editor can run it just by
  opening the folder. Use git inside the box.
- Do not copy your personal SSH key into a box. Create a separate key or an access token that
  is limited to what the box needs.

[docs/SECURITY.md](docs/SECURITY.md) lists exactly what each setting means.

## Good to know

- **Building a box again keeps two things:** its home directory and the shared folder.
  `aibox edit` and `aibox rebuild` build everything else anew, so packages you installed by
  hand are gone afterwards. Put packages you want to keep into the box's package list.
- **A web server in the box** is only reachable from your browser on a forwarded port. Give
  the box ports with `aibox edit`, and start the server on one of them.
- **To see what aibox did,** read `~/.local/share/aibox/aibox.log`. It records every command
  and every podman command aibox ran.

## More

The [manual](docs/MANUAL.md) has the rest:

- [Creating a box without the menu](docs/MANUAL.md#creating-a-box-without-the-menu), for scripts
- [What survives what](docs/MANUAL.md#what-survives-what)
- [AI agents](docs/MANUAL.md#ai-agents), and how to add your own
- [Where aibox keeps its files](docs/MANUAL.md#where-aibox-keeps-its-files)
- [Updating](docs/MANUAL.md#updating-aibox) and [removing](docs/MANUAL.md#removing-aibox) aibox
- [Known limits](docs/MANUAL.md#known-limits)
- [Development](docs/MANUAL.md#development)

Found a bug, or have a computer that aibox marks as untested? Please
[open an issue](https://github.com/marwyg/aibox/issues/new/choose).

Want to change something? [CONTRIBUTING.md](CONTRIBUTING.md) says how. You may use an AI for
it; [AGENTS.md](AGENTS.md) is the file to give it.

## License

aibox is licensed under the [Apache License, Version 2.0](LICENSE). You may use, change and
pass it on, also in your own products, as long as the licence and the [NOTICE](NOTICE) file
stay with it and changed files say that they were changed.

Copyright 2026 Martin Wygas. aibox was written with Claude, an AI model made by Anthropic; see
[AUTHORS](AUTHORS).
