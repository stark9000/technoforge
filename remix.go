// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// remix.go - change a loaded tracker module into a different piece of music.
//
// The module is analysed first: every instrument gets a role (kick, snare,
// hat, open hat, perc, bass, lead) from its name, how it is used and how its
// sample sounds. The remix then works on those roles: mute drums or bass,
// replace the drums with TechnoForge's own, transpose, snap the notes to a
// scale, randomise melodies inside the key, change the tempo, shuffle the
// order of the patterns.

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
)

type RemixRole int

const (
	RmNone RemixRole = iota
	RmKick
	RmSnare
	RmHat
	RmOHat
	RmPerc
	RmBass
	RmLead
	rmRoleCount
)

var rmRoleNames = [...]string{"-", "KICK", "SNARE", "HAT", "OPEN HAT", "PERC", "BASS", "LEAD"}

func (r RemixRole) String() string { return rmRoleNames[r] }
func (r RemixRole) IsDrum() bool   { return r >= RmKick && r <= RmPerc }

type RoleInfo struct {
	Inst  int // instrument number (1-based)
	Name  string
	Role  RemixRole // in use (after overrides)
	Auto  RemixRole // what the analysis found
	Notes int       // how often it is played
	Modal int       // most used note as written in the pattern (0-based)
}

// ---------------------------------------------------------------- analysis

func rmNameRole(name string) RemixRole {
	l := strings.ToLower(name)
	toks := strings.FieldsFunc(l, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
	has := func(ss ...string) bool {
		for _, s := range ss {
			if strings.Contains(l, s) {
				return true
			}
		}
		return false
	}
	digits := func(s string) bool {
		for _, c := range s {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	tok := func(ss ...string) bool {
		for _, t := range toks {
			for _, s := range ss {
				if t == s || (strings.HasPrefix(t, s) && digits(t[len(s):])) {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("open hat", "openhat", "ohat", "o-hat", "cymbal", "crash", "ride", "splash") || tok("oh", "ohh", "ohat"):
		return RmOHat
	case has("hihat", "hi-hat", "hi hat", "hat") || tok("hh", "hats", "chh"):
		return RmHat
	case has("kick", "bassdrum", "bass drum", "kik", "bdrum") || tok("bd", "kd", "kck"):
		return RmKick
	case has("snare", "clap", "rimshot") || tok("sd", "sn", "snr", "cp", "clp", "rim"):
		return RmSnare
	case has("conga", "bongo", "perc", "cowbell", "shaker", "tamb", "clave", "cabasa", "timbale", "drum") || tok("tom", "toms"):
		return RmPerc
	case has("bass") || tok("bs", "sub"):
		return RmBass
	case has("lead", "pad", "arp", "string", "piano", "pluck", "organ", "synth", "chord", "stab",
		"bell", "voice", "vox", "flute", "brass", "guitar", "pizz", "choir"):
		return RmLead
	}
	return RmNone
}

// sample brightness (Hz), time to fade to 10 % (ms) and share of low energy.
func rmFeat(data []int16, rate float64) (fc, t10, low float64, ok bool) {
	n0 := min(len(data), 32768)
	if n0 < 96 {
		return
	}
	d := make([]float64, n0)
	for i := range d {
		d[i] = float64(data[i]) / 32768
	}
	rate = math.Max(2000, math.Min(96000, rate))
	start := int(0.001 * rate)
	n := min(n0, int(0.12*rate))
	if n-start < 32 {
		start, n = 0, n0
	}
	var sq, df float64
	for i := start + 1; i < n; i++ {
		y := d[i] - d[i-1]
		sq += d[i] * d[i]
		df += y * y
	}
	if sq < 1e-9 {
		return
	}
	a := 1 - math.Exp(-2*math.Pi*200/rate)
	var lp, le, tot float64
	for i := start; i < n; i++ {
		lp += a * (d[i] - lp)
		le += lp * lp
		tot += d[i] * d[i]
	}
	if tot > 0 {
		low = le / tot
	}
	fc = rate / math.Pi * math.Asin(math.Min(1, math.Sqrt(df/sq)/2))
	win := max(8, int(0.004*rate))
	var env []float64
	peak, pk := 0.0, 0
	for i := 0; i+win <= n0; i += win {
		var e float64
		for _, v := range d[i : i+win] {
			e += v * v
		}
		e = math.Sqrt(e / float64(win))
		env = append(env, e)
		if e > peak {
			peak, pk = e, len(env)-1
		}
	}
	t10 = float64(n0) / rate * 1000
	for k := pk; k < len(env); k++ {
		if env[k] < 0.1*peak {
			t10 = float64(k-pk) * float64(win) / rate * 1000
			break
		}
	}
	return fc, t10, low, true
}

func rmRoleFromFeat(fc, t10, low float64) RemixRole {
	switch {
	case fc < 450 || low > 0.45:
		return RmKick
	case fc >= 5000:
		if t10 < 120 {
			return RmHat
		}
		return RmOHat
	case fc >= 1100:
		if fc > 3500 && t10 > 250 {
			return RmOHat
		}
		return RmSnare
	}
	return RmPerc
}

// sampleRateAt is how fast the sample plays for a note (0-based, relnote included).
func (m *trkModule) sampleRateAt(s *trkSample, note int) float64 {
	if m.Amiga {
		idx := note - (modNoteBase - 1)
		for idx < 0 {
			idx += 12
		}
		for idx > 35 {
			idx -= 12
		}
		return 7093789.2 / (2 * float64(modPeriods[idx]))
	}
	return 8363 * math.Exp2((float64(note-48)+float64(s.Finetune)/128)/12)
}

// walkCells visits the song in order and tells which instrument is active in
// every cell. fn is called once per cell of every pattern visit.
func (m *trkModule) walkCells(fn func(pat, row, ch int, c trkNote, inst int)) {
	last := make([]int, m.Channels)
	for _, pi := range m.Orders {
		if pi < 0 || pi >= len(m.Patterns) {
			continue
		}
		pt := &m.Patterns[pi]
		for r := 0; r < pt.Rows; r++ {
			for c := 0; c < m.Channels; c++ {
				cl := pt.Cells[r][c]
				if cl.Inst != 0 {
					last[c] = int(cl.Inst)
				}
				fn(pi, r, c, cl, last[c])
			}
		}
	}
}

// AnalyseRoles finds a role for every instrument; over holds manual overrides.
func AnalyseRoles(m *trkModule, over map[int]RemixRole) []RoleInfo {
	type st struct {
		n       int
		notes   map[int]int
		pitches []int
	}
	stats := map[int]*st{}
	m.walkCells(func(pat, row, ch int, c trkNote, inst int) {
		if c.Note < 1 || c.Note > 96 || inst < 1 || inst > len(m.Insts) {
			return
		}
		if c.Eff == 3 || c.Eff == 5 || c.Vol >= 0xF0 { // tone porta is not a new hit
			return
		}
		s := stats[inst]
		if s == nil {
			s = &st{notes: map[int]int{}}
			stats[inst] = s
		}
		in := &m.Insts[inst-1]
		smp := in.sampleAt(int(c.Note) - 1)
		rel := 0
		if smp != nil {
			rel = int(smp.RelNote)
		}
		s.n++
		s.notes[int(c.Note)-1]++
		s.pitches = append(s.pitches, int(c.Note)-1+rel)
	})

	var infos []RoleInfo
	var tonal []int
	for inst := 1; inst <= len(m.Insts); inst++ {
		s := stats[inst]
		in := &m.Insts[inst-1]
		ri := RoleInfo{Inst: inst, Name: in.Name}
		if len(in.Samples) > 0 && in.Name == "" {
			ri.Name = in.Samples[0].Name
		}
		if s == nil {
			ri.Role = RmNone
			infos = append(infos, ri)
			continue
		}
		ri.Notes = s.n
		bc := 0
		for n, c := range s.notes {
			if c > bc || (c == bc && n < ri.Modal) {
				ri.Modal, bc = n, c
			}
		}
		role := rmNameRole(in.Name)
		smp := in.sampleAt(ri.Modal)
		relNote := 0
		if smp != nil {
			relNote = int(smp.RelNote)
		}
		if role == RmNone && smp != nil {
			role = rmNameRole(smp.Name)
		}
		if role == RmNone && smp != nil {
			distinct := 0
			for _, c := range s.notes {
				if c*20 >= s.n {
					distinct++
				}
			}
			rate := m.sampleRateAt(smp, ri.Modal+relNote)
			if s.n >= 6 && distinct <= 2 && smp.Loop == 0 && float64(len(smp.Data))/rate < 2.0 {
				if fc, t10, low, ok := rmFeat(smp.Data, rate); ok {
					role = rmRoleFromFeat(fc, t10, low)
				}
			}
		}
		ri.Auto = role
		if role == RmNone || role == RmBass || role == RmLead {
			tonal = append(tonal, s.pitches...)
		}
		infos = append(infos, ri)
	}
	sort.Ints(tonal)
	p25 := 0
	if len(tonal) > 0 {
		p25 = tonal[len(tonal)/4]
	}
	for i := range infos {
		ri := &infos[i]
		if ri.Auto == RmNone && ri.Notes > 0 {
			if ri.Notes*100 < len(tonal) {
				continue
			}
			pitches := stats[ri.Inst].pitches
			sort.Ints(pitches)
			if pitches[len(pitches)/2] <= p25 {
				ri.Auto = RmBass
			} else {
				ri.Auto = RmLead
			}
		}
		ri.Role = ri.Auto
		if o, ok := over[ri.Inst]; ok {
			ri.Role = o
		}
	}
	return infos
}

func (in *trkInst) sampleAt(note int) *trkSample {
	if len(in.Samples) == 0 {
		return nil
	}
	note = max(0, min(95, note))
	i := int(in.Keymap[note])
	if i >= len(in.Samples) {
		i = 0
	}
	return &in.Samples[i]
}

// ---------------------------------------------------------------- scales

var rmScales = []struct {
	Name string
	Set  []int
}{
	{"NONE", nil},
	{"MINOR", []int{0, 2, 3, 5, 7, 8, 10}},
	{"MAJOR", []int{0, 2, 4, 5, 7, 9, 11}},
	{"DORIAN", []int{0, 2, 3, 5, 7, 9, 10}},
	{"PHRYGIAN", []int{0, 1, 3, 5, 7, 8, 10}},
	{"MINOR PENTA", []int{0, 3, 5, 7, 10}},
	{"BLUES", []int{0, 3, 5, 6, 7, 10}},
}

var rmNoteNames = [...]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

// snapToSet moves a note (0-based) to the nearest note whose pitch class is in
// the allowed set (pcs are absolute 0..11). Ties go down.
func snapToSet(note int, allowed [12]bool) int {
	for d := 0; d <= 6; d++ {
		if allowed[((note-d)%12+12)%12] {
			return note - d
		}
		if allowed[((note+d)%12+12)%12] {
			return note + d
		}
	}
	return note
}

// ---------------------------------------------------------------- options

type RemixOpts struct {
	TempoPct   int // 50..200
	Transpose  int // semitones
	Scale      int // index into rmScales (0 = none)
	Root       int // 0..11, C = 0
	NoteChance int // 0..100 percent of melody notes that are varied
	Drums      int // 0 keep, 1 mute, 2 TechnoForge drums
	Bass       int // 0 keep, 1 mute
	Lead       int // 0 keep, 1 mute
	Shuffle    bool
	Seed       int64
	MuteCh     map[int]bool
	RoleOver   map[int]RemixRole
}

func DefaultRemix() RemixOpts {
	return RemixOpts{TempoPct: 100, Seed: 1, MuteCh: map[int]bool{}, RoleOver: map[int]RemixRole{}}
}

func (o RemixOpts) Changed() bool {
	return o.TempoPct != 100 || o.Transpose != 0 || o.Scale != 0 || o.NoteChance != 0 ||
		o.Drums != 0 || o.Bass != 0 || o.Lead != 0 || o.Shuffle || len(o.MuteCh) > 0
}

// ---------------------------------------------------------------- drums from the synth

var (
	techDrumOnce sync.Once
	techDrums    map[RemixRole][]float32
)

// techDrumShots renders one hit of each TechnoForge drum (44.1 kHz mono).
func techDrumShots() map[RemixRole][]float32 {
	techDrumOnce.Do(func() {
		techDrums = map[RemixRole][]float32{}
		type spec struct {
			role RemixRole
			set  func(*Pattern)
			secs float64
			gain float32
		}
		specs := []spec{
			{RmKick, func(p *Pattern) { p.Kick[0] = true }, 0.55, 1.0},
			{RmSnare, func(p *Pattern) { p.Clap[0] = true }, 0.40, 0.9},
			{RmHat, func(p *Pattern) { p.Hat[0] = true }, 0.14, 0.7},
			{RmOHat, func(p *Pattern) { p.OHat[0] = true }, 0.50, 0.7},
			{RmPerc, func(p *Pattern) { p.Perc[0] = true }, 0.35, 0.85},
		}
		for _, sp := range specs {
			var pat Pattern
			sp.set(&pat)
			prm := DefaultParams()
			prm.BPM, prm.Swing, prm.Mode, prm.Fills = 120, 0, 0, false
			prm.Reverb, prm.Delay, prm.Duck = 0, 0, 0
			e := NewEngine()
			e.loopBars = 1
			e.Set(pat, prm)
			e.lastMode = prm.Mode
			e.playing.Store(true)
			e.reset()
			n := int(SampleRate * 2) // one bar at 120 BPM
			l := make([]float32, n)
			r := make([]float32, n)
			e.Render(l, r)
			m := int(sp.secs * SampleRate)
			out := make([]float32, m)
			var peak float32
			for i := 0; i < m; i++ {
				out[i] = (l[i] + r[i]) * 0.5
				if a := float32(math.Abs(float64(out[i]))); a > peak {
					peak = a
				}
			}
			fade := int(0.03 * SampleRate)
			for i := 0; i < fade && i < m; i++ {
				out[m-1-i] *= float32(i) / float32(fade)
			}
			if peak > 0 {
				for i := range out {
					out[i] *= 0.95 * sp.gain / peak
				}
			}
			techDrums[sp.role] = out
		}
	})
	return techDrums
}

// replaceWithShot turns an instrument into a one-shot drum that plays at its
// natural pitch when the instrument's most used note is played.
func replaceWithShot(m *trkModule, in *trkInst, shot []float32, modal int) {
	var old trkSample
	if len(in.Samples) > 0 {
		old = in.Samples[0]
	}
	s := trkSample{Name: in.Name, Vol: 64, Pan: old.Pan, Loop: 0}
	if s.Pan == 0 && old.Pan == 0 {
		s.Pan = 128
	}
	if m.Amiga {
		rate := m.sampleRateAt(&trkSample{}, modal)
		n := int(float64(len(shot)) * rate / SampleRate)
		n &^= 1
		s.Data = make([]int16, n)
		for i := 0; i < n; i++ {
			pos := float64(i) * SampleRate / rate
			k := int(pos)
			f := float32(pos - float64(k))
			a := shot[min(k, len(shot)-1)]
			b := shot[min(k+1, len(shot)-1)]
			v := (a + (b-a)*f) * 127
			s.Data[i] = int16(math.Round(float64(v))) << 8
		}
		s.Pan = 128
		s.HasRaw, s.RawLS, s.RawLL = true, 0, 0
		in.Samples = []trkSample{s}
		return
	}
	// XM: keep the 44.1 kHz data and tune it with the relative note
	total := 12 * math.Log2(SampleRate/8363) // semitones above C-4 pitch
	want := total - float64(modal-48)
	rel := int(math.Round(want))
	rel = max(-96, min(95, rel))
	s.RelNote = int8(rel)
	s.Finetune = int8(math.Round((want - float64(rel)) * 128))
	s.Data = make([]int16, len(shot))
	for i, v := range shot {
		s.Data[i] = int16(math.Round(float64(v) * 32000))
	}
	in.Samples = []trkSample{s}
	in.Keymap = [96]uint8{}
}

// ---------------------------------------------------------------- the remix

func rmFold(note, lo, hi int) int {
	for note < lo {
		note += 12
	}
	for note > hi {
		note -= 12
	}
	return note
}

// Remix returns a changed copy of m. roles must come from AnalyseRoles.
func Remix(orig *trkModule, o RemixOpts, roles []RoleInfo) *trkModule {
	m := orig.Clone()
	rng := rand.New(rand.NewSource(o.Seed*7919 + 13))
	roleOf := func(inst int) RemixRole {
		if inst >= 1 && inst <= len(roles) {
			return roles[inst-1].Role
		}
		return RmNone
	}

	// 1. drums from the synth
	if o.Drums == 2 {
		shots := techDrumShots()
		for _, ri := range roles {
			if ri.Role.IsDrum() && ri.Inst <= len(m.Insts) {
				if sh := shots[ri.Role]; sh != nil {
					replaceWithShot(m, &m.Insts[ri.Inst-1], sh, ri.Modal)
				}
			}
		}
	}

	// 2. which pitch classes does the song itself use (for "in key" randomising)
	var pcCount [12]int
	total := 0
	m.walkCells(func(pat, row, ch int, c trkNote, inst int) {
		if c.Note >= 1 && c.Note <= 96 {
			if r := roleOf(inst); r == RmBass || r == RmLead || r == RmNone {
				pcCount[(int(c.Note)-1)%12]++
				total++
			}
		}
	})
	var songSet [12]bool
	for i, n := range pcCount {
		if total > 0 && float64(n)/float64(total) >= 0.03 {
			songSet[i] = true
		}
	}
	var allowed [12]bool
	useScale := o.Scale > 0 && o.Scale < len(rmScales)
	if useScale {
		for _, d := range rmScales[o.Scale].Set {
			allowed[(o.Root+d)%12] = true
		}
	} else {
		allowed = songSet
	}
	var degrees []int // allowed pitch classes, ascending
	for pc := 0; pc < 12; pc++ {
		if allowed[pc] {
			degrees = append(degrees, pc)
		}
	}
	if len(degrees) == 0 {
		degrees = []int{0, 2, 4, 5, 7, 9, 11}
		for _, d := range degrees {
			allowed[d] = true
		}
	}

	lo, hi := 0, 95
	if m.Amiga {
		lo, hi = modNoteBase-1, modNoteBase-1+35
	}

	// 3. cell level changes (done once per pattern: a pattern shared by many
	//    order slots must not be changed twice)
	done := map[int]bool{}
	last := make([]int, m.Channels)
	for _, pi := range m.Orders {
		if pi < 0 || pi >= len(m.Patterns) {
			continue
		}
		first := !done[pi]
		done[pi] = true
		pt := &m.Patterns[pi]
		for r := 0; r < pt.Rows; r++ {
			for c := 0; c < m.Channels; c++ {
				cl := &pt.Cells[r][c]
				if cl.Inst != 0 {
					last[c] = int(cl.Inst)
				}
				if !first {
					continue
				}
				role := roleOf(last[c])
				mute := o.MuteCh[c] ||
					(role.IsDrum() && o.Drums == 1) ||
					(role == RmBass && o.Bass == 1) ||
					(role == RmLead && o.Lead == 1)
				if mute {
					muteCell(cl)
					continue
				}
				if cl.Note < 1 || cl.Note > 96 || role.IsDrum() {
					continue
				}
				n := int(cl.Note) - 1
				if o.Transpose != 0 {
					n += o.Transpose
				}
				if o.Scale > 0 || o.NoteChance > 0 {
					n = snapToSet(n, allowed)
				}
				if o.NoteChance > 0 && rng.Intn(100) < o.NoteChance {
					chance := 1.0
					if role == RmBass {
						chance = 0.4
					}
					if rng.Float64() < chance {
						pc := ((n % 12) + 12) % 12
						idx := 0
						for i, d := range degrees {
							if d == pc {
								idx = i
							}
						}
						step := []int{-2, -1, 1, 2}[rng.Intn(4)]
						ni := idx + step
						oct := 0
						for ni < 0 {
							ni += len(degrees)
							oct--
						}
						for ni >= len(degrees) {
							ni -= len(degrees)
							oct++
						}
						n = n - pc + degrees[ni] + 12*oct
					}
				}
				n = rmFold(n, lo, hi)
				cl.Note = uint8(n + 1)
			}
		}
	}

	// 4. tempo
	if o.TempoPct != 100 {
		f := float64(o.TempoPct) / 100
		m.BPM = max(32, min(255, int(math.Round(float64(m.BPM)*f))))
		for pi := range m.Patterns {
			for r := range m.Patterns[pi].Cells {
				for c := range m.Patterns[pi].Cells[r] {
					cl := &m.Patterns[pi].Cells[r][c]
					if cl.Eff == 15 && cl.Par >= 32 {
						cl.Par = uint8(max(32, min(255, int(math.Round(float64(cl.Par)*f)))))
					}
				}
			}
		}
	}

	// 5. shuffle the order of the patterns (jumps are removed so it just plays on)
	if o.Shuffle && len(m.Orders) > 3 {
		for pi := range m.Patterns {
			for r := range m.Patterns[pi].Cells {
				for c := range m.Patterns[pi].Cells[r] {
					if cl := &m.Patterns[pi].Cells[r][c]; cl.Eff == 11 {
						cl.Eff, cl.Par = 0, 0
					}
				}
			}
		}
		mid := m.Orders[1 : len(m.Orders)-1]
		rng.Shuffle(len(mid), func(i, j int) { mid[i], mid[j] = mid[j], mid[i] })
		m.Restart = 0
	}
	return m
}

// muteCell silences a cell but keeps what steers the song (speed/tempo,
// jumps, pattern breaks and loops).
func muteCell(c *trkNote) {
	keep := c.Eff == 11 || c.Eff == 13 || c.Eff == 15 ||
		(c.Eff == 14 && (c.Par>>4 == 6 || c.Par>>4 == 14))
	e, p := c.Eff, c.Par
	*c = trkNote{}
	if keep {
		c.Eff, c.Par = e, p
	}
}
