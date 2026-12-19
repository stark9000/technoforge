// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// arrange.go - turns one groove into a long track that develops.
//
// A SONG is a list of bars. Every bar carries its own pattern, so sections
// can bring drums and bass in and out, drop everything for a breakdown, and
// get a fresh pattern every 8 or 16 bars - all rolled from the same
// generator (built-in style or learned song) so the track stays coherent.
//
//   INTRO -> BUILD -> GROOVE -> BREAKDOWN -> BUILD -> DROP -> ... -> OUTRO
//
// How many of these sections are used depends on the length: a 15 s clip
// gets a short groove / breakdown / build / drop, a 5 min track gets the
// whole story with a second breakdown and a second drop.

import (
	"math"
	"math/rand"
	"sort"
)

type SecKind int

const (
	SecIntro SecKind = iota
	SecBuild
	SecGroove
	SecBreak
	SecDrop
	SecOutro
)

var secNames = [...]string{"INTRO", "BUILD", "GROOVE", "BREAKDOWN", "DROP", "OUTRO"}

func (k SecKind) String() string {
	if k < 0 || int(k) >= len(secNames) {
		return "-"
	}
	return secNames[k]
}

// BarSpec is everything the engine needs to play one bar.
type BarSpec struct {
	Pat      Pattern // already masked (e.g. no kick in a breakdown)
	Kind     SecKind
	Sec      int // index of the section
	BarInSec int
	SecLen   int
	Crash    bool    // cymbal crash on the first step
	Fill     bool    // allow the hat/clap fill on the last quarter
	Wet      float64 // 0..1 extra reverb/delay (breakdowns wash out)
	Cut      float64 // bass filter offset, -0.3 (dark) .. +0.2 (open)
}

type SecInfo struct {
	Kind  SecKind
	Start int
	Bars  int
}

type Song struct {
	Bars []BarSpec
	Secs []SecInfo
}

type SongOpts struct {
	Bars   int                      // total length in bars
	Phrase int                      // bars per pattern change: 8 or 16
	Seed   int64                    // different seeds give different arrangements
	Base   Pattern                  // the pattern on screen = the main groove
	Gen    func(seed int64) Pattern // rolls a new pattern in the same style
}

type secPlan struct {
	kind SecKind
	bars int
}

// planSections chooses which sections fit in `total` bars and how long each is.
func planSections(total int) []secPlan {
	if total < 12 {
		return []secPlan{{SecGroove, total}}
	}
	type cand struct {
		kind SecKind
		w    float64
		prio int // lower = more essential
	}
	full := []cand{
		{SecIntro, 2, 5}, {SecBuild, 1, 7}, {SecGroove, 4, 1}, {SecBreak, 2, 3},
		{SecBuild, 1, 4}, {SecDrop, 5, 2},
		// second breakdown -> build -> drop: only ever used as a complete trio
		{SecBreak, 1.5, 12}, {SecBuild, 1, 12}, {SecDrop, 4, 12},
		{SecOutro, 2, 6},
	}
	slots := total / 4 // sections are made of 4-bar slots
	var use []cand
	for _, c := range full {
		if c.prio <= slots {
			use = append(use, c)
		}
	}
	alloc := make([]int, len(use))
	var wsum float64
	for i := range alloc {
		alloc[i] = 1
		wsum += use[i].w
	}
	extra := slots - len(use)
	if extra > 0 {
		type frac struct {
			i int
			f float64
		}
		var fr []frac
		given := 0
		for i, c := range use {
			share := float64(extra) * c.w / wsum
			n := int(math.Floor(share))
			alloc[i] += n
			given += n
			fr = append(fr, frac{i, share - float64(n)})
		}
		sort.Slice(fr, func(a, b int) bool { return fr[a].f > fr[b].f })
		for k := 0; given < extra; k, given = k+1, given+1 {
			alloc[fr[k%len(fr)].i]++
		}
	}
	// builds longer than 8 bars drag: give the extra to the biggest section
	for i, c := range use {
		if c.kind == SecBuild && alloc[i] > 2 {
			ex := alloc[i] - 2
			alloc[i] = 2
			best := -1
			for j, d := range use {
				if d.kind != SecBuild && (best < 0 || d.w > use[best].w) {
					best = j
				}
			}
			alloc[best] += ex
		}
	}
	plan := make([]secPlan, len(use))
	for i, c := range use {
		plan[i] = secPlan{c.kind, alloc[i] * 4}
	}
	// leftover bars (total not a multiple of 4) go to the first groove
	left := total - slots*4
	for i := range plan {
		if plan[i].kind == SecGroove {
			plan[i].bars += left
			break
		}
	}
	return plan
}

// evolve makes a related-but-new pattern: k selects what changes, so the
// kick and clap stay (the track keeps its identity) while hats, perc and
// bass are renewed step by step.
func evolve(base, fresh Pattern, k int) Pattern {
	p := base
	switch k % 4 {
	case 1:
		p.Hat, p.OHat, p.Perc = fresh.Hat, fresh.OHat, fresh.Perc
	case 2:
		p.Bass = fresh.Bass
	case 3:
		p.Hat, p.OHat, p.Perc, p.Bass = fresh.Hat, fresh.OHat, fresh.Perc, fresh.Bass
	}
	return p
}

func masked(p Pattern, kick, clap, hat, ohat, perc, bass bool) Pattern {
	if !kick {
		p.Kick = [16]bool{}
	}
	if !clap {
		p.Clap = [16]bool{}
	}
	if !hat {
		p.Hat = [16]bool{}
	}
	if !ohat {
		p.OHat = [16]bool{}
	}
	if !perc {
		p.Perc = [16]bool{}
	}
	if !bass {
		p.Bass = [16]Note{}
	}
	return p
}

// BuildSong lays out the whole track.
func BuildSong(o SongOpts) *Song {
	total := o.Bars
	if total < 1 {
		total = 1
	}
	phrase := 8
	if o.Phrase >= 16 {
		phrase = 16
	}
	gen := o.Gen
	if gen == nil {
		gen = func(int64) Pattern { return o.Base }
	}
	fresh := func(k int) Pattern { return gen(o.Seed*1009 + int64(k)*7 + 3) }
	r := rand.New(rand.NewSource(o.Seed*131 + 11))

	baseA := o.Base
	dropBase := []Pattern{
		evolve(baseA, fresh(900), 3),
		evolve(baseA, fresh(901), 3),
	}
	breakBase := evolve(baseA, fresh(902), 2)

	plan := planSections(total)
	song := &Song{}
	gk, drops := 0, 0
	prev := SecKind(-1)

	for si, sc := range plan {
		start := len(song.Bars)
		song.Secs = append(song.Secs, SecInfo{sc.kind, start, sc.bars})

		// one pattern per phrase (groove / drop evolve, the rest stay put)
		base := baseA
		evolving := sc.kind == SecGroove || sc.kind == SecDrop
		switch sc.kind {
		case SecDrop:
			base = dropBase[drops%2]
			drops++
		case SecBreak:
			base = breakBase
			if r.Intn(2) == 0 {
				base = evolve(baseA, fresh(910+si), 2)
			}
		}
		nPhr := (sc.bars + phrase - 1) / phrase
		pats := make([]Pattern, nPhr)
		for i := range pats {
			pats[i] = base
			if evolving && i > 0 {
				pats[i] = evolve(base, fresh(gk+i), i%4)
			}
		}
		gk += nPhr + 1

		half := sc.bars / 2
		for b := 0; b < sc.bars; b++ {
			pat := pats[b/phrase]
			f := float64(b) / float64(max(sc.bars-1, 1)) // 0..1 through the section
			bs := BarSpec{Kind: sc.kind, Sec: si, BarInSec: b, SecLen: sc.bars}
			switch sc.kind {
			case SecIntro:
				second := b >= half && sc.bars >= 8
				bs.Pat = masked(pat, true, false, true, second, second, false)
				bs.Cut = -0.18 * (1 - f)
				bs.Wet = 0.3
			case SecBuild:
				bs.Pat = pat
				bs.Wet = 0.4 + 0.6*f
			case SecGroove:
				bs.Pat = pat
				bs.Fill = b%4 == 3 || b == sc.bars-1
			case SecBreak:
				second := b >= half && sc.bars >= 8
				bs.Pat = masked(pat, false, false, false, second, second || sc.bars < 8, true)
				bs.Cut = -0.25
				bs.Wet = 1
			case SecDrop:
				bs.Pat = pat
				bs.Cut = 0.08
				bs.Wet = 0.1
				bs.Fill = b%4 == 3 || b == sc.bars-1
			case SecOutro:
				second := b >= half && sc.bars >= 8
				bs.Pat = masked(pat, true, false, true, !second, !second, false)
				bs.Cut = -0.2 * f
				bs.Wet = 0.3 + 0.4*f
			}
			bs.Crash = b == 0 && (sc.kind == SecDrop || (sc.kind == SecGroove && prev == SecBuild))
			song.Bars = append(song.Bars, bs)
		}
		prev = sc.kind
	}
	return song
}
