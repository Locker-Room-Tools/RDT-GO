package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"syscall"
)

type diagnosticPort struct {
	Published string `json:"published"`
	HostIP    string `json:"host_ip"`
	Protocol  string `json:"protocol"`
	Target    uint32 `json:"target"`
}

// PublishedEndpoint identifies a fixed port and transport protocol.
type PublishedEndpoint struct {
	Protocol string
	Port     uint16
}

// PublishedPort describes a host binding and its location in a Compose project.
type PublishedPort struct {
	Endpoint PublishedEndpoint
	Host     netip.Addr
	Location string
}

func diagnosePublishedPorts(services map[string]diagnosticService) ([]PublishedPort, DiagnosticCheck) {
	check := DiagnosticCheck{Name: "published_ports", Status: DiagnosticPassed, Message: "No fixed published port declarations overlap."}
	byEndpoint := make(map[PublishedEndpoint][]PublishedPort)
	var ports []PublishedPort
	var skipped bool
	for _, name := range slices.Sorted(maps.Keys(services)) {
		for i, entry := range services[name].Ports {
			location := fmt.Sprintf("services.%q.ports[%d]", name, i+1)
			port, ok := ParseFixedPublishedPort(entry.Published, entry.HostIP, entry.Protocol, location)
			if !ok {
				skipped = true
				check.Findings = append(check.Findings, location+" uses a dynamic or unsupported published port.")
				continue
			}
			for _, prior := range byEndpoint[port.Endpoint] {
				if HostsOverlap(prior.Host, port.Host) {
					check.Status = DiagnosticFailed
					check.Findings = append(check.Findings, fmt.Sprintf("%s conflicts with %s.", port.Location, prior.Location))
				}
			}
			byEndpoint[port.Endpoint] = append(byEndpoint[port.Endpoint], port)
			ports = append(ports, port)
		}
	}
	if check.Status == DiagnosticFailed {
		check.Message = "Some fixed published port declarations overlap."
	} else if skipped {
		check.Status, check.Message = DiagnosticSkipped, "Fixed ports did not overlap. Some declarations could not be checked."
	}
	return ports, check
}

// ParseFixedPublishedPort accepts a literal fixed TCP or UDP host binding.
func ParseFixedPublishedPort(published, hostIP, protocol, location string) (PublishedPort, bool) {
	port, err := strconv.ParseUint(published, 10, 16)
	if err != nil || port == 0 {
		return PublishedPort{}, false
	}
	if protocol == "" {
		protocol = "tcp"
	}
	if protocol != "tcp" && protocol != "udp" {
		return PublishedPort{}, false
	}
	var host netip.Addr
	if hostIP != "" {
		host, err = netip.ParseAddr(hostIP)
		if err != nil {
			return PublishedPort{}, false
		}
		host = host.Unmap()
	}
	return PublishedPort{PublishedEndpoint{protocol, uint16(port)}, host, location}, true
}

// HostsOverlap reports whether addresses for the same endpoint can conflict.
func HostsOverlap(a, b netip.Addr) bool {
	return !a.IsValid() || !b.IsValid() || a == b ||
		a.Is4() == b.Is4() && (a.IsUnspecified() || b.IsUnspecified())
}

func diagnoseHostPorts(ctx context.Context, docker string, ports []PublishedPort) DiagnosticCheck {
	check := DiagnosticCheck{Name: "host_ports", Status: DiagnosticSkipped, Message: "No fixed published ports to probe."}
	if len(ports) == 0 {
		return check
	}
	if LocalDockerEndpoint(ctx, docker) == "" {
		check.Message = "The Docker context is remote or could not be confirmed as local."
		return check
	}
	check.Status, check.Message = DiagnosticPassed, "Fixed published ports are available on this machine."
	var skipped bool
	for _, port := range ports {
		switch err := ProbePublishedPort(ctx, port); {
		case AddressInUse(err):
			check.Status = DiagnosticFailed
			check.Findings = append(check.Findings, port.Location+" requests an occupied host port.")
		case err != nil:
			skipped = true
			check.Findings = append(check.Findings, port.Location+" could not be probed on this machine.")
		}
	}
	if check.Status == DiagnosticFailed {
		check.Message = "Some fixed published ports are already in use."
	} else if skipped {
		check.Status, check.Message = DiagnosticSkipped, "Some host port probes could not be completed."
	}
	return check
}

// AddressInUse classifies probe errors caused by an occupied port.
func AddressInUse(err error) bool {
	const wsaAddressInUse syscall.Errno = 10048
	return errors.Is(err, syscall.EADDRINUSE) || runtime.GOOS == "windows" && errors.Is(err, wsaAddressInUse)
}

// ProbePublishedPort briefly binds the port and releases it before returning.
func ProbePublishedPort(ctx context.Context, port PublishedPort) error {
	host, network := "", port.Endpoint.Protocol
	if port.Host.IsValid() {
		host = port.Host.String()
		if port.Host.Is4() {
			network += "4"
		} else {
			network += "6"
		}
	}
	address := net.JoinHostPort(host, strconv.Itoa(int(port.Endpoint.Port)))
	var listen net.ListenConfig
	if port.Endpoint.Protocol == "udp" {
		conn, err := listen.ListenPacket(ctx, network, address)
		if err == nil {
			conn.Close()
		}
		return err
	}
	conn, err := listen.Listen(ctx, network, address)
	if err == nil {
		conn.Close()
	}
	return err
}
