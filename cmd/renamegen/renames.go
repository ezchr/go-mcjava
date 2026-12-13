package main

import (
	"fmt"
	"sort"
	"strings"
)

// renameGuess is an entry of an older version that is likely the same thing as a newer entry
// under another name.
type renameGuess struct {
	From, To string
	Score    float64
	Likely   bool // strong enough to be a stand-in; else only reported
	Evidence string
}

const (
	possibleScore = 0.45
	likelyScore   = 0.65
)

// similarity is the Dice coefficient of the two names' letter pairs, or how much of the longer
// name the shorter one is when one contains the other.
func similarity(a, b string) float64 {
	_, a = splitNS(a)
	_, b = splitNS(b)
	if a == b {
		return 1
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	contain := 0.0
	if a != "" && strings.Contains(b, a) {
		contain = float64(len(a)) / float64(len(b))
	}
	pairs := func(s string) map[string]int {
		m := map[string]int{}
		for i := 0; i+1 < len(s); i++ {
			m[s[i:i+2]]++
		}
		return m
	}
	pa, pb := pairs(a), pairs(b)
	inter, total := 0, 0
	for k, n := range pa {
		inter += min(n, pb[k])
		total += n
	}
	for _, n := range pb {
		total += n
	}
	dice := 0.0
	if total > 0 {
		dice = 2 * float64(inter) / float64(total)
	}
	return max(dice, contain)
}

// neighbours is the nearest entry before and after index i that the other version has too.
func neighbours(list []string, i int, other map[string]bool) (prev, next string) {
	prev, next = "^", "$"
	for j := i - 1; j >= 0; j-- {
		if other[list[j]] {
			prev = list[j]
			break
		}
	}
	for j := i + 1; j < len(list); j++ {
		if other[list[j]] {
			next = list[j]
			break
		}
	}
	return
}

// detectRenames pairs the entries of a list that the newer version dropped with the ones it
// added: Mojang's DataFixer renames first, then by score: the same name in another namespace, a
// similar name, the same place in the list (between the same neighbours) and, for blocks, the
// same properties.
func (g *gen) detectRenames(a, b *version, reg string, oldList, newList []string, hasA, hasB map[string]bool) []*renameGuess {
	var removed, added []int
	for i, e := range oldList {
		if !hasB[e] {
			removed = append(removed, i)
		}
	}
	for i, e := range newList {
		if !hasA[e] {
			added = append(added, i)
		}
	}
	if len(removed) == 0 || len(added) == 0 {
		return nil
	}
	var all []*renameGuess
	for _, i := range removed {
		x := oldList[i]
		px, nx := neighbours(oldList, i, hasB)
		for _, k := range added {
			n := newList[k]
			pn, nn := neighbours(newList, k, hasA)
			var ev []string
			s := 0.0
			if g.dfFinal[reg][x] == n {
				s = 2
				ev = append(ev, "DataFixer")
			}
			_, xp := splitNS(x)
			_, np := splitNS(n)
			if xp == np {
				s += 0.7
				ev = append(ev, "same name in another namespace")
			}
			sim := similarity(x, n)
			s += 0.5 * sim
			if sim >= 0.5 && xp != np {
				ev = append(ev, fmt.Sprintf("similar name (%.2f)", sim))
			}
			if px == pn && px != "^" {
				s += 0.2
				ev = append(ev, "same place (after "+px+")")
				if nx == nn {
					s += 0.1
				}
			}
			if reg == "minecraft:block" {
				if ob, ok := a.blocks[x]; ok {
					if nb, ok := b.blocks[n]; ok && ob.propSig() == nb.propSig() {
						s += 0.15
						ev = append(ev, "same properties")
					}
				}
			}
			if s >= possibleScore {
				all = append(all, &renameGuess{From: x, To: n, Score: s, Likely: s >= likelyScore, Evidence: strings.Join(ev, ", ")})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Score != all[j].Score {
			return all[i].Score > all[j].Score
		}
		return all[i].To < all[j].To
	})
	usedFrom, usedTo := map[string]bool{}, map[string]bool{}
	var out []*renameGuess
	for _, r := range all {
		if usedFrom[r.From] || usedTo[r.To] {
			continue
		}
		usedFrom[r.From], usedTo[r.To] = true, true
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].To < out[j].To })
	return out
}

// renamesOf is detectRenames for a registry between two versions (cached).
func (g *gen) renamesOf(a, b *version, reg string) []*renameGuess {
	if !a.hasReg(reg) || !b.hasReg(reg) {
		return nil
	}
	return g.detectRenames(a, b, reg, a.regs[reg], b.regs[reg], a.has[reg], b.has[reg])
}

// guess is the rename guess that maps the newest version's entry to old's, if any.
func (g *gen) guess(old *version, reg, entry string) *renameGuess {
	k := old.Pkg
	if g.guesses[k] == nil {
		g.guesses[k] = map[string]map[string]*renameGuess{}
	}
	m, ok := g.guesses[k][reg]
	if !ok {
		m = map[string]*renameGuess{}
		for _, r := range g.renamesOf(old, g.newest, reg) {
			m[r.To] = r
		}
		g.guesses[k][reg] = m
	}
	return m[entry]
}
