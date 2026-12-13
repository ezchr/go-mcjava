// Package limitstest checks that a package's readers take each supported version's limits
// (limits.For). Each package a limits.Set field names as its reader calls Run from a test.
package limitstest

import (
	"fmt"
	"slices"
	"sort"
	"testing"

	"github.com/ezchr/go-mcjava/limits"
)

// Probe runs the reader under test for protocol on input holding a value of size n (a string of
// n UTF-16 units, a list of n entries, n bytes) and returns the error it reads it with (nil: it
// accepted it).
type Probe func(protocol int32, n int) error

// Fixed is a limit a package reads every version with (the frame and NBT bounds): every
// supported version's limit has to be it.
type Fixed int

// Run checks every Set field read by package reader. A Probe has to accept the limit of each
// supported version and refuse one more; a Fixed value has to be every version's limit. A field
// of the reader's without a check fails, and so does a check for no such field.
func Run(t *testing.T, reader string, checks map[string]any) {
	t.Helper()
	for _, err := range limits.Errors() {
		t.Error(err)
	}
	mine := map[string]bool{}
	for _, f := range limits.Fields() {
		if !slices.Contains(f.Readers, reader) {
			continue
		}
		mine[f.Name] = true
		c, ok := checks[f.Name]
		if !ok {
			t.Errorf("limits.Set.%s (%s) is read by package %s, which has no check of it", f.Name, f.Selector, reader)
			continue
		}
		for _, tab := range limits.Tables {
			p := int32(tab.Protocol)
			lim, _ := limits.For(p).Get(f.Name)
			switch c := c.(type) {
			case Fixed:
				if lim != int(c) {
					t.Errorf("%s: limits.Set.%s is %d, but package %s reads every version with %d: make it take limits.For(protocol).%s",
						tab.Version, f.Name, lim, reader, int(c), f.Name)
				}
			case Probe:
				if lim == 0 && f.Optional {
					continue
				}
				if err := c(p, lim); err != nil {
					t.Errorf("%s: %s refuses %d, the limit (limits.Set.%s): %v", tab.Version, reader, lim, f.Name, err)
				}
				if err := c(p, lim+1); err == nil {
					t.Errorf("%s: %s accepts %d, one more than the limit (limits.Set.%s)", tab.Version, reader, lim+1, f.Name)
				}
			default:
				panic(fmt.Sprintf("limitstest: check of %s is a %T", f.Name, c))
			}
		}
	}
	var stale []string
	for name := range checks {
		if !mine[name] {
			stale = append(stale, name)
		}
	}
	sort.Strings(stale)
	for _, name := range stale {
		t.Errorf("a check of %s, which is not a limits.Set field read by package %s", name, reader)
	}
}
