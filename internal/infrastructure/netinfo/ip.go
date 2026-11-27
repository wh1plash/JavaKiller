// Package netinfo provides local network interface inspection utilities.
package netinfo

import (
	"net"
	"time"

	"JavaKiller/internal/domain"
)

var _ domain.IPDetector = (*LocalIPDetector)(nil)

// LocalIPDetector determines the host's primary non-loopback IPv4 address.
type LocalIPDetector struct{}

// NewLocalIPDetector creates a LocalIPDetector.
func NewLocalIPDetector() *LocalIPDetector {
	return &LocalIPDetector{}
}

// DetectLocalIP returns the preferred outbound IPv4 address, falling back to active interfaces.
func (d *LocalIPDetector) DetectLocalIP() string {
	if conn, err := net.DialTimeout("udp4", "8.8.8.8:80", 200*time.Millisecond); err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && !addr.IP.IsLoopback() {
			return addr.IP.String()
		}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
				return ip4.String()
			}
		}
	}

	return ""
}
