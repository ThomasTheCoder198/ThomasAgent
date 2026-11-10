package outbound

import (
	"crypto/tls"
	"crypto/x509"
	stderrors "errors"
	"net"
)

const dialOperation = "dial"

// IsUnreachable reports a failure before any HTTP response: name resolution, TCP connect or TLS handshake. The host
// is wrong or down, which the operator fixes in the base URL, unlike a timeout or a 5xx from a live host.
func IsUnreachable(err error) bool {
	var dnsErr *net.DNSError
	var opErr *net.OpError
	var certErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	switch {
	case stderrors.As(err, &dnsErr), stderrors.As(err, &certErr), stderrors.As(err, &recordErr),
		stderrors.As(err, &unknownAuthority), stderrors.As(err, &hostnameErr), stderrors.As(err, &invalidCert):
		return true
	case stderrors.As(err, &opErr):
		return opErr.Op == dialOperation
	}
	return false
}
