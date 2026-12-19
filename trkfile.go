// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// trkfile.go - read AND write tracker modules (.xm and .mod) with everything
// kept: patterns, instruments, envelopes and the sample data. This is what
// the REMIX screen edits; trkplay.go plays it and remix.go changes it.
//
// Internally every module is XM-shaped. A MOD is converted on loading
// (period -> XM note, 8-bit samples -> 16-bit) and converted back on saving.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// trkNote is one cell. Note: 0 = none, 1..96 = C-0..B-7, 97 = key off.
type trkNote struct {
	Note, Inst, Vol, Eff, Par uint8
}

func (n trkNote) empty() bool { return n == trkNote{} }

type trkPattern struct {
	Rows  int
	Cells [][]trkNote // [row][channel]
}

type trkEnv struct {
	Pts                        [][2]uint16
	On, Sustain, Loop          bool
	SustPt, LoopStart, LoopEnd uint8
}

type trkSample struct {
	Name      string
	Data      []int16 // always 16-bit in memory
	LoopStart int
	LoopLen   int
	Loop      uint8 // 0 none, 1 forward, 2 ping-pong
	Vol       uint8 // 0..64
	Finetune  int8  // -128..127 (MOD: -8..7 times 16)
	Pan       uint8
	RelNote   int8
	Is8       bool // came from an 8-bit sample: save it as 8-bit again
	// MOD only: the loop words exactly as found in the file for a sample
	// that does not loop (players treat 0 and 1 differently)
	RawLS, RawLL int
	HasRaw       bool
	Raw          []byte // original 40-byte XM sample header (kept for exact saving)
}

type trkInst struct {
	Name                                 string
	Samples                              []trkSample
	Keymap                               [96]uint8
	VolEnv, PanEnv                       trkEnv
	VibType, VibSweep, VibDepth, VibRate uint8
	Fadeout                              uint16
	Raw                                  []byte // original 263-byte XM instrument header
}

type trkModule struct {
	Name     string
	Format   string // "XM" or "MOD"
	Tracker  string
	Channels int
	Orders   []int
	Restart  int
	Patterns []trkPattern
	Insts    []trkInst // instrument number n = Insts[n-1]
	Speed    int
	BPM      int
	Amiga    bool // MOD: period based pitch
	Sig      string
	XMVer    int // XM version word, kept so players use the same quirks
	RawName  []byte
	RawOrd   []byte
	Trailer  []byte // extension chunks some trackers (OpenMPT) append to an XM
}

func (m *trkModule) Clone() *trkModule {
	c := *m
	c.Orders = append([]int(nil), m.Orders...)
	c.Patterns = make([]trkPattern, len(m.Patterns))
	for i, p := range m.Patterns {
		np := trkPattern{Rows: p.Rows, Cells: make([][]trkNote, len(p.Cells))}
		for r := range p.Cells {
			np.Cells[r] = append([]trkNote(nil), p.Cells[r]...)
		}
		c.Patterns[i] = np
	}
	c.Insts = make([]trkInst, len(m.Insts))
	for i, in := range m.Insts {
		ni := in
		ni.Samples = make([]trkSample, len(in.Samples))
		for j, s := range in.Samples {
			ns := s
			ns.Data = append([]int16(nil), s.Data...)
			ni.Samples[j] = ns
		}
		ni.VolEnv.Pts = append([][2]uint16(nil), in.VolEnv.Pts...)
		ni.PanEnv.Pts = append([][2]uint16(nil), in.PanEnv.Pts...)
		c.Insts[i] = ni
	}
	return &c
}

func newPattern(rows, ch int) trkPattern {
	p := trkPattern{Rows: rows, Cells: make([][]trkNote, rows)}
	for r := range p.Cells {
		p.Cells[r] = make([]trkNote, ch)
	}
	return p
}

func trkStr(b []byte) string {
	n := 0
	for n < len(b) && b[n] != 0 {
		n++
	}
	s := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return ' '
		}
		return r
	}, string(b[:n]))
	return strings.TrimRight(s, " ")
}

// nameField writes a name into n bytes, keeping the original padding when
// the name was not changed (some players judge a file's origin by it).
func nameField(raw []byte, n int, name string) []byte {
	if len(raw) >= n && trkStr(raw[:n]) == name {
		return raw[:n]
	}
	out := make([]byte, n)
	putStr(out, name)
	return out
}

func putStr(b []byte, s string) {
	for i := range b {
		b[i] = 0
	}
	copy(b, s)
}

// TrkRead loads an .xm or .mod from memory.
func TrkRead(d []byte) (m *trkModule, err error) {
	defer func() {
		if r := recover(); r != nil {
			m, err = nil, errors.New("corrupt module")
		}
	}()
	if len(d) > 80 && string(d[:17]) == "Extended Module: " {
		return readXM(d)
	}
	if len(d) > 4 && string(d[:4]) == "IMPM" {
		return nil, errors.New("Impulse Tracker (.it) files can be learned from but not remixed - use .xm or .mod")
	}
	if len(d) > 1084 || (len(d) > 600 && d[470] >= 1 && d[470] <= 128) {
		return readMOD(d)
	}
	return nil, errors.New("not an .xm or .mod file")
}

// ------------------------------------------------------------------- XM

func readXM(d []byte) (*trkModule, error) {
	u16 := func(p int) int { return int(binary.LittleEndian.Uint16(d[p:])) }
	u32 := func(p int) int { return int(binary.LittleEndian.Uint32(d[p:])) }
	m := &trkModule{Format: "XM", Name: trkStr(d[17:37]), Tracker: string(d[38:58])}
	m.XMVer = u16(58)
	m.RawName = append([]byte(nil), d[17:37]...)
	m.RawOrd = append([]byte(nil), d[80:80+256]...)
	hs := u32(60)
	songLen := u16(64)
	m.Restart = u16(66)
	m.Channels = u16(68)
	npat := u16(70)
	nins := u16(72)
	flags := u16(74)
	m.Speed, m.BPM = u16(76), u16(78)
	if m.Channels < 1 || m.Channels > 64 || songLen > 256 {
		return nil, errors.New("bad XM header")
	}
	if flags&1 == 0 {
		return nil, errors.New("Amiga-frequency XM files are not supported (only linear)")
	}
	for i := 0; i < songLen; i++ {
		m.Orders = append(m.Orders, int(d[80+i]))
	}
	pos := 60 + hs
	for p := 0; p < npat; p++ {
		hl := u32(pos)
		rows := u16(pos + 5)
		psz := u16(pos + 7)
		pos += hl
		pt := newPattern(rows, m.Channels)
		data := d[pos : pos+psz]
		pos += psz
		q := 0
		next := func() uint8 {
			if q >= len(data) {
				q++
				return 0
			}
			v := data[q]
			q++
			return v
		}
		for r := 0; r < rows && psz > 0; r++ {
			for c := 0; c < m.Channels; c++ {
				b := next()
				var n trkNote
				if b&0x80 != 0 {
					if b&1 != 0 {
						n.Note = next()
					}
					if b&2 != 0 {
						n.Inst = next()
					}
					if b&4 != 0 {
						n.Vol = next()
					}
					if b&8 != 0 {
						n.Eff = next()
					}
					if b&16 != 0 {
						n.Par = next()
					}
				} else {
					n.Note, n.Inst, n.Vol, n.Eff, n.Par = b, next(), next(), next(), next()
				}
				pt.Cells[r][c] = n
			}
		}
		m.Patterns = append(m.Patterns, pt)
	}
	m.Insts = make([]trkInst, nins)
	for i := 0; i < nins; i++ {
		ihs := u32(pos)
		in := &m.Insts[i]
		in.Name = trkStr(d[pos+4 : pos+26])
		in.Raw = append([]byte(nil), d[pos:pos+min(ihs, 263)]...)
		ns := u16(pos + 27)
		shs := 40
		if ns > 0 {
			shs = u32(pos + 29)
			copy(in.Keymap[:], d[pos+33:pos+129])
			readEnv := func(off, npts int, sus, ls, le, typ uint8) trkEnv {
				e := trkEnv{On: typ&1 != 0, Sustain: typ&2 != 0, Loop: typ&4 != 0, SustPt: sus, LoopStart: ls, LoopEnd: le}
				for k := 0; k < npts && k < 12; k++ {
					e.Pts = append(e.Pts, [2]uint16{uint16(u16(off + k*4)), uint16(u16(off + k*4 + 2))})
				}
				return e
			}
			b := d[pos:]
			in.VolEnv = readEnv(pos+129, int(b[225]), b[227], b[228], b[229], b[233])
			in.PanEnv = readEnv(pos+177, int(b[226]), b[230], b[231], b[232], b[234])
			in.VibType, in.VibSweep, in.VibDepth, in.VibRate = b[235], b[236], b[237], b[238]
			in.Fadeout = uint16(u16(pos + 239))
		}
		pos += ihs
		type hdr struct{ length, typ int }
		var hd []hdr
		for s := 0; s < ns; s++ {
			h := d[pos : pos+shs]
			var sm trkSample
			sm.Raw = append([]byte(nil), h...)
			ln := int(binary.LittleEndian.Uint32(h[0:]))
			sm.LoopStart = int(binary.LittleEndian.Uint32(h[4:]))
			sm.LoopLen = int(binary.LittleEndian.Uint32(h[8:]))
			sm.Vol = h[12]
			sm.Finetune = int8(h[13])
			typ := int(h[14])
			sm.Loop = uint8(typ & 3)
			sm.Pan = h[15]
			sm.RelNote = int8(h[16])
			sm.Name = trkStr(h[18:min(40, len(h))])
			if typ&0x10 != 0 { // positions are in bytes in the file
				sm.LoopStart /= 2
				sm.LoopLen /= 2
			}
			in.Samples = append(in.Samples, sm)
			hd = append(hd, hdr{ln, typ})
			pos += shs
		}
		for s, h := range hd {
			end := min(pos+h.length, len(d))
			b := d[pos:end]
			pos = end
			sm := &in.Samples[s]
			if h.typ&0x10 == 0 {
				sm.Is8 = true
			}
			if h.typ&0x10 != 0 {
				var acc int16
				for i := 0; i+1 < len(b); i += 2 {
					acc += int16(binary.LittleEndian.Uint16(b[i:]))
					sm.Data = append(sm.Data, acc)
				}
			} else {
				var acc int8
				for _, v := range b {
					acc += int8(v)
					sm.Data = append(sm.Data, int16(acc)<<8)
				}
			}
			if sm.Loop != 0 {
				if sm.LoopStart > len(sm.Data) {
					sm.LoopStart = len(sm.Data)
				}
				if sm.LoopStart+sm.LoopLen > len(sm.Data) {
					sm.LoopLen = len(sm.Data) - sm.LoopStart
				}
				if sm.LoopLen < 1 {
					sm.Loop = 0
				}
			}
		}
	}
	if pos < len(d) {
		m.Trailer = append([]byte(nil), d[pos:]...)
	}
	return m, nil
}

func writeXM(m *trkModule) ([]byte, error) {
	var b bytes.Buffer
	w16 := func(v int) { binary.Write(&b, binary.LittleEndian, uint16(v)) }
	w32 := func(v int) { binary.Write(&b, binary.LittleEndian, uint32(v)) }
	if len(m.Orders) > 256 || len(m.Patterns) > 256 || len(m.Insts) > 128 {
		return nil, errors.New("module too big for XM")
	}
	hdr := make([]byte, 20)
	b.WriteString("Extended Module: ")
	b.Write(nameField(m.RawName, 20, m.Name))
	b.WriteByte(0x1A)
	if m.Tracker != "" {
		copy(hdr, m.Tracker)
		for i := len(m.Tracker); i < 20; i++ {
			hdr[i] = ' '
		}
	} else {
		putStr(hdr, "TechnoForge")
	}
	b.Write(hdr)
	ver := m.XMVer
	if ver == 0 {
		ver = 0x0104
	}
	w16(ver)
	w32(276)
	w16(len(m.Orders))
	w16(m.Restart)
	w16(m.Channels)
	w16(len(m.Patterns))
	w16(len(m.Insts))
	w16(1) // linear frequencies
	w16(m.Speed)
	w16(m.BPM)
	ord := make([]byte, 256)
	if len(m.RawOrd) == 256 {
		copy(ord, m.RawOrd)
	}
	for i, o := range m.Orders {
		ord[i] = byte(o)
	}
	b.Write(ord)

	for _, pt := range m.Patterns {
		var pk bytes.Buffer
		for r := 0; r < pt.Rows; r++ {
			for c := 0; c < m.Channels; c++ {
				n := pt.Cells[r][c]
				if n.Note != 0 && n.Inst != 0 && n.Vol != 0 && n.Eff != 0 && n.Par != 0 && n.Note < 0x80 {
					pk.Write([]byte{n.Note, n.Inst, n.Vol, n.Eff, n.Par})
					continue
				}
				var flag byte = 0x80
				var body []byte
				if n.Note != 0 {
					flag |= 1
					body = append(body, n.Note)
				}
				if n.Inst != 0 {
					flag |= 2
					body = append(body, n.Inst)
				}
				if n.Vol != 0 {
					flag |= 4
					body = append(body, n.Vol)
				}
				if n.Eff != 0 {
					flag |= 8
					body = append(body, n.Eff)
				}
				if n.Par != 0 {
					flag |= 16
					body = append(body, n.Par)
				}
				pk.WriteByte(flag)
				pk.Write(body)
			}
		}
		w32(9)
		b.WriteByte(0)
		w16(pt.Rows)
		w16(pk.Len())
		b.Write(pk.Bytes())
	}

	for _, in := range m.Insts {
		ns := len(in.Samples)
		if ns == 0 {
			if len(in.Raw) >= 29 && len(in.Raw) < 263 { // keep the original header as it was
				h := append([]byte(nil), in.Raw...)
				copy(h[4:26], nameField(in.Raw[4:26], 22, in.Name))
				b.Write(h)
				continue
			}
			w32(29)
			nm := make([]byte, 22)
			putStr(nm, in.Name)
			b.Write(nm)
			b.WriteByte(0)
			w16(0)
			continue
		}
		// instrument header: start from the original bytes, patch our fields
		h := make([]byte, 263)
		var rawName []byte
		if len(in.Raw) == 263 {
			copy(h, in.Raw)
			rawName = in.Raw[4:26]
		}
		binary.LittleEndian.PutUint32(h[0:], 263)
		copy(h[4:26], nameField(rawName, 22, in.Name))
		binary.LittleEndian.PutUint16(h[27:], uint16(ns))
		binary.LittleEndian.PutUint32(h[29:], 40)
		copy(h[33:129], in.Keymap[:])
		putEnv := func(off int, e trkEnv) {
			for k, pt := range e.Pts {
				if k >= 12 {
					break
				}
				binary.LittleEndian.PutUint16(h[off+k*4:], pt[0])
				binary.LittleEndian.PutUint16(h[off+k*4+2:], pt[1])
			}
		}
		putEnv(129, in.VolEnv)
		putEnv(177, in.PanEnv)
		h[225], h[226] = byte(min(12, len(in.VolEnv.Pts))), byte(min(12, len(in.PanEnv.Pts)))
		h[227], h[228], h[229] = in.VolEnv.SustPt, in.VolEnv.LoopStart, in.VolEnv.LoopEnd
		h[230], h[231], h[232] = in.PanEnv.SustPt, in.PanEnv.LoopStart, in.PanEnv.LoopEnd
		typ := func(e trkEnv) byte {
			var t byte
			if e.On {
				t |= 1
			}
			if e.Sustain {
				t |= 2
			}
			if e.Loop {
				t |= 4
			}
			return t
		}
		h[233], h[234] = typ(in.VolEnv), typ(in.PanEnv)
		h[235], h[236], h[237], h[238] = in.VibType, in.VibSweep, in.VibDepth, in.VibRate
		binary.LittleEndian.PutUint16(h[239:], in.Fadeout)
		b.Write(h)

		// sample headers, then the data (delta coded)
		var datas [][]byte
		for _, s := range in.Samples {
			var raw []byte
			t := byte(s.Loop & 3)
			unit := 1
			if s.Is8 {
				raw = make([]byte, len(s.Data))
				var prev int8
				for i, v := range s.Data {
					cur := int8(v >> 8)
					raw[i] = byte(cur - prev)
					prev = cur
				}
			} else {
				raw = make([]byte, len(s.Data)*2)
				var prev int16
				for i, v := range s.Data {
					binary.LittleEndian.PutUint16(raw[i*2:], uint16(v-prev))
					prev = v
				}
				t |= 0x10
				unit = 2
			}
			datas = append(datas, raw)
			x := make([]byte, 40)
			var rawSN []byte
			if len(s.Raw) >= 40 {
				copy(x, s.Raw[:40])
				rawSN = s.Raw[18:40]
				t |= x[14] &^ 0x13 // keep unknown type bits
			}
			binary.LittleEndian.PutUint32(x[0:], uint32(len(raw)))
			binary.LittleEndian.PutUint32(x[4:], uint32(s.LoopStart*unit))
			binary.LittleEndian.PutUint32(x[8:], uint32(s.LoopLen*unit))
			x[12], x[13], x[14], x[15], x[16] = s.Vol, byte(s.Finetune), t, s.Pan, byte(s.RelNote)
			copy(x[18:40], nameField(rawSN, 22, s.Name))
			b.Write(x)
		}
		for _, raw := range datas {
			b.Write(raw)
		}
	}
	b.Write(m.Trailer)
	return b.Bytes(), nil
}

// ------------------------------------------------------------------- MOD

var modPeriods = [36]int{
	856, 808, 762, 720, 678, 640, 604, 570, 538, 508, 480, 453,
	428, 404, 381, 360, 339, 320, 302, 285, 269, 254, 240, 226,
	214, 202, 190, 180, 170, 160, 151, 143, 135, 127, 120, 113,
}

const modNoteBase = 37 // internal XM note of the MOD's lowest note (C-1)

func readMOD(d []byte) (*trkModule, error) {
	sig := string(d[1080:1084])
	ch, ns := 0, 31
	switch sig {
	case "M.K.", "M!K!", "FLT4", "4CHN":
		ch = 4
	case "6CHN":
		ch = 6
	case "8CHN", "OCTA", "FLT8", "CD81":
		ch = 8
	default:
		if sig[2:] == "CH" && sig[0] >= '0' && sig[0] <= '9' && sig[1] >= '0' && sig[1] <= '9' {
			ch = int(sig[0]-'0')*10 + int(sig[1]-'0')
		}
	}
	if ch == 0 {
		if sl := int(d[470]); sl >= 1 && sl <= 128 {
			ch, ns, sig = 4, 15, ""
		} else {
			return nil, errors.New("unknown module format")
		}
	}
	lenPos := 20 + ns*30
	ordPos := lenPos + 2
	pos := ordPos + 128
	if ns == 31 {
		pos += 4
	}
	m := &trkModule{Format: "MOD", Name: trkStr(d[:20]), Channels: ch, Speed: 6, BPM: 125, Amiga: true, Sig: sig}
	songLen := int(d[lenPos])
	maxPat := 0
	for i := 0; i < 128; i++ {
		o := int(d[ordPos+i])
		if i < songLen {
			m.Orders = append(m.Orders, o)
		}
		maxPat = max(maxPat, o)
	}
	for p := 0; p <= maxPat; p++ {
		pt := newPattern(64, ch)
		for r := 0; r < 64; r++ {
			for c := 0; c < ch; c++ {
				if pos+4 > len(d) {
					break
				}
				b0, b1, b2, b3 := int(d[pos]), int(d[pos+1]), int(d[pos+2]), int(d[pos+3])
				pos += 4
				period := (b0&0x0F)<<8 | b1
				var n trkNote
				n.Inst = uint8((b0 & 0xF0) | (b2 >> 4))
				n.Eff = uint8(b2 & 0x0F)
				n.Par = uint8(b3)
				if period > 0 {
					best, bd := 0, 1<<30
					for i, pp := range modPeriods {
						if dd := abs(pp - period); dd < bd {
							best, bd = i, dd
						}
					}
					n.Note = uint8(modNoteBase + best)
				}
				pt.Cells[r][c] = n
			}
		}
		m.Patterns = append(m.Patterns, pt)
	}
	m.Insts = make([]trkInst, ns)
	for i := 0; i < ns; i++ {
		h := d[20+i*30 : 20+(i+1)*30]
		in := &m.Insts[i]
		in.Name = trkStr(h[:22])
		ln := (int(h[22])<<8 | int(h[23])) * 2
		ft := int(h[24] & 0x0F)
		if ft > 7 {
			ft -= 16
		}
		ls := (int(h[26])<<8 | int(h[27])) * 2
		ll := (int(h[28])<<8 | int(h[29])) * 2
		sm := trkSample{Name: in.Name, Vol: min(h[25], 64), Finetune: int8(ft * 16), Pan: 128}
		end := min(pos+ln, len(d))
		for j := pos; j < end; j++ {
			sm.Data = append(sm.Data, int16(int8(d[j]))<<8)
		}
		if pos < end {
			pos = end
		}
		if ll <= 2 {
			sm.RawLS, sm.RawLL, sm.HasRaw = ls/2, ll/2, true
		}
		if ll > 2 {
			sm.Loop, sm.LoopStart, sm.LoopLen = 1, ls, ll
			if sm.LoopStart > len(sm.Data) {
				sm.LoopStart = len(sm.Data)
			}
			if sm.LoopStart+sm.LoopLen > len(sm.Data) {
				sm.LoopLen = len(sm.Data) - sm.LoopStart
			}
			if sm.LoopLen < 2 {
				sm.Loop = 0
			}
		}
		in.Samples = []trkSample{sm}
	}
	return m, nil
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func writeMOD(m *trkModule) ([]byte, error) {
	if len(m.Insts) > 31 {
		return nil, errors.New("a MOD can have at most 31 samples")
	}
	if len(m.Orders) > 128 || len(m.Patterns) > 128 {
		return nil, errors.New("module too big for MOD")
	}
	var b bytes.Buffer
	nm := make([]byte, 20)
	putStr(nm, m.Name)
	b.Write(nm)
	for i := 0; i < 31; i++ {
		h := make([]byte, 30)
		if i < len(m.Insts) && len(m.Insts[i].Samples) > 0 {
			in := m.Insts[i]
			s := in.Samples[0]
			putStr(h[:22], in.Name)
			words := len(s.Data) / 2
			if words > 0xFFFF {
				words = 0xFFFF
			}
			h[22], h[23] = byte(words>>8), byte(words)
			h[24] = byte(int(s.Finetune)/16) & 0x0F
			h[25] = min(s.Vol, 64)
			ls, ll := 0, 0 // no loop (0,0 plays once in OpenMPT; 0,1 does not)
			if s.Loop != 0 && s.LoopLen > 2 {
				ls, ll = s.LoopStart/2, s.LoopLen/2
			} else if s.HasRaw {
				ls, ll = s.RawLS, s.RawLL
			}
			h[26], h[27] = byte(ls>>8), byte(ls)
			h[28], h[29] = byte(ll>>8), byte(ll)
		} else {
			h[29] = 1
		}
		b.Write(h)
	}
	b.WriteByte(byte(len(m.Orders)))
	b.WriteByte(127)
	ord := make([]byte, 128)
	for i, o := range m.Orders {
		ord[i] = byte(o)
	}
	b.Write(ord)
	sig := m.Sig
	if sig == "" {
		sig = "M.K."
	}
	if m.Channels != 4 {
		sig = fmt.Sprintf("%dCHN", m.Channels)
		if m.Channels >= 10 {
			sig = fmt.Sprintf("%dCH", m.Channels)
		}
	}
	b.WriteString(sig)
	for _, pt := range m.Patterns {
		for r := 0; r < 64; r++ {
			for c := 0; c < m.Channels; c++ {
				var n trkNote
				if r < pt.Rows {
					n = pt.Cells[r][c]
				}
				period := 0
				if n.Note >= 1 && n.Note <= 96 {
					idx := int(n.Note) - modNoteBase
					for idx < 0 {
						idx += 12
					}
					for idx > 35 {
						idx -= 12
					}
					period = modPeriods[idx]
				}
				inst := int(n.Inst)
				if inst > 31 {
					inst = 0
				}
				b.Write([]byte{byte(inst&0xF0) | byte(period>>8), byte(period), byte(inst&0x0F)<<4 | n.Eff&0x0F, n.Par})
			}
		}
	}
	for i := 0; i < len(m.Insts); i++ {
		if len(m.Insts[i].Samples) == 0 {
			continue
		}
		s := m.Insts[i].Samples[0]
		words := min(len(s.Data)/2, 0xFFFF)
		for j := 0; j < words*2; j++ {
			b.WriteByte(byte(int8(s.Data[j] >> 8)))
		}
	}
	return b.Bytes(), nil
}

// TrkWrite saves the module in its own format.
func TrkWrite(m *trkModule) ([]byte, error) {
	if m.Format == "MOD" {
		return writeMOD(m)
	}
	return writeXM(m)
}

// freqToPeriodNote helps tools turn a sample rate into a relative note.
func semisFromRatio(r float64) float64 { return 12 * math.Log2(r) }
