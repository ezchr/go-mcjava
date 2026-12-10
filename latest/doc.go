// Package latest is the newest protocol go-mcjava supports, under names that do not change
// when a newer one is added: latest.ClientboundPlaySound, latest.BuiltinID("minecraft:item",
// ...), and so on.
//
// Code that writes Java packets should use this package rather than a version package (v778,
// ...): go-mcjava expects ids and packet numbers of the newest protocol everywhere and the
// version layer (package version) translates them for older clients. Naming a version package
// instead keeps that version's numbers while go-mcjava treats them as the newest one's once a
// newer version is added. Name a version package only where an older version is meant on
// purpose, such as a check for one client version.
package latest

//go:generate go run ../cmd/latestgen -root .. -pkg v778 -o latest_gen.go
