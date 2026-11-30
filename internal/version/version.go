// Package version holds the build version of the server.
package version

// Version is the release version (e.g. "v1.2.3"). Release builds set it with
//
//	go build -ldflags "-X kube-dynamic-dns/internal/version.Version=v1.2.3"
//
// Local and development builds report "dev".
var Version = "dev"
