package aiconnect

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// DiagnosticCheck is one observation about a connection.
type DiagnosticCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // pass | warn | fail | info
	Detail string `json:"detail"`
}

// Diagnostics explains why a profile is in its current state.
type Diagnostics struct {
	ProfileID string            `json:"profile_id"`
	State     State             `json:"state"`
	Endpoint  string            `json:"endpoint"`
	Checks    []DiagnosticCheck `json:"checks"`
	Recovery  string            `json:"recovery,omitempty"`
}

// Diagnose performs read-only reachability checks (DNS, TCP, TLS) plus
// configuration and credential checks. It never sends a provider request, so it
// cannot change a profile's state or bill an account.
func (e *Engine) Diagnose(ctx context.Context, id string) (*Diagnostics, error) {
	ent, err := e.lookup(id)
	if err != nil {
		return nil, err
	}
	ent.mu.Lock()
	profile := cloneProfile(ent.profile)
	cred, _ := e.credentialFor(ent)
	ent.mu.Unlock()

	report := &Diagnostics{ProfileID: profile.ID, State: profile.State, Endpoint: profile.Endpoint}

	if strings.TrimSpace(profile.Endpoint) == "" {
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "endpoint", Status: "fail", Detail: "no endpoint configured"})
	} else {
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "endpoint", Status: "pass", Detail: profile.Endpoint})
	}

	switch {
	case profile.RequiresCredentials && (cred == nil || len(cred.Values) == 0):
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "credential", Status: "fail", Detail: "no credential stored for a profile that requires one"})
	case cred != nil && cred.Fingerprint() != "":
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "credential", Status: "pass", Detail: "stored (fingerprint " + cred.Fingerprint() + ")"})
	default:
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "credential", Status: "pass", Detail: "no credential required"})
	}

	if _, ok := lookupAdapter(profile.Protocol, e.client); !ok {
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "adapter", Status: "fail", Detail: "no adapter registered for " + profile.Protocol})
	} else {
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "adapter", Status: "pass", Detail: profile.Protocol})
	}

	if strings.TrimSpace(profile.Endpoint) != "" {
		report.Checks = append(report.Checks, reachabilityChecks(ctx, profile.Endpoint)...)
	}

	if profile.State == StateUnsupported {
		report.Checks = append(report.Checks, DiagnosticCheck{Name: "capability", Status: "warn", Detail: "this surface is declared unsupported"})
	}

	report.Recovery = recoveryHint(profile)
	return report, nil
}

func reachabilityChecks(ctx context.Context, endpoint string) []DiagnosticCheck {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" {
		return []DiagnosticCheck{{Name: "endpoint", Status: "fail", Detail: "endpoint is not a valid URL"}}
	}
	host := parsed.Hostname()
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}

	var checks []DiagnosticCheck

	resolveCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if net.ParseIP(host) != nil {
		checks = append(checks, DiagnosticCheck{Name: "dns", Status: "pass", Detail: "literal address " + host})
	} else if addresses, lookupErr := net.DefaultResolver.LookupHost(resolveCtx, host); lookupErr != nil {
		checks = append(checks, DiagnosticCheck{Name: "dns", Status: "fail", Detail: Redact(lookupErr.Error())})
	} else {
		checks = append(checks, DiagnosticCheck{Name: "dns", Status: "pass", Detail: host + " → " + strings.Join(addresses, ", ")})
	}

	dialer := &net.Dialer{Timeout: 3 * time.Second}
	conn, dialErr := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if dialErr != nil {
		checks = append(checks, DiagnosticCheck{Name: "tcp", Status: "fail", Detail: fmt.Sprintf("%s:%s → %v", host, port, dialErr)})
		return checks
	}
	checks = append(checks, DiagnosticCheck{Name: "tcp", Status: "pass", Detail: host + ":" + port + " reachable"})
	_ = conn.Close()

	if parsed.Scheme == "https" {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
		tlsConn, tlsErr := tlsDialer.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
		if tlsErr != nil {
			checks = append(checks, DiagnosticCheck{Name: "tls", Status: "fail", Detail: Redact(tlsErr.Error())})
		} else {
			state := tlsConn.(*tls.Conn).ConnectionState()
			checks = append(checks, DiagnosticCheck{Name: "tls", Status: "pass", Detail: "TLS " + tls.VersionName(state.Version)})
			_ = tlsConn.Close()
		}
	}
	return checks
}

func recoveryHint(p Profile) string {
	switch p.State {
	case StateVerified, StateConnected:
		if p.LastVerifiedAt == nil {
			return "connected but not verified yet; run verify to exercise the declared capabilities"
		}
		return "no action needed"
	case StateAuthRequired:
		return "supply the " + joinAuth(p.AuthMethods) + " credential and connect"
	case StateAuthFailed:
		return "the endpoint rejected the credential; replace it and connect again"
	case StatePermissionDenied:
		return "the credential is valid but lacks the required scope; grant it at the provider"
	case StateUnavailable:
		if strings.TrimSpace(p.Endpoint) == "" {
			return "set an endpoint (or run discovery for a local runtime)"
		}
		return "the endpoint did not answer; check that the service is running and reachable"
	case StateDegraded:
		return "requests are failing; check provider status and run verify once it recovers"
	case StateUnsupported:
		return "no supported interface is configured for this surface; use an endpoint or gateway if one is published"
	default:
		return "run connect to establish a real connection"
	}
}
