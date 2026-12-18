//go:build !windows && !linux

package main

import (
	"fmt"
	"net"
)

// The local target and addon offers exist on Windows and Linux only; elsewhere every check
// fails closed.

func localOffersSupported() bool                 { return false }
func addonOfferBases() []string                  { return addonOfferBasesOverride }
func localReadOffers() []addonOfferRaw           { return nil }
func localPathEqual(a, b string) bool            { return a == b }
func localSameExe(a, b string) bool              { return false }
func localURLWrite(u string, service bool) error { return nil }
func localURLDelete(service bool) error          { return nil }

func localCheckSecure(p string) error { return fmt.Errorf("not supported on this system") }

func localFinalPath(p string) (string, error) { return "", fmt.Errorf("not supported on this system") }

func localConnPeer(conn net.Conn) (localPeer, error) {
	return localPeer{}, fmt.Errorf("the local target is supported on Windows and Linux only")
}

func localListenerExes(port int) ([]string, error) {
	return nil, fmt.Errorf("the local target is supported on Windows and Linux only")
}
