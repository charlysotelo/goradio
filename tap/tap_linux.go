package tap

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// From <linux/if_tun.h>. The syscall package has no names for these.
const (
	tunSetIff = 0x400454ca // ioctl: attach this descriptor to an interface
	iffTAP    = 0x0002     // Ethernet frames, not bare IP packets
	iffNoPI   = 0x1000     // no 4-byte packet-information prefix on each frame
	ifNameLen = 16         // IFNAMSIZ, including the trailing NUL
)

// ifreq is the part of struct ifreq that TUNSETIFF uses, padded to full size.
type ifreq struct {
	name  [ifNameLen]byte
	flags uint16
	_     [22]byte
}

// Device is an open TAP interface. Each Read returns exactly one Ethernet
// frame and each Write sends exactly one. The interface disappears when the
// device is closed.
type Device struct {
	*os.File
	Name string
}

// Open creates the TAP interface name, or attaches to it if it already exists
// as a persistent TAP device. It needs CAP_NET_ADMIN, usually meaning root.
// The interface starts down and without an address.
func Open(name string) (*Device, error) {
	if len(name) == 0 || len(name) >= ifNameLen {
		return nil, fmt.Errorf("tap: interface name %q must be 1 to %d bytes", name, ifNameLen-1)
	}
	// Non-blocking, so that os.File waits for frames in Go's poller and Close
	// wakes up a pending Read.
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("tap: open /dev/net/tun: %w", err)
	}
	req := ifreq{flags: iffTAP | iffNoPI}
	copy(req.name[:], name)
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), tunSetIff, uintptr(unsafe.Pointer(&req))); errno != 0 {
		syscall.Close(fd)
		return nil, fmt.Errorf("tap: create %s: %w", name, errno)
	}
	// Only wrap the descriptor now: the poller cannot watch it until it is
	// attached to an interface.
	return &Device{File: os.NewFile(uintptr(fd), "/dev/net/tun"), Name: name}, nil
}
