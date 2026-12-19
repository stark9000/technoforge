// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// calmui.go - the NEW SONG screen: pick a mode, press MAKE NEW SONG, save it.
// The music itself is written in calm.go.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

var calmLengths = []int{30, 60, 90, 120, 180, 240, 300, 420, 600, 900}

type calmDone struct {
	job  int64
	spec CalmSpec
	pcm  []byte
}

type calmLike struct {
	name string
	spec CalmSpec // only Mode, BPM and Happy are used
	err  error
}

type calmState struct {
	open bool
	set  CalmSpec // the settings on screen
	btns []*Button

	songs []CalmSpec // everything made so far, for PREVIOUS / NEXT
	cur   int

	ready   CalmSpec // what pcm holds
	pcm     []byte
	player  *audio.Player
	job     atomic.Int64
	busy    atomic.Bool
	percent atomic.Int64
	done    chan calmDone
	want    *CalmSpec // render this as soon as the running one has stopped

	likeCh  chan calmLike
	picking atomic.Bool
	volume  float64
	vol     *Slider
	volDrag bool
	saved   string // file name shown next to SAVE WAV
}

func (g *Game) calmOpen() bool { return g.cs != nil && g.cs.open }

func (g *Game) calmToggle() {
	if g.cs == nil {
		g.cs = &calmState{cur: -1, done: make(chan calmDone, 1), likeCh: make(chan calmLike, 1)}
		g.cs.set = CalmSpec{Seconds: 120}
		g.cs.setMode(CalmOrbit)
		g.cs.volume = 1
		g.cs.load()
		g.buildCalmUI()
	}
	c := g.cs
	c.open = !c.open
	if !c.open {
		c.cancel()
		c.stop()
		c.save()
		g.setStatus("Ready.")
		return
	}
	g.eng.SetPlaying(false)
	g.setStatus("Pick a mode and press MAKE NEW SONG.")
}

func (c *calmState) setMode(m CalmMode) {
	c.set.Mode = m
	c.set.BPM = calmModes[m].BPM
	c.set.Drums = calmModes[m].Drums
}

func (c *calmState) playing() bool { return c.player != nil && c.player.IsPlaying() }

func (c *calmState) stop() {
	if c.player != nil {
		c.player.Pause()
		c.player.Close()
		c.player = nil
	}
}

// cancel ends a render that is still running.
func (c *calmState) cancel() {
	c.job.Add(1)
	c.want = nil
}

// ---------------------------------------------------------------- actions

func (g *Game) calmMake() {
	c := g.cs
	sp := c.set
	sp.Seed = rand.Int63n(900000) + 100000
	g.calmAdd(sp)
}

// calmSurprise picks the mode, mood, speed and drums by itself (not the length).
func (g *Game) calmSurprise() {
	c := g.cs
	c.setMode(CalmMode(rand.Intn(int(numCalmModes))))
	c.set.Happy = rand.Intn(2) == 0
	c.set.BPM += float64(rand.Intn(5)-2) * 4
	if rand.Intn(5) == 0 {
		c.set.Drums = !c.set.Drums
	}
	g.calmMake()
}

// calmChange keeps the tune but uses the settings on screen.
func (g *Game) calmChange() {
	c := g.cs
	sp := c.set
	sp.Seed = c.songs[c.cur].Seed
	g.calmAdd(sp)
}

func (g *Game) calmAdd(sp CalmSpec) {
	c := g.cs
	c.songs = append(c.songs, sp)
	if len(c.songs) > calmHistory {
		c.songs = c.songs[len(c.songs)-calmHistory:]
	}
	c.cur = len(c.songs) - 1
	g.calmRender(sp)
	if err := c.save(); err != nil {
		g.setStatus("Could not remember this song: " + err.Error())
	}
}

func (g *Game) calmGo(d int) {
	c := g.cs
	c.cur += d
	c.set = c.songs[c.cur]
	g.calmRender(c.set)
}

func (g *Game) calmRender(sp CalmSpec) {
	c := g.cs
	c.stop()
	job := c.job.Add(1)
	if !c.busy.CompareAndSwap(false, true) {
		c.want = &sp // the old one stops within a moment
		return
	}
	c.want = nil
	c.pcm = nil
	c.saved = ""
	c.percent.Store(0)
	g.setStatus("Writing your song ...")
	go func() {
		pcm := RenderCalm(sp, func(f float64) bool {
			c.percent.Store(int64(f * 100))
			return c.job.Load() == job
		})
		c.done <- calmDone{job, sp, pcm}
	}()
}

func (g *Game) calmPlay() {
	c := g.cs
	if c.playing() {
		c.stop()
		return
	}
	if c.pcm == nil { // a remembered song: write it again first
		if c.cur >= 0 && !c.busy.Load() {
			g.calmGo(0)
		}
		return
	}
	ctx := audio.CurrentContext()
	if ctx == nil {
		return
	}
	c.stop()
	c.player = ctx.NewPlayerFromBytes(c.pcm)
	c.player.SetVolume(c.volume * c.volume) // squared feels even to the ear
	c.player.Play()
}

func calmLenName(s int) string {
	if s%60 == 0 {
		return fmt.Sprintf("%d min", s/60)
	}
	if s < 60 {
		return fmt.Sprintf("%d sec", s)
	}
	return fmt.Sprintf("%d min %d sec", s/60, s%60)
}

func (g *Game) calmSave() {
	c := g.cs
	sp := c.ready
	mood := "Dreamy"
	if sp.Happy {
		mood = "Happy"
	}
	drums := ""
	if sp.Drums != calmModes[sp.Mode].Drums {
		drums = map[bool]string{true: "_drums", false: "_nodrums"}[sp.Drums]
	}
	name := fmt.Sprintf("%s_%s_%s_%.0fbpm%s_%ds_%d.wav",
		strings.ReplaceAll(sp.Title(), " ", "_"),
		strings.ReplaceAll(strings.Title(strings.ToLower(calmModes[sp.Mode].Name)), " ", "_"),
		mood, sp.BPM, drums, sp.Seconds, sp.Seed)
	path := filepath.Join("exports", name)
	os.MkdirAll("exports", 0o755)
	if err := writePCMWav(path, c.pcm); err != nil {
		g.setStatus("Could not save: " + err.Error())
		return
	}
	c.saved = sp.Title()
	if full, err := filepath.Abs(path); err == nil {
		path = full
	}
	g.setStatus("Saved " + path)
}

func (g *Game) calmFolder() {
	os.MkdirAll("exports", 0o755)
	p, err := filepath.Abs("exports")
	if err == nil {
		err = openFolder(p)
	}
	if err != nil {
		g.setStatus("Could not open the folder: " + p)
	}
}

func writePCMWav(path string, pcm []byte) error {
	h := make([]byte, 44)
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(pcm)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], 2)
	binary.LittleEndian.PutUint32(h[24:], SampleRate)
	binary.LittleEndian.PutUint32(h[28:], SampleRate*4)
	binary.LittleEndian.PutUint16(h[32:], 4)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(pcm)))
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err = f.Write(h); err == nil {
		_, err = f.Write(pcm)
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// ---------------------------------------------------------------- "like this song"

// calmLikeFile reads only the speed and the mood (major / minor) of a song
// and picks the closest mode. No notes or samples are taken from it.
func calmLikeFile(name string, data []byte) (res calmLike) {
	res.name = name
	defer func() {
		if recover() != nil {
			res.err = errors.New("unreadable file")
		}
	}()
	var m *module
	var err error
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xm":
		m, err = parseXM(data)
	case ".it":
		m, err = parseIT(data)
	case ".mod":
		m, err = parseMOD(data)
	default:
		err = errors.New("only .xm, .mod and .it songs can be opened")
	}
	if err != nil {
		res.err = err
		return
	}
	bpm := float64(m.tempo) * 6 / float64(max(1, m.speed))
	for bpm > 145 {
		bpm /= 2
	}
	for bpm < 62 {
		bpm *= 2
	}
	sp := &res.spec
	sp.BPM = math.Round(bpm)
	switch {
	case bpm >= 108:
		sp.Mode = PixelNight
	case bpm >= 84:
		sp.Mode = CalmOrbit
	default:
		sp.Mode = SoftClouds
	}
	sp.Happy = songIsMajor(data)
	return
}

// songIsMajor compares the notes used with typical major and minor songs.
func songIsMajor(data []byte) bool {
	d := append([]byte(nil), data...)
	if len(d) > 74 && strings.HasPrefix(string(d), "Extended Module: ") {
		d[74] |= 1 // old-style XM: the note names are the same
	}
	m, err := TrkRead(d)
	if err != nil {
		return false
	}
	var pc [12]float64
	roles := AnalyseRoles(m, nil)
	m.walkCells(func(pat, row, ch int, c trkNote, inst int) {
		if c.Note < 1 || c.Note > 96 || inst < 1 || inst > len(m.Insts) || roles[inst-1].Role.IsDrum() {
			return
		}
		if s := m.Insts[inst-1].sampleAt(int(c.Note) - 1); s != nil {
			pc[((int(c.Note)-1+int(s.RelNote))%12+12)%12]++
		}
	})
	maj := [12]float64{6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88}
	mnr := [12]float64{6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17}
	fit := func(p [12]float64) float64 {
		best := -2.0
		for k := 0; k < 12; k++ {
			var mx, my, xy, xx, yy float64
			for i := range pc {
				mx += pc[i] / 12
				my += p[i] / 12
			}
			for i := range pc {
				a, b := pc[(i+k)%12]-mx, p[i]-my
				xy += a * b
				xx += a * a
				yy += b * b
			}
			if xx > 0 {
				best = math.Max(best, xy/math.Sqrt(xx*yy))
			}
		}
		return best
	}
	return fit(maj) > fit(mnr)
}

func (g *Game) calmPick() {
	c := g.cs
	if !canOpenDialog {
		g.setStatus("Drop an .xm, .mod or .it song onto this window.")
		return
	}
	if !c.picking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer c.picking.Store(false)
		p := openSongDialog()
		if p == "" {
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			c.likeCh <- calmLike{name: filepath.Base(p), err: err}
			return
		}
		c.likeCh <- calmLikeFile(filepath.Base(p), b)
	}()
}

func (g *Game) calmUseLike(l calmLike) {
	c := g.cs
	if l.err != nil {
		g.setStatus(l.name + ": " + l.err.Error())
		return
	}
	c.setMode(l.spec.Mode)
	c.set.BPM, c.set.Happy = l.spec.BPM, l.spec.Happy
	g.calmMake()
	g.setStatus("Speed and mood taken from " + l.name + ". Writing a new song ...")
}

// ---------------------------------------------------------------- window

func (g *Game) buildCalmUI() {
	c := g.cs
	add := func(x, y, w, h float64, label string, active, enabled func() bool, click func()) {
		c.btns = append(c.btns, &Button{x: x, y: y, w: w, h: h, label: func() string { return label },
			active: active, enabled: enabled, click: click})
	}
	has := func() bool { return c.pcm != nil }
	made := func() bool { return c.cur >= 0 }

	add(1040, 14, 116, 36, "BACK", nil, nil, g.calmToggle)
	for i := range calmModes {
		m := CalmMode(i)
		add(24+float64(i)*382, 112, 368, 56, calmModes[i].Name,
			func() bool { return c.set.Mode == m }, nil, func() { c.setMode(m) })
	}

	step := func(y float64, dec, inc func()) {
		add(150, y, 40, 36, "-", nil, nil, dec)
		add(370, y, 40, 36, "+", nil, nil, inc)
	}
	length := func(d int) func() {
		return func() {
			k := 0
			for i, v := range calmLengths {
				if v <= c.set.Seconds {
					k = i
				}
			}
			c.set.Seconds = calmLengths[clampInt(k+d, 0, len(calmLengths)-1)]
		}
	}
	step(240, length(-1), length(1))
	step(290, func() { c.set.BPM = math.Max(60, c.set.BPM-4) }, func() { c.set.BPM = math.Min(150, c.set.BPM+4) })
	add(150, 340, 126, 36, "DREAMY", func() bool { return !c.set.Happy }, nil, func() { c.set.Happy = false })
	add(284, 340, 126, 36, "HAPPY", func() bool { return c.set.Happy }, nil, func() { c.set.Happy = true })
	add(150, 390, 126, 36, "ON", func() bool { return c.set.Drums }, nil, func() { c.set.Drums = true })
	add(284, 390, 126, 36, "OFF", func() bool { return !c.set.Drums }, nil, func() { c.set.Drums = false })

	add(560, 240, 290, 64, "MAKE NEW SONG", nil, nil, g.calmMake)
	add(866, 240, 290, 64, "SAME TUNE, NEW SETTINGS", nil, func() bool {
		if !made() {
			return false
		}
		a, b := c.set, c.songs[c.cur]
		a.Seed = b.Seed
		return a != b
	}, g.calmChange)
	add(560, 340, 290, 36, "MAKE ONE LIKE A SONG FILE ...", nil, func() bool { return !c.picking.Load() }, g.calmPick)

	add(866, 340, 290, 36, "SURPRISE ME", nil, nil, g.calmSurprise)

	add(24, 560, 130, 48, "PREVIOUS", nil, func() bool { return c.cur > 0 }, func() { g.calmGo(-1) })
	add(162, 560, 160, 48, "", nil, func() bool { return made() && !c.busy.Load() }, g.calmPlay)
	c.btns[len(c.btns)-1].label = func() string {
		if c.playing() {
			return "STOP"
		}
		return "PLAY"
	}
	add(330, 560, 130, 48, "NEXT", nil, func() bool { return c.cur < len(c.songs)-1 }, func() { g.calmGo(1) })
	add(866, 560, 290, 48, "SAVE WAV", nil, has, g.calmSave)
	add(866, 618, 290, 36, "OPEN SONGS FOLDER", nil, nil, g.calmFolder)
	c.vol = &Slider{label: "VOLUME", ptr: &c.volume, min: 0, max: 1, format: pct, x: 490, y: 571}
}

func (g *Game) updateCalm() {
	c := g.cs
	mx, my := ebiten.CursorPosition()
	fx, fy := float64(mx), float64(my)
	left := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)

	select {
	case d := <-c.done:
		c.busy.Store(false)
		if d.pcm != nil && d.job == c.job.Load() {
			c.pcm, c.ready = d.pcm, d.spec
			g.setStatus("Ready. SAVE WAV keeps it, MAKE NEW SONG writes another one.")
			g.calmPlay()
		} else if c.want != nil {
			g.calmRender(*c.want)
		}
	default:
	}
	select {
	case l := <-c.likeCh:
		g.calmUseLike(l)
	default:
	}
	if files := ebiten.DroppedFiles(); files != nil {
		found := false
		fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || found || !isModuleFile(p) {
				return nil
			}
			if b, e := fs.ReadFile(files, p); e == nil {
				found = true
				g.calmUseLike(calmLikeFile(filepath.Base(p), b))
			}
			return nil
		})
		if !found {
			g.setStatus("Only .xm, .mod and .it songs can be opened.")
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsKeyJustPressed(ebiten.KeyN) {
		g.calmToggle()
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		g.calmPlay()
	}
	pressButtons(c.btns, fx, fy, left)
	// volume (for listening only, the saved file is always full level)
	if left && c.vol.hit(fx, fy) {
		c.volDrag = true
	}
	_, wheel := ebiten.Wheel()
	if c.volDrag {
		c.vol.setFromMouse(fx)
		c.volDrag = ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	} else if wheel != 0 && inRect(fx, fy, c.vol.x, c.vol.y, 340, 26) {
		c.vol.nudge(math.Copysign(1, wheel))
	}
	if c.player != nil {
		c.player.SetVolume(c.volume * c.volume)
	}
	// click on the bar to jump
	if left && c.player != nil && c.pcm != nil && inRect(fx, fy, 24, 510, 1132, 30) {
		t := (fx - 24) / 1132 * float64(len(c.pcm)/4) / SampleRate
		c.player.SetPosition(time.Duration(t * float64(time.Second)))
	}
}

func mmss(s float64) string { return fmt.Sprintf("%d:%02d", int(s)/60, int(s)%60) }

func (g *Game) drawCalm(dst *ebiten.Image) {
	c := g.cs
	dst.Fill(colBG)
	drawText(dst, "NEW SONG", 24, 8, 30, colText, false)
	drawText(dst, "writes a brand new calm song every time", 212, 22, 14, colDim, false)
	for _, b := range c.btns {
		g.drawButton(dst, b)
	}
	head := func(s string, x, y float64) { drawText(dst, s, x, y, 15, colText, false) }
	head("1.  PICK A MODE", 24, 82)
	for i, m := range calmModes {
		drawText(dst, m.Desc, 24+float64(i)*382+(368-textWidth(m.Desc, 13, false))/2, 174, 13, colDim, false)
	}
	head("2.  CHANGE IF YOU LIKE", 24, 210)
	head("3.  MAKE IT", 560, 210)
	head("4.  LISTEN AND SAVE", 24, 470)

	for _, r := range []struct {
		label, val string
		y          float64
	}{{"LENGTH", calmLenName(c.set.Seconds), 240}, {"SPEED", fmt.Sprintf("%.0f BPM", c.set.BPM), 290}, {"MOOD", "", 340}, {"DRUMS", "", 390}} {
		drawText(dst, r.label, 24, r.y+9, 14, colDim, false)
		if r.val != "" {
			fillRect(dst, 196, r.y, 168, 36, colOff, 1)
			drawText(dst, r.val, 196+(168-textWidth(r.val, 15, false))/2, r.y+9, 15, colText, false)
		}
	}
	drawText(dst, "Opens an .xm, .mod or .it file and reads only its speed and mood.", 560, 384, 13, colDim, false)
	drawText(dst, "The tune is always new. You can also drop the file on this window.", 560, 402, 13, colDim, false)

	// progress / position bar
	fillRect(dst, 24, 510, 1132, 30, colOff, 1)
	green := color.RGBA{36, 110, 64, 255}
	msg := "no song yet"
	switch {
	case c.busy.Load():
		p := float64(c.percent.Load()) / 100
		fillRect(dst, 24, 510, 1132*p, 30, color.RGBA{60, 76, 130, 255}, 1)
		msg = fmt.Sprintf("writing your song ...  %.0f%%", p*100)
	case c.pcm != nil:
		total := float64(len(c.pcm)/4) / SampleRate
		at := 0.0
		if c.player != nil {
			at = math.Min(total, c.player.Position().Seconds())
		}
		fillRect(dst, 24, 510, 1132*at/total, 30, green, 1)
		mood := "dreamy"
		if c.ready.Happy {
			mood = "happy"
		}
		msg = fmt.Sprintf("%s / %s     \"%s\"     %s, %s     song %d of %d", mmss(at), mmss(total), c.ready.Title(),
			calmModes[c.ready.Mode].Name, mood, c.cur+1, len(c.songs))
	case c.cur >= 0:
		msg = fmt.Sprintf("press PLAY to hear \"%s\" again     song %d of %d", c.songs[c.cur].Title(), c.cur+1, len(c.songs))
	}
	drawText(dst, msg, 24+(1132-textWidth(msg, 14, false))/2, 516, 14, colText, false)
	c.vol.draw(dst)
	if c.saved != "" {
		s := "SAVED  \"" + c.saved + "\""
		drawText(dst, s, 850-textWidth(s, 14, false), 628, 14, lampOn, false)
	}
	drawText(dst, "SPACE = play / stop     click the bar to jump     N or ESC = back", 24, 626, 13, colDim, false)
	drawText(dst, g.getStatus(), 24, 714, 14, colDim, false)
}
