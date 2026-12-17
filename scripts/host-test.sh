#!/usr/bin/env bash
#
# End-to-end test of aibox on a real computer.
#
# The unit tests never start a container. This script does: it creates a real box,
# checks from the inside that everything works the way aibox promises, and deletes
# the box again.
#
# The test box has everything switched on that your host computer offers: windows
# on your desktop, the graphics card if there is one, and three forwarded ports. The defaults that
# aibox proposes switch all of these off, and a box without them would leave most
# of the checks with nothing to check. Your own defaults are not changed.
#
# Usage:   scripts/host-test.sh
#          AIBOX_TEST_DISPLAY=wayland+x11 scripts/host-test.sh
#          AIBOX_TEST_PROGRAM=/usr/bin/aibox scripts/host-test.sh
# Needs:   podman, go, curl. Run it as your normal user inside your desktop session.
#
# AIBOX_TEST_PROGRAM is the aibox to test, for example the one that a package
# installed; go is not needed then. Without it the script builds aibox from this
# folder and tests that.
#
# AIBOX_TEST_DISTRIBUTION is the distribution of the test box: fedora,
# ubuntu or debian.
# Without it the box gets the one of your defaults.
#
# AIBOX_TEST_DISPLAY sets the display setting of the test box: off, wayland,
# wayland+x11 or x11. Without it the box gets "wayland" on a Wayland desktop, "x11"
# on an X11 desktop, and "off" when there is no desktop session.
#
# Every check prints PASS, FAIL or SKIP. If something fails, the full output of this
# script is what a bug report needs.

set -u

cd "$(dirname "$0")/.."

box_name="selftest-$$"
container="aibox-${box_name}"
aibox="${AIBOX_TEST_PROGRAM:-./bin/aibox}"
passed=0
failed=0
skipped=0

pass() { echo "PASS  $1"; passed=$((passed + 1)); }
fail() { echo "FAIL  $1"; [ -n "${2:-}" ] && echo "      $2"; failed=$((failed + 1)); }
skip() { echo "SKIP  $1"; skipped=$((skipped + 1)); }

# Runs a command inside the box as the box user, in a login shell like `aibox enter` does.
in_box() { podman exec --user "$USER" "$container" bash -lc "$1"; }

# check "description" command...   passes when the command succeeds.
check() {
	local description="$1"
	shift
	local output
	if output="$("$@" 2>&1)"; then
		pass "$description"
	else
		fail "$description" "$output"
	fi
}

cleanup() {
	echo
	echo "== Cleaning up"
	"$aibox" delete "$box_name" --yes --delete-shared-folder || true
	rm -f "${settings_file:-}"
}

echo "== Host"
echo "podman:  $(podman --version 2>&1)"
echo "system:  $(. /etc/os-release && echo "$PRETTY_NAME")"
echo "session: XDG_CURRENT_DESKTOP=${XDG_CURRENT_DESKTOP:-} XDG_SESSION_TYPE=${XDG_SESSION_TYPE:-} WAYLAND_DISPLAY=${WAYLAND_DISPLAY:-} DISPLAY=${DISPLAY:-}"
echo "selinux: $(getenforce 2>/dev/null || echo "not installed")"
echo

if [ -z "${AIBOX_TEST_PROGRAM:-}" ]; then
	echo "== Building aibox"
	go build -o "$aibox" ./cmd/aibox || { echo "The build failed."; exit 1; }
else
	echo "== Testing the installed aibox"
fi
version="$("$aibox" --version)" || { echo "${aibox} does not run."; exit 1; }
echo "program: ${aibox} (${version})"

echo
echo "== aibox doctor"
"$aibox" doctor

# Images that no tag points to any more. A box must not leave one behind.
dangling_images() { podman images --quiet --filter label=aibox=true --filter dangling=true | sort -u | wc -l; }
dangling_images_before="$(dangling_images)"

test_display="${AIBOX_TEST_DISPLAY:-}"
if [ -z "$test_display" ]; then
	if [ -n "${WAYLAND_DISPLAY:-}" ]; then
		test_display="wayland"
	elif [ -n "${DISPLAY:-}" ]; then
		test_display="x11"
	else
		test_display="off"
	fi
fi
# The graphics card is switched on only where there is one. A computer without
# one, such as a server or a virtual machine without a virtual card, has nothing
# to pass into the box, and asking for it would only produce a warning.
test_gpu="false"
if ls /dev/dri/renderD* >/dev/null 2>&1 || [ -e /proc/driver/nvidia/version ]; then
	test_gpu="true"
fi
settings_file="$(mktemp)"
{
	[ -n "${AIBOX_TEST_DISTRIBUTION:-}" ] && echo "distribution = \"${AIBOX_TEST_DISTRIBUTION}\""
	echo "display = \"${test_display}\""
	echo "gpu = ${test_gpu}"
	echo "port_count = 3"
	# Not the usual name, to see that another one works.
	echo "shared_folder_name = \"test-files\""
	# Small, so that the check that goes beyond it does not take long.
	echo "memory_limit_gb = 4"
} > "$settings_file"
create_options=(--yes --from "$settings_file")

echo
echo "== Creating box ${box_name}"
if ! "$aibox" create "$box_name" "${create_options[@]}"; then
	echo "FAIL  aibox create"
	cleanup
	exit 1
fi
trap cleanup EXIT
pass "aibox create"

box_file="${XDG_DATA_HOME:-$HOME/.local/share}/aibox/boxes/${box_name}/box.toml"
setting() { sed -n "s/^$1 = //p" "$box_file" | tr -d '"'; }
shared_folder="$(setting shared_folder)"
first_port="$(setting first_port)"
port_count="$(setting port_count)"
display="$(setting display)"
gpu="$(setting gpu)"
systemd="$(setting systemd)"
echo "settings: display=${display} gpu=${gpu} systemd=${systemd} ports=${first_port}+${port_count} shared=${shared_folder}"

echo
echo "== Starting"
check "aibox start" "$aibox" start "$box_name"
check "aibox list shows the box as running" sh -c "'$aibox' list | grep '$box_name' | grep -q running"

echo
echo "== Identity"
check "the hostname is the box name" test "$(in_box hostname)" = "$box_name"
check "the box user has your name" test "$(in_box 'id -un')" = "$USER"
check "the box user has your user id" test "$(in_box 'id -u')" = "$(id -u)"
check "the home directory is /home/$USER" test "$(in_box 'echo $HOME')" = "/home/$USER"
check "the home directory is writable" in_box 'touch ~/.aibox-selftest'
check "sudo works without a password" in_box 'sudo -n true'
check "AIBOX_NAME is set" test "$(in_box 'echo $AIBOX_NAME')" = "$box_name"
check "XDG_RUNTIME_DIR points to an existing directory" in_box 'test -d "$XDG_RUNTIME_DIR" && test -w "$XDG_RUNTIME_DIR"'
if [ "$systemd" = "true" ]; then
	# `aibox start` waits for systemd, so even the first shell after a cold start
	# gets the directory that systemd creates, not the stand-in in /tmp.
	check "the first shell after starting has the runtime directory of systemd" test "$(in_box 'echo $XDG_RUNTIME_DIR')" = "/run/user/$(id -u)"
fi
check "the prompt shows (aibox)" sh -c "podman exec --user '$USER' '$container' bash -lic 'echo \"\$PS1\"' 2>/dev/null | grep -q aibox"
check "the prompt shows (aibox) in a shell that is no login shell too" sh -c "podman exec --user '$USER' '$container' bash -ic 'echo \"\$PS1\"' 2>/dev/null | grep -q aibox"
check "manual pages are installed" in_box 'man -w ls'

check "programs in the box show the letters of all languages" test "$(in_box 'locale charmap')" = "UTF-8"
if [ "$(setting distribution)" != "fedora" ]; then
	# Installing a package says a lot about an Ubuntu or Debian box: whether it reaches the
	# package sources, whether apt waits for a service that does not run (it then
	# prints an error but succeeds), and whether cowsay, which both install in
	# /usr/games, is found.
	apt_output="$(in_box 'sudo apt-get update && sudo apt-get install -y cowsay && cowsay moo' 2>&1)"
	if [ $? -eq 0 ] && ! echo "$apt_output" | grep -q '^E\(rror\)\?:'; then
		pass "apt installs a package without errors, and the program is found"
	else
		fail "apt installs a package without errors, and the program is found" "$(echo "$apt_output" | tail -n 8)"
	fi
fi

echo
echo "== Shared folder"
echo "from the host" > "${shared_folder}/host-file"
check "a file created on the host is visible in the box" in_box 'grep -q "from the host" ~/test-files/host-file'
check "the box can create files in the shared folder" in_box 'echo "from the box" > ~/test-files/box-file'
check "a file created in the box belongs to you on the host" test "$(stat -c %U "${shared_folder}/box-file" 2>&1)" = "$USER"
check "your real home directory is not visible in the box" sh -c "! podman exec '$container' test -e '/home/$USER/.ssh' && ! podman exec '$container' test -e '$HOME/.bash_history'"

echo
echo "== Isolation"
# Root in the box must be an unprivileged id on this computer, not you and not root.
in_box 'sudo touch ~/test-files/root-file'
owner_of_root_file="$(stat -c %u "${shared_folder}/root-file" 2>&1)"
if [ "$owner_of_root_file" != "0" ] && [ "$owner_of_root_file" != "$(id -u)" ]; then
	pass "a file created by root in the box belongs to an unprivileged id here (${owner_of_root_file})"
else
	fail "a file created by root in the box belongs to an unprivileged id here" "owner: ${owner_of_root_file}"
fi
in_box 'sudo rm ~/test-files/root-file'
check "the box has its own process list" test "$(podman exec "$container" sh -c 'ls -d /proc/[0-9]* | wc -l')" -lt "$(ls -d /proc/[0-9]* | wc -l)"
check "the box does not see the environment of this computer" sh -c "! podman exec '$container' printenv XDG_SESSION_ID"
# /dev/dri/card* belong to every graphics card, /dev/nvidia-modeset to NVIDIA's
# driver. A box with an NVIDIA card and windows gets NVIDIA's own ones, because
# windows drawn by the card need them (see docs/SECURITY.md). No box gets those
# of another card.
monitor_devices="$(podman exec "$container" sh -c 'ls /dev/dri/card* /dev/nvidia-modeset 2>/dev/null' | tr '\n' ' ')"
if [ "$gpu" = "true" ] && [ "$display" != "off" ] && [ -e /proc/driver/nvidia/version ]; then
	not_nvidia=""
	for device in $monitor_devices; do
		[ "$device" = "/dev/nvidia-modeset" ] && continue
		driver="$(basename "$(readlink "/sys/class/drm/$(basename "$device")/device/driver")")"
		[ "$driver" = "nvidia" ] || not_nvidia="${not_nvidia} ${device} (driver: ${driver})"
	done
	if [ -n "$monitor_devices" ] && [ -z "$not_nvidia" ]; then
		pass "a box with windows gets the monitor devices of the NVIDIA card (${monitor_devices% }), and of no other card"
	else
		fail "a box with windows gets the monitor devices of the NVIDIA card, and of no other card" \
			"in the box: ${monitor_devices:-none}; not NVIDIA's:${not_nvidia:- none}"
	fi
elif [ -z "$monitor_devices" ]; then
	pass "the box has no devices that control monitors"
else
	fail "the box has no devices that control monitors" "in the box: ${monitor_devices}"
fi
echo "info  SELinux label of the box: $(podman exec "$container" cat /proc/1/attr/current 2>&1 | tr -d '\0')"
echo "info  the name host.containers.internal in the box: $(in_box 'getent hosts host.containers.internal' 2>&1 || echo 'not known')"

echo
echo "== systemd"
if [ "$systemd" = "true" ]; then
	# This comes before the limits: the check there ends a program because it uses
	# too much memory, and systemd 259 can count that as a failure.
	state="$(in_box 'systemctl is-system-running --wait' 2>&1)"
	if [ "$state" = "running" ]; then
		pass "systemd has booted, and no service has failed"
	else
		# "degraded" means that at least one service has failed.
		fail "systemd has booted, and no service has failed" "${state}: $(in_box 'systemctl --failed --no-pager --no-legend' 2>&1)"
	fi
	check "the user service manager is running" in_box 'systemctl --user is-system-running --wait || systemctl --user status >/dev/null'
else
	skip "systemd (switched off for this box)"
fi

echo
echo "== Limits"
# The kernel counts every thread as a process. Podman's own limit is 2048, which
# builds of large Java projects exceed.
check "the box may have 16384 processes and threads" test "$(podman exec "$container" cat /sys/fs/cgroup/pids.max)" = "16384"
if [ "$systemd" = "true" ]; then
	# Whether a shell falls under systemd's own limit depends on how far systemd had
	# started when the first program entered the box, so the next check alone could
	# pass by luck.
	check "systemd does not set a lower limit for each service" test "$(in_box 'systemctl show --property=DefaultTasksMax --value')" = "infinity"
fi
check "a program in the box can start 3000 threads" in_box "python3 -c '
import threading
threading.stack_size(65536)
finish = threading.Event()
threads = [threading.Thread(target=finish.wait) for _ in range(3000)]
try:
    for thread in threads: thread.start()
finally:
    finish.set()
'"

check "the box has the memory limit of its settings" test "$(podman exec "$container" cat /sys/fs/cgroup/memory.max)" = "$((4 * 1024 * 1024 * 1024))"
check "the box gets no swap on top of it" test "$(podman exec "$container" cat /sys/fs/cgroup/memory.swap.max)" = "0"
# The program asks for 5 GB in small steps and must be ended by the kernel
# (status 137) before it has them. The box itself must keep running.
in_box "python3 -c '
blocks = [bytearray(b\"x\") * (64 * 1024 * 1024) for _ in range(80)]
'" >/dev/null 2>&1
status=$?
if [ "$status" -eq 137 ] && in_box true; then
	pass "a program that needs more memory than the limit is stopped, and the box keeps running"
else
	fail "a program that needs more memory than the limit is stopped, and the box keeps running" "status: ${status}"
fi

echo
echo "== Forwarded ports"
if [ "${port_count:-0}" -gt 0 ]; then
	server_is_listening() { podman exec "$container" ss --no-header --listening --tcp --numeric "sport = :${first_port}" | grep -q .; }
	server_has_stopped() { ! server_is_listening; }
	# Tries a command for up to 10 seconds. How long a server takes to start depends
	# on how busy the computer is. Only the server is waited for: the connection from
	# the host gets a single try, so that a port that works only sometimes is noticed.
	wait_until() {
		for _ in $(seq 50); do
			"$@" && return
			sleep 0.2
		done
		echo "info  gave up waiting: $*"
	}

	# Every check opens http://localhost:<port>/ like a user would. On the host,
	# "localhost" means ::1 first; nothing listens there, so the connection is
	# refused and curl, like browsers, tries 127.0.0.1 next.
	for bind_address in 127.0.0.1 0.0.0.0 localhost; do
		# 127.0.0.1 is the default of many development servers, 0.0.0.0 what
		# containers are usually told to use, and "localhost" what Vite and Node
		# use (in the box it means 127.0.0.1, see /etc/gai.conf there).
		podman exec --detach --user "$USER" "$container" python3 -m http.server "$first_port" --bind "$bind_address" >/dev/null
		wait_until server_is_listening
		check "a server on ${bind_address}:${first_port} in the box is reachable as localhost from the host" curl --silent --show-error --fail --max-time 5 --output /dev/null "http://localhost:${first_port}/"
		podman exec "$container" pkill -f http.server
		wait_until server_has_stopped
	done

	check "the ports are bound to 127.0.0.1 only" sh -c "podman port '$container' | grep -q '127.0.0.1:${first_port}' && ! podman port '$container' | grep -v -- '-> 127.0.0.1:'"
else
	skip "forwarded ports (the box has none)"
fi

echo
echo "== Display"
connect_to_socket='import os, socket, sys; s = socket.socket(socket.AF_UNIX); s.connect(sys.argv[1])'
case "$display" in
wayland*)
	check "WAYLAND_DISPLAY names a socket in the box" in_box 'test -S "$WAYLAND_DISPLAY"'
	check "the box can connect to the Wayland socket" in_box "python3 -c '$connect_to_socket' \"\$WAYLAND_DISPLAY\""
	;;
esac
case "$display" in
*x11)
	x11_socket="/tmp/.X11-unix/X$(in_box 'echo ${DISPLAY#:}' | cut -d. -f1)"
	check "DISPLAY names a socket in the box" in_box "test -S '$x11_socket'"
	check "the box can connect to the X11 socket" in_box "python3 -c '$connect_to_socket' '$x11_socket'"
	# aibox copies the key of the X server into the box when the host computer has
	# one (XAUTHORITY or ~/.Xauthority), as GNOME and KDE do. Some desktops, such
	# as Hyprland, start Xwayland without a key and let in every program of the
	# user instead ("SI:localuser" in `xhost`), which includes the box user.
	if [ -f "${XAUTHORITY:-}" ] || [ -f "$HOME/.Xauthority" ]; then
		check "the key of the X server is in the box, readable by the box user only" in_box 'test "$(stat -c "%U %a" "$XAUTHORITY")" = "$(id -un) 600"'
		# This sends the first message of the X11 protocol with the key from the file
		# that XAUTHORITY names; the server answers 1 for "accepted". Without a key,
		# GNOME and KDE turn every program away.
		check "the X server accepts the box user with the key that aibox copied in" in_box "python3 - '$x11_socket' <<'PYTHON'
import os, socket, struct, sys

def fields(data):
    position = 0
    while position < len(data):
        family, = struct.unpack('>H', data[position:position + 2]); position += 2
        values = []
        for _ in range(4):
            length, = struct.unpack('>H', data[position:position + 2]); position += 2
            values.append(data[position:position + length]); position += length
        yield family, values

display = os.environ['DISPLAY'].lstrip(':').split('.')[0].encode()
with open(os.environ['XAUTHORITY'], 'rb') as file:
    keys = [(name, key) for family, (address, number, name, key) in fields(file.read())
            if number in (display, b'') and name == b'MIT-MAGIC-COOKIE-1']
if not keys:
    sys.exit('no key for this display')
name, key = keys[0]
padding = lambda data: data + b'\\0' * (-len(data) % 4)
connection = socket.socket(socket.AF_UNIX)
connection.connect(sys.argv[1])
connection.sendall(struct.pack('<BxHHHHxx', 0x6c, 11, 0, len(name), len(key)) + padding(name) + padding(key))
sys.exit(0 if connection.recv(1) == b'\\x01' else 'the X server refused the key')
PYTHON"
	else
		echo "info  this host computer has no key of the X server; xhost says: $(DISPLAY="${DISPLAY:-}" xhost 2>&1 | tr '\n' ' ')"
		check "the X server accepts the box user without a key" in_box "python3 - '$x11_socket' <<'PYTHON'
import socket, struct, sys
connection = socket.socket(socket.AF_UNIX)
connection.connect(sys.argv[1])
connection.sendall(struct.pack('<BxHHHHxx', 0x6c, 11, 0, 0, 0))
sys.exit(0 if connection.recv(1) == b'\\x01' else 'the X server refused the box user')
PYTHON"
	fi
	;;
esac
[ "$display" = "off" ] && skip "display (switched off for this box)"

echo
echo "== GPU"
if [ "$gpu" = "true" ]; then
	check "a render device is usable by the box user" in_box 'for device in /dev/dri/renderD*; do test -r "$device" && test -w "$device" && exit 0; done; exit 1'
	if [ -e /proc/driver/nvidia/version ]; then
		check "nvidia-smi works in the box" in_box 'nvidia-smi'
		# The box gets only some of the card's devices (see docs/SECURITY.md).
		# CUDA is what AI work needs; libcuda comes from the host with the driver.
		check "CUDA works in the box" in_box "python3 -c '
import ctypes, sys
cuda = ctypes.CDLL(\"libcuda.so.1\")
context, memory, device = ctypes.c_void_p(), ctypes.c_void_p(), ctypes.c_int()
for status in (cuda.cuInit(0), cuda.cuDeviceGet(ctypes.byref(device), 0),
               cuda.cuCtxCreate_v2(ctypes.byref(context), 0, device),
               cuda.cuMemAlloc_v2(ctypes.byref(memory), 64 * 1024 * 1024)):
    if status != 0:
        sys.exit(\"CUDA error %d\" % status)
'"
	fi
elif [ "$test_gpu" = "false" ]; then
	skip "GPU (this computer has no graphics card)"
else
	skip "GPU (switched off for this box)"
fi

echo
echo "== Stop, rebuild, keep the home directory"
check "aibox stop" "$aibox" stop "$box_name"
check "aibox list shows the box as stopped" sh -c "'$aibox' list | grep '$box_name' | grep -q stopped"
# The home directory of the box has no folder of this name yet, unlike in a new box.
sed -i 's/^shared_folder_name = .*/shared_folder_name = "renamed-files"/' "$box_file"
check "aibox rebuild" "$aibox" rebuild "$box_name"
check "aibox start after rebuild" "$aibox" start "$box_name"
check "the home directory survived the rebuild" in_box 'test -e ~/.aibox-selftest'
check "the shared folder survived the rebuild, under its new name in the box" in_box 'test -e ~/renamed-files/box-file'

trap - EXIT
cleanup
check "the box is gone after delete" sh -c "! podman container exists '$container'"
check "no image of the box was left behind" test "$(dangling_images)" -le "$dangling_images_before"
check "the shared folder was removed as requested" sh -c "! test -e '$shared_folder'"

echo
echo "== Result: ${passed} passed, ${failed} failed, ${skipped} skipped"
if command -v ausearch >/dev/null && [ "$(getenforce 2>/dev/null)" = "Enforcing" ]; then
	echo "To see whether SELinux blocked anything during this test, run:"
	echo "  sudo ausearch --message avc --start recent"
fi
[ "$failed" -eq 0 ]
