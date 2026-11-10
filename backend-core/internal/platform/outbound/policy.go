package outbound

import (
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	schemeHTTPS    = "https"
	schemeHTTP     = "http"
	portHTTPS      = "443"
	portHTTP       = "80"
	maxPort        = 65535
	maxHostLength  = 253
	maxLabelLength = 63
)

func IsSupportedScheme(scheme string) bool { return scheme == schemeHTTPS || scheme == schemeHTTP }

type policy struct {
	privateDestinations map[string]bool
	blocked             []netip.Prefix
	// neverAllowed stays blocked even for an allowlisted host:port: cloud metadata and link-local services.
	neverAllowed                    []netip.Prefix
	ipv6Public                      netip.Prefix
	rejected, unavailable, timedOut errors.NamedError
	unreachable                     errors.NamedError
}

// newPolicy builds the LLM-provider mapping; App callers use newPolicyFor with their own codes.
func newPolicy(allowlist []string) (*policy, error) {
	return newPolicyFor(llmGuard(0, allowlist))
}

func newPolicyFor(cfg GuardConfig) (*policy, error) {
	if cfg.Rejected == "" || cfg.Unavailable == "" || cfg.TimedOut == "" {
		return nil, errors.ErrValidationFailed.WithMessage("outbound guard requires per-target error codes")
	}
	allowlist := cfg.PrivateAllowlist
	if err := ValidatePrivateAllowlist(allowlist); err != nil {
		return nil, err
	}
	p := &policy{
		privateDestinations: make(map[string]bool), ipv6Public: netip.MustParsePrefix("2000::/3"),
		rejected: cfg.Rejected, unavailable: cfg.Unavailable, timedOut: cfg.TimedOut, unreachable: cfg.Unreachable,
	}
	for _, prefix := range []string{"fe80::/10", "169.254.0.0/16"} {
		p.neverAllowed = append(p.neverAllowed, netip.MustParsePrefix(prefix))
	}
	for _, destination := range allowlist {
		p.privateDestinations[strings.ToLower(destination)] = true
	}
	// Global-unicast includes reserved/documentation space; exclude it explicitly.
	for _, prefix := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
	} {
		p.blocked = append(p.blocked, netip.MustParsePrefix(prefix))
	}
	return p, nil
}

func ValidatePrivateAllowlist(allowlist []string) error {
	for _, destination := range allowlist {
		host, port, err := net.SplitHostPort(destination)
		if err != nil || !validHost(host) || !validPort(port) || net.JoinHostPort(host, port) != destination {
			return errors.ErrValidationFailed.WithMessage("private allowlist requires exact hostname:port destinations")
		}
	}
	return nil
}

func validPort(port string) bool {
	value, err := strconv.Atoi(port)
	return err == nil && value > 0 && value <= maxPort && strconv.Itoa(value) == port
}

func validHost(host string) bool {
	if address, err := netip.ParseAddr(host); err == nil {
		return address.Zone() == "" && !address.Is4In6()
	}
	if len(host) == 0 || len(host) > maxHostLength {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !validLabel(label) {
			return false
		}
	}
	// Runs only after ParseAddr failed: "2130706433" and "0177.0.0.1" are IPv4 spellings some resolvers accept.
	return !allDigits(host[strings.LastIndexByte(host, '.')+1:])
}

func allDigits(label string) bool {
	for _, character := range label {
		if character < '0' || character > '9' {
			return false
		}
	}
	return label != ""
}

func validLabel(label string) bool {
	if len(label) == 0 || len(label) > maxLabelLength || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return false
	}
	for _, character := range strings.ToLower(label) {
		if !validDNSCharacter(character) {
			return false
		}
	}
	return true
}

func validDNSCharacter(character rune) bool {
	return (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '-'
}

func (p *policy) validateURL(destination *url.URL) error {
	if !validURLAuthority(destination) {
		return p.rejected.WithMessage("outbound URL is invalid")
	}
	if destination.Scheme != schemeHTTPS && destination.Scheme != schemeHTTP {
		return p.rejected.WithMessage("outbound scheme is not permitted")
	}
	port := effectivePort(destination)
	if !validPort(port) {
		return p.rejected.WithMessage("outbound port is invalid")
	}
	if destination.Scheme == schemeHTTP && !p.privateDestinations[net.JoinHostPort(strings.ToLower(destination.Hostname()), port)] {
		return p.rejected.WithMessage("outbound HTTP destination is not allowlisted")
	}
	return nil
}

func effectivePort(destination *url.URL) string {
	if port := destination.Port(); port != "" {
		return port
	}
	if destination.Scheme == schemeHTTP {
		return portHTTP
	}
	return portHTTPS
}

// ValidateStaticURL checks a URL as written (an App manifest's baseUrl) without any DNS call: DNS is only
// meaningful at call time, where the guarded dialer pins the address (R13).
func ValidateStaticURL(raw string, privateAllowlist []string) error {
	p, err := newPolicyFor(GuardConfig{
		PrivateAllowlist: privateAllowlist,
		Rejected:         errors.ErrAppDestinationRejected, Unavailable: errors.ErrAppUnavailable, TimedOut: errors.ErrDependencyTimeout,
	})
	if err != nil {
		return err
	}
	destination, err := url.Parse(raw)
	if err != nil {
		return errors.ErrValidationFailed.WithMessage("URL is not parseable")
	}
	// url.Parse drops an empty fragment ("…/api#"), but a caller that appends a route would then make the route
	// the fragment and every request would reach the base path.
	if strings.Contains(raw, "#") {
		return errors.ErrValidationFailed.WithMessage("URL must not carry a fragment")
	}
	if destination.RawQuery != "" || destination.ForceQuery {
		return errors.ErrValidationFailed.WithMessage("URL must not carry a query")
	}
	if err := p.validateURL(destination); err != nil {
		return errors.ErrValidationFailed.WithCause(err)
	}
	if address, err := netip.ParseAddr(destination.Hostname()); err == nil {
		allowed := p.privateDestinations[net.JoinHostPort(strings.ToLower(destination.Hostname()), effectivePort(destination))]
		if !p.permitsAddress(address, allowed) {
			return errors.ErrValidationFailed.WithMessage("URL address is not permitted")
		}
	}
	return nil
}

func validURLAuthority(destination *url.URL) bool {
	return destination != nil && destination.User == nil && destination.Fragment == "" && destination.Opaque == "" && validHost(destination.Hostname())
}

func (p *policy) permitsAddress(address netip.Addr, privateAllowed bool) bool {
	if invalidAddress(address) {
		return false
	}
	if p.inNeverAllowed(address) {
		return false
	}
	if privateAllowed && (address.IsPrivate() || address.IsLoopback()) {
		return true
	}
	return p.permitsPublicAddress(address)
}

func (p *policy) inNeverAllowed(address netip.Addr) bool {
	for _, prefix := range p.neverAllowed {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

func invalidAddress(address netip.Addr) bool {
	return !address.IsValid() || address.Zone() != "" || address.Is4In6() || address.IsUnspecified() || address.IsMulticast()
}

func (p *policy) permitsPublicAddress(address netip.Addr) bool {
	if !address.IsGlobalUnicast() || (address.Is6() && !p.ipv6Public.Contains(address)) {
		return false
	}
	for _, prefix := range p.blocked {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}
