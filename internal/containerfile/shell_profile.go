package containerfile

// shellProfileScript is the content of distro.ShellProfileFile, which every shell in
// the box reads when it starts: login shells through /etc/profile, and other
// interactive bash shells (the ones "podman exec" starts) through /etc/bashrc on
// Fedora and through the lines that distro adds on Ubuntu and Debian. It is the same for every box:
// the prompt asks bash for the user and the box name (\u and \h), and the user
// id is asked from the system, because root reads this script too.
//
// Why the prompt set here is the one the user sees, on Fedora: bash starts with
// a built-in default prompt, and /etc/bashrc replaces the prompt only while it
// still has that default. A login shell reads this script before /etc/bashrc,
// which then leaves our prompt alone. Other interactive shells read /etc/bashrc
// first, which sets Fedora's prompt and reads this script afterwards. On Ubuntu and Debian the
// .bashrc of the user sets a prompt without asking; this script is read at its end.
//
// The script is copied into the image with a quoted heredoc (see shellProfile),
// so every character below reaches the file unchanged. It must not contain a
// line that consists only of "EOF", because that would end the heredoc early.
const shellProfileScript = `# Shell settings for aibox boxes, read by every shell that starts in the box.

# Show "(aibox)" in colour in the prompt. Only interactive bash shells have a
# prompt of this kind; scripts and other shells skip this part.
# \u is the user, \h the name of the box, \W the current folder. The colour
# codes stand between \[ and \] so that bash does not count them as visible
# characters, which would break the editing of long command lines.
if [ -n "${BASH_VERSION:-}" ] && [ -n "${PS1:-}" ]; then
    PS1='[\u@\h \[\e[1;35m\](aibox)\[\e[0m\] \W]\$ '
fi

# Graphical programs look in XDG_RUNTIME_DIR for the display and keep their own
# sockets there. Normally a login sets this variable, but entering a box with
# podman is not a login. Boxes that boot systemd have /run/user/<user id>;
# in other boxes a private folder in /tmp takes its place.
if [ -z "${XDG_RUNTIME_DIR:-}" ]; then
    XDG_RUNTIME_DIR="/run/user/$(id -u)"
    if [ ! -d "$XDG_RUNTIME_DIR" ]; then
        XDG_RUNTIME_DIR="/tmp/runtime-$(id -u)"
        mkdir -p -m 0700 "$XDG_RUNTIME_DIR"
    fi
    export XDG_RUNTIME_DIR
fi
`
