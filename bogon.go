package internetdata

import (
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"sync"
)

// IsBogon reports whether an address is private, loopback, link-local,
// documentation, multicast or otherwise not routable on the public internet,
// including the IPv6 equivalents and the 6to4 and Teredo ranges that wrap them.
//
// The API answers each with every flag false and every key empty, so the
// client answers them itself and they never cost a request. Client.IsBogon is
// the same check, for code that already holds a client. An IPv4-mapped address
// (::ffff:8.8.8.8) is judged as the IPv4 address it carries, and a zoned IPv6
// address (fe80::1%eth0) as the address without its zone.
func IsBogon(ip string) bool {
	addr, err := netip.ParseAddr(unzoned(ip))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	prefixes := bogonPrefixesV6
	if addr.Is4() {
		prefixes = bogonPrefixesV4
	}
	for _, prefix := range prefixes() {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// unzoned is ip without its IPv6 zone, which names a local interface and is no
// part of the address: a range contains no zoned address. It cuts the text from
// the first %, where a colon comes before it and something after.
func unzoned(ip string) string {
	address, zone, found := strings.Cut(ip, "%")
	if !found || zone == "" || !strings.Contains(address, ":") {
		return ip
	}
	return address
}

// unmapped is the IPv4 address an IPv4-mapped IPv6 address carries, dotted, and
// any other string as given. A server listening on :: can see an IPv4 visitor
// in the mapped form, which read whole is inside ::ffff:0:0/96 and so would be
// answered as a bogon with no request made.
func unmapped(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4In6() {
		return ip
	}
	return addr.Unmap().String()
}

// canonical is the text an address is looked up, sent and cached as, so that
// every spelling of one address is one cache entry and one request: the IPv4
// address an IPv4-mapped one carries, any other IPv6 address in RFC 5952 text
// (lowercase, no leading zeros, the first longest run of zero groups as ::), and
// any other string as given. A bogon keeps the text it is answered with, and a
// zoned one the text as passed, an IPv4-mapped one included.
func canonical(ip string) string {
	if unzoned(ip) != ip && IsBogon(ip) {
		return ip
	}
	ip = unmapped(ip)
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is6() || IsBogon(ip) {
		return ip
	}
	return addr.String()
}

// The answer a bogon gets, the one the API gives a bogon on a paid plan: every
// flag present and false, every detail object present and empty (web an empty
// list), location, asn, company, abuse, whois and rwhois with every key empty,
// hostname empty, reverse_ip and its deprecated twin hosted_domains 0 with no
// domains and is_bogon true.
//
// Deliberately the WIDEST shape whatever plan you are on, so a caller must not
// infer which fields their plan includes from a bogon answer.
func bogonResult(ip string) *Result {
	return &Result{
		LookupResponse: LookupResponse{
			IP:            ip,
			IsBogon:       true,
			IsVpn:         ptr(false),
			IsResproxy:    ptr(false),
			IsDcproxy:     ptr(false),
			IsMobproxy:    ptr(false),
			IsIspproxy:    ptr(false),
			IsPubproxy:    ptr(false),
			IsHosting:     ptr(false),
			IsCdn:         ptr(false),
			IsBot:         ptr(false),
			IsCarrier:     ptr(false),
			IsSatellite:   ptr(false),
			IsSSH:         ptr(false),
			IsSMTP:        ptr(false),
			IsWeb:         ptr(false),
			IsDNSResolver: ptr(false),
			IsBittorrent:  ptr(false),
			IsPlace:       ptr(false),
			Vpn:           &ClassDetail{},
			Resproxy:      &ProxyDetail{},
			Dcproxy:       &ProxyDetail{},
			Mobproxy:      &ProxyDetail{},
			Ispproxy:      &IspproxyDetail{},
			Pubproxy:      &PubproxyDetail{},
			Hosting:       &ClassDetail{},
			Cdn:           &ClassDetail{},
			Bot:           &BotDetail{},
			Carrier:       &CarrierDetail{},
			Satellite:     &SatelliteDetail{},
			SSH:           &SSHDetail{},
			SMTP:          &SMTPDetail{},
			Web:           &[]WebDetail{},
			DNSResolver:   &DNSResolverDetail{},
			Bittorrent:    &BitTorrentDetail{},
			Place:         &PlaceDetail{},
			Location:      *everyKey[Location](),
			Asn:           *everyKey[Asn](),
			Company:       everyKey[Company](),
			Abuse:         everyKey[AbuseContact](),
			Whois:         everyKey[Whois](),
			Rwhois:        everyKey[Rwhois](),
			ReverseIP:     &ReverseIP{Domains: &[]string{}},
			HostedDomains: &HostedDomains{Domains: &[]string{}},
		},
	}
}

// everyKey is a T with every member present and empty: each pointer member,
// one a paid plan answers, points at its zero value.
func everyKey[T any]() *T {
	var v T
	value := reflect.ValueOf(&v).Elem()
	for i := range value.NumField() {
		if field := value.Field(i); field.Kind() == reflect.Pointer {
			field.Set(reflect.New(field.Type().Elem()))
		}
	}
	return &v
}

// Parsed on first use rather than at init, so importing the package costs
// nothing for a consumer that never looks an address up.
var (
	bogonPrefixesV4 = sync.OnceValue(func() []netip.Prefix { return parsePrefixes(bogonV4) })
	bogonPrefixesV6 = sync.OnceValue(func() []netip.Prefix { return parsePrefixes(bogonV6) })
)

// The table is generated and checked upstream, and TestBogonTableParses asserts
// every entry here, so an unparseable one is a broken build rather than
// something a caller can hit.
func parsePrefixes(cidrs []string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, cidr := range cidrs {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			panic(fmt.Sprintf("internetdata: unparseable bogon range %q: %v", cidr, err))
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

func ptr[T any](v T) *T {
	return &v
}
