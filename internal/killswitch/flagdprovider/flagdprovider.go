// Package flagdprovider builds the flagd provider behind the kill switch. It is separate so that
// internal/killswitch stays independent of the provider.
package flagdprovider

import flagd "github.com/open-feature/go-sdk-contrib/providers/flagd/pkg"

// New returns an uncached RPC provider (spec 225): the library serves cached static flags without
// contacting flagd, so a hung flagd would keep answering "not killed". WithRPCResolver stops
// FLAGD_RESOLVER from selecting an in-memory copy.
func New(host string, port uint16) (*flagd.Provider, error) {
	return flagd.NewProvider(flagd.WithHost(host), flagd.WithPort(port), flagd.WithRPCResolver(), flagd.WithoutCache())
}
