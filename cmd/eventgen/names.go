package main

import (
	"fmt"
	"strings"

	"github.com/ezchr/go-mcjava/events"
)

// goPrefix names a class's Go constants: the simple name, nested names joined, without
// Clientbound/Serverbound and Packet (ClientboundAnimatePacket -> Animate,
// ClientboundRecipeBookAddPacket$Entry -> RecipeBookAddEntry, Display$TextDisplay -> TextDisplay).
func goPrefix(name string) string {
	s := name[strings.LastIndexByte(name, '/')+1:]
	parts := strings.Split(s, "$")
	for i, p := range parts {
		p = strings.TrimPrefix(p, "Clientbound")
		p = strings.TrimPrefix(p, "Serverbound")
		p = strings.TrimSuffix(p, "Packet")
		parts[i] = p
	}
	out := parts[0]
	for _, p := range parts[1:] {
		if strings.HasSuffix(p, out) { // Display$TextDisplay
			out = p
		} else {
			out += p
		}
	}
	return out
}

// fullPrefix is goPrefix keeping the direction, for names two sets would share.
func fullPrefix(name string) string {
	s := name[strings.LastIndexByte(name, '/')+1:]
	p := goPrefix(name)
	for _, d := range []string{"Clientbound", "Serverbound"} {
		if strings.HasPrefix(s, d) {
			return d + p
		}
	}
	return p
}

// set's class (goPrefix); sets that would share a name keep their direction
// (ServerboundPlayerAbilities...), then their whole key. An enum's other numberings than its id
// end their prefix with the field (Relative#bit: RelativeBitX, Direction#data2d:
// DirectionData2dNorth).
func prefixes(versions [][]*set) (map[string]string, error) {
	suffix := func(k string) string {
		i := strings.IndexByte(k, '#')
		if i < 0 || k[i+1:] == "id" {
			return ""
		}
		return strings.ToUpper(k[i+1:i+2]) + k[i+2:]
	}
	names := map[string]map[string]bool{}
	class := map[string]string{}
	for _, sets := range versions {
		for _, s := range sets {
			if names[s.Key] == nil {
				names[s.Key] = map[string]bool{}
			}
			for _, n := range s.Order {
				names[s.Key][n] = true
			}
			class[s.Key] = s.class
		}
	}
	out := map[string]string{}
	for k := range names {
		out[k] = goPrefix(class[k]) + suffix(k)
	}
	for round := 0; round < 3; round++ {
		owners := map[string][]string{}
		for k, ns := range names {
			for n := range ns {
				g := events.GoName(out[k], n)
				owners[g] = append(owners[g], k)
			}
		}
		clash := map[string]bool{}
		for _, l := range owners {
			if len(l) > 1 {
				for _, k := range l {
					clash[k] = true
				}
			}
		}
		if len(clash) == 0 {
			return out, nil
		}
		for k := range clash {
			switch round {
			case 0:
				out[k] = fullPrefix(class[k]) + suffix(k)
			default:
				out[k] = camelPath(k)
			}
		}
	}
	return nil, fmt.Errorf("Go names still clash after renaming")
}

func camelPath(key string) string {
	var b strings.Builder
	for _, p := range strings.FieldsFunc(key, func(r rune) bool { return r == '.' || r == '$' || r == '#' }) {
		b.WriteString(strings.ToUpper(p[:1]) + p[1:])
	}
	return b.String()
}
