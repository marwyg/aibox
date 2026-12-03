package ports

import (
	"net"
	"strings"
	"testing"
)

// The fake answers to "can this port be listened on?" that the tests below use.

func everyPort(port int) bool { return true }

func noPort(port int) bool { return false }

func everyPortExcept(unbindable ...int) func(port int) bool {
	return func(port int) bool {
		for _, unbindablePort := range unbindable {
			if port == unbindablePort {
				return false
			}
		}
		return true
	}
}

func onlyPortsFrom(lowestBindable int) func(port int) bool {
	return func(port int) bool { return port >= lowestBindable }
}

func TestFindFreeBlock(t *testing.T) {
	tests := []struct {
		name    string
		count   int
		taken   []int
		canBind func(port int) bool
		want    int
	}{
		{
			name:    "starts at 20000 when nothing is in use",
			count:   3,
			canBind: everyPort,
			want:    20000,
		},
		{
			name:    "picks a single port",
			count:   1,
			canBind: everyPort,
			want:    20000,
		},
		{
			name:    "moves behind the ports of another box",
			count:   3,
			taken:   []int{20000, 20001, 20002},
			canBind: everyPort,
			want:    20003,
		},
		{
			name:    "moves behind a taken port in the middle of the block",
			count:   3,
			taken:   []int{20001},
			canBind: everyPort,
			want:    20002,
		},
		{
			name:    "moves behind a taken port at the end of the block",
			count:   3,
			taken:   []int{20002},
			canBind: everyPort,
			want:    20003,
		},
		{
			name:    "skips a gap between taken ports that is too small",
			count:   3,
			taken:   []int{20002, 20005},
			canBind: everyPort,
			want:    20006,
		},
		{
			name:    "uses a gap between taken ports that is exactly big enough",
			count:   3,
			taken:   []int{20000, 20004},
			canBind: everyPort,
			want:    20001,
		},
		{
			name:    "does not care about the order of the taken ports",
			count:   2,
			taken:   []int{20003, 20000, 20001},
			canBind: everyPort,
			want:    20004,
		},
		{
			name:    "ignores taken ports outside the range it searches",
			count:   3,
			taken:   []int{8080, 19999, 40000},
			canBind: everyPort,
			want:    20000,
		},
		{
			name:    "moves behind a port that another program listens on",
			count:   3,
			canBind: everyPortExcept(20001),
			want:    20002,
		},
		{
			name:    "avoids taken ports and ports of other programs together",
			count:   2,
			taken:   []int{20000, 20003},
			canBind: everyPortExcept(20002, 20005),
			want:    20006,
		},
		{
			name:    "uses the last block below 32768",
			count:   3,
			canBind: onlyPortsFrom(32765),
			want:    32765,
		},
		{
			name:    "needs no port at all for a count of 0, even when nothing is free",
			count:   0,
			canBind: noPort,
			want:    0,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := FindFreeBlock(test.count, test.taken, test.canBind)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != test.want {
				t.Errorf("got first port %d, want %d", got, test.want)
			}
		})
	}
}

func TestFindFreeBlockFailsWhenNoBlockIsFree(t *testing.T) {
	tests := []struct {
		name    string
		count   int
		taken   []int
		canBind func(port int) bool
	}{
		{
			name:    "fails when no port can be listened on",
			count:   1,
			canBind: noPort,
		},
		{
			name:    "fails rather than use ports from 32768 upward",
			count:   3,
			canBind: onlyPortsFrom(32766),
		},
		{
			name:    "fails when the only free block has a taken port in it",
			count:   3,
			taken:   []int{32766},
			canBind: onlyPortsFrom(32765),
		},
		{
			name:    "fails when more ports are wanted than the range has",
			count:   20000,
			canBind: everyPort,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := FindFreeBlock(test.count, test.taken, test.canBind)

			if err == nil {
				t.Fatalf("expected an error, got first port %d", got)
			}
			// The message has to tell the user what to do about it.
			if !strings.Contains(err.Error(), "use fewer forwarded ports") {
				t.Errorf("the error %q does not suggest fewer ports", err)
			}
		})
	}
}

func TestCanBindSeesWhetherAPortIsInUse(t *testing.T) {
	// Port 0 asks the operating system for any port that is free right now.
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("cannot listen on 127.0.0.1: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	if CanBind(port) {
		t.Errorf("port %d is being listened on, but CanBind says it is free", port)
	}

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if !CanBind(port) {
		t.Errorf("port %d was released, but CanBind says it is in use", port)
	}
}
