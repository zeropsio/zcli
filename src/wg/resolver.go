package wg

// ResolverProblem is why a system does not find the names of a project although the project's DNS server answers.
type ResolverProblem int

const (
	ResolverUnknown ResolverProblem = iota
	// ResolverNotAsked means that /etc/resolv.conf does not lead to systemd-resolved, so programs never ask it.
	ResolverNotAsked
	// ResolverNotRunning means that systemd-resolved does not run, so it keeps no names of a tunnel.
	ResolverNotRunning
	// ResolverDnssec means that systemd-resolved checks the names of the tunnel with DNSSEC, which the project's DNS server does not offer.
	ResolverDnssec
	// ResolverDnsOverTls means that systemd-resolved asks the project's DNS server over TLS, which the server does not offer.
	ResolverDnsOverTls
	// ResolverPolicyRules means that a group policy sets NRPT rules, so Windows ignores the rule of the tunnel.
	ResolverPolicyRules
)
