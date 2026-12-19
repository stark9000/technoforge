// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// learn.go - learns a small "groove profile" from tracker modules
// (.mod / .xm / .it) and turns it into new patterns.
//
// Only statistics are kept (which 16th steps kick / clap / hat / bass use,
// which bass intervals appear, tempo ...). No notes, samples or music are
// stored, so learned_style.json is tiny and contains no one's tune.
//
// Flow:  bytes -> module (parse*) -> Profile (analyze) -> Pattern (GenerateLearned)

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
)

// ---------------------------------------------------------------------
// profile + library
// ---------------------------------------------------------------------

// Profile is the learned feel of one song. The [16] arrays are the chance
// (0..1) that the instrument plays on each 16th step of a bar.
type Profile struct {
	Name     string      `json:"name"`
	BPM      float64     `json:"bpm"`
	Bars     int         `json:"bars"`
	Kick     [16]float64 `json:"kick"`
	Clap     [16]float64 `json:"clap"`
	Hat      [16]float64 `json:"hat"`
	OHat     [16]float64 `json:"ohat"`
	Perc     [16]float64 `json:"perc"`
	Bass     [16]float64 `json:"bass"`
	BassSemi [25]float64 `json:"bass_semi"` // how often each interval above the tonic is used
	Accent   float64     `json:"accent"`
	Slide    float64     `json:"slide"`
}

func sum16(a *[16]float64) float64 {
	s := 0.0
	for _, v := range a {
		s += v
	}
	return s
}

// usable = has a real beat or bass line to copy from.
func (p *Profile) usable() bool {
	return p != nil && p.Bars > 0 && sum16(&p.Kick)+sum16(&p.Bass) >= 1
}

type Library struct {
	Songs []*Profile `json:"songs"`
}

func LoadLibrary(path string) (*Library, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lib Library
	if err := json.Unmarshal(b, &lib); err != nil {
		return nil, err
	}
	return &lib, nil
}

func (l *Library) Save(path string) error {
	b, err := json.MarshalIndent(l, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func (l *Library) Usable() []*Profile {
	var out []*Profile
	for _, s := range l.Songs {
		if s.usable() {
			out = append(out, s)
		}
	}
	return out
}

// Pick chooses a song from the seed (same seed = same song). With blend > 0
// a second song is mixed in: blend is the share of the second one (0..0.5).
func (l *Library) Pick(seed int64, blend float64) *Profile {
	u := l.Usable()
	if len(u) == 0 {
		return nil
	}
	r := rand.New(rand.NewSource(seed*31 + 7))
	ia := r.Intn(len(u))
	if blend <= 0 || len(u) == 1 {
		return u[ia]
	}
	ib := (ia + 1 + r.Intn(len(u)-1)) % len(u)
	return mixProfiles(u[ia], u[ib], math.Min(blend, 0.5))
}

func mixProfiles(a, b *Profile, w float64) *Profile {
	o := &Profile{
		Name:   a.Name + " x " + b.Name,
		BPM:    math.Round(a.BPM*(1-w) + b.BPM*w),
		Bars:   a.Bars,
		Accent: a.Accent*(1-w) + b.Accent*w,
		Slide:  a.Slide*(1-w) + b.Slide*w,
	}
	if b.Bars < o.Bars {
		o.Bars = b.Bars
	}
	for i := 0; i < 16; i++ {
		o.Kick[i] = a.Kick[i]*(1-w) + b.Kick[i]*w
		o.Clap[i] = a.Clap[i]*(1-w) + b.Clap[i]*w
		o.Hat[i] = a.Hat[i]*(1-w) + b.Hat[i]*w
		o.OHat[i] = a.OHat[i]*(1-w) + b.OHat[i]*w
		o.Perc[i] = a.Perc[i]*(1-w) + b.Perc[i]*w
		o.Bass[i] = a.Bass[i]*(1-w) + b.Bass[i]*w
	}
	for i := range o.BassSemi {
		o.BassSemi[i] = a.BassSemi[i]*(1-w) + b.BassSemi[i]*w
	}
	return o
}

func isModuleFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xm", ".mod", ".it":
		return true
	}
	return false
}

// ---------------------------------------------------------------------
// pattern generator
// ---------------------------------------------------------------------

// GenerateLearned builds one bar that "plays like" the profile.
// Same profile + same seed = same pattern.
func GenerateLearned(pr *Profile, seed int64) Pattern {
	r := rand.New(rand.NewSource(seed*7919 + 424243))
	var p Pattern

	fill := func(dst *[16]bool, prob *[16]float64) int {
		n := 0
		for s := 0; s < 16; s++ {
			if r.Float64() < prob[s] {
				dst[s] = true
				n++
			}
		}
		return n
	}
	if fill(&p.Kick, &pr.Kick) < 2 {
		for _, s := range kickSteps {
			p.Kick[s] = true
		}
	}
	if fill(&p.Clap, &pr.Clap) == 0 {
		p.Clap[4], p.Clap[12] = true, true
	}
	fill(&p.Hat, &pr.Hat)
	fill(&p.OHat, &pr.OHat)
	fill(&p.Perc, &pr.Perc)

	total := 0.0
	for _, v := range pr.BassSemi {
		total += v
	}
	pickSemi := func() int {
		if total <= 0 {
			return 0
		}
		x := r.Float64() * total
		for i, v := range pr.BassSemi {
			x -= v
			if x <= 0 {
				return i
			}
		}
		return 0
	}
	for s := 0; s < 16; s++ {
		if r.Float64() < pr.Bass[s] {
			p.Bass[s] = Note{On: true, Semi: pickSemi(), Accent: r.Float64() < pr.Accent, Slide: r.Float64() < pr.Slide}
		}
	}

	// same safety rules as the built-in styles
	for s := 0; s < 16; s++ {
		if p.Bass[s].Slide && !p.Bass[(s+1)%16].On {
			p.Bass[s].Slide = false
		}
	}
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

// ---------------------------------------------------------------------
// module model (what all three parsers produce)
// ---------------------------------------------------------------------

type cell struct {
	note  int // MIDI-style note, -1 = none (only the pitch class and intervals matter)
	ins   int // instrument/sample number, 0 = none
	vol   int // 0..64, -1 = none
	porta bool
	speed int // set-speed command, 0 = none
	tempo int // set-BPM command, 0 = none
}

var emptyCell = cell{note: -1, vol: -1}

type voice struct {
	name   string
	data   []float32 // first few thousand frames, mono, -1..1 (may be empty)
	length int       // full length in frames
	loop   bool
}

type module struct {
	order  []int
	pats   [][][]cell // pattern -> row -> channel
	speed  int
	tempo  int
	voices map[int]*voice
}

var errBadModule = errors.New("not a readable tracker module")

const analysisFrames = 4096

func rd8(b []byte, o int) int {
	if o < 0 || o >= len(b) {
		return 0
	}
	return int(b[o])
}
func rd16(b []byte, o int) int   { return rd8(b, o) | rd8(b, o+1)<<8 }
func rd32(b []byte, o int) int   { return rd16(b, o) | rd16(b, o+2)<<16 }
func rdBE16(b []byte, o int) int { return rd8(b, o)<<8 | rd8(b, o+1) }

func rdStr(b []byte, o, n int) string {
	if o < 0 || o >= len(b) {
		return ""
	}
	e := o + n
	if e > len(b) {
		e = len(b)
	}
	out := make([]byte, 0, n)
	for _, c := range b[o:e] {
		if c == 0 {
			break
		}
		out = append(out, c)
	}
	return string(out)
}

func s8(v int) int  { return int(int8(v)) }
func s16(v int) int { return int(int16(v)) }

// ---------------------------------------------------------------------
// MOD
// ---------------------------------------------------------------------

func parseMOD(b []byte) (*module, error) {
	if len(b) < 1084 {
		return nil, errBadModule
	}
	sig := string(b[1080:1084])
	ch := 0
	switch {
	case sig == "M.K." || sig == "M!K!" || sig == "FLT4" || sig == "4CHN":
		ch = 4
	case sig == "6CHN":
		ch = 6
	case sig == "8CHN" || sig == "OCTA" || sig == "CD81" || sig == "FLT8":
		ch = 8
	case sig[1:] == "CHN" && sig[0] >= '1' && sig[0] <= '9':
		ch = int(sig[0] - '0')
	case sig[2:] == "CH" && sig[0] >= '0' && sig[0] <= '9' && sig[1] >= '0' && sig[1] <= '9':
		ch = int(sig[0]-'0')*10 + int(sig[1]-'0')
	}
	if ch < 1 || ch > 32 {
		return nil, errBadModule
	}

	m := &module{speed: 6, tempo: 125, voices: map[int]*voice{}}
	type smp struct {
		name string
		n    int
		loop bool
	}
	var smps [31]smp
	for i := range smps {
		o := 20 + i*30
		smps[i] = smp{name: rdStr(b, o, 22), n: rdBE16(b, o+22) * 2, loop: rdBE16(b, o+28)*2 > 2}
	}
	songLen := rd8(b, 950)
	if songLen < 1 || songLen > 128 {
		songLen = 128
	}
	nPat := 0
	for i := 0; i < 128; i++ {
		if v := rd8(b, 952+i); v+1 > nPat {
			nPat = v + 1
		}
	}
	for i := 0; i < songLen; i++ {
		m.order = append(m.order, rd8(b, 952+i))
	}

	patSize := 64 * ch * 4
	if avail := (len(b) - 1084) / patSize; nPat > avail {
		nPat = avail
	}
	for p := 0; p < nPat; p++ {
		rows := make([][]cell, 64)
		for r := range rows {
			rows[r] = make([]cell, ch)
			for c := 0; c < ch; c++ {
				o := 1084 + p*patSize + (r*ch+c)*4
				b0, b1, b2, b3 := rd8(b, o), rd8(b, o+1), rd8(b, o+2), rd8(b, o+3)
				cl := emptyCell
				period := (b0&0x0F)<<8 | b1
				if period > 0 {
					cl.note = 48 + int(math.Round(12*math.Log2(428/float64(period))))
				}
				cl.ins = (b0 & 0xF0) | (b2 >> 4)
				fx := b2 & 0x0F
				switch {
				case fx == 0xF && b3 > 0 && b3 < 32:
					cl.speed = b3
				case fx == 0xF && b3 >= 32:
					cl.tempo = b3
				case fx == 3 || fx == 5:
					cl.porta = true
				case fx == 0xC:
					cl.vol = b3
				}
				rows[r][c] = cl
			}
		}
		m.pats = append(m.pats, rows)
	}

	pos := 1084 + nPat*patSize
	for i, s := range smps {
		v := &voice{name: s.name, length: s.n, loop: s.loop}
		for k := 0; k < s.n && k < analysisFrames && pos+k < len(b); k++ {
			v.data = append(v.data, float32(s8(int(b[pos+k])))/128)
		}
		m.voices[i+1] = v
		pos += s.n
	}
	return m, nil
}

// ---------------------------------------------------------------------
// XM
// ---------------------------------------------------------------------

func parseXM(b []byte) (*module, error) {
	if len(b) < 336 {
		return nil, errBadModule
	}
	hdr := rd32(b, 60)
	songLen := rd16(b, 64)
	ch := rd16(b, 68)
	nPat := rd16(b, 70)
	nIns := rd16(b, 72)
	if ch < 1 || ch > 64 || songLen > 256 || nPat > 256 || nIns > 128 {
		return nil, errBadModule
	}
	m := &module{speed: rd16(b, 76), tempo: rd16(b, 78), voices: map[int]*voice{}}
	if m.speed < 1 || m.speed > 31 {
		m.speed = 6
	}
	if m.tempo < 32 {
		m.tempo = 125
	}
	for i := 0; i < songLen; i++ {
		m.order = append(m.order, rd8(b, 80+i))
	}

	off := 60 + hdr
	for p := 0; p < nPat; p++ {
		hl := rd32(b, off)
		rows := rd16(b, off+5)
		psize := rd16(b, off+7)
		if hl < 9 || rows < 1 || rows > 256 {
			return nil, errBadModule
		}
		data := b[min(off+hl, len(b)):min(off+hl+psize, len(b))]
		pos := 0
		next := func() int {
			if pos >= len(data) {
				return 0
			}
			v := int(data[pos])
			pos++
			return v
		}
		pat := make([][]cell, rows)
		for r := range pat {
			pat[r] = make([]cell, ch)
			for c := 0; c < ch; c++ {
				cl := emptyCell
				if pos >= len(data) {
					pat[r][c] = cl
					continue
				}
				v := next()
				var note, ins, vol, fx, fp int
				if v&0x80 != 0 {
					if v&1 != 0 {
						note = next()
					}
					if v&2 != 0 {
						ins = next()
					}
					if v&4 != 0 {
						vol = next()
					}
					if v&8 != 0 {
						fx = next()
					}
					if v&16 != 0 {
						fp = next()
					}
				} else {
					note, ins, vol, fx, fp = v, next(), next(), next(), next()
				}
				if note >= 1 && note <= 96 {
					cl.note = note + 11
				}
				cl.ins = ins
				if vol >= 0x10 && vol <= 0x50 {
					cl.vol = vol - 0x10
				} else if vol>>4 == 0xF {
					cl.porta = true
				}
				switch {
				case fx == 0xF && fp > 0 && fp < 32:
					cl.speed = fp
				case fx == 0xF && fp >= 32:
					cl.tempo = fp
				case fx == 3 || fx == 5:
					cl.porta = true
				}
				pat[r][c] = cl
			}
		}
		m.pats = append(m.pats, pat)
		off += hl + psize
	}

	for i := 1; i <= nIns; i++ {
		ihs := rd32(b, off)
		if ihs < 29 || off >= len(b) {
			break
		}
		iname := rdStr(b, off+4, 22)
		ns := rd16(b, off+27)
		if ns == 0 {
			m.voices[i] = &voice{name: iname}
			off += ihs
			continue
		}
		shs := rd32(b, off+29)
		if shs < 18 || ns > 64 {
			break
		}
		sh := off + ihs
		dataPos := sh + ns*shs
		for j := 0; j < ns; j++ {
			o := sh + j*shs
			n := rd32(b, o)
			loopLen := rd32(b, o+8)
			typ := rd8(b, o+14)
			if j == 0 {
				v := &voice{name: iname + " " + rdStr(b, o+18, 22), loop: typ&3 != 0 && loopLen > 0}
				if typ&0x10 != 0 {
					v.length = n / 2
					acc := 0
					for k := 0; k < analysisFrames && k < v.length && dataPos+2*k+1 < len(b); k++ {
						acc += s16(rd16(b, dataPos+2*k))
						v.data = append(v.data, float32(int16(acc))/32768)
					}
				} else {
					v.length = n
					acc := 0
					for k := 0; k < analysisFrames && k < n && dataPos+k < len(b); k++ {
						acc += s8(rd8(b, dataPos+k))
						v.data = append(v.data, float32(int8(acc))/128)
					}
				}
				m.voices[i] = v
			}
			dataPos += n
		}
		off = dataPos
	}
	return m, nil
}

// ---------------------------------------------------------------------
// IT
// ---------------------------------------------------------------------

func parseIT(b []byte) (*module, error) {
	if len(b) < 0xC0 {
		return nil, errBadModule
	}
	ordNum, insNum, smpNum, patNum := rd16(b, 0x20), rd16(b, 0x22), rd16(b, 0x24), rd16(b, 0x26)
	flags := rd16(b, 0x2C)
	if ordNum > 256 || insNum > 256 || smpNum > 4000 || patNum > 256 {
		return nil, errBadModule
	}
	m := &module{speed: rd8(b, 0x32), tempo: rd8(b, 0x33), voices: map[int]*voice{}}
	if m.speed < 1 {
		m.speed = 6
	}
	if m.tempo < 32 {
		m.tempo = 125
	}
	for i := 0; i < ordNum; i++ {
		m.order = append(m.order, rd8(b, 0xC0+i))
	}
	insTab := 0xC0 + ordNum
	smpTab := insTab + insNum*4
	patTab := smpTab + smpNum*4

	smps := map[int]*voice{}
	for i := 0; i < smpNum; i++ {
		o := rd32(b, smpTab+4*i)
		if o <= 0 || o+0x50 > len(b) || string(b[o:o+4]) != "IMPS" {
			continue
		}
		fl := rd8(b, o+0x12)
		v := &voice{name: rdStr(b, o+0x14, 26), length: rd32(b, o+0x30), loop: fl&16 != 0}
		ptr := rd32(b, o+0x48)
		if fl&1 != 0 && fl&8 == 0 && ptr > 0 { // has data, not compressed
			signed := rd8(b, o+0x2E)&1 != 0
			for k := 0; k < analysisFrames && k < v.length; k++ {
				if fl&2 != 0 {
					if ptr+2*k+1 >= len(b) {
						break
					}
					x := s16(rd16(b, ptr+2*k))
					if !signed {
						x -= 32768
						x = s16(x)
					}
					v.data = append(v.data, float32(x)/32768)
				} else {
					if ptr+k >= len(b) {
						break
					}
					x := rd8(b, ptr+k)
					if signed {
						x = s8(x)
					} else {
						x -= 128
					}
					v.data = append(v.data, float32(x)/128)
				}
			}
		}
		smps[i+1] = v
	}
	if flags&4 != 0 { // instrument mode: notes point at instruments
		for i := 0; i < insNum; i++ {
			o := rd32(b, insTab+4*i)
			if o <= 0 || o+0x40+240 > len(b) || string(b[o:o+4]) != "IMPI" {
				continue
			}
			nv := &voice{name: rdStr(b, o+0x20, 26)}
			for k := 0; k < 120; k++ {
				if sid := rd8(b, o+0x40+2*k+1); sid > 0 {
					if sv := smps[sid]; sv != nil {
						nv.name += " " + sv.name
						nv.data, nv.length, nv.loop = sv.data, sv.length, sv.loop
					}
					break
				}
			}
			m.voices[i+1] = nv
		}
	} else {
		m.voices = smps
	}

	const ch = 64
	for p := 0; p < patNum; p++ {
		o := rd32(b, patTab+4*p)
		var pat [][]cell
		if o <= 0 || o+8 > len(b) {
			pat = make([][]cell, 64)
			for r := range pat {
				pat[r] = make([]cell, ch)
				for c := range pat[r] {
					pat[r][c] = emptyCell
				}
			}
			m.pats = append(m.pats, pat)
			continue
		}
		length, rows := rd16(b, o), rd16(b, o+2)
		if rows < 1 || rows > 256 {
			rows = 64
		}
		data := b[o+8 : min(o+8+length, len(b))]
		pos := 0
		next := func() int {
			if pos >= len(data) {
				return 0
			}
			v := int(data[pos])
			pos++
			return v
		}
		var lastMask, lastNote, lastIns, lastVol, lastCmd, lastVal [ch]int
		pat = make([][]cell, rows)
		for r := 0; r < rows; r++ {
			pat[r] = make([]cell, ch)
			for c := range pat[r] {
				pat[r][c] = emptyCell
			}
			for pos < len(data) {
				cv := next()
				if cv == 0 {
					break
				}
				c := (cv - 1) & 63
				mask := lastMask[c]
				if cv&0x80 != 0 {
					mask = next()
					lastMask[c] = mask
				}
				if mask&1 != 0 {
					lastNote[c] = next()
				}
				if mask&2 != 0 {
					lastIns[c] = next()
				}
				if mask&4 != 0 {
					lastVol[c] = next()
				}
				if mask&8 != 0 {
					lastCmd[c] = next()
					lastVal[c] = next()
				}
				cl := emptyCell
				if mask&(1|16) != 0 && lastNote[c] < 120 {
					cl.note = lastNote[c]
				}
				if mask&(2|32) != 0 {
					cl.ins = lastIns[c]
				}
				if mask&(4|64) != 0 {
					if v := lastVol[c]; v <= 64 {
						cl.vol = v
					} else if v >= 193 && v <= 202 {
						cl.porta = true
					}
				}
				if mask&(8|128) != 0 {
					switch cmd, val := lastCmd[c], lastVal[c]; {
					case cmd == 1 && val > 0:
						cl.speed = val
					case cmd == 20 && val >= 0x20:
						cl.tempo = val
					case cmd == 7:
						cl.porta = true
					}
				}
				pat[r][c] = cl
			}
		}
		m.pats = append(m.pats, pat)
	}
	return m, nil
}

// ---------------------------------------------------------------------
// working out what each instrument is
// ---------------------------------------------------------------------

type role int

const (
	roleNone role = iota
	roleKick
	roleClap
	roleHat
	roleOHat
	rolePerc
	roleBass
	numRoles
)

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func roleFromName(name string) role {
	low := strings.ToLower(name)
	toks := strings.FieldsFunc(low, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(low, s) {
				return true
			}
		}
		return false
	}
	// short names must be a whole word (optionally followed by a number: bd2)
	tok := func(words ...string) bool {
		for _, t := range toks {
			for _, w := range words {
				if strings.HasPrefix(t, w) && isDigits(t[len(w):]) {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("kick", "bassdrum", "bass drum", "bass-drum") || tok("bd", "kik", "kck"):
		return roleKick
	case has("openhat", "open hat", "open-hat", "crash", "cymbal", "ride") || tok("oh", "ohh", "ohat") ||
		(has("open") && has("hat", "hh")):
		return roleOHat
	case tok("hat", "hihat", "hh", "chh", "shaker") || has("hi-hat", "hi hat", "closed"):
		return roleHat
	case has("snare", "clap") || tok("sd", "sn", "snr", "cp", "rim", "rimshot"):
		return roleClap
	case tok("tom", "conga", "bongo", "cowbell", "clave", "perc", "block", "tamb"):
		return rolePerc
	case has("bass", "reese") || tok("sub", "303", "acid", "bs"):
		return roleBass
	}
	return roleNone
}

// roleFromData is the fallback when a name says nothing: it looks at how
// noisy / long / looped the sample is.
func roleFromData(v *voice) role {
	n := len(v.data)
	if n < 64 {
		return roleNone
	}
	var e float64
	cross := 0
	for i, x := range v.data {
		e += float64(x) * float64(x)
		if i > 0 && (x >= 0) != (v.data[i-1] >= 0) {
			cross++
		}
	}
	if math.Sqrt(e/float64(n)) < 0.02 {
		return roleNone
	}
	zcr := float64(cross) / float64(n-1)
	switch {
	case v.loop && zcr < 0.12:
		return roleBass
	case v.loop:
		return roleNone
	case zcr < 0.06 && v.length < 40000:
		return roleKick
	case zcr > 0.35 && v.length < 6000:
		return roleHat
	case zcr > 0.35 && v.length < 40000:
		return roleOHat
	case zcr > 0.12 && zcr <= 0.35 && v.length < 40000:
		return roleClap
	case zcr >= 0.06 && v.length < 40000:
		return rolePerc
	}
	return roleNone
}

func classify(v *voice) role {
	if r := roleFromName(v.name); r != roleNone {
		return r
	}
	return roleFromData(v)
}

// ---------------------------------------------------------------------
// analysis: module -> Profile
// ---------------------------------------------------------------------

func analyze(m *module) (*Profile, error) {
	roles := map[int]role{}
	for id, v := range m.voices {
		roles[id] = classify(v)
	}

	type bassNote struct {
		midi, vol int
		porta     bool
	}
	var hits [numRoles][16]float64
	var bass []bassNote
	bpmRows := map[int]int{}
	chIns := make([]int, 128)
	speed, tempo := m.speed, m.tempo
	if speed < 1 {
		speed = 6
	}
	if tempo < 32 {
		tempo = 125
	}
	bars := 0.0

	for _, o := range m.order {
		if o < 0 || o >= len(m.pats) {
			continue
		}
		pat := m.pats[o]
		for r, row := range pat {
			for _, c := range row {
				if c.speed > 0 {
					speed = c.speed
				}
				if c.tempo > 0 {
					tempo = c.tempo
				}
			}
			bpmRows[int(math.Round(float64(tempo)*6/float64(speed)))]++

			var seen [numRoles]bool
			step := r % 16
			for ci, c := range row {
				ins := c.ins
				if ins > 0 && ci < len(chIns) {
					chIns[ci] = ins
				} else if ci < len(chIns) {
					ins = chIns[ci]
				}
				if c.note < 0 || ins == 0 {
					continue
				}
				rl := roles[ins]
				if rl == roleNone || seen[rl] {
					continue
				}
				seen[rl] = true
				hits[rl][step]++
				if rl == roleBass {
					bass = append(bass, bassNote{c.note, c.vol, c.porta})
				}
			}
		}
		bars += float64(len(pat)) / 16
	}
	if bars < 1 {
		return nil, errors.New("no patterns played")
	}

	pr := &Profile{Bars: int(math.Round(bars))}
	prob := func(dst *[16]float64, role role) {
		for s := 0; s < 16; s++ {
			dst[s] = math.Min(1, hits[role][s]/bars)
		}
	}
	prob(&pr.Kick, roleKick)
	prob(&pr.Clap, roleClap)
	prob(&pr.Hat, roleHat)
	prob(&pr.OHat, roleOHat)
	prob(&pr.Perc, rolePerc)
	prob(&pr.Bass, roleBass)

	// tempo: the BPM that was used for the most rows, folded into 90..180
	bestBPM, bestRows := 125, 0
	for b, n := range bpmRows {
		if n > bestRows || (n == bestRows && b < bestBPM) {
			bestBPM, bestRows = b, n
		}
	}
	f := float64(bestBPM)
	for f > 180 {
		f /= 2
	}
	for f < 90 && f > 0 {
		f *= 2
	}
	pr.BPM = math.Round(clamp(f, 90, 180))

	// bass: tonic = most used pitch class; intervals counted above its lowest note
	if len(bass) > 0 {
		var pc [12]int
		for _, n := range bass {
			pc[((n.midi%12)+12)%12]++
		}
		tonic := 0
		for i := range pc {
			if pc[i] > pc[tonic] {
				tonic = i
			}
		}
		base := 1 << 30
		for _, n := range bass {
			if ((n.midi%12)+12)%12 == tonic && n.midi < base {
				base = n.midi
			}
		}
		var hist [25]float64
		porta, loud, vols, maxVol, minVol := 0, 0, 0, 0, 1<<30
		for _, n := range bass {
			d := n.midi - base
			for d < 0 {
				d += 12
			}
			for d > 24 {
				d -= 12
			}
			hist[d]++
			if n.porta {
				porta++
			}
			if n.vol >= 0 {
				vols++
				maxVol, minVol = max(maxVol, n.vol), min(minVol, n.vol)
			}
		}
		for _, n := range bass {
			if vols >= 4 && maxVol > minVol && n.vol >= maxVol {
				loud++
			}
		}
		for i, v := range hist {
			pr.BassSemi[i] = v / float64(len(bass))
		}
		pr.Slide = math.Min(0.5, float64(porta)/float64(len(bass)))
		pr.Accent = 0.12
		if vols >= 4 && maxVol > minVol {
			pr.Accent = clamp(float64(loud)/float64(vols), 0.05, 0.4)
		}
	} else {
		pr.BassSemi[0] = 1
		pr.Accent = 0.12
	}

	if !pr.usable() {
		return nil, errors.New("no drums or bass line found")
	}
	return pr, nil
}

// LearnBytes works out the groove profile of one module file.
func LearnBytes(name string, data []byte) (*Profile, error) {
	var (
		m   *module
		err error
	)
	switch {
	case len(data) > 17 && string(data[:17]) == "Extended Module: ":
		m, err = parseXM(data)
	case len(data) > 4 && string(data[:4]) == "IMPM":
		m, err = parseIT(data)
	default:
		m, err = parseMOD(data)
	}
	if err != nil {
		return nil, err
	}
	pr, err := analyze(m)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	pr.Name = strings.TrimSuffix(base, filepath.Ext(base))
	return pr, nil
}
