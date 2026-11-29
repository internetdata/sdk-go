package internetdata

import (
	"github.com/internetdata/sdk-go/v2/internal/api"
	"github.com/internetdata/sdk-go/v2/internal/held"
)

// The wire shapes a lookup answers with, re-exported so a consumer never has to
// name an internal package.
type (
	LookupResponse    = api.LookupResponse
	ClassDetail       = api.ClassDetail
	ProxyDetail       = api.ProxyDetail
	PubproxyDetail    = api.PubproxyDetail
	CarrierDetail     = api.CarrierDetail
	SatelliteDetail   = api.SatelliteDetail
	SSHDetail         = api.SSHDetail
	SMTPDetail        = api.SMTPDetail
	WebDetail         = api.WebDetail
	DNSResolverDetail = api.DNSResolverDetail
	BitTorrentDetail  = api.BitTorrentDetail
	BotDetail         = api.BotDetail
	// UserAgentVerdict is whose bot the user agent sent with a lookup names,
	// and whether this address bears that out. Only an answer to a lookup
	// sent with UserAgent carries one, with every field.
	UserAgentVerdict = api.UserAgentVerdict
	// Verdict is UserAgentVerdict.Verdict: VerdictVerified, VerdictSpoofed,
	// VerdictUnverifiable or VerdictNotBot, or a verdict this release was not
	// built with, as served.
	Verdict = api.UserAgentVerdictVerdict
	// Location is where the address is, on every answer, with or without a
	// key. The members beyond the country and its currency are a paid plan's.
	Location = api.Location
	// Asn is the AS announcing the address, on every answer, with or without a
	// key: Asn is 0 where none does.
	Asn              = api.Asn
	Company          = api.Company
	AbuseContact     = api.AbuseContact
	Whois            = api.Whois
	Rwhois           = api.Rwhois
	HostedDomains    = api.HostedDomains
	AsnHostedDomains = api.AsnHostedDomains
	AsnPrefix        = api.AsnPrefix
	DomainDNS        = api.DomainDNS
	DNSAddressRecord = api.DNSAddressRecord
	DNSMxRecord      = api.DNSMxRecord
	DNSNsRecord      = api.DNSNsRecord
	DNSCnameRecord   = api.DNSCnameRecord
	DomainIPRanges   = api.DomainIPRanges
	DomainIPRange    = api.DomainIPRange
	DomainHost       = api.DomainHost
	CohostedDomains  = api.CohostedDomains
	DomainWeb        = api.DomainWeb
	DomainWebLinks   = api.DomainWebLinks
	DomainRedirects  = api.DomainRedirects
	DomainBacklinks  = api.DomainBacklinks
	// AsnLookupResponse is what LookupASN answers.
	AsnLookupResponse = api.AsnLookupResponse
	// DomainLookupResponse is what LookupDomain answers.
	DomainLookupResponse = api.DomainLookupResponse
	DisposableDetail     = api.DisposableDetail
)

// The verdicts a UserAgentVerdict carries.
const (
	// VerdictVerified is an agent whose operator vouches for this address as it.
	VerdictVerified = api.Verified
	// VerdictSpoofed is a bot whose operator does not vouch for this address,
	// or an address that posed as the bot before.
	VerdictSpoofed = api.Spoofed
	// VerdictUnverifiable is a bot no published list or registered space can
	// confirm.
	VerdictUnverifiable = api.Unverifiable
	// VerdictNotBot is a browser, an app or a script.
	VerdictNotBot = api.NotBot
)

// Result is what a lookup answers.
//
// A pointer member is one your plan does not include. It never means "we could
// not check", so nil and false are genuinely different answers: nil is "not in
// your plan", false is "checked, and no". BoolValue collapses the two for
// callers who only want to know whether an address is flagged. The same holds
// inside a shared object, so Location.City is nil in the basics, the answer a
// lookup without a key gets.
//
// A detail object that is present but empty means the flag above it is false. A
// populated one always carries every one of its keys, empty values included.
// IsBogon is true for a private or reserved address, which the client answers
// itself.
//
// IsBot, IsCarrier, IsSatellite, IsSSH, IsSMTP, IsWeb, IsDNSResolver and
// IsBittorrent, on a paid plan or a free key's full answers, and Asn.Type with
// them, keep the non-optional types they had until the next major: in the
// basics they read false, and "" for the type, which is absent as well, though
// never nil. Company and Abuse, a free key's full answers' or a paid plan's too,
// keep their struct types the same way: in the basics each reads as the struct
// with every member empty, so Company.Name is "". The middleware package reads
// all of them as absent.
type Result struct {
	// The answer as it was served, with the wire's own optionality intact. Its
	// fields are promoted, so r.IsTor and r.Location read straight off the
	// Result.
	LookupResponse

	// The wire paths of the members the answer left out that LookupResponse
	// cannot show as nil, which the middleware package reads through held. A
	// Result built by hand has none, so all of them read as served.
	unserved []string
}

func init() {
	held.Unserved = func(result any) []string {
		if r, ok := result.(*Result); ok && r != nil {
			return r.unserved
		}
		return nil
	}
}

// BoolValue returns the value of the bool pointer passed in, or false if the
// pointer is nil.
//
// Go has no `??`, so this is how a caller who only wants to know whether an
// address is flagged reads a tier-gated member: BoolValue(r.IsVpn). Read the
// pointer itself wherever absent and false must be told apart, which is the
// whole reason these are pointers. Same name and behavior as stripe-go's
// helper of the same name, so it should already be familiar.
func BoolValue(v *bool) bool {
	if v != nil {
		return *v
	}
	return false
}
