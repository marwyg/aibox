// Package ports picks the forwarded ports of a box. Each box gets a block of
// consecutive ports, and a port has the same number on the host and in the box, so
// that an address printed by a program in the box also works in a browser on the host.
package ports

import (
	"fmt"
	"net"
	"strconv"
)

// Forwarded ports are picked from this range, both ends included. It lies inside
// the range that package box allows in a box.toml (box.LowestAllowedPort to
// box.HighestAllowedPort), which only rules out ports that cannot work at all.
const (
	// lowestPickedPort is far above the ports that development servers and databases
	// use by default (3000, 5432, 8080, ...). A box that took one of those would
	// get in the way of programs the user starts directly on the host.
	lowestPickedPort = 20000

	// highestPickedPort is the last port before 32768. From 32768 upward, Linux hands
	// out ports for outgoing connections (see /proc/sys/net/ipv4/ip_local_port_range).
	// A forwarded port in that range could, at the moment the box starts, already
	// be in use by some unrelated connection.
	highestPickedPort = 32767
)

// FindFreeBlock picks the ports for a box that wants count forwarded ports. It
// returns the first port of the lowest block of count consecutive ports in which
// every port is free. The other ports of the block follow directly after it.
//
// A port is free when it is not in taken and canBind says that it can be listened
// on right now. taken holds the ports that are reserved even while nobody listens
// on them: the ports of all other boxes, running or not, and the ports published
// by other containers. canBind is normally CanBind; tests pass their own.
//
// A box without forwarded ports needs no block: for a count of 0 the result is 0.
func FindFreeBlock(count int, taken []int, canBind func(port int) bool) (firstPort int, err error) {
	if count <= 0 {
		return 0, nil
	}

	isTaken := map[int]bool{}
	for _, port := range taken {
		isTaken[port] = true
	}

	// Walk upward and count how many free ports were seen in a row. As soon as
	// there are enough of them, the block that ends at the current port is the answer.
	freePortsInARow := 0
	for port := lowestPickedPort; port <= highestPickedPort; port++ {
		if isTaken[port] || !canBind(port) {
			freePortsInARow = 0
			continue
		}
		freePortsInARow++
		if freePortsInARow == count {
			return port - count + 1, nil
		}
	}

	return 0, fmt.Errorf("there is no free block of %d consecutive ports between %d and %d; "+
		"use fewer forwarded ports, or delete a box you no longer need so that its ports become free",
		count, lowestPickedPort, highestPickedPort)
}

// CanBind reports whether a program could start listening on the TCP port at
// 127.0.0.1 right now. It finds out by listening on the port for a moment.
//
// The answer is only true for this moment. Another program can take the port
// between this check and the start of the box; no check can rule that out. Starting
// the box then fails with podman's "address already in use" error.
func CanBind(port int) bool {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	// Closing only fails when the listener is closed already, so there is nothing to handle.
	_ = listener.Close()
	return true
}
