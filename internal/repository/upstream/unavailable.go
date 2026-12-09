package upstream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Unavailable is ErrUnavailable with a reason a client may see (spec 035):
// it never names the upstream URL or host. Cause, for the log, may.
type Unavailable struct {
	Repo, Reason string
	Cause        error
}

func (e *Unavailable) Error() string {
	s := "upstream unavailable: " + e.Repo + ": " + e.Reason
	if e.Cause != nil {
		s += ": " + e.Cause.Error()
	}
	return s
}

func (e *Unavailable) Is(target error) bool { return target == ErrUnavailable }
func (e *Unavailable) Unwrap() error        { return e.Cause }

func unavailable(repo, reason string, cause error) error {
	return &Unavailable{Repo: repo, Reason: reason, Cause: cause}
}

// Reasons lists "<repo>: <reason>" for every Unavailable in err's tree.
func Reasons(err error) []string {
	var out []string
	var walk func(error)
	walk = func(e error) {
		switch x := e.(type) {
		case nil:
		case *Unavailable:
			out = append(out, x.Repo+": "+x.Reason)
		case interface{ Unwrap() []error }:
			for _, c := range x.Unwrap() {
				walk(c)
			}
		case interface{ Unwrap() error }:
			walk(x.Unwrap())
		}
	}
	walk(err)
	return out
}

// connReason classifies a failed request without quoting it: net errors
// name the host.
func connReason(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var tlsRecord tls.RecordHeaderError
	var op *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return "upstream timed out"
	case errors.As(err, &dns):
		return "upstream host not found"
	case errors.As(err, &cert), errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &tlsRecord):
		return "TLS handshake failed"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.As(err, &op) && op.Op == "proxyconnect":
		return "outbound proxy failed"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "upstream timed out"
	}
	// Windows errnos do not match the syscall constants.
	switch s := err.Error(); {
	case strings.Contains(s, "tls:") || strings.Contains(s, "x509:"):
		return "TLS handshake failed"
	case strings.Contains(s, "refused"):
		return "connection refused"
	case strings.Contains(s, "forcibly closed") || strings.Contains(s, "connection reset"):
		return "connection reset"
	}
	return "connection failed"
}

func statusReason(code int) string {
	return "upstream answered " + strconv.Itoa(code) + " " + http.StatusText(code)
}

// retryIn is how long until an open breaker lets a trial through.
func (b *breakers) retryIn(id int64, now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s := b.m[id]; s != nil && s.open && now.Before(s.openUntil) {
		return s.openUntil.Sub(now).Round(time.Second)
	}
	return 0
}
