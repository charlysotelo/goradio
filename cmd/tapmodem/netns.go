package main

import (
	"fmt"
	"os/exec"
	"strings"
)

// end is one side of the link: a TAP interface and the network namespace of
// the same name that it lives in.
type end struct {
	name string
	cidr string
}

func (e end) ip() string { return strings.SplitN(e.cidr, "/", 2)[0] }

// setup creates the namespace, moves the interface into it and gives it an
// address, using the ip command so you can see and repeat every step by hand.
// The file descriptor tapmodem holds keeps working after the move. undo is
// never nil and removes only what setup created.
func (e end) setup() (undo func(), err error) {
	undo = func() {}
	// "ip netns add" fails if the namespace exists, so this never takes over
	// (and later deletes) one that isn't ours.
	if err := ip("netns", "add", e.name); err != nil {
		return undo, fmt.Errorf("%w\nif an earlier run was killed, remove it with: ip netns del %s", err, e.name)
	}
	undo = func() { _ = ip("netns", "del", e.name) }

	if err := ip("link", "set", e.name, "netns", e.name); err != nil {
		return undo, err
	}
	// No automatic IPv6 address, whose housekeeping traffic would otherwise
	// show up in the counters. This fails harmlessly on kernels without IPv6.
	_ = ip("-n", e.name, "link", "set", e.name, "addrgenmode", "none")

	for _, args := range [][]string{
		// The radio is slow, so a long queue would add seconds of delay
		// under load ("bufferbloat"). Keep it short and let TCP adapt.
		{"-n", e.name, "link", "set", e.name, "txqueuelen", "20"},
		{"-n", e.name, "addr", "add", e.cidr, "dev", e.name},
		{"-n", e.name, "link", "set", "lo", "up"},
		{"-n", e.name, "link", "set", e.name, "up"},
	} {
		if err := ip(args...); err != nil {
			return undo, err
		}
	}
	return undo, nil
}

func ip(args ...string) error {
	out, err := exec.Command("ip", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ip %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
