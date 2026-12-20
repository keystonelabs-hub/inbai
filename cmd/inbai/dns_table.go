// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
)

// nsResolver finds the name servers of a DNS name. net.Resolver is one.
type nsResolver interface {
	LookupNS(ctx context.Context, name string) ([]*net.NS, error)
}

// dnsZoneTimeout bounds the whole NS walk, so a resolver that does not answer cannot hang
// the command.
const dnsZoneTimeout = 5 * time.Second

// findDNSZone returns the DNS zone that holds domain: the first name with NS records, from
// domain up to the label under the top level. It never asks for a top-level name. When no
// name answers, the zone is domain itself and found is false.
func findDNSZone(ctx context.Context, domain string) (zone string, found bool) {
	domain = dnsName(domain)
	ctx, cancel := context.WithTimeout(ctx, dnsZoneTimeout)
	defer cancel()
	for name := domain; strings.Contains(name, "."); name = name[strings.Index(name, ".")+1:] {
		servers, err := lookupNS.LookupNS(ctx, name+".")
		if err == nil && len(servers) > 0 {
			return name, true
		}
		if ctx.Err() != nil {
			break
		}
	}
	return domain, false
}

// checkDNSZone returns zone without case and final dot. It fails when zone is not domain or
// a parent of it, label by label.
func checkDNSZone(zone, domain string) (string, error) {
	z, d := dnsName(zone), dnsName(domain)
	if z == "" || strings.HasPrefix(z, ".") || (z != d && !strings.HasSuffix(d, "."+z)) {
		return "", fmt.Errorf("--dns-zone %s is not %s or a parent domain of it", zone, domain)
	}
	return z, nil
}

// zoneHost is name as a DNS panel wants it: without the zone, @ for the zone itself, and
// the full name with a final dot when name is outside the zone.
func zoneHost(name, zone string) string {
	name, zone = dnsName(name), dnsName(zone)
	switch {
	case name == zone:
		return "@"
	case strings.HasSuffix(name, "."+zone):
		return strings.TrimSuffix(name, "."+zone)
	}
	return name + "."
}

// dnsRow is one record as the table prints it.
type dnsRow struct {
	Type, Host, Priority, Status, Value string
}

// dnsRowFor is entry as a table row. An MX value splits into its priority and its host, and
// the host keeps its final dot.
func dnsRowFor(entry stalwart.Entry, status, zone string) dnsRow {
	row := dnsRow{Type: entry.Type, Host: zoneHost(entry.Name, zone), Status: status, Value: entry.Value}
	if fields := strings.Fields(entry.Value); entry.Type == "MX" && len(fields) == 2 {
		row.Priority, row.Value = fields[0], fields[1]+"."
	}
	return row
}

// dnsTable is the zone of a mail domain, sorted for a DNS panel.
type dnsTable struct {
	domain    string
	zone      string
	zoneFound bool
	required  []dnsRow
	optional  []dnsRow
	notNeeded int
	// dkim is false while the zone has no DKIM record yet.
	dkim     bool
	mismatch bool
}

// newDNSTable sorts records into the required and optional rows of the table and counts the
// rest. Required rows come in a fixed order, not in the order of the zone.
func newDNSTable(records []zoneRecord, domain, mailHost, zone string, zoneFound bool) dnsTable {
	t := dnsTable{domain: dnsName(domain), zone: dnsName(zone), zoneFound: zoneFound}
	var required []zoneRecord
	entries := make([]stalwart.Entry, len(records))
	for i, record := range records {
		entries[i] = record.entry
		switch record.need {
		case needRequired:
			required = append(required, record)
		case needNotNeeded:
			t.notNeeded++
		default:
			t.optional = append(t.optional, dnsRowFor(record.entry, record.status, t.zone))
		}
		t.mismatch = t.mismatch || record.status == "mismatch"
	}
	sort.SliceStable(required, func(i, j int) bool {
		return requiredRank(required[i].entry, t.domain, mailHost) < requiredRank(required[j].entry, t.domain, mailHost)
	})
	for _, record := range required {
		t.required = append(t.required, dnsRowFor(record.entry, record.status, t.zone))
	}
	t.dkim = hasDKIM(entries, domain)
	return t
}

// hasDKIM is true when entries hold a TXT record under ._domainkey.<domain>. It is the one
// test for "the server has made the DKIM keys".
func hasDKIM(entries []stalwart.Entry, domain string) bool {
	suffix := "._domainkey." + dnsName(domain)
	for _, entry := range entries {
		if entry.Type == "TXT" && strings.HasSuffix(dnsName(entry.Name), suffix) {
			return true
		}
	}
	return false
}

// requiredRank is the place of a required record: MX, SPF at the domain, SPF at the mail
// host, DKIM, then DMARC.
func requiredRank(entry stalwart.Entry, domain, mailHost string) int {
	name := dnsName(entry.Name)
	switch {
	case entry.Type == "MX":
		return 0
	case name == domain:
		return 1
	case name == dnsName(mailHost):
		return 2
	case strings.HasSuffix(name, "._domainkey."+domain):
		return 3
	}
	return 4
}

// missing is the number of required rows that are not published.
func (t dnsTable) missing() int {
	n := 0
	for _, row := range t.required {
		if row.Status != "published" {
			n++
		}
	}
	return n
}

// zoneLine says which zone Host is relative to. hint says how to set the zone by hand.
func (t dnsTable) zoneLine(hint string) string {
	if t.zoneFound {
		return fmt.Sprintf("Add them in the DNS zone %s. Host is the name without the zone, and @ is the zone itself.", t.zone)
	}
	return fmt.Sprintf("The DNS zone of %s could not be found, so Host is relative to %s. %s @ is the zone itself.", t.domain, t.zone, hint)
}

// dkimLine is what the table says while the server has no DKIM key for the domain yet. rerun
// says which command shows the keys.
func dkimLine(rerun string) string {
	return "DKIM: not ready yet. The server is still making the keys. " + rerun
}

// valuesLine is the hint on how to type the values into a DNS panel.
const valuesLine = "Type each value as one line, without quotes. Some panels keep MX in a separate mail section."

// mismatchLine is the hint for a record whose name has another value in DNS.
const mismatchLine = "A mismatch row has another value at that name. Keep unrelated records there, but a name may have only one v=spf1 record, so change the existing one instead of adding a second."

// notNeededText counts the records an inbAI host does not need, or is "" when there are none.
func notNeededText(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "Not needed on this host: 1 record for mail clients and MTA-STS."
	}
	return fmt.Sprintf("Not needed on this host: %d records for mail clients and MTA-STS.", n)
}

// dnsColumns holds the widths of the first four columns. Value is last and not padded, so a
// long DKIM key wraps without pushing other columns.
type dnsColumns [4]int

var dnsHeader = dnsRow{Type: "TYPE", Host: "HOST", Priority: "PRIORITY", Status: "STATUS", Value: "VALUE"}

func columnsFor(groups ...[]dnsRow) dnsColumns {
	c := columnsOf(dnsHeader)
	for _, rows := range groups {
		for _, row := range rows {
			for i, width := range columnsOf(row) {
				c[i] = max(c[i], width)
			}
		}
	}
	return c
}

func columnsOf(row dnsRow) dnsColumns {
	return dnsColumns{len(printable(row.Type)), len(printable(row.Host)), len(row.Priority), len(row.Status)}
}

// write prints row indented by two spaces. Values from the zone go through printable, so a
// control character cannot change what the terminal shows.
func (c dnsColumns) write(w io.Writer, row dnsRow) {
	writef(w, "  %-*s  %-*s  %-*s  %-*s  %s\n", c[0], printable(row.Type), c[1], printable(row.Host),
		c[2], row.Priority, c[3], row.Status, printable(row.Value))
}

// print writes the table output of domain add.
func (t dnsTable) print(w io.Writer) {
	cols := columnsFor(t.required, t.optional)
	writef(w, "DNS records for %s\n%s\n\nRequired\n", t.domain, t.zoneLine("--dns-zone sets the zone."))
	cols.write(w, dnsHeader)
	for _, row := range t.required {
		cols.write(w, row)
	}
	if len(t.optional) > 0 {
		writef(w, "\nOptional\n")
		for _, row := range t.optional {
			cols.write(w, row)
		}
	}
	writef(w, "\n%s\n", valuesLine)
	if t.mismatch {
		writef(w, "%s\n", mismatchLine)
	}
	full := "inbai domain add --domain " + t.domain + " --format zone prints every record as a zone file."
	if text := notNeededText(t.notNeeded); text != "" {
		full = text + " " + full
	}
	writef(w, "%s\n\n", full)
	doctor := "inbai doctor --domain " + t.domain + " runs the full check."
	switch n := t.missing(); {
	case n == 1:
		writef(w, "1 required record is not published yet. Add it, wait 10 to 30 minutes, then run this command again. %s\n", doctor)
	case n > 1:
		writef(w, "%d required records are not published yet. Add them, wait 10 to 30 minutes, then run this command again. %s\n", n, doctor)
	case t.dkim:
		writef(w, "All required records are published. %s\n", doctor)
	}
	if !t.dkim {
		writef(w, "%s\n", dkimLine("Run this command again in a minute."))
	}
}
