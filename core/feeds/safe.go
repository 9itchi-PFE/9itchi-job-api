package feeds

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// ErrPrivateAddress is returned when a link leads to an address that is not on the public internet
// (this machine, the local network, the cloud metadata service) or to a port other than 80 and 443.
var ErrPrivateAddress = errors.New("this address cannot be read")

// cgnat is the carrier-grade NAT range (100.64.0.0/10), not covered by netip's checks.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// NewPublicReader returns a Reader for links students give: it connects only to public addresses on ports 80
// and 443 (checked on the resolved address, at every redirect and for robots.txt), follows at most 3 redirects,
// gives up after 15 seconds and reads at most 2 MiB. The collector keeps NewReader (admin-entered sources).
func NewPublicReader(userAgent string) *Reader {
	return newPublicReader(userAgent, false)
}

// newPublicReader with allowLocal lets tests reach an httptest server on 127.0.0.1 and its random port.
func newPublicReader(userAgent string, allowLocal bool) *Reader {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		if allowLocal {
			return nil
		}
		return checkPublic(address)
	}}
	transport := &http.Transport{
		Proxy:                 nil, // a proxy would hide the real destination from the check
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
			return ErrBadURL
		}
		return nil
	}}
	return &Reader{HTTP: client, UserAgent: userAgent, MaxPages: 1, MaxBytes: 2 << 20}
}

// checkPublic refuses a resolved address that is not a public unicast IP on port 80 or 443.
func checkPublic(address string) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPrivateAddress, err)
	}
	if p := ap.Port(); p != 80 && p != 443 {
		return ErrPrivateAddress
	}
	ip := ap.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() ||
		ip.IsUnspecified() || cgnat.Contains(ip) || (ip.Is4() && ip.As4()[0] == 0) {
		return ErrPrivateAddress
	}
	return nil
}
