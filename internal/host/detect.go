package host

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Detect inspects the machine aibox runs on. It fails when the current user cannot
// be determined or is root; everything else that is missing on the machine simply
// leaves its field empty or false.
func Detect() (Host, error) {
	currentUser, err := user.Current()
	if err != nil {
		return Host{}, fmt.Errorf("finding out which user runs aibox: %w", err)
	}
	return detectFrom(currentUser, os.Getenv, "/")
}

// detectFrom builds the Host from the three places the facts come from: the user
// account, the environment variables and the files below filesystemRoot.
//
// On the real machine getenv is os.Getenv and filesystemRoot is "/". Tests pass
// their own variables and a temporary directory that plays the role of "/", so
// they can describe a machine by creating a few files.
// Paths in the returned Host never contain filesystemRoot: they are the paths as
// the real machine would see them.
func detectFrom(currentUser *user.User, getenv func(name string) string, filesystemRoot string) (Host, error) {
	userID, err := normalUserID(currentUser)
	if err != nil {
		return Host{}, err
	}
	x11Socket, x11Display := findX11(getenv("DISPLAY"), filesystemRoot)
	renderDevices := findRenderDevices(filesystemRoot)

	return Host{
		Username:             currentUser.Username,
		UserID:               userID,
		HomeDirectory:        homeDirectory(currentUser, getenv("HOME")),
		AccountHomeDirectory: RealLocation(currentUser.HomeDir),
		Desktop:              getenv("XDG_CURRENT_DESKTOP"),

		WaylandSocket: findWaylandSocket(getenv("WAYLAND_DISPLAY"), getenv("XDG_RUNTIME_DIR"), filesystemRoot),
		X11Socket:     x11Socket,
		X11Display:    x11Display,

		XAuthorityFile: findXAuthorityFile(getenv("XAUTHORITY"), homeDirectory(currentUser, getenv("HOME")), filesystemRoot),

		RenderDevices:               renderDevices,
		GPUDrivers:                  findGPUDrivers(renderDevices, filesystemRoot),
		NvidiaDriverLoaded:          exists(filesystemRoot, nvidiaDriverVersionFile),
		NvidiaContainerToolkitReady: isProgramInstalled(nvidiaToolkitProgram, getenv("PATH"), filesystemRoot),

		SELinuxEnforcing: isSELinuxEnforcing(filesystemRoot),

		MemoryGB:           findMemoryGB(filesystemRoot),
		LimitableResources: findLimitableResources(userID, filesystemRoot),
	}, nil
}

// homeDirectory returns the home directory of the user. The HOME variable comes
// first, as it does for the shell and for every program that follows the XDG
// rules; the user account is the fallback for the rare case that HOME is not set.
func homeDirectory(currentUser *user.User, homeVariable string) string {
	if filepath.IsAbs(homeVariable) {
		return RealLocation(homeVariable)
	}
	return RealLocation(currentUser.HomeDir)
}

// RealLocation follows the symbolic links in a path, so that a folder is known by
// the one name that cannot be an alias. This matters for everything that guards
// private folders: on Fedora Silverblue /home is a link to /var/home, and a link
// inside a harmless folder can point at ~/.ssh. A check on the text of a path
// would be fooled by the second spelling.
//
// The end of a path may not exist yet, for example the shared folder of a box that
// is about to be created. The links in the part that exists are followed and the
// rest is kept.
func RealLocation(path string) string {
	existingPart := filepath.Clean(path)
	missingPart := ""
	for {
		resolved, err := filepath.EvalSymlinks(existingPart)
		if err == nil {
			return filepath.Join(resolved, missingPart)
		}
		parent := filepath.Dir(existingPart)
		if parent == existingPart {
			// Not even the start of the path could be read.
			return filepath.Clean(path)
		}
		missingPart = filepath.Join(filepath.Base(existingPart), missingPart)
		existingPart = parent
	}
}

// normalUserID returns the numeric id of the user and refuses root.
func normalUserID(currentUser *user.User) (int, error) {
	userID, err := strconv.Atoi(currentUser.Uid)
	if err != nil {
		return 0, fmt.Errorf("the user id %q of user %q is not a number", currentUser.Uid, currentUser.Username)
	}
	if userID == 0 {
		// As root, podman would not be rootless: a program that escapes from the box
		// would be root on the host. The box user is also a copy of the host user,
		// and that must not be root.
		return 0, errors.New("aibox must not be run as root: it uses rootless podman; " +
			"run it as your normal user, without sudo")
	}
	return userID, nil
}

// findWaylandSocket returns the path of the Wayland socket of the desktop session,
// or "" when there is none.
//
// WAYLAND_DISPLAY follows the rule of the Wayland client library: it is either a
// full path, or a name such as "wayland-0" inside the directory XDG_RUNTIME_DIR.
func findWaylandSocket(waylandDisplay, runtimeDirectory, filesystemRoot string) string {
	if waylandDisplay == "" {
		return ""
	}
	socket := waylandDisplay
	if !filepath.IsAbs(socket) {
		if runtimeDirectory == "" {
			return ""
		}
		socket = filepath.Join(runtimeDirectory, waylandDisplay)
	}
	// The variable alone proves nothing: it is still set in a terminal multiplexer
	// or an SSH session that outlived the desktop session.
	if !exists(filesystemRoot, socket) {
		return ""
	}
	return socket
}

// x11SocketDirectory is where an X server puts the socket of each local display:
// display 0 gets the socket "X0", display 1 gets "X1".
const x11SocketDirectory = "/tmp/.X11-unix"

// findX11 returns the path of the X11 socket that the DISPLAY value refers to and
// the DISPLAY value to use inside the box. Both are "" when DISPLAY does not name
// a local X server whose socket exists.
func findX11(display, filesystemRoot string) (socket, displayInBox string) {
	displayNumber, isLocal := localDisplayNumber(display)
	if !isLocal {
		return "", ""
	}
	socket = x11SocketDirectory + "/X" + displayNumber
	if !exists(filesystemRoot, socket) {
		return "", ""
	}
	// The box gets the socket under the same name, so the same DISPLAY value works
	// there. It is passed on unchanged to keep the screen number, if there is one.
	return socket, display
}

// localDisplayNumber returns the display number of a DISPLAY value that refers to
// an X server on this machine: "1" for ":1" and for ":1.0". The part after the dot
// selects a screen of that server and is not part of the socket name.
//
// A value with a host name before the colon is not local. The common case is
// "localhost:10.0" in an SSH session with X11 forwarding: that display is reached
// through a network connection of the SSH server, and there is no socket file that
// could be shared with a box.
func localDisplayNumber(display string) (displayNumber string, isLocal bool) {
	numbers, hasNoHostName := strings.CutPrefix(display, ":")
	if !hasNoHostName {
		return "", false
	}
	displayNumber, screenNumber, hasScreenNumber := strings.Cut(numbers, ".")
	if !isDecimalNumber(displayNumber) {
		return "", false
	}
	if hasScreenNumber && !isDecimalNumber(screenNumber) {
		return "", false
	}
	return displayNumber, true
}

// isDecimalNumber reports whether text consists of digits only. strconv.Atoi is not
// used because it also accepts a sign, and "X-1" is not a socket name.
func isDecimalNumber(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// findXAuthorityFile returns the file with the X server's key: the one that the
// XAUTHORITY variable names, as X programs look there first, or ~/.Xauthority,
// where they look otherwise. It returns "" when that file does not exist.
func findXAuthorityFile(xAuthorityVariable, homeDirectory, filesystemRoot string) string {
	file := xAuthorityVariable
	if !filepath.IsAbs(file) {
		file = filepath.Join(homeDirectory, ".Xauthority")
	}
	if !exists(filesystemRoot, file) {
		return ""
	}
	return file
}

// renderDeviceDirectory is where the kernel puts its GPU devices.
const renderDeviceDirectory = "/dev/dri"

// findRenderDevices returns the GPUs that the kernel offers for rendering. Each GPU
// with a kernel graphics driver appears as /dev/dri/renderD128, renderD129 and so
// on. The "card*" entries next to them are for controlling monitors, which a box
// does not need.
func findRenderDevices(filesystemRoot string) []string {
	// A missing directory gives no entries, which is the right answer: no GPU.
	// The entries come sorted by name.
	entries, _ := os.ReadDir(filepath.Join(filesystemRoot, renderDeviceDirectory))

	var devices []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "renderD") {
			devices = append(devices, renderDeviceDirectory+"/"+entry.Name())
		}
	}
	return devices
}

// findGPUDrivers returns the names of the kernel drivers of the render devices.
// The kernel shows each device in /sys/class/drm, with a link named "driver" that
// points to the folder of its driver; the name of that folder is the driver's name.
//
// The graphics card of a virtual machine is a virtio device on the PCI bus. Its
// "device" is the PCI device, whose driver is the generic "virtio-pci"; the
// graphics driver (virtio_gpu) belongs to the virtio device inside it.
func findGPUDrivers(renderDevices []string, filesystemRoot string) []string {
	var drivers []string
	for _, device := range renderDevices {
		deviceFolder := filepath.Join(filesystemRoot, "/sys/class/drm", filepath.Base(device), "device")
		link, err := os.Readlink(filepath.Join(deviceFolder, "driver"))
		if err != nil {
			continue
		}
		if filepath.Base(link) == "virtio-pci" {
			virtioDrivers, _ := filepath.Glob(filepath.Join(deviceFolder, "virtio*", "driver"))
			if len(virtioDrivers) > 0 {
				if virtioLink, err := os.Readlink(virtioDrivers[0]); err == nil {
					link = virtioLink
				}
			}
		}
		if driver := filepath.Base(link); !slices.Contains(drivers, driver) {
			drivers = append(drivers, driver)
		}
	}
	return drivers
}

// nvidiaDriverVersionFile exists while the kernel driver published by NVIDIA is
// loaded. The community driver "nouveau" does not create it; a GPU that runs on
// nouveau is used through its render device like an AMD or Intel GPU.
const nvidiaDriverVersionFile = "/proc/driver/nvidia/version"

// isProgramInstalled reports whether one of the folders in the PATH variable
// holds a program with this name, as the shell would find it. Folders given
// without a full path are skipped: they depend on the folder aibox is started in.
func isProgramInstalled(name, pathVariable, filesystemRoot string) bool {
	for _, folder := range filepath.SplitList(pathVariable) {
		if filepath.IsAbs(folder) && exists(filesystemRoot, filepath.Join(folder, name)) {
			return true
		}
	}
	return false
}

// isSELinuxEnforcing reports whether SELinux blocks what its policy forbids. The
// kernel shows the mode in a file that contains "1" for enforcing and "0" for
// permissive (violations are only logged). Without SELinux the file does not exist.
func isSELinuxEnforcing(filesystemRoot string) bool {
	mode, err := os.ReadFile(filepath.Join(filesystemRoot, "/sys/fs/selinux/enforce"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(mode)) == "1"
}

// findMemoryGB returns the size of the memory in GB, rounded, or 0 when it cannot
// be found out. The kernel reports it in a line such as "MemTotal:  32315408 kB".
func findMemoryGB(filesystemRoot string) int {
	content, err := os.ReadFile(filepath.Join(filesystemRoot, "/proc/meminfo"))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(content), "\n") {
		words := strings.Fields(line)
		if len(words) < 2 || words[0] != "MemTotal:" {
			continue
		}
		kilobytes, err := strconv.Atoi(words[1])
		if err != nil {
			return 0
		}
		const kilobytesPerGB = 1024 * 1024
		return (kilobytes + kilobytesPerGB/2) / kilobytesPerGB
	}
	return 0
}

// findLimitableResources returns what the user may limit. Limits are the work of
// the kernel's control groups. systemd gives every logged-in user a group of their
// own, and a file in it lists, separated by spaces, what may be limited below it.
func findLimitableResources(userID int, filesystemRoot string) []string {
	groupOfUser := fmt.Sprintf("/sys/fs/cgroup/user.slice/user-%d.slice/user@%d.service", userID, userID)
	controllers, err := os.ReadFile(filepath.Join(filesystemRoot, groupOfUser, "cgroup.controllers"))
	if err != nil {
		return nil
	}
	return strings.Fields(string(controllers))
}

// exists reports whether there is a file, directory or socket at path, which is a
// full path as seen from filesystemRoot. Every failure to look at it counts as
// "not there", because a fact aibox cannot see is a fact it cannot use.
func exists(filesystemRoot, path string) bool {
	_, err := os.Stat(filepath.Join(filesystemRoot, path))
	return err == nil
}
