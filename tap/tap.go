// Package tap opens Linux TAP devices.
//
// A TAP device is a network interface with a program on the other end instead
// of a wire. When the kernel sends an Ethernet frame out of the interface,
// the program reads it from a file descriptor; when the program writes a
// frame, the kernel sees it arrive on the interface. ARP, ping, TCP and every
// application above them work unchanged: they cannot tell the "cable" is Go
// code. (A TUN device is the same idea one layer up, carrying IP packets
// without the Ethernet header.)
package tap

// MaxFrame is the largest Ethernet frame a device with the usual 1500-byte
// MTU produces: 14 bytes of header, an optional 4-byte VLAN tag and the
// payload. TAP frames carry no FCS; package frame adds its own CRC-32, which
// does the same job on the air.
const MaxFrame = 14 + 4 + 1500
