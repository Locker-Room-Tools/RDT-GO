package add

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

type publishedEndpoint struct {
	protocol string
	port     uint16
}

type publishedPort struct {
	endpoint publishedEndpoint
	host     netip.Addr
	location string
}

func diagnosePublishedPorts(services map[string]diagnosticService) ([]publishedPort, DiagnosticCheck) {
	check := DiagnosticCheck{Name: "published_ports", Status: DiagnosticPassed, Message: "No fixed published port declarations overlap."}
	byEndpoint := make(map[publishedEndpoint][]publishedPort)
	var ports []publishedPort
	var skipped bool
	for _, name := range slices.Sorted(maps.Keys(services)) {
		for i, entry := range services[name].Ports {
			location := fmt.Sprintf("services.%q.ports[%d]", name, i+1)
			port, ok := fixedPublishedPort(entry, location)
			if !ok {
				skipped = true
				check.Findings = append(check.Findings, location+" uses a dynamic or unsupported published port.")
				continue
			}
			for _, prior := range byEndpoint[port.endpoint] {
				if hostsOverlap(prior.host, port.host) {
					check.Status = DiagnosticFailed
					check.Findings = append(check.Findings, fmt.Sprintf("%s conflicts with %s.", port.location, prior.location))
				}
			}
			byEndpoint[port.endpoint] = append(byEndpoint[port.endpoint], port)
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

func fixedPublishedPort(entry diagnosticPort, location string) (publishedPort, bool) {
	port, err := strconv.ParseUint(entry.Published, 10, 16)
	if err != nil || port == 0 {
		return publishedPort{}, false
	}
	protocol := entry.Protocol
	if protocol == "" {
		protocol = "tcp"
	}
	if protocol != "tcp" && protocol != "udp" {
		return publishedPort{}, false
	}
	var host netip.Addr
	if entry.HostIP != "" {
		host, err = netip.ParseAddr(entry.HostIP)
		if err != nil {
			return publishedPort{}, false
		}
		host = host.Unmap()
	}
	return publishedPort{publishedEndpoint{protocol, uint16(port)}, host, location}, true
}

func hostsOverlap(a, b netip.Addr) bool {
	return !a.IsValid() || !b.IsValid() || a == b ||
		a.Is4() == b.Is4() && (a.IsUnspecified() || b.IsUnspecified())
}

func diagnoseHostPorts(ctx context.Context, docker string, ports []publishedPort) DiagnosticCheck {
	check := DiagnosticCheck{Name: "host_ports", Status: DiagnosticSkipped, Message: "No fixed published ports to probe."}
	if len(ports) == 0 {
		return check
	}
	if localDockerEndpoint(ctx, docker) == "" {
		check.Message = "The Docker context is remote or could not be confirmed as local."
		return check
	}
	check.Status, check.Message = DiagnosticPassed, "Fixed published ports are available on this machine."
	var skipped bool
	for _, port := range ports {
		switch err := probePublishedPort(ctx, port); {
		case addressInUse(err):
			check.Status = DiagnosticFailed
			check.Findings = append(check.Findings, port.location+" requests an occupied host port.")
		case err != nil:
			skipped = true
			check.Findings = append(check.Findings, port.location+" could not be probed on this machine.")
		}
	}
	if check.Status == DiagnosticFailed {
		check.Message = "Some fixed published ports are already in use."
	} else if skipped {
		check.Status, check.Message = DiagnosticSkipped, "Some host port probes could not be completed."
	}
	return check
}

func addressInUse(err error) bool {
	const wsaAddressInUse syscall.Errno = 10048
	return errors.Is(err, syscall.EADDRINUSE) || runtime.GOOS == "windows" && errors.Is(err, wsaAddressInUse)
}

func probePublishedPort(ctx context.Context, port publishedPort) error {
	host, network := "", port.endpoint.protocol
	if port.host.IsValid() {
		host = port.host.String()
		if port.host.Is4() {
			network += "4"
		} else {
			network += "6"
		}
	}
	address := net.JoinHostPort(host, strconv.Itoa(int(port.endpoint.port)))
	var listen net.ListenConfig
	if port.endpoint.protocol == "udp" {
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
