package latest_test

import (
	"fmt"
	"testing"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/version"
)

// TestLatestIsNewest fails when a newer version package becomes version.Newest and package
// latest was not regenerated for it (change -pkg in doc.go and run go generate ./latest).
func TestLatestIsNewest(t *testing.T) {
	if want := fmt.Sprintf("v%d", version.Newest.Protocol); latest.Package != want {
		t.Fatalf("package latest is %s but version.Newest is %s: regenerate it", latest.Package, want)
	}
}
