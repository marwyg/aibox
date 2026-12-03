# What a box can and cannot reach

aibox aims for sensible isolation: an AI agent (or any program) running in a box should not be
able to read your private files, watch your other programs, or change your system. It does not
aim for maximum security. A box is a rootless podman container, which is a strong boundary but
shares the kernel of your host computer. If you need protection against a determined attacker who
targets kernel vulnerabilities, use a virtual machine instead.

This page lists what every setting opens up, so that you can decide for yourself. After a box
is built, aibox prints the same information for that box.

Parts of this page describe how podman, SELinux and the desktops behave. aibox itself is tested
without running containers, so these parts rest on their documentation;
`scripts/host-test.sh` checks them on a real computer.

## What every box has

| Protection | What it means |
|---|---|
| Rootless podman | The container runs with your user's rights, never as root of your host computer. |
| User namespace (`--userns=keep-id`) | Your user in the box is you on your host computer, but only for files that are shared with the box. `root` in the box is an unprivileged id on your host computer. |
| Own filesystem | The box sees its own system and its own home directory. Your real home directory is not visible. |
| Own process list, network and shared memory | Programs in the box cannot see or signal programs on your host computer. aibox asks for these explicitly, so they do not depend on podman's configuration files. |
| Dropped capabilities, seccomp | Podman's default restrictions on what programs in the box may ask the kernel to do. |

SELinux confinement, an extra layer on Fedora and similar systems, applies only to boxes that
open no windows and use no NVIDIA card. With the recommended defaults on a GNOME or KDE desktop
a box may open windows, so it runs without SELinux confinement.

## What every box can reach

- **The shared folder.** Everything in it can be read, changed and deleted by programs in the
  box. That is its purpose. It works in both directions: a script, git hook or build file that
  a program in the box writes there runs with your full rights if you execute it on your
  computer. Review what you run from the shared folder, or work with those files only from
  inside the box.
- **The internet and your local network.** A box has normal outgoing network access. A program
  in the box can upload anything it can read (the shared folder, the box's home directory) and
  can reach devices in your network such as your router or a NAS. Connections from a box carry
  the address of your host computer, so devices that trust your host computer by address trust the box.
- **Servers on your host computer that listen on all network interfaces.** A box reaches them under
  the name `host.containers.internal`: for example an SSH server, or a development server
  started with `--host 0.0.0.0`. Your firewall does not filter these connections. Servers that
  listen only on `localhost` are not reachable from a box.
- **Whatever you log in to inside the box.** If you log in to GitHub or an AI service inside
  the box, programs in the box can use that login. Do not copy your personal SSH key into a
  box. Create a separate key or an access token that is limited to the repositories the box
  needs.
- **Proxy settings.** Podman passes the variables `http_proxy` and `https_proxy` of your
  computer into a box, including a password if they contain one.

aibox does not restrict network access yet.

## What each setting opens up

### Shared folder

aibox refuses folders that would expose private files: your home directory as a whole, hidden
folders in it such as `~/.ssh`, system folders, `/tmp`, and the home directories of other
users. Symbolic links are followed before this check, so a link cannot smuggle such a folder
in. Each box needs a folder of its own; folders of two boxes may not lie inside each other.

On systems with SELinux, sharing a folder permanently changes its SELinux label so that
containers may use it. Do not choose a folder that a service on your host computer, such as a web
server, reads as well.

### Open windows on your desktop

What a program in a box can do with access to your desktop depends on the desktop.

| Choice | A program in the box can then |
|---|---|
| No | not show any window. |
| Wayland programs only, on GNOME | show windows, also ones that imitate other programs, and use the clipboard while its window is focused. It cannot see other windows or read keys typed into other programs. |
| Wayland programs only, on KDE Plasma | additionally read and replace the clipboard at any time, which includes passwords you copy. |
| Wayland programs only, on Sway, Hyprland and other desktops | capture your screen and send keystrokes to other programs, which amounts to control of your desktop session. aibox does not recommend this choice on these desktops, and treats every desktop it does not know the same way. |
| Also older X11 programs (Wayland desktop) | additionally observe and control the programs on your desktop that still use X11, such as many Electron programs. If one of them is a terminal, the box can run commands as you. On an X11 desktop this choice shares nothing, because there the X11 server is the whole desktop. |
| X11 (X11 desktop) | read every keystroke and the content of every window on your desktop, including your browser, and send input to other programs. On an X11 desktop this removes the isolation from your running programs. |

For the two X11 choices, aibox copies the key of the X server (its "Xauthority cookie") into
the box every time the box is started or entered, because GNOME and KDE Plasma create a new
key at every login and let no program in without it. The box gets only the key for the one
display it shares. The key lets programs in the box do what the table above describes, and
nothing more: it is only valid for the X11 socket that the box already has.

On systems with SELinux, sharing any display socket requires aibox to switch off SELinux
confinement for that box (`--security-opt label=disable`), because SELinux does not allow a
confined container to talk to the desktop. The other protections listed above stay active.

### Graphics card (GPU)

Programs in the box talk directly to the graphics driver in the kernel of your host computer.
Drivers are large and complex, so this is a larger attack surface than a box without GPU
access. Only the devices for rendering are passed, not the ones that control monitors. For
NVIDIA cards, SELinux confinement is switched off for the box, as NVIDIA's own documentation
requires.

### Forwarded ports

Servers running in the box on the forwarded ports are reachable at `localhost:<port>` from
every program and every user on your host computer, including web pages open in your browser.
aibox binds the ports to the localhost address `127.0.0.1`, so they are not reachable from
other devices in your network. (Not to `::1` as well: see the comment in
`internal/container/create_arguments.go` for why.)

### AI agents

For every agent you tick, aibox downloads the official installer from the agent's maker and
runs it inside the box, as the box user. The installer, and the agent it installs, can then do
everything a program in the box can do, and nothing more. aibox does not check what an
installer downloads; it trusts the maker's website the way you do when you install the agent
yourself. Agents update themselves from the same source.

Your logins to AI services are not copied from your host computer into a box. You log in once
per box, inside the box, and every program in that box can use that login (see "Whatever you
log in to inside the box" above).

An entry in `~/.config/aibox/agents.toml` is a shell command that aibox runs in your boxes.
Only put commands there that you would run yourself.

### systemd, packages, user name

These do not change what the box can reach.

## Creating a box without the menu

`aibox create --yes` creates a box without showing the settings menu and its notes, also
together with `--from <file>`. aibox then prints what the new box can reach. Without `--yes`,
`--from` only fills in the menu. A settings file given with `--from` cannot choose the shared
folder: the new box always gets a folder from your own defaults.

## Sudo inside the box

The box user can become root inside the box without a password, so that software can be
installed. Root inside the box is not root on your host computer: because of the user namespace it
is an unprivileged id. It owns nothing there except the files it creates in the shared folder;
removing those from your host computer needs `podman unshare rm`.

## Not protected against

- Kernel vulnerabilities. All containers share the kernel of your host computer.
- Resource exhaustion. A program in the box can use all CPU, memory and disk space that your
  user may use. aibox sets no limits yet.
- A program in the box that changes the shell prompt. The `(aibox)` mark in the prompt helps
  you, but a program in the box can change it or imitate the prompt of your host computer.
- Mistakes on your side, such as running untrusted files from the shared folder.

## Reporting a problem

If you find a way for a program in a box to reach something this page says it cannot reach,
please report it privately through "Report a vulnerability" on the project's GitHub page
(under Security), not as a public issue, so that it can be fixed before others learn of it.
Other problems are welcome as issues.
