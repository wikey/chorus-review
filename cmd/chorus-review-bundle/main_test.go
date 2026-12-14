package main

import (
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
)

func TestBundleCommandActiveInventoryIsReady(t *testing.T) {
	if _, err := catalog.ActiveResponseSchemaInventory(); err != nil {
		t.Fatal(err)
	}
}
