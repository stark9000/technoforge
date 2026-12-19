// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// wav.go - offline export of an exact-length, seamless-looping WAV.
//
// How exact length works: the number of bars that best fits the target
// time is chosen, then the BPM is nudged a little so those bars last
// exactly the requested seconds (e.g. 15.000 s, not 14.7 s).
//
// How the seamless loop works: the track is rendered twice in a row and
// only the second pass is kept, so reverb and delay tails from the end of
// the loop are already ringing at the start of the file.

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

type ExportInfo struct {
	Path    string
	BPM     float64
	Bars    int
	Seconds float64
}

// RenderLoop renders `seconds` of audio (stereo float32) for the pattern.
// mk builds the arrangement for SONG mode (it is told how many bars to fill).
func RenderLoop(pat Pattern, prm Params, seconds float64, mk func(bars int) *Song) (l, r []float32, info ExportInfo) {
	total := int(math.Round(seconds * prm.BPM / 240))
	if total < 2 {
		total = 2
	}
	bpm := float64(total) * 240 / seconds
	prm.BPM = bpm
	if prm.Mode == 1 {
		prm.BuildBars = total / 2
		prm.DropBars = total - prm.BuildBars
	}

	e := NewEngine()
	e.loopBars = total
	e.Set(pat, prm)
	if prm.Mode == 2 && mk != nil {
		e.SetSong(mk(total))
	}
	e.lastMode = prm.Mode
	e.playing.Store(true)
	e.reset()

	n := int(math.Round(seconds * SampleRate))
	l = make([]float32, n)
	r = make([]float32, n)
	e.Render(l, r) // warm-up pass (discarded)
	e.Render(l, r) // the pass we keep

	// normalise to -1 dBFS
	peak := float32(0)
	for i := 0; i < n; i++ {
		if a := float32(math.Abs(float64(l[i]))); a > peak {
			peak = a
		}
		if a := float32(math.Abs(float64(r[i]))); a > peak {
			peak = a
		}
	}
	if peak > 0 {
		g := float32(0.891) / peak
		for i := 0; i < n; i++ {
			l[i] *= g
			r[i] *= g
		}
	}
	info = ExportInfo{BPM: bpm, Bars: total, Seconds: seconds}
	return
}

// ExportWAV renders and writes a 16-bit / 44.1 kHz stereo WAV into dir.
func ExportWAV(pat Pattern, prm Params, seconds float64, dir, tag string, mk func(bars int) *Song) (ExportInfo, error) {
	l, r, info := RenderLoop(pat, prm, seconds, mk)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return info, err
	}
	name := fmt.Sprintf("techno_%s_%.0fbpm_%ds.wav", tag, info.BPM, int(seconds))
	info.Path = filepath.Join(dir, name)
	return info, WriteWAV(info.Path, l, r)
}

func WriteWAV(path string, l, r []float32) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)

	n := len(l)
	dataLen := uint32(n * 4)
	hdr := make([]byte, 44)
	copy(hdr[0:], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], 36+dataLen)
	copy(hdr[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(hdr[16:], 16)
	binary.LittleEndian.PutUint16(hdr[20:], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:], 2) // channels
	binary.LittleEndian.PutUint32(hdr[24:], SampleRate)
	binary.LittleEndian.PutUint32(hdr[28:], SampleRate*4)
	binary.LittleEndian.PutUint16(hdr[32:], 4)  // block align
	binary.LittleEndian.PutUint16(hdr[34:], 16) // bits
	copy(hdr[36:], "data")
	binary.LittleEndian.PutUint32(hdr[40:], dataLen)
	if _, err := w.Write(hdr); err != nil {
		return err
	}

	buf := make([]byte, 4)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(buf[0:], uint16(toInt16(l[i])))
		binary.LittleEndian.PutUint16(buf[2:], uint16(toInt16(r[i])))
		if _, err := w.Write(buf); err != nil {
			return err
		}
	}
	return w.Flush()
}

func toInt16(x float32) int16 {
	v := float64(x) * 32767
	if v > 32767 {
		v = 32767
	}
	if v < -32768 {
		v = -32768
	}
	return int16(math.Round(v))
}
