// Package dns is the parent directory of the DNS provider adapters.
// Each subpackage (cloudflare, route53, google, azure) implements port.DNSProvider.
// Providers that manage records as RRSets (route53, google, azure) build on the shared rrset layer.
package dns
