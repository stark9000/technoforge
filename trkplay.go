// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// trkplay.go - renders a tracker module (XM / MOD) to stereo audio.
//
// It follows FastTracker 2 / ProTracker behaviour for the things that shape
// the sound: instruments with volume and pan envelopes, fadeout, auto
// vibrato, the volume column and the usual effect set (arpeggio, slides,
// tone portamento, vibrato, tremolo, sample offset, retrigger, note cut and
// delay, pattern loop / break / jump, speed and tempo, global volume ...).

import (
	"math"
)

type trkVoice struct {
	inst   *trkInst
	instNo int
	smp    *trkSample
	active bool
	pos    float64
	dir    float64
	period float64
	target float64
	note   int // 0-based note including the relative note
	vol    int
	pan    int
	keyOn  bool
	fade   int
	vTick  int
	pTick  int

	portaUp, portaDn, tonePorta    int
	vibSpd, vibDep, vibPos         int
	vibWave, tremWave              int
	tremSpd, tremDep, tremPos      int
	volSlide, panSlide, sOffset    int
	arp                            int
	retrigX, retrigY, retrigCnt    int
	avPos, avCount                 int
	fineUp, fineDn, fineVU, fineVD int
	cutTick, delayTick             int
	delayNote                      trkNote
	vsMem                          int

	gotNote bool // a note was (re)triggered this row

	outFreq, outVol, outPan float64
}

type trkPlayer struct {
	m         *trkModule
	sr        float64
	ch        []trkVoice
	speed     int
	bpm       int
	gvol      int
	gvolSlide int
	order     int
	row       int

	patDelay int
	loopRow  []int
	loopCnt  []int

	jumpOrder int // -1 none
	breakRow  int // -1 none
	nextLoop  int // row to jump to for E6x, -1 none

	visited  map[int]bool
	noCheck  bool
	ncOrder  int
	ncRow    int
	finished bool

	outL, outR []float32
}

var trkSine [64]float64

func init() {
	for i := range trkSine {
		trkSine[i] = math.Sin(2 * math.Pi * float64(i) / 64)
	}
}

func (p *trkPlayer) freqOf(period float64) float64 {
	if p.m.Amiga {
		if period < 1 {
			period = 1
		}
		return 7093789.2 / (2 * period)
	}
	return 8363 * math.Exp2((4608-period)/768)
}

func (p *trkPlayer) clampPeriod(v float64) float64 {
	if p.m.Amiga {
		return math.Max(113, math.Min(856, v))
	}
	return math.Max(1, math.Min(7680, v))
}

func (p *trkPlayer) periodFor(v *trkVoice, note int) float64 {
	if p.m.Amiga {
		idx := note - (modNoteBase - 1)
		for idx < 0 {
			idx += 12
		}
		for idx > 35 {
			idx -= 12
		}
		per := float64(modPeriods[idx])
		if v.smp != nil {
			per *= math.Exp2(-float64(v.smp.Finetune) / 16 / 96)
		}
		return per
	}
	ft := 0.0
	if v.smp != nil {
		ft = float64(v.smp.Finetune)
	}
	return 7680 - float64(note)*64 - ft/2
}

func wave(kind, pos int) float64 {
	pos &= 63
	switch kind & 3 {
	case 1: // ramp down
		return float64(32-pos) / 32
	case 2: // square
		if pos < 32 {
			return 1
		}
		return -1
	}
	return trkSine[pos]
}

// ---------------------------------------------------------------- envelopes

func envValue(e *trkEnv, tick int) float64 {
	n := len(e.Pts)
	if n == 0 {
		return 64
	}
	if tick <= int(e.Pts[0][0]) {
		return float64(e.Pts[0][1])
	}
	for i := 1; i < n; i++ {
		x0, y0 := int(e.Pts[i-1][0]), float64(e.Pts[i-1][1])
		x1, y1 := int(e.Pts[i][0]), float64(e.Pts[i][1])
		if tick < x1 {
			if x1 == x0 {
				return y1
			}
			return y0 + (y1-y0)*float64(tick-x0)/float64(x1-x0)
		}
	}
	return float64(e.Pts[n-1][1])
}

func (p *trkPlayer) stepEnv(e *trkEnv, tick int, keyOn bool) int {
	n := len(e.Pts)
	if !e.On || n == 0 {
		return tick
	}
	if e.Sustain && keyOn && int(e.SustPt) < n && tick >= int(e.Pts[e.SustPt][0]) {
		return int(e.Pts[e.SustPt][0])
	}
	tick++
	if e.Loop && int(e.LoopEnd) < n && int(e.LoopStart) < n && tick >= int(e.Pts[e.LoopEnd][0]) {
		tick = int(e.Pts[e.LoopStart][0])
	}
	return tick
}

// ---------------------------------------------------------------- notes

func (p *trkPlayer) setInstrument(v *trkVoice, instNo int) {
	if instNo < 1 || instNo > len(p.m.Insts) {
		return
	}
	v.instNo = instNo
	v.inst = &p.m.Insts[instNo-1]
}

func (p *trkPlayer) resetVoiceFromSample(v *trkVoice) {
	if v.smp != nil {
		v.vol = int(v.smp.Vol)
		if p.m.Format == "XM" {
			v.pan = int(v.smp.Pan)
		}
	}
	v.fade = 32768
	v.vTick, v.pTick = 0, 0
	v.keyOn = true
	v.avCount, v.avPos = 0, 0
}

func (p *trkPlayer) trigger(v *trkVoice, c trkNote, ci int) {
	hasPorta := c.Eff == 3 || c.Eff == 5 || (c.Vol >= 0xF0)
	if c.Inst != 0 && int(c.Inst) <= len(p.m.Insts) {
		p.setInstrument(v, int(c.Inst))
		if c.Note == 0 || c.Note == 97 {
			// instrument number alone re-reads volume/pan and restarts envelopes
			if v.smp != nil || v.inst != nil {
				if s := p.sampleFor(v, v.note); s != nil {
					v.smp = s
				}
				p.resetVoiceFromSample(v)
			}
		}
	}
	if c.Note == 97 {
		v.keyOn = false
		if v.inst != nil && !v.inst.VolEnv.On {
			v.vol = 0
		}
		return
	}
	if c.Note == 0 || c.Note > 96 {
		return
	}
	if v.inst == nil {
		return
	}
	note := int(c.Note) - 1
	s := p.sampleFor(v, note)
	if s == nil {
		return
	}
	n := note + int(s.RelNote)
	if n < 0 {
		n = 0
	}
	if n > 118 {
		n = 118
	}
	if hasPorta {
		v.target = p.periodFor(&trkVoice{smp: s}, n)
		if !v.active && v.smp == nil {
			v.smp = s
		}
		if c.Inst != 0 {
			p.resetVoiceFromSample(v)
		}
		return
	}
	v.smp = s
	v.note = n
	v.period = p.periodFor(v, n)
	v.target = v.period
	v.pos, v.dir = 0, 1
	v.active = len(s.Data) > 0
	v.gotNote = true
	if c.Inst != 0 {
		p.resetVoiceFromSample(v)
	}
	v.fade = 32768
	v.vTick, v.pTick = 0, 0
	v.keyOn = true
	v.avCount, v.avPos = 0, 0
	if v.vibWave&4 == 0 {
		v.vibPos = 0
	}
	if v.tremWave&4 == 0 {
		v.tremPos = 0
	}
	_ = ci
}

func (p *trkPlayer) sampleFor(v *trkVoice, note int) *trkSample {
	in := v.inst
	if in == nil || len(in.Samples) == 0 {
		return nil
	}
	if note < 0 {
		note = 0
	}
	if note > 95 {
		note = 95
	}
	i := int(in.Keymap[note])
	if p.m.Format == "MOD" || i >= len(in.Samples) {
		i = 0
	}
	return &in.Samples[i]
}

// ---------------------------------------------------------------- rows

func (p *trkPlayer) processRow() {
	pt := &p.m.Patterns[p.m.Orders[p.order]]
	p.jumpOrder, p.breakRow, p.nextLoop = -1, -1, -1
	cells := pt.Cells[p.row]
	for ci := range p.ch {
		v := &p.ch[ci]
		c := cells[ci]
		v.gotNote = false
		v.cutTick, v.delayTick = -1, -1
		v.arp = 0
		v.volSlide, v.panSlide = 0, 0

		// note delay is decided before the note is played
		if c.Eff == 14 && c.Par>>4 == 0xD && c.Par&15 > 0 {
			v.delayTick = int(c.Par & 15)
			v.delayNote = c
			p.rowEffect(v, c, ci, true)
			continue
		}
		p.trigger(v, c, ci)
		p.rowEffect(v, c, ci, false)
	}
}

func lo(b uint8) int { return int(b & 15) }
func hi(b uint8) int { return int(b >> 4) }

func (p *trkPlayer) rowEffect(v *trkVoice, c trkNote, ci int, delayed bool) {
	// ---- XM volume column
	vc := int(c.Vol)
	switch {
	case vc >= 0x10 && vc <= 0x50:
		if !delayed {
			v.vol = vc - 0x10
		}
	case vc >= 0x60 && vc <= 0x6F:
		v.volSlide = -(vc & 15)
	case vc >= 0x70 && vc <= 0x7F:
		v.volSlide = vc & 15
	case vc >= 0x80 && vc <= 0x8F:
		v.vol = clampInt(v.vol-(vc&15), 0, 64)
	case vc >= 0x90 && vc <= 0x9F:
		v.vol = clampInt(v.vol+(vc&15), 0, 64)
	case vc >= 0xA0 && vc <= 0xAF:
		if vc&15 != 0 {
			v.vibSpd = vc & 15
		}
	case vc >= 0xB0 && vc <= 0xBF:
		if vc&15 != 0 {
			v.vibDep = vc & 15
		}
	case vc >= 0xC0 && vc <= 0xCF:
		v.pan = (vc & 15) * 17
	case vc >= 0xD0 && vc <= 0xDF:
		v.panSlide = -(vc & 15)
	case vc >= 0xE0 && vc <= 0xEF:
		v.panSlide = vc & 15
	case vc >= 0xF0:
		if vc&15 != 0 {
			v.tonePorta = (vc & 15) * 16
		}
	}

	par := int(c.Par)
	switch c.Eff {
	case 0:
		if par != 0 {
			v.arp = par
		}
	case 1:
		if par != 0 {
			v.portaUp = par
		}
	case 2:
		if par != 0 {
			v.portaDn = par
		}
	case 3:
		if par != 0 {
			v.tonePorta = par
		}
	case 4:
		if hi(c.Par) != 0 {
			v.vibSpd = hi(c.Par)
		}
		if lo(c.Par) != 0 {
			v.vibDep = lo(c.Par)
		}
	case 5, 6, 10:
		if par != 0 {
			v.vsMem = slideVal(c.Par)
		}
		v.volSlide = v.vsMem
	case 7:
		if hi(c.Par) != 0 {
			v.tremSpd = hi(c.Par)
		}
		if lo(c.Par) != 0 {
			v.tremDep = lo(c.Par)
		}
	case 8:
		v.pan = par
	case 9:
		if par != 0 {
			v.sOffset = par
		}
		if v.gotNote && v.smp != nil {
			v.pos = float64(v.sOffset * 256)
			if int(v.pos) >= len(v.smp.Data) {
				v.active = false
			}
		}
	case 11:
		p.jumpOrder = par
	case 12:
		v.vol = clampInt(par, 0, 64)
	case 13:
		p.breakRow = hi(c.Par)*10 + lo(c.Par)
	case 14:
		p.extended(v, c, ci)
	case 15:
		if par == 0 {
			break
		}
		if par < 32 {
			p.speed = par
		} else {
			p.bpm = par
		}
	case 16:
		p.gvol = clampInt(par, 0, 64)
	case 17:
		if par != 0 {
			p.gvolSlide = slideVal(c.Par)
		}
	case 20:
		v.keyOn = false
		if v.inst != nil && !v.inst.VolEnv.On {
			v.vol = 0
		}
	case 25:
		if par != 0 {
			v.panSlide = slideVal(c.Par)
		}
	case 27:
		if hi(c.Par) != 0 {
			v.retrigX = hi(c.Par)
		}
		if lo(c.Par) != 0 {
			v.retrigY = lo(c.Par)
		}
	case 33:
		switch hi(c.Par) {
		case 1:
			v.period = p.clampPeriod(v.period - float64(lo(c.Par)))
		case 2:
			v.period = p.clampPeriod(v.period + float64(lo(c.Par)))
		}
	}
}

func slideVal(b uint8) int {
	if b>>4 != 0 {
		return int(b >> 4)
	}
	return -int(b & 15)
}

func (p *trkPlayer) extended(v *trkVoice, c trkNote, ci int) {
	x := lo(c.Par)
	switch hi(c.Par) {
	case 1: // fine porta up
		if x != 0 {
			v.fineUp = x
		}
		mul := 4.0
		if p.m.Amiga {
			mul = 1
		}
		v.period = p.clampPeriod(v.period - float64(v.fineUp)*mul)
	case 2:
		if x != 0 {
			v.fineDn = x
		}
		mul := 4.0
		if p.m.Amiga {
			mul = 1
		}
		v.period = p.clampPeriod(v.period + float64(v.fineDn)*mul)
	case 4:
		v.vibWave = x
	case 5:
		if v.smp != nil {
			v.smp.Finetune = int8((x - 8) * 16)
		}
	case 6:
		if x == 0 {
			p.loopRow[ci%1] = p.row // single shared loop point (rarely differs per channel)
		} else {
			if p.loopCnt[0] == 0 {
				p.loopCnt[0] = x
			} else {
				p.loopCnt[0]--
			}
			if p.loopCnt[0] > 0 {
				p.nextLoop = p.loopRow[0]
			}
		}
	case 7:
		v.tremWave = x
	case 8:
		v.pan = x * 17
	case 9:
		v.retrigX = x
		v.retrigY = 0
	case 10:
		if x != 0 {
			v.fineVU = x
		}
		v.vol = clampInt(v.vol+v.fineVU, 0, 64)
	case 11:
		if x != 0 {
			v.fineVD = x
		}
		v.vol = clampInt(v.vol-v.fineVD, 0, 64)
	case 12:
		v.cutTick = x
		if x == 0 {
			v.vol = 0
		}
	case 14:
		if p.patDelay == 0 {
			p.patDelay = x
		}
	}
}

// ---------------------------------------------------------------- ticks

func (p *trkPlayer) tickEffects(tick int) {
	pt := &p.m.Patterns[p.m.Orders[p.order]]
	cells := pt.Cells[p.row]
	for ci := range p.ch {
		v := &p.ch[ci]
		c := cells[ci]
		if v.delayTick == tick {
			p.trigger(v, v.delayNote, ci)
			p.rowEffect(v, v.delayNote, ci, false)
			c = v.delayNote
		}
		if tick == v.cutTick {
			v.vol = 0
		}
		// volume slides (also from the volume column)
		if v.volSlide != 0 {
			v.vol = clampInt(v.vol+v.volSlide, 0, 64)
		}
		if v.panSlide != 0 {
			v.pan = clampInt(v.pan+v.panSlide, 0, 255)
		}
		mul := 4.0
		if p.m.Amiga {
			mul = 1
		}
		vc := int(c.Vol)
		switch c.Eff {
		case 1:
			v.period = p.clampPeriod(v.period - float64(v.portaUp)*mul)
		case 2:
			v.period = p.clampPeriod(v.period + float64(v.portaDn)*mul)
		case 0:
			// arpeggio handled when computing the output frequency
		case 3, 5:
			p.slideToTarget(v, mul)
		case 4, 6:
			v.vibPos = (v.vibPos + v.vibSpd) & 63
		case 7:
			v.tremPos = (v.tremPos + v.tremSpd) & 63
		case 17:
			p.gvol = clampInt(p.gvol+p.gvolSlide, 0, 64)
		case 27:
			if v.retrigX > 0 && tick%v.retrigX == 0 {
				v.pos, v.dir = 0, 1
				switch v.retrigY {
				case 1:
					v.vol--
				case 2:
					v.vol -= 2
				case 3:
					v.vol -= 4
				case 4:
					v.vol -= 8
				case 5:
					v.vol -= 16
				case 6:
					v.vol = v.vol * 2 / 3
				case 7:
					v.vol /= 2
				case 9:
					v.vol++
				case 10:
					v.vol += 2
				case 11:
					v.vol += 4
				case 12:
					v.vol += 8
				case 13:
					v.vol += 16
				case 14:
					v.vol = v.vol * 3 / 2
				case 15:
					v.vol *= 2
				}
				v.vol = clampInt(v.vol, 0, 64)
			}
		case 14:
			if hi(c.Par) == 9 && lo(c.Par) > 0 && tick%lo(c.Par) == 0 {
				v.pos, v.dir = 0, 1
			}
		}
		if vc >= 0xF0 {
			p.slideToTarget(v, mul)
		}
		if vc >= 0xB0 && vc <= 0xBF {
			v.vibPos = (v.vibPos + v.vibSpd) & 63
		}
		// instrument envelopes / fadeout
		if v.inst != nil && p.m.Format == "XM" {
			v.vTick = p.stepEnv(&v.inst.VolEnv, v.vTick, v.keyOn)
			v.pTick = p.stepEnv(&v.inst.PanEnv, v.pTick, v.keyOn)
			if !v.keyOn && v.inst.Fadeout > 0 {
				v.fade -= int(v.inst.Fadeout)
				if v.fade < 0 {
					v.fade = 0
				}
			}
			if !v.keyOn && !v.inst.VolEnv.On && v.inst.Fadeout == 0 {
				// key off without envelope/fadeout: FT2 keeps the volume at 0 already
			}
			v.avCount++
		}
	}
}

func (p *trkPlayer) slideToTarget(v *trkVoice, mul float64) {
	step := float64(v.tonePorta) * mul
	if v.period > v.target {
		v.period = math.Max(v.target, v.period-step)
	} else if v.period < v.target {
		v.period = math.Min(v.target, v.period+step)
	}
}

// computeOutputs turns the voice state into frequency / volume / pan for the tick.
func (p *trkPlayer) computeOutputs(tick int) {
	pt := &p.m.Patterns[p.m.Orders[p.order]]
	cells := pt.Cells[p.row]
	for ci := range p.ch {
		v := &p.ch[ci]
		if !v.active || v.smp == nil {
			continue
		}
		c := cells[ci]
		period := v.period
		// arpeggio
		if c.Eff == 0 && c.Par != 0 && !(v.delayTick > 0 && tick < v.delayTick) {
			off := 0
			switch tick % 3 {
			case 1:
				off = hi(c.Par)
			case 2:
				off = lo(c.Par)
			}
			if off != 0 {
				if p.m.Amiga {
					period = period / math.Exp2(float64(off)/12)
				} else {
					period -= float64(off) * 64
				}
			}
		}
		// vibrato
		if c.Eff == 4 || c.Eff == 6 || (c.Vol >= 0xB0 && c.Vol <= 0xBF) {
			d := wave(v.vibWave, v.vibPos) * float64(v.vibDep)
			if p.m.Amiga {
				period += d * 2 / 8 * 1.0
			} else {
				period += d * 2
			}
		}
		// XM auto vibrato
		if p.m.Format == "XM" && v.inst != nil && v.inst.VibDepth > 0 {
			amp := float64(v.inst.VibDepth)
			if v.inst.VibSweep > 0 {
				amp = math.Min(amp, amp*float64(v.avCount)/float64(v.inst.VibSweep))
			}
			v.avPos = (v.avPos + int(v.inst.VibRate)) & 255
			var w float64
			switch v.inst.VibType {
			case 1:
				w = 1
				if v.avPos >= 128 {
					w = -1
				}
			case 2:
				w = float64(128-v.avPos) / 128
			case 3:
				w = float64(v.avPos-128) / 128
			default:
				w = math.Sin(2 * math.Pi * float64(v.avPos) / 256)
			}
			period += w * amp * 0.5
		}
		period = p.clampPeriod(period)
		v.outFreq = p.freqOf(period)

		vol := float64(v.vol)
		if c.Eff == 7 {
			vol += wave(v.tremWave, v.tremPos) * float64(v.tremDep) * 2
		}
		vol = math.Max(0, math.Min(64, vol)) / 64
		pan := float64(v.pan)
		if p.m.Format == "XM" && v.inst != nil {
			if v.inst.VolEnv.On {
				vol *= envValue(&v.inst.VolEnv, v.vTick) / 64
			}
			vol *= float64(v.fade) / 32768
			if v.inst.PanEnv.On {
				pe := envValue(&v.inst.PanEnv, v.pTick)
				pan += (pe - 32) * (128 - math.Abs(pan-128)) / 32
			}
		}
		v.outVol = vol * float64(p.gvol) / 64
		v.outPan = math.Max(0, math.Min(255, pan)) / 255
	}
}

func (p *trkPlayer) mixTick(n int) {
	base := len(p.outL)
	p.outL = append(p.outL, make([]float32, n)...)
	p.outR = append(p.outR, make([]float32, n)...)
	for ci := range p.ch {
		v := &p.ch[ci]
		if !v.active || v.smp == nil || v.outVol <= 0 {
			continue
		}
		s := v.smp
		data := s.Data
		ln := len(data)
		step := v.outFreq / p.sr
		gl := float32(v.outVol * (1 - v.outPan) * 0.5)
		gr := float32(v.outVol * v.outPan * 0.5)
		loopEnd := s.LoopStart + s.LoopLen
		for i := 0; i < n; i++ {
			idx := int(v.pos)
			if idx < 0 || idx >= ln {
				v.active = false
				break
			}
			frac := float32(v.pos - float64(idx))
			s0 := float32(data[idx])
			var s1 float32
			if idx+1 < ln && !(s.Loop == 1 && idx+1 >= loopEnd) {
				s1 = float32(data[idx+1])
			} else if s.Loop == 1 && idx+1 >= loopEnd {
				s1 = float32(data[s.LoopStart])
			} else {
				s1 = s0
			}
			sm := (s0 + (s1-s0)*frac) * (1.0 / 32768)
			p.outL[base+i] += sm * gl
			p.outR[base+i] += sm * gr
			v.pos += step * v.dir
			switch s.Loop {
			case 1:
				if v.pos >= float64(loopEnd) {
					v.pos = float64(s.LoopStart) + math.Mod(v.pos-float64(loopEnd), float64(s.LoopLen))
				}
			case 2:
				if v.dir > 0 && v.pos >= float64(loopEnd) {
					v.pos = 2*float64(loopEnd) - v.pos
					v.dir = -1
				} else if v.dir < 0 && v.pos < float64(s.LoopStart) {
					v.pos = 2*float64(s.LoopStart) - v.pos
					v.dir = 1
				}
			default:
				if v.pos >= float64(ln) {
					v.active = false
				}
			}
			if !v.active {
				break
			}
		}
	}
}

// ---------------------------------------------------------------- driver

func (p *trkPlayer) init() {
	m := p.m
	p.ch = make([]trkVoice, m.Channels)
	p.speed, p.bpm = max(m.Speed, 1), m.BPM
	if p.bpm < 32 {
		p.bpm = 125
	}
	p.gvol = 64
	p.loopRow = make([]int, 1)
	p.loopCnt = make([]int, 1)
	p.visited = map[int]bool{}
	for i := range p.ch {
		v := &p.ch[i]
		v.dir = 1
		v.pan = 128
		v.cutTick, v.delayTick = -1, -1
		if m.Format == "MOD" {
			if i%4 == 0 || i%4 == 3 {
				v.pan = 48
			} else {
				v.pan = 208
			}
		}
	}
}

// RenderModule plays the module once through and returns stereo audio.
// maxSeconds stops very long (or endlessly looping) songs.
func RenderModule(m *trkModule, sr float64, maxSeconds float64) (l, r []float32) {
	p := &trkPlayer{m: m, sr: sr}
	if len(m.Orders) == 0 || len(m.Patterns) == 0 {
		return nil, nil
	}
	p.init()
	maxSamples := int(maxSeconds * sr)
	for p.order < len(m.Orders) && len(p.outL) < maxSamples {
		pi := m.Orders[p.order]
		if pi >= len(m.Patterns) { // pattern missing: skip it
			p.order++
			p.row = 0
			continue
		}
		key := p.order*1024 + p.row
		if p.visited[key] && !p.noCheck {
			break
		}
		p.visited[key] = true
		if p.noCheck && (p.order != p.ncOrder || p.row > p.ncRow) {
			p.noCheck = false
		}

		p.processRow()
		ticks := p.speed * (1 + p.patDelay)
		for t := 0; t < ticks; t++ {
			if t > 0 {
				p.tickEffects(t)
			}
			p.computeOutputs(t)
			spt := int(sr * 2.5 / float64(p.bpm))
			p.mixTick(spt)
		}
		p.patDelay = 0

		// where next?
		rows := m.Patterns[pi].Rows
		nextOrder, nextRow := p.order, p.row+1
		switch {
		case p.nextLoop >= 0:
			nextRow = p.nextLoop
			p.noCheck, p.ncOrder, p.ncRow = true, p.order, p.row
		case p.jumpOrder >= 0:
			nextOrder = p.jumpOrder
			nextRow = 0
			if p.breakRow >= 0 {
				nextRow = p.breakRow
			}
			p.loopCnt[0], p.loopRow[0] = 0, 0
		case p.breakRow >= 0:
			nextOrder = p.order + 1
			nextRow = p.breakRow
			p.loopCnt[0], p.loopRow[0] = 0, 0
		case nextRow >= rows:
			nextOrder = p.order + 1
			nextRow = 0
			p.loopCnt[0], p.loopRow[0] = 0, 0
		}
		if nextOrder != p.order && nextOrder < len(m.Orders) {
			if np := m.Orders[nextOrder]; np < len(m.Patterns) && nextRow >= m.Patterns[np].Rows {
				nextRow = 0
			}
		}
		p.order, p.row = nextOrder, nextRow
	}
	// let the last notes ring out briefly
	p.mixTick(int(sr * 0.25))
	return p.outL, p.outR
}
