package limits

import (
	"fmt"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestReaders checks that every package a Set field names as its reader runs limitstest for it.
func TestReaders(t *testing.T) {
	var readers []string
	for _, f := range Fields() {
		if !reflect.ValueOf(Set{}).FieldByName(f.Name).CanInt() {
			t.Errorf("Set.%s is not an int", f.Name)
		}
		for _, r := range f.Readers {
			if r == "" {
				t.Errorf("Set.%s has no reader", f.Name)
			} else if !slices.Contains(readers, r) {
				readers = append(readers, r)
			}
		}
	}
	for _, r := range readers {
		file := path.Join("..", r, "versionlimits_test.go")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("package %s reads limits but has no limit test: %v", r, err)
			continue
		}
		if !strings.Contains(string(b), fmt.Sprintf("limitstest.Run(t, %q,", r)) {
			t.Errorf("%s does not run limitstest.Run(t, %q, ...)", file, r)
		}
	}
}
