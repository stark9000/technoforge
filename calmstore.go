// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// calmstore.go - remembers the NEW SONG screen between runs (settings, volume
// and the last songs) in a small file next to the program, and names songs.
// Only the settings and seeds are kept: a song is written again from those.

import (
	"encoding/json"
	"math"
	"os"
)

const (
	calmFile    = "calm_songs.json"
	calmHistory = 50
)

type calmSaved struct {
	Settings CalmSpec
	Volume   float64
	Songs    []CalmSpec
}

func (sp *CalmSpec) fix() {
	sp.Mode = CalmMode(clampInt(int(sp.Mode), 0, int(numCalmModes)-1))
	if !(sp.BPM >= 60 && sp.BPM <= 150) {
		sp.BPM = calmModes[sp.Mode].BPM
	}
	sp.Seconds = clampInt(sp.Seconds, calmLengths[0], calmLengths[len(calmLengths)-1])
}

func (c *calmState) load() {
	b, err := os.ReadFile(calmFile)
	if err != nil {
		return
	}
	var s calmSaved
	if json.Unmarshal(b, &s) != nil {
		return
	}
	s.Settings.fix()
	s.Settings.Seed = 0
	c.set, c.volume = s.Settings, math.Max(0, math.Min(1, s.Volume))
	for _, sp := range s.Songs {
		sp.fix()
		c.songs = append(c.songs, sp)
	}
	c.cur = len(c.songs) - 1
}

func (c *calmState) save() error {
	s := calmSaved{Settings: c.set, Volume: c.volume, Songs: c.songs}
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(calmFile, b, 0o644)
}

var (
	calmNameA = [...]string{"Silver", "Quiet", "Golden", "Paper", "Velvet", "Morning", "Distant", "Little", "Crystal", "Hidden",
		"Lazy", "Winter", "Summer", "Floating", "Gentle", "Sleepy", "Violet", "Amber", "Misty", "Open", "Electric", "Warm", "Blue", "Secret"}
	calmNameB = [...]string{"Harbor", "Lanterns", "River", "Satellite", "Garden", "Window", "Islands", "Train", "Meadow", "Signals",
		"Rooftops", "Rain", "Lighthouse", "Circuit", "Horizon", "Balcony", "Comet", "Village", "Postcard", "Tides", "Stairway", "Arcade", "Orchard"}
)

// Title gives every tune a name that is easy to remember (same seed = same name).
func (sp CalmSpec) Title() string {
	n := int(uint64(sp.Seed*2654435761) >> 7 % uint64(len(calmNameA)*len(calmNameB)))
	return calmNameA[n%len(calmNameA)] + " " + calmNameB[n/len(calmNameA)]
}
