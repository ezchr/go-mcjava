package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// overrides is version/fallback_overrides.json: the hand-made decisions.
type overrides struct {
	Comment []string `json:"_comment,omitempty"`
	// Materials maps a material word of new content to stand-in materials, best first
	// ("poplar" -> ["birch"]: poplar_planks becomes birch_planks, poplar_boat birch_boat).
	Materials map[string][]string `json:"materials,omitempty"`
	// Registries holds a policy for every entry of a registry that no entry override covers:
	// a registry that is never sent to clients.
	Registries map[string]registryPolicy `json:"registries,omitempty"`
	// Entries holds the decision for one newest-version entry, per registry.
	Entries map[string]map[string]entryOverride `json:"entries,omitempty"`
	// Packets says how each packet an older version lacks is handled, by
	// "phase/direction/minecraft:name".
	Packets map[string]string `json:"packets,omitempty"`
}

type registryPolicy struct {
	// Drop is why the registry's entries are not sent to older clients (they get -1).
	Drop string `json:"drop"`
}

type entryOverride struct {
	// Use lists stand-ins, best first: the first one the older version has (or has a stand-in
	// for) is sent.
	Use []string `json:"use,omitempty"`
	// Drop is why the entry is not sent to older versions at all (-1).
	Drop string `json:"drop,omitempty"`
	// Why says why Use was chosen.
	Why string `json:"why,omitempty"`
	// Open marks a proposal the owner has not confirmed: the question to ask.
	Open string `json:"open,omitempty"`
	// Decided says who confirmed a proposal, and when ("owner 2026-12-13").
	Decided string `json:"decided,omitempty"`
}

func loadOverrides(path string) (*overrides, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var o overrides
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&o); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	var bad []string
	for reg, m := range o.Entries {
		for e, ov := range m {
			if (len(ov.Use) == 0) == (ov.Drop == "") {
				bad = append(bad, reg+" "+e+": give exactly one of use and drop")
			}
			if ov.Open != "" && ov.Decided != "" {
				bad = append(bad, reg+" "+e+": open and decided at once")
			}
		}
	}
	for reg, p := range o.Registries {
		if p.Drop == "" {
			bad = append(bad, reg+": a registry policy needs drop")
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return nil, fmt.Errorf("%s:\n  %s", path, strings.Join(bad, "\n  "))
	}
	return &o, nil
}
