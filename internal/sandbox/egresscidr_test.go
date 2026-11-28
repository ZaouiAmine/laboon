package sandbox

import (
	"net"
	"testing"
)

// TestEgressBadCIDR checks that an AllowCIDRs entry that does not parse keeps
// the policy restricted: it admits nothing, and it does not leave the run
// with no allowlist and every address open.
func TestEgressBadCIDR(t *testing.T) {
	for _, bad := range []string{"10.0.0.0/33", "10.0.0.0", "nonsense"} {
		e := newEgress(Config{AllowCIDRs: []string{bad}})
		for _, ip := range []string{"8.8.8.8", "10.0.0.1", "2001:4860:4860::8888"} {
			if e.connectAllowed(net.ParseIP(ip), 443) {
				t.Errorf("AllowCIDRs %q admits %s", bad, ip)
			}
		}
	}
}
