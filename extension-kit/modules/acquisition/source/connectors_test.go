package main

import (
	"reflect"
	"testing"

	a "mosaune/extensionkit/capabilities/acquisition/v1"
)

// The provided component declares exactly the historical connectors.
func TestProvidedComponentDeclaresHistoricalConnectors(t *testing.T) {
	list, err := connectors()
	if err != nil || list.Validate() != nil || !reflect.DeepEqual(list.Connectors, a.Historical()) {
		t.Fatal(list, err)
	}
}
