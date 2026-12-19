// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// synth.go - the TechnoForge sound engine.
//
// Everything here is plain Go maths on sample buffers (no audio libraries).
// The SAME Render() function is used for live playback and for WAV export,
// so what you hear while tuning is exactly what ends up in the file.

import (
	"math"
	"sync"
	"sync/atomic"
)

const (
	SampleRate = 44100
	twoPi      = 2 * math.Pi
)

// Note is one step of the bass line.
type Note struct {
	On     bool
	Accent bool
	Slide  bool // glide into the NEXT step's note (303 style)
	Semi   int  // semitones above the root note (0..24)
}

// Pattern is one bar (16 sixteenth-note steps).
type Pattern struct {
	Kick, Clap, Hat, OHat, Perc [16]bool
	Bass                        [16]Note
}

// Params are all the knobs.
type Params struct {
	BPM, Swing           float64 // swing = how far odd 16ths are delayed (in steps, 0..0.35)
	Cutoff, Reso, EnvMod float64 // bass filter, all 0..1
	KickDecay, KickPunch float64 // decay in seconds, punch 0..1
	Drive                float64
	Duck                 float64 // sidechain pump amount
	Reverb, Delay        float64
	BassVol, HatVol      float64
	Master               float64
	Root                 float64 // 0..11 semitones above A
	Mode                 int     // 0 = loop, 1 = build + drop, 2 = song
	BuildBars, DropBars  int
	Fills                bool
	Phrase               int // SONG mode: bars between fresh patterns (8 or 16)
}

func clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

// ---------------------------------------------------------------------
// small DSP building blocks
// ---------------------------------------------------------------------

// svf is a TPT state variable filter (stable at any cutoff).
type svf struct{ ic1, ic2 float64 }

func (s *svf) process(x, g, k float64) (lp, bp, hp float64) {
	a1 := 1 / (1 + g*(g+k))
	a2 := g * a1
	a3 := g * a2
	v3 := x - s.ic2
	v1 := a1*s.ic1 + a2*v3
	v2 := s.ic2 + a2*s.ic1 + a3*v3
	s.ic1 = 2*v1 - s.ic1
	s.ic2 = 2*v2 - s.ic2
	return v2, v1, x - k*v1 - v2
}

// hp1 is a one-pole high-pass.
type hp1 struct{ x1, y1 float64 }

func (h *hp1) process(x, a float64) float64 {
	y := a * (h.y1 + x - h.x1)
	h.x1, h.y1 = x, y
	return y
}

type comb struct {
	buf []float64
	i   int
	fs  float64
}

func newComb(n int) comb { return comb{buf: make([]float64, n)} }

func (c *comb) process(in, fb, damp float64) float64 {
	out := c.buf[c.i]
	c.fs = out*(1-damp) + c.fs*damp
	c.buf[c.i] = in + c.fs*fb
	c.i++
	if c.i >= len(c.buf) {
		c.i = 0
	}
	return out
}

type allpass struct {
	buf []float64
	i   int
}

func newAllpass(n int) allpass { return allpass{buf: make([]float64, n)} }

func (a *allpass) process(in float64) float64 {
	b := a.buf[a.i]
	out := b - in
	a.buf[a.i] = in + b*0.5
	a.i++
	if a.i >= len(a.buf) {
		a.i = 0
	}
	return out
}

type delayLine struct {
	buf []float64
	w   int
}

func newDelay(n int) *delayLine { return &delayLine{buf: make([]float64, n)} }

func (d *delayLine) read(delay float64) float64 {
	n := len(d.buf)
	pos := float64(d.w) - delay
	for pos < 0 {
		pos += float64(n)
	}
	i := int(pos)
	f := pos - float64(i)
	a := d.buf[i%n]
	b := d.buf[(i+1)%n]
	return a + (b-a)*f
}

func (d *delayLine) write(x float64) {
	d.buf[d.w] = x
	d.w++
	if d.w >= len(d.buf) {
		d.w = 0
	}
}

func polyBLEP(t, dt float64) float64 {
	if t < dt {
		t /= dt
		return t + t - t*t - 1
	}
	if t > 1-dt {
		t = (t - 1) / dt
		return t*t + t + t + 1
	}
	return 0
}

// ---------------------------------------------------------------------
// the engine
// ---------------------------------------------------------------------

type Engine struct {
	// shared with the UI (guarded)
	mu  sync.Mutex
	pat Pattern
	prm Params

	playing  atomic.Bool
	resetReq atomic.Bool
	dispStep atomic.Int32
	dispBar  atomic.Int32 // bar inside the arrangement
	dispDrop atomic.Int32 // 1 once the drop (or loop) is playing
	// song mode position (for the info panel)
	dispKind, dispSec, dispSecBar, dispSecLen atomic.Int32
	song                                      *Song // set by the UI, never modified after

	scopeMu  sync.Mutex
	scope    [2048]float32
	scopePos int

	// ---- everything below is touched only by the audio goroutine ----
	sr         float64
	cp         Pattern // snapshot used for the current chunk
	cprm       Params
	rootMidi   float64
	loopBars   int // >0 only for export: length of the loop in bars
	csong      *Song
	bs         *BarSpec // the bar being played in song mode, nil otherwise
	rBar       int      // bar inside the current build-up (riser progress)
	rLen       int
	wet, wetT  float64 // extra reverb/delay (song mode)
	cutA, cutT float64 // bass filter offset (song mode)

	// sequencer
	phase     float64
	step, bar int
	pendStep  int
	pendCnt   float64
	lastMode  int
	barIn     int
	inBuild   bool

	ns uint32 // noise generator state

	// kick
	kOn     bool
	kT, kPh float64
	// hats
	hOn, oOn    bool
	hT, oT      float64
	hVel, oVel  float64
	hPan, oPan  float64
	hp1a, hp2a  hp1
	hp1b, hp2b  hp1
	aHat, aOHat float64
	// clap
	cOn   bool
	cT    float64
	cVel  float64
	cF    svf
	gClap float64
	// perc
	pOn                  bool
	pT, pPh, pFreq, pVel float64
	// crash
	xOn      bool
	xT       float64
	xh1, xh2 hp1
	aCrash   float64
	// bass
	bFreq, bTarget, bGlide float64
	bPh, bSubPh            float64
	bGate, bEnv, bFEnv     float64
	fDec                   float64
	bAcc                   bool
	prevSlide              bool
	bF                     [4]float64
	// riser
	rF  svf
	rPh float64
	// sidechain
	dEnv, dSm float64
	// fx
	combL, combR [4]comb
	apL, apR     [2]allpass
	dlL, dlR     *delayLine
	dlTime       float64
	dlLP         [2]float64
	// master
	dcXL, dcYL, dcXR, dcYR float64
}

func NewEngine() *Engine {
	e := &Engine{sr: SampleRate}
	e.ns = 0x2545F491
	e.pendStep = -1
	e.dSm = 1
	e.rLen = 1
	for j, n := range []int{1116, 1188, 1277, 1356} {
		e.combL[j] = newComb(n)
		e.combR[j] = newComb(n + 23)
	}
	e.apL = [2]allpass{newAllpass(556), newAllpass(441)}
	e.apR = [2]allpass{newAllpass(579), newAllpass(464)}
	e.dlL = newDelay(2 * SampleRate)
	e.dlR = newDelay(2 * SampleRate)
	e.dlTime = 0.4 * SampleRate
	e.aHat = math.Exp(-twoPi * 7000 / e.sr)
	e.aOHat = math.Exp(-twoPi * 6000 / e.sr)
	e.aCrash = math.Exp(-twoPi * 3500 / e.sr)
	e.gClap = math.Tan(math.Pi * 1300 / e.sr)
	e.prm = DefaultParams()
	e.cprm = e.prm
	e.fDec = 0.9998
	e.bGlide = 1
	e.reset()
	return e
}

// ---- control side (safe to call from the UI goroutine) ----

func (e *Engine) Set(p Pattern, prm Params) {
	e.mu.Lock()
	e.pat, e.prm = p, prm
	e.mu.Unlock()
}

// SetSong hands the engine the arrangement used when Params.Mode == 2.
func (e *Engine) SetSong(s *Song) {
	e.mu.Lock()
	e.song = s
	e.mu.Unlock()
}

// SongPos reports the section being played in song mode.
func (e *Engine) SongPos() (kind SecKind, sec, barInSec, secLen int) {
	return SecKind(e.dispKind.Load()), int(e.dispSec.Load()), int(e.dispSecBar.Load()), int(e.dispSecLen.Load())
}

func (e *Engine) SetPlaying(on bool) {
	if on && !e.playing.Load() {
		e.resetReq.Store(true)
	}
	e.playing.Store(on)
}

func (e *Engine) Playing() bool { return e.playing.Load() }

// Position returns the step (0..15), bar inside the arrangement and
// whether we are past the build-up.
func (e *Engine) Position() (step, bar int, drop bool) {
	return int(e.dispStep.Load()), int(e.dispBar.Load()), e.dispDrop.Load() == 1
}

// Scope copies the most recent mono samples (len(dst) <= 2048).
func (e *Engine) Scope(dst []float32) {
	e.scopeMu.Lock()
	n := len(e.scope)
	for i := range dst {
		dst[i] = e.scope[(e.scopePos-len(dst)+i+n)%n]
	}
	e.scopeMu.Unlock()
}

// ---- audio side ----

func (e *Engine) reset() {
	e.step = 15
	e.bar = -1
	e.phase = 1e12
	e.pendStep = -1
	e.dEnv = 0
	e.kOn = false
	e.bGate = 0
	e.prevSlide = false
	e.dispStep.Store(-1)
}

func (e *Engine) noise() float64 {
	x := e.ns
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	e.ns = x
	return float64(int32(x)) / 2147483648.0
}

func (e *Engine) barInArr() int {
	b := e.bar
	if b < 0 {
		b = 0
	}
	if e.cprm.Mode == 1 {
		t := e.cprm.BuildBars + e.cprm.DropBars
		if t < 1 {
			t = 1
		}
		return b % t
	}
	if e.loopBars > 0 {
		return b % e.loopBars
	}
	return b % 4
}

func (e *Engine) advance(stepLen, swing float64) {
	e.step++
	if e.step >= 16 {
		e.step = 0
		e.bar++
	}
	e.barIn = e.barInArr()
	build := e.cprm.BuildBars
	if build < 1 {
		build = 1
	}
	e.inBuild = e.cprm.Mode == 1 && e.barIn < build
	e.bs = nil
	e.rBar, e.rLen = e.barIn, build
	e.wetT, e.cutT = 0, 0
	if e.cprm.Mode == 2 && e.csong != nil && len(e.csong.Bars) > 0 {
		b := e.bar
		if b < 0 {
			b = 0
		}
		b %= len(e.csong.Bars)
		e.bs = &e.csong.Bars[b]
		e.barIn = b
		e.inBuild = e.bs.Kind == SecBuild
		e.rBar, e.rLen = e.bs.BarInSec, e.bs.SecLen
		e.wetT, e.cutT = e.bs.Wet, e.bs.Cut
		e.dispKind.Store(int32(e.bs.Kind))
		e.dispSec.Store(int32(e.bs.Sec))
		e.dispSecBar.Store(int32(e.bs.BarInSec))
		e.dispSecLen.Store(int32(e.bs.SecLen))
	}
	e.dispStep.Store(int32(e.step))
	e.dispBar.Store(int32(e.barIn))
	if e.inBuild {
		e.dispDrop.Store(0)
	} else {
		e.dispDrop.Store(1)
	}
	if e.step%2 == 1 && swing >= 1 {
		e.pendStep, e.pendCnt = e.step, swing
	} else {
		e.trigger(e.step, stepLen)
	}
}

// trigger starts every voice that should sound on step s.
func (e *Engine) trigger(s int, stepLen float64) {
	p := &e.cp
	prm := &e.cprm
	mode1 := prm.Mode == 1
	bi := e.barIn
	build := prm.BuildBars
	if build < 1 {
		build = 1
	}
	inBuild := mode1 && bi < build
	lastBuild := inBuild && bi == build-1
	preLast := inBuild && bi == build-2
	phr := bi
	if mode1 && !inBuild {
		phr = bi - build
	}
	fillOK := prm.Fills && !inBuild && phr%4 == 3
	crash := mode1 && bi == build
	if e.bs != nil { // song mode: this bar brings its own pattern and flags
		p = &e.bs.Pat
		inBuild = e.bs.Kind == SecBuild
		lastBuild = inBuild && e.bs.BarInSec == e.bs.SecLen-1
		preLast = inBuild && e.bs.BarInSec == e.bs.SecLen-2
		fillOK = prm.Fills && e.bs.Fill
		crash = e.bs.Crash
	}
	fill := fillOK && s >= 12
	brk := lastBuild && s >= 12 // the little gap right before the drop

	// kick (+ sidechain trigger)
	if p.Kick[s] && !brk {
		e.kOn, e.kT, e.kPh = true, 0, 0
		e.dEnv = 1
	}

	// hats
	pan := 0.25
	if (s/2)%2 == 1 {
		pan = -0.25
	}
	vel := 0.65
	if s%4 == 2 {
		vel = 0.9
	} else if s%2 == 1 {
		vel = 0.55
	}
	if (p.Hat[s] || fill) && !brk {
		e.hOn, e.hT, e.hVel, e.hPan = true, 0, vel, pan
		e.oOn = false // closed hat chokes the open hat
	}
	if p.OHat[s] && !brk {
		e.oOn, e.oT, e.oVel, e.oPan = true, 0, 0.85, -pan
	}

	// clap (+ build-up roll)
	clap, cv := p.Clap[s], 1.0
	if preLast {
		clap = s%2 == 0
		cv = 0.45 + 0.03*float64(s)
	}
	if lastBuild {
		clap = true
		cv = 0.4 + 0.6*float64(s)/15
	}
	if fill && s >= 14 {
		clap, cv = true, 0.8
	}
	if clap {
		e.cOn, e.cT, e.cVel = true, 0, cv
	}

	// perc
	if p.Perc[s] && !brk {
		e.pOn, e.pT, e.pPh = true, 0, 0
		e.pFreq = 260 + 40*float64(s%7)
		e.pVel = 0.8
	}

	// crash on the drop
	if crash && s == 0 {
		e.xOn, e.xT = true, 0
	}

	// bass
	n := p.Bass[s]
	nx := p.Bass[(s+1)%16]
	if inBuild {
		n.On = false
	}
	if n.On {
		freq := 440 * math.Pow(2, (e.rootMidi+float64(n.Semi)-69)/12)
		legato := e.prevSlide && e.bGate > 0
		e.bTarget = freq
		if e.bFreq == 0 {
			e.bFreq = freq
		}
		if legato {
			e.bGlide = 1 - math.Exp(-1/(0.05*e.sr))
		} else {
			e.bFreq = freq
			e.bGlide = 1
			e.bFEnv = 1
			tau := 0.20
			if n.Accent {
				tau = 0.10
			}
			e.fDec = math.Exp(-1 / (tau * e.sr))
		}
		e.bAcc = n.Accent
		hold := 0.55 * stepLen
		if n.Slide && nx.On {
			hold = 1.05 * stepLen
		}
		e.bGate = hold
		e.prevSlide = n.Slide && nx.On
	} else {
		e.prevSlide = false
	}
}

// Render fills L and R with the next len(L) frames of audio.
func (e *Engine) Render(L, R []float32) {
	e.mu.Lock()
	e.cp, e.cprm = e.pat, e.prm
	e.csong = e.song
	e.mu.Unlock()
	prm := &e.cprm
	sr := e.sr

	playing := e.playing.Load()
	if e.resetReq.Swap(false) {
		e.reset()
	}
	if prm.Mode != e.lastMode {
		e.lastMode = prm.Mode
		if playing {
			e.reset()
		}
	}

	bpm := clamp(prm.BPM, 40, 220)
	stepLen := sr * 15 / bpm
	swing := clamp(prm.Swing, 0, 0.45) * stepLen
	e.rootMidi = 33 + math.Round(clamp(prm.Root, 0, 11))
	baseCut := 100 * math.Pow(60, clamp(prm.Cutoff, 0, 1))
	reso := clamp(prm.Reso, 0, 1)
	envMod := clamp(prm.EnvMod, 0, 1)
	kDecay := clamp(prm.KickDecay, 0.08, 1.0)
	kPunch := clamp(prm.KickPunch, 0, 1)
	kDrive := 1 + clamp(prm.Drive, 0, 1)*5
	kDriveNorm := 1 / math.Tanh(kDrive)
	duck := clamp(prm.Duck, 0, 1)
	rv := clamp(prm.Reverb, 0, 1)
	dly := clamp(prm.Delay, 0, 1)
	bassVol := clamp(prm.BassVol, 0, 1)
	hatVol := clamp(prm.HatVol, 0, 1)
	master := clamp(prm.Master, 0, 1)
	dtTarget := math.Min(3*stepLen, float64(len(e.dlL.buf))-4)
	dEnvCoef := math.Exp(-1 / (0.13 * sr))
	const rvFb, rvDamp, dlFb = 0.86, 0.25, 0.5
	build := prm.BuildBars
	if build < 1 {
		build = 1
	}

	for i := range L {
		// ---------------- sequencer ----------------
		if playing {
			e.phase++
			if e.phase >= stepLen {
				e.phase -= stepLen
				if e.phase >= stepLen {
					e.phase = 0
				}
				e.advance(stepLen, swing)
			}
			if e.pendStep >= 0 {
				e.pendCnt--
				if e.pendCnt <= 0 {
					s := e.pendStep
					e.pendStep = -1
					e.trigger(s, stepLen)
				}
			}
		}

		// sidechain envelope
		e.wet += (e.wetT - e.wet) * 6e-5
		e.cutA += (e.cutT - e.cutA) * 6e-5
		e.dEnv *= dEnvCoef
		e.dSm += (1 - duck*e.dEnv - e.dSm) * 0.06

		var dryL, dryR float64
		var hs, os, cs, ps, bs, xs float64

		// ---------------- kick ----------------
		if e.kOn {
			tt := e.kT / sr
			f := 48 + (60+220*kPunch)*math.Exp(-tt/0.038)
			e.kPh += twoPi * f / sr
			if e.kPh > twoPi {
				e.kPh -= twoPi
			}
			amp := math.Exp(-tt * 5 / kDecay)
			k := math.Sin(e.kPh)*amp + e.noise()*math.Exp(-tt/0.0012)*0.3
			k = math.Tanh(k*kDrive) * kDriveNorm * 0.95
			dryL += k
			dryR += k
			e.kT++
			if tt > kDecay*1.5+0.03 {
				e.kOn = false
			}
		}

		// ---------------- closed hat ----------------
		if e.hOn {
			tt := e.hT / sr
			y := e.hp2a.process(e.hp1a.process(e.noise(), e.aHat), e.aHat)
			h := y * math.Exp(-tt/0.022) * e.hVel * 1.5 * hatVol
			dryL += h * (1 - e.hPan)
			dryR += h * (1 + e.hPan)
			hs = h
			e.hT++
			if tt > 0.12 {
				e.hOn = false
			}
		}

		// ---------------- open hat ----------------
		if e.oOn {
			tt := e.oT / sr
			y := e.hp2b.process(e.hp1b.process(e.noise(), e.aOHat), e.aOHat)
			h := y * math.Exp(-tt/0.13) * e.oVel * 1.0 * hatVol
			dryL += h * (1 - e.oPan)
			dryR += h * (1 + e.oPan)
			os = h
			e.oT++
			if tt > 0.9 {
				e.oOn = false
			}
		}

		// ---------------- clap ----------------
		if e.cOn {
			tt := e.cT / sr
			var env float64
			if tt < 0.03 {
				env = math.Exp(-math.Mod(tt, 0.01)/0.0025) * 0.9
			} else {
				env = math.Exp(-(tt - 0.03) / 0.07)
			}
			_, bp, _ := e.cF.process(e.noise(), e.gClap, 0.6)
			c := bp * env * e.cVel * 1.1
			dryL += c
			dryR += c
			cs = c
			e.cT++
			if tt > 0.5 {
				e.cOn = false
			}
		}

		// ---------------- perc ----------------
		if e.pOn {
			tt := e.pT / sr
			f := e.pFreq * (1 + 1.5*math.Exp(-tt/0.02))
			e.pPh += twoPi * f / sr
			if e.pPh > twoPi {
				e.pPh -= twoPi
			}
			pv := math.Sin(e.pPh) * math.Exp(-tt/0.06) * e.pVel * 0.35
			dryL += pv
			dryR += pv
			ps = pv
			e.pT++
			if tt > 0.5 {
				e.pOn = false
			}
		}

		// ---------------- crash ----------------
		if e.xOn {
			tt := e.xT / sr
			y := e.xh2.process(e.xh1.process(e.noise(), e.aCrash), e.aCrash)
			x := y * math.Exp(-tt/0.7) * 0.5
			dryL += x
			dryR += x
			xs = x
			e.xT++
			if tt > 3.5 {
				e.xOn = false
			}
		}

		// ---------------- acid bass ----------------
		if e.bGate > 0 || e.bEnv > 1e-4 {
			if e.bGate > 0 {
				e.bGate--
				e.bEnv += (1 - e.bEnv) * 0.015
			} else {
				e.bEnv *= 0.9988
			}
			e.bFreq += (e.bTarget - e.bFreq) * e.bGlide
			dt := e.bFreq / sr
			e.bPh += dt
			if e.bPh >= 1 {
				e.bPh -= 1
			}
			saw := 2*e.bPh - 1 - polyBLEP(e.bPh, dt)
			e.bSubPh += twoPi * e.bFreq / sr
			if e.bSubPh > twoPi {
				e.bSubPh -= twoPi
			}
			sub := math.Sin(e.bSubPh)

			e.bFEnv *= e.fDec
			amt := envMod * 4.5 * e.bFEnv
			if e.bAcc {
				amt *= 1.3
			}
			cut := math.Min(baseCut*math.Exp2(amt+3*e.cutA), 10000)
			g := 1 - math.Exp(-math.Pi*cut/sr)
			k := 3.9 * reso
			for it := 0; it < 2; it++ { // 2x oversampled ladder filter
				x := math.Tanh(saw*1.4 - k*e.bF[3])
				e.bF[0] += g * (x - e.bF[0])
				e.bF[1] += g * (e.bF[0] - e.bF[1])
				e.bF[2] += g * (e.bF[1] - e.bF[2])
				e.bF[3] += g * (e.bF[2] - e.bF[3])
			}
			gain := bassVol * 0.55
			if e.bAcc {
				gain *= 1.25
			}
			b := (e.bF[3]*(1+0.7*reso) + sub*0.32) * e.bEnv * gain * e.dSm
			dryL += b
			dryR += b
			bs = b
		}

		// ---------------- riser (build-up only) ----------------
		if playing && e.inBuild {
			p := (float64(e.rBar*16+e.step) + e.phase/stepLen) / float64(max(e.rLen, 1)*16)
			p = clamp(p, 0, 1)
			fc := 250 * math.Pow(28, p)
			g := math.Tan(math.Pi * fc / sr)
			_, _, hpn := e.rF.process(e.noise(), g, 0.9)
			e.rPh += twoPi * 180 * math.Pow(8, p) / sr
			if e.rPh > twoPi {
				e.rPh -= twoPi
			}
			r := (hpn*0.30 + math.Sin(e.rPh)*0.07) * p * p
			dryL += r
			dryR += r
			xs += r * 0.5
		}

		// ---------------- effects ----------------
		rvIn := (cs*0.9 + hs*0.3 + os*0.5 + ps*0.8 + bs*0.12 + xs*0.5) * rv * (1 + 1.5*e.wet)
		dlIn := (cs*0.5 + hs*0.45 + os*0.3 + ps*0.8 + bs*0.3) * dly * (1 + 0.8*e.wet)

		in := rvIn * 0.18
		var rl, rr float64
		for j := range e.combL {
			rl += e.combL[j].process(in, rvFb, rvDamp)
			rr += e.combR[j].process(in, rvFb, rvDamp)
		}
		for j := range e.apL {
			rl = e.apL[j].process(rl)
			rr = e.apR[j].process(rr)
		}
		rvGain := 1 - (1-e.dSm)*0.8
		rl *= rvGain
		rr *= rvGain

		e.dlTime += (dtTarget - e.dlTime) * 0.0005
		yl := e.dlL.read(e.dlTime)
		yr := e.dlR.read(e.dlTime)
		e.dlLP[0] += 0.35 * (yr - e.dlLP[0])
		e.dlLP[1] += 0.35 * (yl - e.dlLP[1])
		e.dlL.write(dlIn + e.dlLP[0]*dlFb)
		e.dlR.write(e.dlLP[1] * dlFb)

		// ---------------- master ----------------
		xL := (dryL + rl + yl*0.8) * master
		xR := (dryR + rr + yr*0.8) * master
		oL := xL - e.dcXL + 0.995*e.dcYL
		e.dcXL, e.dcYL = xL, oL
		oR := xR - e.dcXR + 0.995*e.dcYR
		e.dcXR, e.dcYR = xR, oR
		L[i] = float32(math.Tanh(oL))
		R[i] = float32(math.Tanh(oR))
	}

	e.scopeMu.Lock()
	for i := range L {
		e.scope[e.scopePos] = (L[i] + R[i]) * 0.5
		e.scopePos++
		if e.scopePos >= len(e.scope) {
			e.scopePos = 0
		}
	}
	e.scopeMu.Unlock()
}
