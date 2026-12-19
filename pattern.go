// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// pattern.go - style presets and the seeded pattern generator.
// Same style + same seed always gives the same pattern, so a track
// you liked can be recreated by typing its seed again.

import "math/rand"

type Style int

const (
	StyleMinimal Style = iota
	StyleAcid
	StyleDark
	StyleHard
	NumStyles
)

// StyleLearned is not one of the NumStyles presets: it only works once songs
// have been learned (see learn.go / learnui.go).
const StyleLearned = NumStyles

var styleNames = [...]string{"MINIMAL", "ACID", "DARK", "HARD", "LEARNED"}

func DefaultParams() Params {
	p := Params{
		BassVol:   0.75,
		HatVol:    0.6,
		Master:    0.8,
		Root:      0,
		Mode:      0,
		BuildBars: 8,
		DropBars:  8,
		Fills:     true,
		Phrase:    8,
	}
	ApplyStyle(&p, StyleMinimal)
	return p
}

// ApplyStyle sets the sound-shaping knobs for a style. It leaves root,
// master, mode and arrangement settings alone.
func ApplyStyle(p *Params, s Style) {
	switch s {
	case StyleMinimal:
		p.BPM, p.Swing = 126, 0.10
		p.Cutoff, p.Reso, p.EnvMod = 0.40, 0.35, 0.35
		p.KickDecay, p.KickPunch, p.Drive = 0.30, 0.40, 0.15
		p.Duck, p.Reverb, p.Delay = 0.55, 0.18, 0.12
	case StyleAcid:
		p.BPM, p.Swing = 132, 0.05
		p.Cutoff, p.Reso, p.EnvMod = 0.35, 0.72, 0.75
		p.KickDecay, p.KickPunch, p.Drive = 0.28, 0.50, 0.25
		p.Duck, p.Reverb, p.Delay = 0.45, 0.12, 0.28
	case StyleDark:
		p.BPM, p.Swing = 138, 0.0
		p.Cutoff, p.Reso, p.EnvMod = 0.28, 0.45, 0.40
		p.KickDecay, p.KickPunch, p.Drive = 0.40, 0.50, 0.35
		p.Duck, p.Reverb, p.Delay = 0.65, 0.40, 0.22
	case StyleLearned:
		// neutral sound; the tempo comes from the learned song (Game.tuneTo)
		p.BPM, p.Swing = 130, 0.05
		p.Cutoff, p.Reso, p.EnvMod = 0.40, 0.50, 0.50
		p.KickDecay, p.KickPunch, p.Drive = 0.32, 0.50, 0.30
		p.Duck, p.Reverb, p.Delay = 0.55, 0.20, 0.20
	case StyleHard:
		p.BPM, p.Swing = 150, 0.0
		p.Cutoff, p.Reso, p.EnvMod = 0.45, 0.35, 0.50
		p.KickDecay, p.KickPunch, p.Drive = 0.42, 0.70, 0.65
		p.Duck, p.Reverb, p.Delay = 0.60, 0.12, 0.10
	}
}

var (
	minorPick  = []int{0, 0, 0, 3, 5, 7, 10, 12}
	acidPick   = []int{0, 0, 0, 0, 3, 5, 7, 10, 12, 12, 15, 17}
	phrygPick  = []int{0, 0, 1, 0, 3, 5, 7, 8, 12}
	offbeats   = []int{2, 6, 10, 14}
	percSlots  = []int{3, 5, 7, 9, 11, 13, 15}
	kickSteps  = []int{0, 4, 8, 12}
	isKickStep = map[int]bool{0: true, 4: true, 8: true, 12: true}
)

// Generate builds one bar for the given style.
func Generate(style Style, seed int64) Pattern {
	r := rand.New(rand.NewSource(seed*7919 + int64(style)*104729))
	chance := func(p float64) bool { return r.Float64() < p }
	pick := func(a []int) int { return a[r.Intn(len(a))] }

	var p Pattern
	for _, s := range kickSteps {
		p.Kick[s] = true
	}
	p.Clap[4], p.Clap[12] = true, true
	for _, s := range offbeats {
		p.OHat[s] = true
	}

	addPerc := func(n int) {
		perm := r.Perm(len(percSlots))
		for i := 0; i < n && i < len(perm); i++ {
			p.Perc[percSlots[perm[i]]] = true
		}
	}

	switch style {
	case StyleMinimal:
		if chance(0.3) {
			p.Clap[4] = false
		}
		for s := 1; s < 16; s += 2 {
			p.Hat[s] = chance(0.35)
		}
		addPerc(2)
		for _, s := range offbeats {
			if chance(0.85) {
				p.Bass[s] = Note{On: true, Semi: pick(minorPick), Accent: chance(0.1)}
			}
		}

	case StyleAcid:
		for s := 1; s < 16; s += 2 {
			p.Hat[s] = chance(0.6)
		}
		addPerc(2)
		for s := 0; s < 16; s++ {
			if chance(0.78) {
				p.Bass[s] = Note{On: true, Semi: pick(acidPick), Accent: chance(0.25), Slide: chance(0.22)}
			}
		}

	case StyleDark:
		any := false
		for _, s := range offbeats {
			if chance(0.6) {
				any = true
			} else {
				p.OHat[s] = false
			}
		}
		if !any {
			p.OHat[6] = true
		}
		for s := 1; s < 16; s += 2 {
			p.Hat[s] = chance(0.5)
		}
		if chance(0.25) {
			p.Clap[15] = true
		}
		addPerc(4)
		for _, s := range offbeats {
			p.Bass[s] = Note{On: true, Semi: pick(phrygPick), Accent: chance(0.15)}
		}
		for _, s := range []int{7, 15} {
			if chance(0.3) {
				p.Bass[s] = Note{On: true, Semi: pick(phrygPick)}
			}
		}

	case StyleHard:
		for s := 1; s < 16; s += 2 {
			p.Hat[s] = chance(0.9)
		}
		for s := 0; s < 16; s += 2 {
			if !isKickStep[s] {
				p.Hat[s] = chance(0.2)
			}
		}
		addPerc(3)
		for s := 0; s < 16; s++ {
			if isKickStep[s] || !chance(0.92) {
				continue
			}
			semi := 0
			switch {
			case chance(0.12):
				semi = 12
			case chance(0.08):
				semi = 1
			}
			p.Bass[s] = Note{On: true, Semi: semi, Accent: chance(0.08)}
		}
	}

	// slides only make sense when the next step has a note
	for s := 0; s < 16; s++ {
		if p.Bass[s].Slide && !p.Bass[(s+1)%16].On {
			p.Bass[s].Slide = false
		}
	}
	// never leave the bass line empty
	count := 0
	for s := 0; s < 16; s++ {
		if p.Bass[s].On {
			count++
		}
	}
	if count < 3 {
		for _, s := range []int{2, 6, 10, 14} {
			p.Bass[s] = Note{On: true, Semi: 0}
		}
	}
	return p
}
