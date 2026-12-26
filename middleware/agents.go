package middleware

import (
	"crypto/sha256"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/golang-lru/v2/expirable"

	internetdata "github.com/internetdata/sdk-go/v3"
)

// MaxAgentsPerAddress is the most crawler agents one address is looked up with
// while the middleware remembers it, an hour from its first.
const MaxAgentsPerAddress = 4

const (
	// agentsTTL is the client's default cache TTL.
	agentsTTL = time.Hour
	// agentsMax is how many addresses are remembered at once.
	agentsMax = 10_000
	// The most of a header read for a crawler's name the cut dropped. A longer
	// one counts as naming one, since a name can be padded past any bound.
	maxNameScanBytes = 16 << 10
)

// NamesCrawler reports whether a User-Agent names a crawler, the only kind of
// agent whose verdict can be verified or spoofed: its ASCII-lowercased form
// contains one of the crawler terms. It errs toward a match, which costs a
// lookup.
func NamesCrawler(agent string) bool {
	bytes := []byte(agent)
	for i, c := range bytes {
		if 'A' <= c && c <= 'Z' {
			bytes[i] = c + 'a' - 'A'
		}
	}
	lower := string(bytes)
	for _, term := range crawlerTerms {
		if strings.Contains(lower, term) {
			return true
		}
	}
	return false
}

// agentClaim is what one request's agent comes to under AllowBots.
type agentClaim struct {
	// named is whether the agent names a crawler: only such a request can
	// pass as one.
	named bool
	// sent is the agent the lookup carries, empty past the address's bound.
	sent string
	// withheld is whether the whole agent names a crawler and none is sent: past
	// the address's bound, or because the cut lost the name.
	withheld bool
}

// agentLedger remembers the crawler agents each address was looked up with, so
// a visitor inventing an agent per request spends at most MaxAgentsPerAddress
// lookups an hour. An agent is held as its digest, which bounds what an
// address costs whatever the header's length.
type agentLedger struct {
	mu   sync.Mutex
	seen *expirable.LRU[string, *addressAgents]
}

type addressAgents struct {
	digests [][sha256.Size]byte
}

func newAgentLedger() *agentLedger {
	return &agentLedger{seen: expirable.NewLRU[string, *addressAgents](agentsMax, nil, agentsTTL)}
}

// claim records the header's agent, cut to what the API reads, against ip when
// it names a crawler, ip is a public address and the address has room, and says
// whether the lookup sends it. A known agent is sent again. One whose name the
// cut lost claims nothing, as one naming no crawler does.
func (l *agentLedger) claim(ip, header string) agentClaim {
	agent := cutAgent(header)
	named := NamesCrawler(agent)
	// The whole header is read only where the cut dropped some of it, and only
	// so far, since a visitor chooses its length.
	if !named && (len(agent) == len(header) || len(header) <= maxNameScanBytes && !NamesCrawler(header)) {
		return agentClaim{}
	}
	address, public := publicAddress(ip)
	if !public {
		return agentClaim{}
	}
	if !named {
		return agentClaim{withheld: true}
	}
	digest := sha256.Sum256([]byte(agent))
	l.mu.Lock()
	defer l.mu.Unlock()
	known, ok := l.seen.Get(address)
	if !ok {
		known = &addressAgents{}
		l.seen.Add(address, known)
	}
	if slices.Contains(known.digests, digest) {
		return agentClaim{named: true, sent: agent}
	}
	if len(known.digests) >= MaxAgentsPerAddress {
		return agentClaim{named: true, withheld: true}
	}
	// Appended in place: Add again would restart the address's hour.
	known.digests = append(known.digests, digest)
	return agentClaim{named: true, sent: agent}
}

// publicAddress is the text an address is bounded under, the one the client
// sends it as, and false for anything else. A bogon is answered without its
// agent being sent, and a zoned address or other text is refused, so none of
// them is worth remembering: a visitor who can write the header an address is
// read from would mint a record per spelling, zone or header.
func publicAddress(ip string) (string, bool) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", false
	}
	// Unmap drops an IPv4-mapped address's zone, as the client does.
	addr = addr.Unmap()
	if addr.Zone() != "" || internetdata.IsBogon(addr.String()) {
		return "", false
	}
	return addr.String(), true
}
