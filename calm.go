// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// calm.go - writes complete calm songs (the NEW SONG screen).
//
// Nothing here is sampled or copied: chords, melody, bass and drums are
// written from a seed, and every sound is calculated. Three MODES:
//
//   CALM ORBIT   relaxed beat, soft lead
//   PIXEL NIGHT  steady kick, quick chip arpeggio
//   SOFT CLOUDS  bells and warm chords, no drums
//
// Same settings + same seed = same song. Only the sound code is in this
// file; the window is in calmui.go.

import (
	"math"
	"math/cmplx"
	"math/rand"
	"sort"
)

type CalmMode int

const (
	CalmOrbit CalmMode = iota
	PixelNight
	SoftClouds
	numCalmModes
)

type calmModeInfo struct {
	Name, Desc                    string
	BPM                           float64
	Drums                         bool
	arpDiv                        int  // arpeggio notes per beat
	four                          bool // kick on every beat
	lead                          toneKind
	intro, warm, full, brk, outro string
	// parts: P pad, A arpeggio, B bass, M melody, D kick+clap, H hats
}

var calmModes = [...]calmModeInfo{
	{Name: "CALM ORBIT", Desc: "relaxed beat, soft melody", BPM: 92, Drums: true, arpDiv: 2, lead: tnLead,
		intro: "PA", warm: "PABH", full: "PABHDM", brk: "PAM", outro: "PA"},
	{Name: "PIXEL NIGHT", Desc: "steady beat, retro computer notes", BPM: 124, Drums: true, arpDiv: 4, four: true, lead: tnLead,
		intro: "PA", warm: "PABHD", full: "PABHDM", brk: "PAM", outro: "PA"},
	{Name: "SOFT CLOUDS", Desc: "very calm bells, no drums", BPM: 76, Drums: false, arpDiv: 2, lead: tnBell,
		intro: "P", warm: "PBMDH", full: "PABMDH", brk: "PAB", outro: "PM"},
}

// CalmSpec is everything that decides how a song sounds.
type CalmSpec struct {
	Mode    CalmMode
	Happy   bool // false = dreamy (minor), true = happy (major)
	BPM     float64
	Drums   bool
	Seconds int
	Seed    int64
}

// ---------------------------------------------------------------- writing the music

type calmChord struct {
	bass  int   // MIDI note
	notes []int // 4 notes, low to high
}

type calmNote struct {
	at, dur float64 // beats from the start of the bar
	midi    int
}

type calmTheme struct {
	chords [4]calmChord
	mel    [2][8][]calmNote // two 8-bar melodies
	arp    [2][8]int
	bassP  int
}

type calmSection struct {
	bars  int
	parts string
	theme int
	mel   int
}

type calmSong struct {
	spec   CalmSpec
	themes [3]calmTheme
	secs   []calmSection
	last   calmChord
	bars   int
	barLen float64 // seconds
}

// chord progressions as degrees of the major scale (0 = I ... 5 = vi)
var calmDreamy = [][4]int{{5, 3, 0, 4}, {5, 2, 3, 4}, {5, 0, 3, 4}, {3, 4, 5, 0}, {5, 3, 4, 2}, {1, 5, 3, 4}}
var calmHappy = [][4]int{{0, 4, 5, 3}, {0, 2, 3, 4}, {0, 5, 3, 4}, {3, 0, 4, 5}, {0, 3, 5, 4}, {0, 3, 1, 4}}

var majorScale = [...]int{0, 2, 4, 5, 7, 9, 11}

func calmMakeChord(key, deg int, r *rand.Rand) calmChord {
	step := func(d int) int { return key + majorScale[(deg+d)%7] }
	pcs := []int{step(0), step(2), step(4)}
	switch deg {
	case 0, 3: // I, IV: add the 9th or the major 7th
		if r.Intn(2) == 0 {
			pcs = append(pcs, step(1))
		} else {
			pcs = append(pcs, step(6))
		}
	case 4: // V: soft sus colour
		pcs = append(pcs, step(1))
	default: // minor chords: 7th
		pcs = append(pcs, step(6))
	}
	c := calmChord{}
	for _, p := range pcs {
		c.notes = append(c.notes, 55+((p-55)%12+12)%12)
	}
	sort.Ints(c.notes)
	c.bass = 29 + ((step(0)-29)%12+12)%12
	return c
}

type rhythm [][2]float64

var calmRhythms = [numCalmModes][2][]rhythm{
	CalmOrbit: {
		{{{0, 1.5}, {1.5, .5}, {2, 2}}, {{0, 1}, {1, 1}, {2, 2}}, {{0, 1.5}, {1.5, .5}, {2, 1}, {3, 1}},
			{{.5, .5}, {1, 1}, {2, 1.5}, {3.5, .5}}, {{0, 2}, {2, 1}, {3, 1}}},
		{{{0, 3}}, {{0, 2}, {2, 2}}, {{0, 3}, {3, 1}}},
	},
	PixelNight: {
		{{{0, .75}, {.75, .75}, {1.5, .5}, {2, 1.5}, {3.5, .5}}, {{0, 1.5}, {1.5, .5}, {2, 2}},
			{{0, .5}, {.5, .5}, {1, 1}, {2, .75}, {2.75, .75}, {3.5, .5}}, {{0, 2}, {2, 1}, {3, 1}}},
		{{{0, 3}, {3, .5}, {3.5, .5}}, {{0, 1.5}, {1.5, .5}, {2, 2}}, {{0, 3}}},
	},
	SoftClouds: {
		{{{0, 2}, {2, 2}}, {{0, 3}, {3, 1}}, {{0, 2}, {2, 1}, {3, 1}}, {{0, 1}, {1, 1}, {2, 2}}},
		{{{0, 4}}, {{0, 3}}},
	},
}

var calmContours = [][4]float64{{0, 5, 3, -1}, {4, 0, 2, -2}, {-3, 2, 6, 2}, {5, 3, 0, 3}, {0, 3, 6, 4}}

// nearestOf returns the note closest to target whose pitch class is allowed.
func nearestOf(target float64, pcs map[int]bool, lo, hi, avoid int) int {
	best, bd := lo, 1e9
	for n := lo; n <= hi; n++ {
		if !pcs[n%12] || n == avoid {
			continue
		}
		if d := math.Abs(float64(n) - target); d < bd {
			best, bd = n, d
		}
	}
	return best
}

// calmMelody writes 8 bars: a 4-bar idea, then the same rhythm again with a
// changed ending, so the ear recognises it. Long and on-beat notes always
// belong to the chord.
func calmMelody(mode CalmMode, key int, ch [4]calmChord, r *rand.Rand) (out [8][]calmNote) {
	penta := map[int]bool{}
	for _, s := range []int{0, 2, 4, 7, 9} {
		penta[(key+s)%12] = true
	}
	act, long := calmRhythms[mode][0], calmRhythms[mode][1]
	a, b := act[r.Intn(len(act))], act[r.Intn(len(act))]
	rh := [8]rhythm{a, b, a, long[r.Intn(len(long))], a, b, a, long[r.Intn(len(long))]}
	ct := calmContours[r.Intn(len(calmContours))]
	jit := make([]float64, 64) // the same wiggle in both halves
	for i := range jit {
		jit[i] = r.Float64()*6 - 3
	}
	const lo, hi = 67, 83
	prev, same := 0, 0
	for bar := 0; bar < 8; bar++ {
		tones := map[int]bool{}
		for _, n := range ch[bar%4].notes {
			tones[n%12] = true
		}
		for i, c := range rh[bar] {
			q := bar % 4
			next := ct[min(q+1, 3)]
			t := 74 + ct[q] + (next-ct[q])*c[0]/4 + jit[q*8+i]
			if bar >= 5 {
				t += 2
			}
			if prev > 0 { // stay singable
				t = math.Max(float64(prev)-7, math.Min(float64(prev)+7, t))
			}
			pcs := penta
			if c[1] >= 1 || c[0] == 0 || c[0] == 2 {
				pcs = tones
			}
			avoid := -1
			if same >= 1 || c[1] < 1 {
				avoid = prev
			}
			n := nearestOf(t, pcs, lo, hi, avoid)
			if n == prev {
				same++
			} else {
				same = 0
			}
			prev = n
			out[bar] = append(out[bar], calmNote{c[0], c[1], n})
		}
	}
	return
}

var calmArps = [][8]int{{0, 2, 1, 3, 4, 2, 3, 1}, {0, 1, 3, 2, 5, 3, 4, 2}, {0, 1, 2, 3, 4, 3, 2, 1},
	{0, 3, 1, 4, 2, 5, 3, 1}, {4, 2, 3, 1, 2, 0, 1, 3}, {0, 2, 4, 2, 1, 3, 5, 3}}

// calmPlan lays out the sections. total is an even number of bars.
func calmPlan(mi *calmModeInfo, total int, drums bool) []calmSection {
	strip := func(p string) string {
		if drums {
			return p
		}
		out := ""
		for _, c := range p {
			if c != 'D' && c != 'H' {
				out += string(c)
			}
		}
		return out
	}
	if total <= 8 { // very short clip: straight to the point
		return []calmSection{{bars: total, parts: strip(mi.full)}}
	}
	edge := 4
	if total >= 40 {
		edge = 8
	}
	secs := []calmSection{{bars: edge, parts: strip(mi.intro)}}
	left := total - 2*edge
	if total < 16 {
		left = total - edge
	}
	cyc := []string{mi.warm, mi.full, mi.brk, mi.full}
	i := 0
	if left <= 12 {
		i = 1 // no time for the slow way in
	}
	for k := i; left > 0; k++ {
		n := min(8, left)
		left -= n
		kind := k % 4
		if left == 0 && kind == 2 {
			kind = 3 // never end on the quiet middle part
		}
		mel := 0
		if kind == 3 {
			mel = 1
		}
		secs = append(secs, calmSection{bars: n, parts: strip(cyc[kind]), theme: (k / 4) % 3, mel: mel})
	}
	if total >= 16 {
		secs = append(secs, calmSection{bars: edge, parts: strip(mi.outro)})
	}
	return secs
}

func composeCalm(sp CalmSpec) *calmSong {
	mi := &calmModes[sp.Mode]
	r := rand.New(rand.NewSource(sp.Seed*7919 + int64(sp.Mode)*101 + 17))
	s := &calmSong{spec: sp}
	key := r.Intn(12)
	progs := calmDreamy
	home := 5
	if sp.Happy {
		progs, home = calmHappy, 0
	}
	order := r.Perm(len(progs))
	for t := range s.themes {
		th := &s.themes[t]
		for i, d := range progs[order[t]] {
			th.chords[i] = calmMakeChord(key, d, r)
		}
		th.mel[0] = calmMelody(sp.Mode, key, th.chords, r)
		th.mel[1] = calmMelody(sp.Mode, key, th.chords, r)
		th.arp[0] = calmArps[r.Intn(len(calmArps))]
		th.arp[1] = calmArps[r.Intn(len(calmArps))]
		th.bassP = r.Intn(3)
	}
	s.last = calmMakeChord(key, home, r)

	// whole 4-bar groups + a 5..9 s ending = exactly the requested length
	// (2-bar groups in short clips, so the speed stays close to what was asked)
	sec := float64(sp.Seconds)
	bar := 240 / sp.BPM
	group := 4
	if sp.Seconds <= 60 {
		group = 2
	}
	s.bars = group * max(1, int(math.Round((sec-7)/bar/float64(group))))
	tail := math.Max(5, math.Min(9, sec-float64(s.bars)*bar))
	s.barLen = (sec - tail) / float64(s.bars)
	s.secs = calmPlan(mi, s.bars, sp.Drums)
	return s
}

// ---------------------------------------------------------------- instruments

type toneKind int

const (
	tnPad toneKind = iota
	tnArp
	tnBell
	tnLead
	tnBass
)

type stereo struct{ l, r []float32 }

type toneKey struct {
	midi int
	ms   int
	kind toneKind
}

func midiHz(m int) float64 { return 440 * math.Exp2(float64(m-69)/12) }

func calmTone(m int, dur float64, kind toneKind, r *rand.Rand) stereo {
	f := midiHz(m)
	rel := [...]float64{tnPad: 1.2, tnArp: .5, tnBell: 2.2, tnLead: .25, tnBass: .08}[kind]
	n := int((dur + rel) * SampleRate)
	L := make([]float64, n)
	R := L
	const dt = 1.0 / SampleRate
	// partial adds a*sin with an exponential fade, using a fast rotating phasor
	partial := func(dst []float64, hz, a, phase, decay float64) {
		if hz > 16000 {
			return
		}
		z := cmplx.Rect(a, phase)
		w := cmplx.Rect(math.Exp(-decay*dt), twoPi*hz*dt)
		for i := range dst {
			dst[i] += imag(z)
			z *= w
		}
	}
	end := dur + rel
	env := func(t float64) float64 { return 1 }
	switch kind {
	case tnPad:
		R = make([]float64, n)
		for c, dst := range [][]float64{L, R} {
			for _, d := range []float64{-5, 1, 6} {
				ff := f * math.Exp2((d+float64(c)*3-1.5)/1200)
				ph := r.Float64() * twoPi
				for h := 1; h < 9; h++ {
					if ff*float64(h) < 5000 {
						partial(dst, ff*float64(h), 1/math.Pow(float64(h), 1.6), ph*float64(h), 0)
					}
				}
			}
		}
		a := math.Min(.7, dur*.4)
		env = func(t float64) float64 { return .12 * clamp(t/a, 0, 1) * math.Pow(clamp((end-t)/rel, 0, 1), 1.5) }
	case tnArp: // soft 25 % pulse, the highs fade first
		for h := 1; h < 20; h++ {
			if f*float64(h) < 9000 {
				partial(L, f*float64(h), math.Sin(math.Pi*float64(h)*.25)/float64(h), 0, 4.5+1.7*float64(h))
			}
		}
		env = func(t float64) float64 { return .8 * clamp(t/.003, 0, 1) * clamp((end-t)/.05, 0, 1) }
	case tnBell:
		for _, p := range [][3]float64{{1, 1, 1.6}, {2, .35, 2.6}, {3, .12, 4}, {4.02, .16, 5}} {
			partial(L, f*p[0], p[1], 0, p[2])
		}
		env = func(t float64) float64 { return .45 * clamp(t/.006, 0, 1) * clamp((end-t)/.2, 0, 1) }
	case tnLead:
		for i := range L {
			t := float64(i) * dt
			ph := twoPi*f*t + f*.0032*clamp((t-.25)*3, 0, 1)*(1-math.Cos(twoPi*5*t))
			L[i] = math.Sin(ph) + .28*math.Sin(2*ph) + .22*math.Sin(3*ph) + .07*math.Sin(4*ph) + .07*math.Sin(5*ph)
		}
		env = func(t float64) float64 {
			e := clamp((end-t)/rel, 0, 1)
			return .33 * clamp(t/.025, 0, 1) * (.65 + .35*math.Exp(-t*3)) * e * e
		}
	case tnBass:
		for h, a := range []float64{1, .45, .18, .06} {
			partial(L, f*float64(h+1), a, 0, .8*float64(h+1))
		}
		env = func(t float64) float64 { return .5 * clamp(t/.006, 0, 1) * clamp((end-t)/rel, 0, 1) }
	}
	out := stereo{l: make([]float32, n)}
	out.r = out.l
	if kind == tnPad {
		out.r = make([]float32, n)
	}
	for i := 0; i < n; i++ {
		e := env(float64(i) * dt)
		out.l[i] = float32(L[i] * e)
		if kind == tnPad {
			out.r[i] = float32(R[i] * e)
		}
	}
	return out
}

func calmKick() stereo {
	n := int(.32 * SampleRate)
	o := make([]float32, n)
	ph := 0.0
	for i := range o {
		t := float64(i) / SampleRate
		ph += twoPi * (46 + 95*math.Exp(-t*38)) / SampleRate
		o[i] = float32(math.Sin(ph) * math.Exp(-t*10) * clamp((.32-t)/.04, 0, 1) * clamp(t/.002, 0, 1))
	}
	return stereo{o, o}
}

func calmNoise(dur, lo, hi, decay float64, r *rand.Rand) stereo {
	o := make([]float32, int(dur*SampleRate))
	h, l := newBiquad(lo, true), newBiquad(hi, false)
	for i := range o {
		t := float64(i) / SampleRate
		o[i] = float32(l.run(h.run(r.NormFloat64())) * math.Exp(-t*decay) * clamp((dur-t)/.01, 0, 1))
	}
	return stereo{o, o}
}

// ---------------------------------------------------------------- filters, reverb

type biquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func newBiquad(fc float64, high bool) *biquad {
	w := twoPi * fc / SampleRate
	c, al := math.Cos(w), math.Sin(w)/math.Sqrt2
	q := &biquad{a1: -2 * c / (1 + al), a2: (1 - al) / (1 + al)}
	if high {
		q.b0 = (1 + c) / 2 / (1 + al)
		q.b1 = -2 * q.b0
	} else {
		q.b0 = (1 - c) / 2 / (1 + al)
		q.b1 = 2 * q.b0
	}
	q.b2 = q.b0
	return q
}

func (q *biquad) run(x float64) float64 {
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

// onePole is a gentle 6 dB/octave low pass; x - run(x) is the high pass.
type onePole struct{ g, z float64 }

func newOnePole(fc float64) *onePole {
	g := math.Tan(math.Pi * fc / SampleRate)
	return &onePole{g: g / (1 + g)}
}

func (p *onePole) run(x float64) float64 {
	v := (x - p.z) * p.g
	y := v + p.z
	p.z = y + v
	return y
}

func fft(a []complex128, inverse bool) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	tw := make([]complex128, n/2)
	sg := -1.0
	if inverse {
		sg = 1
	}
	for i := range tw {
		tw[i] = cmplx.Rect(1, sg*twoPi*float64(i)/float64(n))
	}
	for size := 2; size <= n; size <<= 1 {
		half, st := size/2, n/size
		for i := 0; i < n; i += size {
			for k := 0; k < half; k++ {
				u, v := a[i+k], a[i+k+half]*tw[k*st]
				a[i+k], a[i+k+half] = u+v, u-v
			}
		}
	}
	if inverse {
		for i := range a {
			a[i] /= complex(float64(n), 0)
		}
	}
}

const (
	revN     = 1 << 18
	revLen   = int(2.8 * SampleRate)
	calmPiec = revN - revLen // longest block the reverb can take at once
)

// calmReverb convolves with 2.8 s of fading filtered noise (a soft hall).
type calmReverb struct {
	hl, hr []complex128
	buf    []complex128
	tl, tr []float64 // overlap
}

func newCalmReverb(r *rand.Rand) *calmReverb {
	v := &calmReverb{buf: make([]complex128, revN), tl: make([]float64, revN), tr: make([]float64, revN)}
	for c := 0; c < 2; c++ {
		h := make([]complex128, revN)
		lp, hp := newOnePole(4200), newOnePole(250)
		e := 0.0
		for i := 0; i < revLen; i++ {
			t := float64(i) / SampleRate
			x := lp.run(r.NormFloat64() * math.Exp(-t*2.6) * clamp(t/.015, 0, 1))
			x -= hp.run(x)
			h[i] = complex(x, 0)
			e += x * x
		}
		for i := range h[:revLen] {
			h[i] /= complex(math.Sqrt(e), 0)
		}
		fft(h, false)
		if c == 0 {
			v.hl = h
		} else {
			v.hr = h
		}
	}
	return v
}

// run replaces l/r (at most calmPiec samples) with their reverb.
func (v *calmReverb) run(l, r []float64) {
	b := v.buf
	for i := range b {
		b[i] = 0
	}
	for i := range l {
		b[i] = complex(l[i], r[i])
	}
	fft(b, false) // both channels in one transform
	for k := 0; k <= revN/2; k++ {
		j := (revN - k) % revN
		x, y := b[k], cmplx.Conj(b[j])
		L, R := (x+y)/2, (x-y)/2i
		YL, YR := L*v.hl[k], R*v.hr[k]
		b[k] = YL + 1i*YR
		b[j] = cmplx.Conj(YL) + 1i*cmplx.Conj(YR)
	}
	fft(b, true)
	for i := range b {
		v.tl[i] += real(b[i])
		v.tr[i] += imag(b[i])
	}
	n := len(l)
	copy(l, v.tl[:n])
	copy(r, v.tr[:n])
	copy(v.tl, v.tl[n:])
	copy(v.tr, v.tr[n:])
	for i := revN - n; i < revN; i++ {
		v.tl[i], v.tr[i] = 0, 0
	}
}

// ---------------------------------------------------------------- rendering

// calmBus holds the audio from "now" a few seconds into the future.
type calmBus struct{ l, r []float64 }

func (b *calmBus) add(s stereo, at int, g, pan float64) {
	a := (pan + 1) * math.Pi / 4
	gl, gr := g*math.Cos(a)*math.Sqrt2, g*math.Sin(a)*math.Sqrt2
	if at < 0 || at >= len(b.l) {
		return
	}
	n := min(len(s.l), len(b.l)-at)
	dl, dr := b.l[at:at+n], b.r[at:at+n]
	for i := 0; i < n; i++ {
		dl[i] += float64(s.l[i]) * gl
		dr[i] += float64(s.r[i]) * gr
	}
}

func (b *calmBus) shift(n int) {
	for _, x := range [][]float64{b.l, b.r} {
		copy(x, x[n:])
		clear(x[len(x)-n:])
	}
}

// RenderCalm writes and renders the song: 16-bit stereo PCM, exactly
// spec.Seconds long. progress (may be nil) gets 0..1 and can return false
// to cancel, then the result is nil.
func RenderCalm(sp CalmSpec, progress func(float64) bool) []byte {
	song := composeCalm(sp)
	mi := &calmModes[sp.Mode]
	r := rand.New(rand.NewSource(sp.Seed + 99)) // small human touches only
	total := sp.Seconds * SampleRate
	beat := song.barLen / 4

	cache := map[toneKey]stereo{}
	tone := func(m int, dur float64, k toneKind) stereo {
		key := toneKey{m, int(dur * 1000), k}
		s, ok := cache[key]
		if !ok {
			s = calmTone(m, dur, k, r)
			cache[key] = s
		}
		return s
	}
	kick := calmKick()
	clap := calmNoise(.22, 900, 5000, 20, r)
	open := calmNoise(.22, 6000, 11000, 16, r)
	var hats [5]stereo
	for i := range hats {
		hats[i] = calmNoise(.06, 6500, 12000, 70, r)
	}

	span := int((song.barLen + 12) * SampleRate)
	mk := func() *calmBus { return &calmBus{make([]float64, span), make([]float64, span)} }
	dry, duck, send, dly := mk(), mk(), mk(), mk()
	pump := make([]float64, span)
	for i := range pump {
		pump[i] = 1
	}

	// echo (dotted eighth, bouncing left/right), reverb, master filters
	D := int(.75 * beat * SampleRate)
	eL, eR := make([]float64, D), make([]float64, D)
	ep := 0
	echoL, echoR := newOnePole(3200), newOnePole(3200)
	rev := newCalmReverb(rand.New(rand.NewSource(5)))
	hpL, hpR := newBiquad(28, true), newBiquad(28, true)
	shL, shR := newOnePole(2200), newOnePole(2200)

	outL, outR := make([]float32, 0, total), make([]float32, 0, total)
	// flush mixes the next n samples down to the output
	flush := func(n int) {
		for n > 0 {
			m := min(n, calmPiec)
			wl, wr := make([]float64, m), make([]float64, m)
			sl, sr := make([]float64, m), make([]float64, m)
			for i := 0; i < m; i++ {
				yl, yr := eL[ep], eR[ep]
				eL[ep] = dly.l[i] + .5*yr
				eR[ep] = dly.r[i] + .5*yl
				if ep++; ep == D {
					ep = 0
				}
				wl[i], wr[i] = echoL.run(yl), echoR.run(yr)
				sl[i], sr[i] = send.l[i]+.2*wl[i], send.r[i]+.2*wr[i]
			}
			rev.run(sl, sr)
			for i := 0; i < m; i++ {
				x := hpL.run(dry.l[i] + (duck.l[i]+.7*wl[i]+.6*sl[i])*pump[i])
				y := hpR.run(dry.r[i] + (duck.r[i]+.7*wr[i]+.6*sr[i])*pump[i])
				x += .9 * (x - shL.run(x))
				y += .9 * (y - shR.run(y))
				outL, outR = append(outL, float32(x)), append(outR, float32(y))
			}
			for _, b := range []*calmBus{dry, duck, send, dly} {
				b.shift(m)
			}
			copy(pump, pump[m:])
			for i := len(pump) - m; i < len(pump); i++ {
				pump[i] = 1
			}
			n -= m
		}
	}

	pos, barNo := 0, 0
	for si, sec := range song.secs {
		th := &song.themes[sec.theme]
		has := func(c rune) bool {
			for _, p := range sec.parts {
				if p == c {
					return true
				}
			}
			return false
		}
		for b := 0; b < sec.bars; b++ {
			at := func(beats float64) int { return int(beats * beat * SampleRate) }
			ch := th.chords[b%4]
			if has('P') {
				for _, m := range ch.notes {
					s := tone(m, song.barLen, tnPad)
					duck.add(s, 0, .27, 0)
					send.add(s, 0, .22, 0)
				}
			}
			if has('A') {
				ord := th.arp[b%2]
				nq := 4 * mi.arpDiv
				for q := 0; q < nq; q++ {
					k := ord[q%8]
					m := ch.notes[k%4] + 12 + 12*(k/4)
					v := .25
					if q%4 == 0 {
						v = .34
					}
					v *= .88 + .24*r.Float64()
					if si == 0 && len(song.secs) > 1 { // fade in
						v *= .35 + .65*float64(b*nq+q)/float64(sec.bars*nq)
					}
					pan := .35
					if q%2 == 1 {
						pan = -pan
					}
					s, t := tone(m, .12, tnArp), at(float64(q)/float64(mi.arpDiv))
					duck.add(s, t, v, pan)
					dly.add(s, t, v*.45, -pan)
					send.add(s, t, v*.35, pan)
				}
			}
			if has('B') {
				pat := [][2]float64{{0, 1.4}, {1.5, .9}, {2.5, 1.3}}
				switch {
				case mi.four:
					pat = [][2]float64{{.5, .4}, {1.5, .4}, {2.5, .4}, {3.5, .4}}
					if th.bassP == 2 {
						pat = [][2]float64{{.5, .4}, {1.5, .4}, {2.5, .4}, {3, .3}, {3.5, .4}}
					}
				case th.bassP == 1:
					pat = [][2]float64{{0, 1.9}, {2, 1.8}}
				case th.bassP == 2:
					pat = [][2]float64{{0, 2.4}, {2.5, 1.3}}
				}
				for _, p := range pat {
					duck.add(tone(ch.bass, p[1]*beat, tnBass), at(p[0]), .36, 0)
				}
			}
			if has('M') {
				for _, n := range th.mel[sec.mel][b%8] {
					s := tone(n.midi, n.dur*beat*.95, mi.lead)
					t := at(n.at) + int(r.Float64()*.008*SampleRate)
					dry.add(s, t, .42, 0)
					dly.add(s, t, .2, 0)
					send.add(s, t, .26, 0)
				}
			}
			if has('D') {
				hits, lvl, depth := []float64{0, 2.5}, .55, .22
				if mi.four {
					hits, lvl, depth = []float64{0, 1, 2, 3}, .62, .45
				}
				for _, x := range hits {
					t := at(x)
					dry.add(kick, t, lvl, 0)
					n := int(.3 * SampleRate)
					for i := 0; i < n; i++ {
						pump[t+i] = math.Min(pump[t+i], 1-depth*math.Pow(1-float64(i)/float64(n), 1.5))
					}
				}
				for _, x := range []float64{1, 3} {
					dry.add(clap, at(x), .3, 0)
					send.add(clap, at(x), .1, 0)
				}
			}
			if has('H') {
				for q := 0; q < 8; q++ {
					v, late := .14, 0.0
					if q%2 == 1 {
						v, late = .26, .04
					}
					dry.add(hats[q%5], at(float64(q)/2+late), v, .2)
				}
				if b%4 == 3 && has('D') {
					dry.add(open, at(3.5), .16, -.2)
				}
			}
			barNo++
			next := int(math.Round(float64(barNo) * song.barLen * SampleRate))
			flush(next - pos)
			pos = next
			if progress != nil && !progress(float64(pos)/float64(total)) {
				return nil
			}
		}
	}
	// closing chord
	for _, m := range song.last.notes {
		s := tone(m, 2.2, tnPad)
		duck.add(s, 0, .3, 0)
		send.add(s, 0, .35, 0)
	}
	duck.add(tone(song.last.bass, 2, tnBass), 0, .28, 0)
	flush(total - pos)
	return calmMaster(outL, outR)
}

// calmMaster rounds off peaks, sets a comfortable background level
// (about -14.5 LUFS, the level video sites use) and fades out the end.
func calmMaster(l, r []float32) []byte {
	var hist [4000]int
	for i := range l {
		for _, v := range [2]float32{l[i], r[i]} {
			hist[min(len(hist)-1, int(math.Abs(float64(v))*500))]++
		}
	}
	k, seen := len(hist)-1, 0
	for ; k > 0; k-- {
		if seen += hist[k]; seen > len(l)*2/1000 {
			break
		}
	}
	g := float32(.6 / (float64(k+1) / 500))
	peak := float32(1e-9)
	for i := range l {
		l[i] = float32(math.Tanh(float64(l[i] * g)))
		r[i] = float32(math.Tanh(float64(r[i] * g)))
		peak = max(peak, l[i], -l[i], r[i], -r[i])
	}
	lv := loudness(l, r)
	gain := math.Min(.84/float64(peak), math.Pow(10, (-14.5-lv)/20))
	fade := 3 * SampleRate
	out := make([]byte, len(l)*4)
	for i := range l {
		a := gain
		if e := len(l) - 1 - i; e < fade {
			a *= math.Pow(float64(e)/float64(fade), 1.5)
		}
		x, y := uint16(toInt16(float32(float64(l[i])*a))), uint16(toInt16(float32(float64(r[i])*a)))
		out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = byte(x), byte(x>>8), byte(y), byte(y>>8)
	}
	return out
}

// loudness measures LUFS (ITU-R BS.1770 weighting, quiet blocks skipped).
func loudness(l, r []float32) float64 {
	mkShelf := func() *biquad {
		const f0, G, Q = 1681.974450955533, 3.999843853973347, 0.7071752369554196
		K := math.Tan(math.Pi * f0 / SampleRate)
		Vh := math.Pow(10, G/20)
		Vb := math.Pow(Vh, 0.4996667741545416)
		a0 := 1 + K/Q + K*K
		return &biquad{b0: (Vh + Vb*K/Q + K*K) / a0, b1: 2 * (K*K - Vh) / a0, b2: (Vh - Vb*K/Q + K*K) / a0,
			a1: 2 * (K*K - 1) / a0, a2: (1 - K/Q + K*K) / a0}
	}
	const block = SampleRate * 4 / 10
	var pw []float64
	for c, x := range [][]float32{l, r} {
		s, h := mkShelf(), newBiquad(38.1, true)
		sum := 0.0
		for i, v := range x {
			y := h.run(s.run(float64(v)))
			sum += y * y
			if i%block == block-1 {
				if c == 0 {
					pw = append(pw, sum/block)
				} else {
					pw[i/block] += sum / block
				}
				sum = 0
			}
		}
	}
	mean := func(min float64) float64 {
		t, n := 0.0, 0
		for _, p := range pw {
			if p > min {
				t += p
				n++
			}
		}
		if n == 0 {
			return 1e-7
		}
		return t / float64(n)
	}
	m := mean(mean(1.2e-7) / 10)
	return -0.691 + 10*math.Log10(m)
}
