// Demonstration provider for E3: a fictional local source, never a real
// service. Lot 1 uses it to prove the generic package installer (startup
// check bound to its version and provider identity); lot 2 adds search and
// details through the generic host adapter. No database, files or network.
package main

import (
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/sdk"
	"os"
)

// Set per release with -ldflags "-X main.buildVersion=…".
var buildVersion = "1.0.0"

const providerID = "exemple"

func handle(r protocol.Request) (any, *protocol.Failure) {
	if r.Capability == "system.health.v1" && r.Operation == "check" {
		return map[string]string{"version": buildVersion, "provider": providerID}, nil
	}
	return nil, &protocol.Failure{Code: "unsupported_operation", Message: "Opération non prise en charge par la source d’exemple."}
}

func main() { _ = sdk.Serve(os.Stdin, os.Stdout, handle) }
