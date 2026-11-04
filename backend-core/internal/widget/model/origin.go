package model

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/idna"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	schemeHTTP       = "http"
	schemeHTTPS      = "https"
	defaultPortHTTP  = 80
	defaultPortHTTPS = 443
	maxPort          = 65535
	wildcard         = "*"
	urlDelimiters    = "?#"
)

// NormalizeOrigin turns an operator-entered site origin into the one form the allowlist stores and compares (R3):
// scheme://host[:port], https (http only for a dev host), lower-cased, default port dropped. A path, query, fragment,
// userinfo or wildcard is refused, because the value is both matched against the browser's Origin and written verbatim
// into a frame-ancestors source.
func NormalizeOrigin(raw string, devHTTPHosts []string) (string, error) {
	scheme, host, port, err := splitOrigin(raw, devHTTPHosts)
	if err != nil {
		return "", err
	}
	if strings.Contains(host, ":") { // an IPv6 literal keeps its brackets
		host = "[" + host + "]"
	}
	origin := scheme + "://" + host
	if port == 0 || (scheme == schemeHTTPS && port == defaultPortHTTPS) || (scheme == schemeHTTP && port == defaultPortHTTP) {
		return origin, nil
	}
	return origin + ":" + strconv.Itoa(port), nil
}

// splitOrigin parses raw and returns the lower-cased scheme and host and the port (0 when absent), or
// WIDGET_ORIGIN_INVALID.
func splitOrigin(raw string, devHTTPHosts []string) (scheme, host string, port int, err error) {
	parsed, err := parseBareOrigin(raw)
	if err != nil {
		return "", "", 0, err
	}
	scheme, host = parsed.Scheme, strings.ToLower(parsed.Hostname())
	host, err = normalizeHost(host)
	if err != nil {
		return "", "", 0, err
	}
	if scheme != schemeHTTPS && (scheme != schemeHTTP || !slices.Contains(devHTTPHosts, host)) {
		return "", "", 0, errors.ErrWidgetOriginInvalid
	}
	if parsed.Port() == "" {
		return scheme, host, 0, nil
	}
	port, err = strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > maxPort {
		return "", "", 0, errors.ErrWidgetOriginInvalid
	}
	return scheme, host, port, nil
}

func normalizeHost(host string) (string, error) {
	if strings.Contains(host, ":") {
		return host, nil
	}
	// Browsers serialize IDNs as ASCII; the stored value also goes verbatim into frame-ancestors.
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return "", errors.ErrWidgetOriginInvalid
	}
	return ascii, nil
}

// parseBareOrigin accepts only scheme://host[:port]: no path, query, fragment, userinfo or wildcard.
func parseBareOrigin(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, wildcard) || strings.ContainsAny(raw, urlDelimiters) {
		return nil, errors.ErrWidgetOriginInvalid
	}
	parsed, err := url.Parse(raw)
	if err != nil || !isBare(parsed) {
		return nil, errors.ErrWidgetOriginInvalid
	}
	return parsed, nil
}

func isBare(u *url.URL) bool {
	return u.Opaque == "" && u.User == nil && u.Path == "" && u.RawPath == "" && u.Hostname() != "" && !strings.HasSuffix(u.Host, ":")
}
