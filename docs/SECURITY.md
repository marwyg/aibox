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
open no windows and use no NVIDIA card. A box made with the defaults that aibox proposes opens
no windows, so it is confined. When you switch windows on for a box, it runs without SELinux
confinement.

The defaults that aibox proposes open nothing that can be chosen: no windows on your desktop,
no graphics card, no forwarded ports and no AI agent. You switch on what a box needs, in
`aibox setup` for every new box or in the menu for one box.

## What every box can reach

- **The shared folder.** Everything in it can be read, changed and deleted by programs in the
  box. That is its purpose. It works in both directions: what a program in the box writes
  there acts with your full rights once your host computer runs it. Treat the folder like a
  download from a stranger. Running a file yourself is not the only way to run it:
  - **git.** A repository carries its own settings and hooks. If a program in the box changes
    them, a command as harmless as `git status` on your host computer runs what the box wrote.
    Shell prompts that show the git state do that as soon as you `cd` into the folder.
  - **Editors and build tools.** Many load project settings, tasks or scripts when a folder is
    opened.

  The safe habit is to use git, editors and build tools for these files inside the box, and on
  your host computer only to look at them or copy them.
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

On systems with SELinux, sharing a folder permanently changes its SELinux label, and that of
every file in it, so that containers may use it. The label stays when the box is deleted.
aibox says so when the folder is chosen and after the box is built, together with the command
that restores the usual label (`restorecon -R <folder>`). For a folder in your home directory
the changed label has no effect on your own programs. Do not choose a folder that a service on
your host computer, such as a web server, reads as well.

### Open windows on your desktop

What a program in a box can do with access to your desktop depends on the desktop.

| Choice | A program in the box can then | Tested with aibox |
|---|---|---|
| No | not show any window. | yes |
| Wayland programs only, on GNOME | show windows, also ones that imitate other programs, and use the clipboard while its window is focused. It cannot see other windows or read keys typed into other programs. | yes |
| Wayland programs only, on KDE Plasma | show windows, read and replace the clipboard at any time, which includes passwords you copy, and send keystrokes to other programs without KDE asking you. If one of them is a terminal, the box can run commands as you. It may be able to capture your screen. aibox does not recommend this choice on KDE Plasma. | yes, except capturing the screen |
| Wayland programs only, on Hyprland, Sway and other desktops | capture your screen, read the clipboard at any time and send keystrokes to other programs, which amounts to control of your desktop session. aibox does not recommend this choice on these desktops, and treats every desktop it does not know the same way. | on Hyprland; **untested** elsewhere |
| Also older X11 programs (Wayland desktop) | additionally observe and control the programs on your desktop that still use X11, such as many Electron programs. If one of them is a terminal, the box can run commands as you. On an X11 desktop this choice shares nothing, because there the X11 server is the whole desktop. | on GNOME, KDE Plasma and Hyprland; **untested** elsewhere |
| X11 (X11 desktop) | read every keystroke and the content of every window on your desktop, including your browser, and send input to other programs. On an X11 desktop this removes the isolation from your running programs. | **untested** |

"Untested" means that aibox has not been tried with real containers on that desktop. The row
then says what the desktop's own documentation promises, and aibox shows the same word in the
settings menu and in `aibox doctor` on such a computer. So far aibox has run on GNOME, KDE
Plasma and Hyprland, all on Wayland. On Hyprland a box with windows was tried: it took a picture of both
monitors, typed into another window, and saw the clipboard without having a window of its own.

KDE Plasma refuses most programs that want to send keystrokes to others or capture the screen.
It decides by the path of the program file which program may do so, and a box has its own
filesystem, in which it can put any program at such a path. This was tried on KDE Plasma 6.6: a
program in a box, at the path of a KDE program that has this right, typed into a text editor on
the host computer. KDE neither asked nor showed anything. The same program at another path was
refused. KDE offered the box its way to capture the screen too, but taking a picture was not
tried. The box also read and replaced the clipboard without having a window of its own.

Through X11, KDE Plasma did ask: when a program in a box wanted to type, KDE showed the question
"Remote Control", and nothing was typed after "Deny". What happens after "Approve" was not tried.
This question does not protect you from a box, because the way described above avoids it.

For the two X11 choices, aibox copies the key of the X server (its "Xauthority cookie") into
the box every time the box is started or entered, because GNOME and KDE Plasma create a new
key at every login and let no program in without it. The box gets only the key for the one
display it shares. The key lets programs in the box do what the table above describes, and
nothing more: it is only valid for the X11 socket that the box already has.

Hyprland starts Xwayland without a key and lets in every program of your user instead (`xhost`
shows `SI:localuser:<you>`). The user in a box has your user number, so it gets in too, and
there is no key for aibox to copy. What the box can do through X11 is the same as above.

On systems with SELinux, sharing any display socket requires aibox to switch off SELinux
confinement for that box (`--security-opt label=disable`), because SELinux does not allow a
confined container to talk to the desktop. The other protections listed above stay active.

### Graphics card (GPU)

Programs in the box talk directly to the graphics driver in the kernel of your host computer.
Drivers are large and complex, so this is a larger attack surface than a box without GPU
access.

For AMD and Intel cards, only the devices for rendering are passed, not the ones that control
monitors. This was checked with the virtual graphics card of a virtual machine, with an AMD
Radeon 780M and with the Intel card of an Arrow Lake processor (driver "i915"). On the last two,
Vulkan worked in a box, also for a window. Intel cards on the newer driver "xe" are
**untested**.

For NVIDIA cards, aibox asks the NVIDIA Container Toolkit which devices and libraries the card
needs, every time it creates or starts such a box. The toolkit's answer includes two devices
that control monitors: `/dev/dri/card1` (or another number) and `/dev/nvidia-modeset`. With
them, a program in the box can read the model and serial number of your monitors. It may also
be able to take over the screen at a moment when your desktop does not hold it, for example
after the desktop crashed, and show anything, such as a fake login screen. That last part
follows from how Linux hands out the screen and was not tried.

- **A box without windows** gets only the devices that computing and drawing need:
  `/dev/nvidia0` (one per card), `/dev/nvidiactl`, `/dev/nvidia-uvm`, `/dev/nvidia-uvm-tools`
  and the render device. CUDA, Vulkan and OpenGL work in it. The one thing that does not work
  is Vulkan driving a monitor directly (`VK_KHR_display`), which a box has no use for;
  `vulkaninfo` stops with an error at that point.
- **A box that may open windows** gets the two devices that control monitors as well, because
  windows drawn by the card need them: without `/dev/dri/card1`, NVIDIA's OpenGL cannot find
  the card your desktop draws on and programs fall back to drawing in software; without
  `/dev/nvidia-modeset`, Vulkan programs crash. The settings menu says so at the graphics card
  setting when both settings are switched on.

Every other device of the card is left out of both, also one that a later driver may add, and
the activity log names what was left out. The libraries and programs of the driver are passed
as the toolkit describes them. Podman is told to take the description of the card from
aibox's folder only (`~/.local/share/aibox/devices`), not from `/etc/cdi` or `/var/run/cdi`,
where the toolkit keeps its own, which gives a box every device.

This was checked with one card, an RTX 5070 Ti with driver 620 on Fedora 45 and Hyprland, in a
box with windows and in one without. Other NVIDIA cards are **untested**. SELinux confinement
is switched off for a box with an NVIDIA card, as NVIDIA's own documentation requires.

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
- Resource exhaustion. A program in the box can use all CPU time and disk space that your user
  may use. Memory is limited when the box has a memory limit, which aibox recommends: half of the
  memory of your host computer. Every box has a limit of its own, so several busy boxes can still
  use all of it together. The number of processes is limited too: a box can have 16384 at once,
  counting every thread, so that a program that starts itself over and over does not block your
  host computer. (Podman's own limit of 2048 is too low for large builds.) Where systemd does not
  let your user set limits, aibox leaves both out; it warns you if the box has a memory limit.
- A program in the box that changes the shell prompt. The `(aibox)` mark in the prompt helps
  you, but a program in the box can change it or imitate the prompt of your host computer.
- Mistakes on your side, such as running files from the shared folder on your host computer,
  or using git or an editor's project features on it there (see "The shared folder" above).

## Reporting a problem

If you find a way for a program in a box to reach something this page says it cannot reach,
please report it privately through "Report a vulnerability" on the project's GitHub page
(under Security), not as a public issue, so that it can be fixed before others learn of it.
Other problems are welcome as issues.
