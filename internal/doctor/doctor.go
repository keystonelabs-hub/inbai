// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
)

// Record is one MX or TXT entry from the domain's zone file.
type Record struct {
	Name  string
	Type  string
	Value string
	// Optional marks a record that mail works without. It is checked and shown, but a
	// missing or different record is a note and never fails.
	Optional bool
}

// Line is one check the operator can read.
type Line struct {
	OK   bool
	Text string
	// Optional marks a line about an optional record.
	Optional bool
}

// Probe is the network access doctor uses. Tests supply a fake.
type Probe interface {
	LookupMX(context.Context, string) ([]*net.MX, error)
	LookupTXT(context.Context, string) ([]string, error)
	LookupIP(context.Context, string) ([]net.IP, error)
	LookupAddr(context.Context, string) ([]string, error)
	Dial(context.Context, string) error
	TLS(context.Context, string, string) error
}

var blocklists = []string{"zen.spamhaus.org", "bl.spamcop.net"}

// Server is this server's own public IPv4 addresses. The A records of the mail
// host and the API host must point to one of them. When IPs is empty, doctor
// cannot tell where they should point, and Unknown says why in plain words.
type Server struct {
	IPs     []net.IP
	Unknown string
}

// addressStatus compares the IPv4 answers for a host with this server's
// addresses. ok is false only when an answer is another machine's address.
// AAAA answers are not compared.
func (s Server) addressStatus(ips []net.IP) (ok bool, status string) {
	if len(s.IPs) == 0 {
		return true, "not checked (" + s.Unknown + ")"
	}
	var stray []string
	for _, ip := range ips {
		if ip.To4() == nil {
			continue
		}
		if !slices.ContainsFunc(s.IPs, ip.Equal) {
			stray = append(stray, ip.String())
		}
	}
	if len(stray) == 0 {
		return true, "ok"
	}
	own := make([]string, len(s.IPs))
	for i, ip := range s.IPs {
		own[i] = ip.String()
	}
	is := "address is"
	if len(own) > 1 {
		is = "addresses are"
	}
	return false, fmt.Sprintf("fix: the A record points to %s, and this server's %s %s; change the A record to this server's address",
		strings.Join(stray, ", "), is, strings.Join(own, ", "))
}

// Run checks the zone records and the mail hosts they name.
// fallbackHost is checked when the zone has no MX record.
//
// publicURL is the https URL remote clients use for the API, or empty. When
// it is set, TLS is checked on its host and port instead of on port 443 of the
// mail hosts, and its host must resolve to an IPv4 address.
//
// server is this server's own addresses. The IPv4 answers for the mail hosts and
// the API host are compared with them.
func Run(ctx context.Context, records []Record, fallbackHost, publicURL string, server Server, probe Probe) []Line {
	var lines []Line
	lines = append(lines, dnsLines(ctx, records, probe)...)
	hosts := mxHosts(records)
	if len(hosts) == 0 && fallbackHost != "" {
		hosts = []string{fallbackHost}
	}
	apiHost, apiAddr, public := httpsEndpoint(publicURL)
	for _, host := range hosts {
		lines = append(lines, hostLines(ctx, host, !public, server, probe)...)
	}
	if public {
		lines = append(lines, apiLines(ctx, apiHost, apiAddr, server, probe)...)
	}
	return lines
}

// httpsEndpoint returns the host and host:port of an https URL. An empty URL,
// or one that is not https, such as http on loopback, is not public.
func httpsEndpoint(raw string) (host, addr string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", "", false
	}
	host = normalize(u.Hostname())
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return host, net.JoinHostPort(host, port), true
}

// apiLines checks the public API endpoint. Remote MCP clients reach it over
// IPv4 and require a certificate they trust.
func apiLines(ctx context.Context, host, addr string, server Server, probe Probe) []Line {
	var lines []Line
	ips, err := probe.LookupIP(ctx, host)
	switch {
	case notFound(err) || (err == nil && len(ips) == 0):
		lines = append(lines, Line{Text: fmt.Sprintf("API address %s: fix: publish an A record with this server's public IPv4 address", host)})
	case err != nil:
		lines = append(lines, Line{Text: fmt.Sprintf("API address %s: fix: the lookup failed", host)})
	case !hasIPv4(ips):
		lines = append(lines, Line{Text: fmt.Sprintf("API address %s: fix: add an A record; remote clients need an IPv4 address", host)})
	default:
		ok, status := server.addressStatus(ips)
		lines = append(lines, Line{OK: ok, Text: fmt.Sprintf("API address %s: %s", host, status)})
	}
	if err := probe.TLS(ctx, addr, host); err != nil {
		lines = append(lines, Line{Text: "TLS " + addr + ": fix: present a certificate that public clients trust; with inbai init --public, " +
			"publish the A record and allow inbound TCP 80 and 443 so Caddy can obtain one"})
	} else {
		lines = append(lines, Line{OK: true, Text: "TLS " + addr + ": ok"})
	}
	return lines
}

func hasIPv4(ips []net.IP) bool {
	for _, ip := range ips {
		if ip.To4() != nil {
			return true
		}
	}
	return false
}

// Healthy reports whether every check passed.
func Healthy(lines []Line) bool {
	if len(lines) == 0 {
		return false
	}
	for _, line := range lines {
		if !line.OK {
			return false
		}
	}
	return true
}

func dnsLines(ctx context.Context, records []Record, probe Probe) []Line {
	var lines []Line
	mxCache := map[string]mxAnswer{}
	txtCache := map[string]txtAnswer{}
	for _, record := range records {
		if record.Type != "MX" && record.Type != "TXT" {
			continue
		}
		var status string
		var ok bool
		switch record.Type {
		case "MX":
			answer, seen := mxCache[record.Name]
			if !seen {
				hosts, err := probe.LookupMX(ctx, record.Name)
				answer = mxAnswer{hosts: hosts, err: err}
				mxCache[record.Name] = answer
			}
			ok, status = matchMX(record.Value, answer)
		default:
			answer, seen := txtCache[record.Name]
			if !seen {
				values, err := probe.LookupTXT(ctx, record.Name)
				answer = txtAnswer{values: values, err: err}
				txtCache[record.Name] = answer
			}
			ok, status = matchTXT(record.Value, answer)
		}
		if record.Optional && !ok {
			ok, status = true, optionalStatus(record.Value, status)
		}
		lines = append(lines, Line{OK: ok, Optional: record.Optional, Text: fmt.Sprintf("DNS %s %s: %s", record.Name, record.Type, status)})
	}
	return lines
}

// optionalStatus words a failed match of an optional record as a note.
func optionalStatus(want, status string) string {
	switch {
	case strings.HasPrefix(status, "fix: publish"):
		return "optional, not published"
	case strings.Contains(status, "does not match"):
		return fmt.Sprintf("optional, the published record does not match %q", want)
	}
	return "optional, the lookup failed"
}

type mxAnswer struct {
	hosts []*net.MX
	err   error
}

type txtAnswer struct {
	values []string
	err    error
}

func matchMX(want string, answer mxAnswer) (bool, string) {
	if notFound(answer.err) || (answer.err == nil && len(answer.hosts) == 0) {
		return false, fmt.Sprintf("fix: publish %q", want)
	}
	if answer.err != nil {
		return false, "fix: the lookup failed"
	}
	for _, host := range answer.hosts {
		got := fmt.Sprintf("%d %s", host.Pref, normalize(host.Host))
		if got == want {
			return true, "ok"
		}
	}
	return false, fmt.Sprintf("fix: the published record does not match %q", want)
}

func matchTXT(want string, answer txtAnswer) (bool, string) {
	if notFound(answer.err) || (answer.err == nil && len(answer.values) == 0) {
		return false, fmt.Sprintf("fix: publish %q", want)
	}
	if answer.err != nil {
		return false, "fix: the lookup failed"
	}
	for _, value := range answer.values {
		if value == want {
			return true, "ok"
		}
	}
	return false, fmt.Sprintf("fix: the published record does not match %q", want)
}

// hostLines checks one mail host. checkTLS adds TLS on its port 443.
func hostLines(ctx context.Context, host string, checkTLS bool, server Server, probe Probe) []Line {
	var lines []Line
	ips, err := probe.LookupIP(ctx, host)
	if notFound(err) || (err == nil && len(ips) == 0) {
		lines = append(lines, Line{Text: fmt.Sprintf("Address %s: fix: publish an A or AAAA record", host)})
	} else if err != nil {
		lines = append(lines, Line{Text: fmt.Sprintf("Address %s: fix: the lookup failed", host)})
	} else {
		lines = append(lines, addressLine(host, ips, server))
		for _, ip := range ips {
			lines = append(lines, ptrLine(ctx, host, ip, probe))
			lines = append(lines, blocklistLines(ctx, ip, probe)...)
		}
	}
	port := net.JoinHostPort(host, "25")
	if err := probe.Dial(ctx, port); err != nil {
		lines = append(lines, Line{Text: "Port 25 " + host + ": fix: allow inbound TCP from the internet"})
	} else {
		lines = append(lines, Line{OK: true, Text: "Port 25 " + host + ": ok"})
	}
	if !checkTLS {
		return lines
	}
	tlsAddr := net.JoinHostPort(host, "443")
	if err := probe.TLS(ctx, tlsAddr, host); err != nil {
		lines = append(lines, Line{Text: "TLS " + tlsAddr + ": fix: present a certificate that public clients trust"})
	} else {
		lines = append(lines, Line{OK: true, Text: "TLS " + tlsAddr + ": ok"})
	}
	return lines
}

// addressLine checks that the mail host's A records point to this server. A
// host with only AAAA records has nothing to compare, since IPv6 is not checked.
func addressLine(host string, ips []net.IP, server Server) Line {
	if !hasIPv4(ips) {
		return Line{OK: true, Text: fmt.Sprintf("Address %s: not checked (no A record; IPv6 addresses are not compared)", host)}
	}
	ok, status := server.addressStatus(ips)
	return Line{OK: ok, Text: fmt.Sprintf("Address %s: %s", host, status)}
}

func ptrLine(ctx context.Context, host string, ip net.IP, probe Probe) Line {
	addr := ip.String()
	_, match, err := ReverseDNS(ctx, host, ip, probe)
	if err != nil {
		return Line{Text: fmt.Sprintf("PTR %s: fix: the lookup failed", addr)}
	}
	if match {
		return Line{OK: true, Text: fmt.Sprintf("PTR %s: ok", addr)}
	}
	return Line{Text: fmt.Sprintf("PTR %s: fix: set the reverse DNS to %s", addr, host)}
}

// ReverseDNS looks up the PTR names of ip and reports whether one of them is
// host. A missing PTR record is no error: names is empty and match is false.
// err is set only when the lookup itself failed.
func ReverseDNS(ctx context.Context, host string, ip net.IP, probe Probe) (names []string, match bool, err error) {
	names, err = probe.LookupAddr(ctx, ip.String())
	if err != nil && !notFound(err) {
		return nil, false, err
	}
	host = normalize(host)
	for i, name := range names {
		names[i] = normalize(name)
		if names[i] == host {
			match = true
		}
	}
	return names, match, nil
}

// IPv4Addresses resolves host to its IPv4 addresses. A name that does not
// resolve, or has no IPv4 address, gives an empty list and no error. err is
// set only when the lookup itself failed.
func IPv4Addresses(ctx context.Context, host string, probe Probe) ([]net.IP, error) {
	ips, err := probe.LookupIP(ctx, host)
	if err != nil && !notFound(err) {
		return nil, err
	}
	var v4 []net.IP
	for _, ip := range ips {
		if ip.To4() != nil {
			v4 = append(v4, ip)
		}
	}
	return v4, nil
}

func blocklistLines(ctx context.Context, ip net.IP, probe Probe) []Line {
	reversed, ok := reverseIPv4(ip)
	if !ok {
		return []Line{{OK: true, Text: fmt.Sprintf("Blocklist %s: not checked (the lists are queried for IPv4 addresses only)", ip)}}
	}
	var lines []Line
	for _, list := range blocklists {
		name := reversed + "." + list
		found, err := probe.LookupIP(ctx, name)
		addr := ip.String()
		switch {
		case notFound(err) || (err == nil && len(found) == 0):
			lines = append(lines, Line{OK: true, Text: fmt.Sprintf("Blocklist %s %s: ok", addr, list)})
		case err != nil:
			lines = append(lines, Line{Text: fmt.Sprintf("Blocklist %s %s: fix: the lookup failed", addr, list)})
		case refused(found):
			lines = append(lines, Line{Text: fmt.Sprintf("Blocklist %s %s: fix: the query was refused; check this list from a public resolver", addr, list)})
		case listed(found):
			lines = append(lines, Line{Text: fmt.Sprintf("Blocklist %s %s: fix: this address is listed; request removal before sending mail", addr, list)})
		default:
			lines = append(lines, Line{OK: true, Text: fmt.Sprintf("Blocklist %s %s: ok", addr, list)})
		}
	}
	return lines
}

func mxHosts(records []Record) []string {
	var hosts []string
	seen := map[string]bool{}
	for _, record := range records {
		if record.Type != "MX" {
			continue
		}
		fields := strings.Fields(record.Value)
		if len(fields) < 2 {
			continue
		}
		host := normalize(fields[len(fields)-1])
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	return hosts
}

func reverseIPv4(ip net.IP) (string, bool) {
	v4 := ip.To4()
	if v4 == nil {
		return "", false
	}
	return fmt.Sprintf("%d.%d.%d.%d", v4[3], v4[2], v4[1], v4[0]), true
}

func listed(ips []net.IP) bool {
	for _, ip := range ips {
		v4 := ip.To4()
		if v4 == nil || v4[0] != 127 {
			continue
		}
		if v4[1] == 255 && v4[2] == 255 {
			continue
		}
		if v4[1] != 0 || v4[2] != 0 || v4[3] >= 2 {
			return true
		}
	}
	return false
}

func refused(ips []net.IP) bool {
	for _, ip := range ips {
		v4 := ip.To4()
		if v4 != nil && v4[0] == 127 && v4[1] == 255 && v4[2] == 255 {
			return true
		}
	}
	return false
}

func notFound(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsNotFound
}

func normalize(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}
