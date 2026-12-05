# aibox

Isolated development containers for AI coding agents, created in seconds.

An AI agent works best when it can run commands freely. On your own computer that means it can
also read your SSH keys, your browser profile and every document you have. aibox gives the
agent its own Linux system instead: a rootless [podman](https://podman.io) container, called a
box, that feels like a normal installation but sees none of your private files. You share
exactly one folder with it. A box is not cut off from the network: programs in it can reach the
internet and your local network (see [What a box can reach](#what-a-box-can-reach)).

```
$ aibox create webshop
$ aibox enter webshop
[anna@webshop (aibox) ~]$ ls
host-share
```

> **aibox is an alpha version.** It has run with real containers on one kind of computer only:
> Fedora 44 with GNOME on Wayland and podman 5.8. Whatever it says about other desktops and
> graphics cards is marked as **untested**. [What that means](docs/MANUAL.md#what-is-tested)

## Quick start

**1. What you need.** Linux with podman 5 or newer, and git, make and Go 1.26.10 or newer to
build aibox. On Fedora:

```
sudo dnf install podman git make golang
```

**2. Build and install aibox.**

```
git clone https://github.com/marwyg/aibox.git
cd aibox
make build
install -D bin/aibox ~/.local/bin/aibox
```

**3. Check your host computer.**

```
aibox doctor
```

**4. Create a box.**

```
aibox create webshop
```

A menu shows every setting with its value, and each one explains itself. The first time, aibox
asks for your defaults first. Nothing that opens a box up is switched on: no windows on your
desktop, no graphics card, no forwarded ports. To get an AI agent installed, tick Claude Code,
Antigravity CLI or OpenCode under "AI agents". Then confirm. The first build takes a few
minutes.

**5. Enter the box and start working.**

```
$ aibox enter webshop
[anna@webshop (aibox) ~]$ cd ~/host-share
[anna@webshop (aibox) host-share]$ claude
```

`~/host-share` in the box is the folder `~/aibox/webshop` on your host computer. It is the one
place where the box and your host computer exchange files. Log in to the agent once, inside
the box: it prints a link that you open in the browser on your host computer.

**6. When you are done.** Leaving the shell (`exit`) leaves the box running.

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

## License

aibox is licensed under the [Apache License, Version 2.0](LICENSE). You may use, change and
pass it on, also in your own products, as long as the licence and the [NOTICE](NOTICE) file
stay with it and changed files say that they were changed.

Copyright 2026 Martin Wygas. aibox was written with Claude, an AI model made by Anthropic; see
[AUTHORS](AUTHORS).
