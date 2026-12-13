package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/limits"
)

// TestRenderLoad checks that a table written as Go source reads back the same.
func TestRenderLoad(t *testing.T) {
	want := &limits.Table{Version: "26.4", Protocol: 778,
		Sigs: map[string]string{
			"network.protocol.handshake.ClientIntentionPacket.STREAM_CODEC": "w:Utf(1024)@hostName r:Utf(1024)",
			"core.component.DataComponents.LORE":                            "Nbt(2097152,512)@lines list(256)@lines",
		},
		Consts: map[string]int64{"network.protocol.handshake.ClientIntentionPacket.MAX_HOST_LENGTH": 1024},
	}
	path := filepath.Join(t.TempDir(), "limits_gen.go")
	src := render(want, "v778")
	if !strings.Contains(string(src), "DO NOT EDIT") {
		t.Error("no generated-code header")
	}
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("load(render(t)) = %+v, want %+v", got, want)
	}
}
