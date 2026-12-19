// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// main.go - TechnoForge window, controls and live audio (Ebitengine).
//
//   F1 About (about.go)
//   N  NEW SONG screen (calm songs, calmui.go)      M  REMIX screen
//   SPACE  play / stop          R  new random pattern (same style)
//   Click or drag on the grid to draw steps.
//   Bass row: drag up/down = pitch, right-click = accent, shift+click = slide.

import (
	"bytes"
	"fmt"
	"image/color"
	"log"
	"math"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// Smaller = snappier knobs but more risk of crackles on a slow PC.
const audioBufferMs = 60

const (
	winW = 1180
	winH = 740

	gridX0    = 120.0
	cellW     = 46.0
	cellH     = 32.0
	cellPitch = 50.0
	rowY0     = 150.0
	rowPitch  = 40.0
	bassY     = 350.0
	bassH     = 52.0

	nBands = 32
	specN  = 2048
)

var rowNames = [...]string{"KICK", "CLAP", "HAT", "OPEN HAT", "PERC", "BASS"}

var (
	colBG     = color.RGBA{10, 10, 16, 255}
	colOff    = color.RGBA{30, 30, 44, 255}
	colOffAlt = color.RGBA{40, 40, 58, 255}
	colText   = color.RGBA{215, 218, 235, 255}
	colDim    = color.RGBA{120, 124, 150, 255}
	colWhite  = color.RGBA{255, 255, 255, 255}
	rowColors = [...]color.RGBA{
		{255, 70, 80, 255},   // kick
		{255, 170, 40, 255},  // clap
		{70, 220, 255, 255},  // hat
		{80, 140, 255, 255},  // open hat
		{190, 100, 255, 255}, // perc
		{80, 255, 140, 255},  // bass
	}
	colAccent = color.RGBA{255, 80, 200, 255}
)

// ---------------------------------------------------------------------
// drawing helpers
// ---------------------------------------------------------------------

var (
	whitePx   *ebiten.Image
	fontReg   *text.GoTextFaceSource
	fontMono  *text.GoTextFaceSource
	faceCache = map[int]*text.GoTextFace{}
)

func initGfx() {
	whitePx = ebiten.NewImage(1, 1)
	whitePx.Fill(color.White)
	var err error
	fontReg, err = text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		log.Fatal(err)
	}
	fontMono, err = text.NewGoTextFaceSource(bytes.NewReader(gomono.TTF))
	if err != nil {
		log.Fatal(err)
	}
}

func face(size int, mono bool) *text.GoTextFace {
	key := size * 2
	src := fontReg
	if mono {
		key++
		src = fontMono
	}
	if f, ok := faceCache[key]; ok {
		return f
	}
	f := &text.GoTextFace{Source: src, Size: float64(size)}
	faceCache[key] = f
	return f
}

func fillRect(dst *ebiten.Image, x, y, w, h float64, c color.RGBA, alpha float64) {
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(w, h)
	op.GeoM.Translate(x, y)
	a := float32(alpha)
	op.ColorScale.Scale(float32(c.R)/255*a, float32(c.G)/255*a, float32(c.B)/255*a, a)
	dst.DrawImage(whitePx, op)
}

func drawText(dst *ebiten.Image, s string, x, y float64, size int, c color.RGBA, mono bool) {
	op := &text.DrawOptions{}
	op.GeoM.Translate(x, y)
	op.ColorScale.ScaleWithColor(c)
	text.Draw(dst, s, face(size, mono), op)
}

func textWidth(s string, size int, mono bool) float64 {
	w, _ := text.Measure(s, face(size, mono), 0)
	return w
}

func inRect(px, py, x, y, w, h float64) bool {
	return px >= x && px < x+w && py >= y && py < y+h
}

// ---------------------------------------------------------------------
// widgets
// ---------------------------------------------------------------------

type Button struct {
	x, y, w, h float64
	label      func() string
	active     func() bool // on/off buttons: is it on? (nil = plain button)
	enabled    func() bool // nil = always
	click      func()
	col        color.RGBA
	flash      int // frames left to show the press, so quick clicks are visible too
}

// pressButtons handles the mouse for a set of buttons.
func pressButtons(btns []*Button, fx, fy float64, left bool) {
	hit := (*Button)(nil)
	for _, b := range btns {
		if b.flash > 0 {
			b.flash--
		}
		if left && hit == nil && inRect(fx, fy, b.x, b.y, b.w, b.h) {
			hit = b
		}
	}
	if hit != nil && (hit.enabled == nil || hit.enabled()) {
		hit.flash = 10
		hit.click()
	}
}

type Slider struct {
	label    string
	ptr      *float64
	min, max float64
	snap     float64
	format   func(float64) string
	x, y     float64
}

const (
	sliderTrackX = 112.0
	sliderTrackW = 170.0
)

func (s *Slider) hit(px, py float64) bool {
	return inRect(px, py, s.x+sliderTrackX-8, s.y, sliderTrackW+16, 26)
}

func (s *Slider) setFromMouse(px float64) {
	t := (px - (s.x + sliderTrackX)) / sliderTrackW
	t = math.Max(0, math.Min(1, t))
	v := s.min + t*(s.max-s.min)
	if s.snap > 0 {
		v = math.Round(v/s.snap) * s.snap
	}
	*s.ptr = v
}

func (s *Slider) nudge(dir float64) {
	step := (s.max - s.min) * 0.02
	if s.snap > 0 {
		step = s.snap
	}
	*s.ptr = math.Max(s.min, math.Min(s.max, *s.ptr+dir*step))
}

// ---------------------------------------------------------------------
// the app
// ---------------------------------------------------------------------

type Game struct {
	eng   *Engine
	pat   Pattern
	prm   Params
	style Style
	seed  int64

	buttons []*Button
	sliders []*Slider
	drag    *Slider

	painting  bool
	paintRow  int
	paintVal  bool
	bassDrag  bool
	bassCol   int
	bassY0    float64
	bassSemi0 int
	bassMoved bool
	bassWasOn bool

	scopeBuf []float32
	hann     []float64
	spec     [nBands]float64
	bandCoef [nBands]float64

	statusMu  sync.Mutex
	status    string
	exporting atomic.Bool

	// learning from tracker modules (learnui.go)
	lib       *Library
	blend     float64 // share of a second learned song mixed in (0..0.5)
	learning  atomic.Bool
	learnCh   chan learnResult
	learnName string // song(s) the current LEARNED pattern is based on
	tunedFor  string

	songBars int // length of the SONG arrangement when played live
	rm       *remixState
	cs       *calmState // the NEW SONG screen
	about    aboutState
}

var noteNames = [...]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

func noteName(root float64, semi int) string {
	m := 33 + int(math.Round(root)) + semi // A1 = MIDI 33
	return noteNames[m%12]
}

func NewGame(eng *Engine) *Game {
	g := &Game{eng: eng, learnCh: make(chan learnResult, 1)}
	g.lib = loadLibrary()
	g.songBars = 64
	g.prm = DefaultParams()
	g.style = StyleMinimal
	ApplyStyle(&g.prm, g.style)
	g.seed = rand.Int63n(900000) + 100000
	g.pat = Generate(g.style, g.seed)
	g.push()

	g.scopeBuf = make([]float32, specN)
	g.hann = make([]float64, specN)
	for i := range g.hann {
		g.hann[i] = 0.5 - 0.5*math.Cos(twoPi*float64(i)/float64(specN-1))
	}
	for b := 0; b < nBands; b++ {
		f := 40 * math.Pow(14000.0/40.0, float64(b)/float64(nBands-1))
		g.bandCoef[b] = 2 * math.Cos(twoPi*f/SampleRate)
	}
	if g.lib != nil {
		g.setStatus(fmt.Sprintf("Ready.  %d learned song(s) loaded - press LEARNED to use them.  SPACE = play/stop,  R = new pattern.", len(g.lib.Usable())))
	} else {
		g.setStatus("Ready.  SPACE = play/stop,  R = new random pattern.  Drop .xm/.mod/.it files on the window to learn their style.")
	}
	g.buildUI()
	return g
}

func (g *Game) push() {
	g.eng.Set(g.pat, g.prm)
	if g.prm.Mode == 2 {
		g.eng.SetSong(g.songMaker()(g.songBars))
	}
}

// songMaker captures what the arrangement is built from (the pattern on
// screen, the seed and the style / learned song) so it can be used later,
// for example by the export thread.
func (g *Game) songMaker() func(bars int) *Song {
	base, seed, phrase, style := g.pat, g.seed, g.prm.Phrase, g.style
	var pr *Profile
	if style == StyleLearned {
		pr = g.currentProfile()
	}
	return func(bars int) *Song {
		gen := func(k int64) Pattern {
			if pr != nil {
				return GenerateLearned(pr, k)
			}
			return Generate(style, k)
		}
		return BuildSong(SongOpts{Bars: bars, Phrase: phrase, Seed: seed, Base: base, Gen: gen})
	}
}

func (g *Game) setStatus(s string) {
	g.statusMu.Lock()
	g.status = s
	g.statusMu.Unlock()
}

func (g *Game) getStatus() string {
	g.statusMu.Lock()
	defer g.statusMu.Unlock()
	return g.status
}

func (g *Game) regen() {
	if g.style == StyleLearned {
		if pr := g.currentProfile(); pr != nil {
			g.learnName = pr.Name
			g.tuneTo(pr)
			g.pat = GenerateLearned(pr, g.seed)
			g.push()
			return
		}
		g.style = StyleMinimal // nothing learned (yet): fall back
		ApplyStyle(&g.prm, g.style)
	}
	g.pat = Generate(g.style, g.seed)
	g.push()
}

// tuneTo takes the tempo of a learned song, once per song, so sliders you
// move by hand are not reset every time you step the seed within one song.
func (g *Game) tuneTo(pr *Profile) {
	if g.tunedFor == pr.Name {
		return
	}
	g.tunedFor = pr.Name
	g.prm.BPM = pr.BPM
}

func (g *Game) setStyle(s Style) {
	if s == StyleLearned && len(g.libUsable()) == 0 {
		g.setStatus("Nothing learned yet - drop .xm / .mod / .it files on this window, or put them in a 'modules' folder and press LEARN.")
		return
	}
	g.style = s
	ApplyStyle(&g.prm, s)
	g.regen()
}

func (g *Game) reroll() {
	g.seed = rand.Int63n(900000) + 100000
	g.regen()
}

// randomizeAll picks a random style, a new seed/pattern and random values
// for every slider. MASTER is left alone so the volume never jumps, and the
// level sliders / cutoff avoid their silent end so the result is always audible.
func (g *Game) randomizeAll() {
	g.style = Style(rand.Intn(int(NumStyles)))
	ApplyStyle(&g.prm, g.style)
	g.seed = rand.Int63n(900000) + 100000
	g.pat = Generate(g.style, g.seed)

	for _, s := range g.sliders {
		if s.ptr == &g.prm.Master {
			continue
		}
		lo := 0.0
		if s.ptr == &g.prm.BassVol || s.ptr == &g.prm.HatVol {
			lo = 0.4
		}
		if s.ptr == &g.prm.Cutoff {
			lo = 0.15
		}
		v := s.min + (lo+rand.Float64()*(1-lo))*(s.max-s.min)
		if s.snap > 0 {
			v = math.Round(v/s.snap) * s.snap
		}
		*s.ptr = v
	}
	g.prm.Fills = rand.Intn(4) != 0
	g.push()
	g.setStatus(fmt.Sprintf("Randomized everything: %s, seed %d, %.0f BPM.  Press again for another.",
		styleNames[g.style], g.seed, g.prm.BPM))
}

func (g *Game) libUsable() []*Profile {
	if g.lib == nil {
		return nil
	}
	return g.lib.Usable()
}

var songLengths = []int{32, 48, 64, 96, 128, 160}

// stepSongBars changes how long the live SONG is ( [ and ] keys ).
func (g *Game) stepSongBars(dir int) {
	i := 0
	for j, v := range songLengths {
		if v == g.songBars {
			i = j
		}
	}
	i = clampInt(i+dir, 0, len(songLengths)-1)
	g.songBars = songLengths[i]
	g.push()
	g.setStatus(fmt.Sprintf("SONG length: %d bars = %.0f s at %.0f BPM", g.songBars, float64(g.songBars)*240/g.prm.BPM, g.prm.BPM))
}

func (g *Game) togglePlay() { g.eng.SetPlaying(!g.eng.Playing()) }

func (g *Game) startExport(sec float64) {
	if !g.exporting.CompareAndSwap(false, true) {
		g.setStatus("Still saving the last one, one moment ...")
		return
	}
	pat, prm, style, seed := g.pat, g.prm, g.style, g.seed
	mk := g.songMaker()
	g.setStatus(fmt.Sprintf("Rendering %.0f s ...", sec))
	go func() {
		defer g.exporting.Store(false)
		tag := fmt.Sprintf("%s_%d", styleNames[style], seed)
		if prm.Mode == 1 {
			tag += "_drop"
		}
		if prm.Mode == 2 {
			tag += fmt.Sprintf("_song%d", prm.Phrase)
		}
		info, err := ExportWAV(pat, prm, sec, "exports", tag, mk)
		if err != nil {
			g.setStatus("Export failed: " + err.Error())
			return
		}
		g.setStatus(fmt.Sprintf("Saved %s   (%d bars at %.1f BPM = exactly %.0f s, loops seamlessly)",
			info.Path, info.Bars, info.BPM, sec))
	}()
}

func pct(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }

func (g *Game) addBtn(x, y, w, h float64, label string, active func() bool, click func(), col color.RGBA) {
	g.buttons = append(g.buttons, &Button{x: x, y: y, w: w, h: h,
		label: func() string { return label }, active: active, click: click, col: col})
}

func (g *Game) buildUI() {
	cyan := color.RGBA{70, 220, 255, 255}
	green := color.RGBA{90, 255, 150, 255}
	orange := color.RGBA{255, 170, 40, 255}

	g.addBtn(1010, 14, 146, 36, "NEW SONG", nil, g.calmToggle, green)
	g.addBtn(908, 14, 94, 36, "ABOUT", nil, g.showAbout, cyan)

	// transport
	g.buttons = append(g.buttons, &Button{x: 24, y: 64, w: 110, h: 34,
		label: func() string {
			if g.eng.Playing() {
				return "STOP"
			}
			return "PLAY"
		},
		active: g.eng.Playing, click: g.togglePlay, col: green})

	// styles
	for i := 0; i < int(NumStyles); i++ {
		st := Style(i)
		g.addBtn(152+float64(i)*108, 64, 100, 34, styleNames[i],
			func() bool { return g.style == st }, func() { g.setStyle(st) }, cyan)
	}

	// learned style + learning
	g.addBtn(1038, 64, 110, 34, "LEARNED", func() bool { return g.style == StyleLearned },
		func() { g.setStyle(StyleLearned) }, colAccent)
	g.addBtn(940, 64, 90, 34, "LEARN", func() bool { return g.learning.Load() }, g.learnFolder, orange)
	mixes := []float64{0, 0.25, 0.5}
	g.addBtn(1012, 106, 64, 30, "MIX", nil, func() {
		for i, v := range mixes {
			if v == g.blend {
				g.blend = mixes[(i+1)%len(mixes)]
				break
			}
		}
		g.setStatus(fmt.Sprintf("Learned-style mix: %.0f%% of a second song.", g.blend*100))
		if g.style == StyleLearned {
			g.regen()
		}
	}, cyan)

	g.addBtn(1082, 106, 74, 30, "REMIX", func() bool { return g.rm != nil && g.rm.open }, g.remixToggle, green)

	// seed
	g.addBtn(596, 64, 34, 34, "<", nil, func() { g.seed--; g.regen() }, colDim)
	g.addBtn(784, 64, 34, 34, ">", nil, func() { g.seed++; g.regen() }, colDim)
	g.addBtn(830, 64, 100, 34, "REROLL", nil, g.reroll, orange)

	// arrangement
	g.addBtn(24, 106, 58, 30, "LOOP", func() bool { return g.prm.Mode == 0 },
		func() { g.prm.Mode = 0; g.push() }, cyan)
	g.addBtn(88, 106, 112, 30, "BUILD+DROP", func() bool { return g.prm.Mode == 1 },
		func() { g.prm.Mode = 1; g.push() }, cyan)
	g.addBtn(206, 106, 54, 30, "SONG", func() bool { return g.prm.Mode == 2 },
		func() { g.prm.Mode = 2; g.push() }, colAccent)
	g.addBtn(268, 106, 42, 30, "4+4", func() bool { return g.prm.BuildBars == 4 },
		func() { g.prm.BuildBars, g.prm.DropBars = 4, 4; g.push() }, cyan)
	g.addBtn(316, 106, 42, 30, "8+8", func() bool { return g.prm.BuildBars == 8 },
		func() { g.prm.BuildBars, g.prm.DropBars = 8, 8; g.push() }, cyan)
	g.addBtn(364, 106, 58, 30, "FILLS", func() bool { return g.prm.Fills },
		func() { g.prm.Fills = !g.prm.Fills; g.push() }, cyan)
	// SONG mode: a fresh pattern every 8 or 16 bars
	g.addBtn(430, 106, 52, 30, "8 BAR", func() bool { return g.prm.Phrase != 16 },
		func() { g.prm.Phrase = 8; g.push() }, colAccent)
	g.addBtn(488, 106, 58, 30, "16 BAR", func() bool { return g.prm.Phrase == 16 },
		func() { g.prm.Phrase = 16; g.push() }, colAccent)

	// export
	for i, e := range []struct {
		label string
		sec   float64
	}{{"15s", 15}, {"30s", 30}, {"1m", 60}, {"2m", 120}, {"3m", 180}, {"5m", 300}} {
		sec := e.sec
		g.addBtn(636+float64(i)*44, 106, 40, 30, e.label, nil, func() { g.startExport(sec) }, orange)
		g.buttons[len(g.buttons)-1].enabled = func() bool { return !g.exporting.Load() }
	}

	// randomize everything
	g.addBtn(904, 106, 100, 30, "RANDOMIZE", nil, g.randomizeAll, colAccent)

	// sliders: 3 columns x 5 rows
	p := &g.prm
	cols := [3][]*Slider{
		{
			{label: "BPM", ptr: &p.BPM, min: 90, max: 180, snap: 1, format: func(v float64) string { return fmt.Sprintf("%.0f", v) }},
			{label: "SWING", ptr: &p.Swing, min: 0, max: 0.35, format: func(v float64) string { return fmt.Sprintf("%.0f%%", 50+v*50) }},
			{label: "KICK LENGTH", ptr: &p.KickDecay, min: 0.12, max: 0.6, format: func(v float64) string { return fmt.Sprintf("%.0f ms", v*1000) }},
			{label: "KICK PUNCH", ptr: &p.KickPunch, min: 0, max: 1, format: pct},
			{label: "DRIVE", ptr: &p.Drive, min: 0, max: 1, format: pct},
		},
		{
			{label: "ROOT NOTE", ptr: &p.Root, min: 0, max: 11, snap: 1, format: func(v float64) string { return noteName(v, 0) }},
			{label: "CUTOFF", ptr: &p.Cutoff, min: 0, max: 1, format: func(v float64) string { return fmt.Sprintf("%.0f Hz", 100*math.Pow(60, v)) }},
			{label: "RESONANCE", ptr: &p.Reso, min: 0, max: 1, format: pct},
			{label: "ENV MOD", ptr: &p.EnvMod, min: 0, max: 1, format: pct},
			{label: "BASS LEVEL", ptr: &p.BassVol, min: 0, max: 1, format: pct},
		},
		{
			{label: "PUMP", ptr: &p.Duck, min: 0, max: 1, format: pct},
			{label: "REVERB", ptr: &p.Reverb, min: 0, max: 1, format: pct},
			{label: "DELAY", ptr: &p.Delay, min: 0, max: 1, format: pct},
			{label: "HATS", ptr: &p.HatVol, min: 0, max: 1, format: pct},
			{label: "MASTER", ptr: &p.Master, min: 0, max: 1, format: pct},
		},
	}
	for c, col := range cols {
		for r, s := range col {
			s.x = 24 + float64(c)*390
			s.y = 566 + float64(r)*28
			g.sliders = append(g.sliders, s)
		}
	}
}

// ---------------------------------------------------------------------
// grid helpers
// ---------------------------------------------------------------------

func cellX(i int) float64 { return gridX0 + float64(i)*cellPitch + float64(i/4)*8 }

func rowTop(row int) float64 {
	if row == 5 {
		return bassY
	}
	return rowY0 + float64(row)*rowPitch
}

func (g *Game) hitCell(px, py float64) (row, col int) {
	row, col = -1, -1
	for r := 0; r < 6; r++ {
		h := cellH
		if r == 5 {
			h = bassH
		}
		if py >= rowTop(r) && py < rowTop(r)+h {
			row = r
			break
		}
	}
	for i := 0; i < 16; i++ {
		if px >= cellX(i) && px < cellX(i)+cellW {
			col = i
			break
		}
	}
	return
}

func (g *Game) cell(row, col int) *bool {
	switch row {
	case 0:
		return &g.pat.Kick[col]
	case 1:
		return &g.pat.Clap[col]
	case 2:
		return &g.pat.Hat[col]
	case 3:
		return &g.pat.OHat[col]
	default:
		return &g.pat.Perc[col]
	}
}

func shiftHeld() bool {
	return ebiten.IsKeyPressed(ebiten.KeyShiftLeft) || ebiten.IsKeyPressed(ebiten.KeyShiftRight)
}

// ---------------------------------------------------------------------
// update
// ---------------------------------------------------------------------

func (g *Game) Update() error {
	if g.about.open {
		g.updateAbout()
		return nil
	}
	if g.calmOpen() {
		g.updateCalm()
		return nil
	}
	if g.remixOpen() {
		g.updateRemix()
		return nil
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyF1) {
		g.showAbout()
		return nil
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyN) {
		g.calmToggle()
		return nil
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyM) {
		g.remixToggle()
		return nil
	}
	mx, my := ebiten.CursorPosition()
	fx, fy := float64(mx), float64(my)
	left := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	right := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight)
	down := ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	_, wheel := ebiten.Wheel()

	if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		g.togglePlay()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyR) {
		g.reroll()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyA) {
		g.randomizeAll()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyL) {
		g.learnFolder()
	}
	for _, k := range []struct {
		key ebiten.Key
		dir int
	}{{ebiten.KeyBracketLeft, -1}, {ebiten.KeyBracketRight, 1}} {
		if inpututil.IsKeyJustPressed(k.key) {
			g.stepSongBars(k.dir)
		}
	}
	if files := ebiten.DroppedFiles(); files != nil {
		g.handleDrop(files)
	}
	select {
	case res := <-g.learnCh:
		g.applyLearned(res)
	default:
	}

	// buttons + sliders
	pressButtons(g.buttons, fx, fy, left)
	if left && creditHit(fx, fy) {
		g.showAbout()
	}
	if g.about.open || g.calmOpen() || g.remixOpen() {
		return nil // a button opened another screen
	}
	if left {
		for _, s := range g.sliders {
			if s.hit(fx, fy) {
				g.drag = s
			}
		}
	}
	if g.drag != nil {
		if down {
			g.drag.setFromMouse(fx)
			g.push()
		} else {
			g.drag = nil
		}
	}

	// grid
	row, col := g.hitCell(fx, fy)
	changed := false

	if left && row >= 0 && row < 5 && col >= 0 {
		p := g.cell(row, col)
		*p = !*p
		g.painting, g.paintRow, g.paintVal = true, row, *p
		changed = true
	}
	if g.painting {
		if down {
			if row == g.paintRow && col >= 0 {
				if p := g.cell(row, col); *p != g.paintVal {
					*p = g.paintVal
					changed = true
				}
			}
		} else {
			g.painting = false
		}
	}

	if row == 5 && col >= 0 {
		n := &g.pat.Bass[col]
		if left {
			if shiftHeld() {
				if n.On {
					n.Slide = !n.Slide
					changed = true
				}
			} else {
				g.bassDrag, g.bassCol = true, col
				g.bassY0, g.bassSemi0 = fy, n.Semi
				g.bassMoved, g.bassWasOn = false, n.On
				if !n.On {
					n.On = true
					changed = true
				}
			}
		}
		if right {
			n.Accent = !n.Accent
			if !n.On {
				n.On = true
			}
			changed = true
		}
		if wheel != 0 && n.On {
			n.Semi = clampInt(n.Semi+int(math.Copysign(1, wheel)), 0, 24)
			changed = true
		}
	}
	if g.bassDrag {
		if down {
			n := &g.pat.Bass[g.bassCol]
			if math.Abs(fy-g.bassY0) > 4 {
				g.bassMoved = true
			}
			if g.bassMoved {
				s := clampInt(g.bassSemi0+int((g.bassY0-fy)/5), 0, 24)
				if s != n.Semi {
					n.Semi = s
					changed = true
				}
			}
		} else {
			if !g.bassMoved && g.bassWasOn {
				g.pat.Bass[g.bassCol].On = false // plain click on a lit step turns it off
				changed = true
			}
			g.bassDrag = false
		}
	}
	if changed {
		g.push()
	}

	// wheel over sliders
	if wheel != 0 && row < 0 {
		for _, s := range g.sliders {
			if inRect(fx, fy, s.x, s.y, 340, 26) {
				s.nudge(math.Copysign(1, wheel))
				g.push()
			}
		}
	}

	g.updateSpectrum()
	return nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// updateSpectrum runs a Goertzel filter bank over the latest audio.
func (g *Game) updateSpectrum() {
	g.eng.Scope(g.scopeBuf)
	for b := 0; b < nBands; b++ {
		coef := g.bandCoef[b]
		var s1, s2 float64
		for i, v := range g.scopeBuf {
			s0 := float64(v)*g.hann[i] + coef*s1 - s2
			s2, s1 = s1, s0
		}
		pow := s1*s1 + s2*s2 - coef*s1*s2
		if pow < 0 {
			pow = 0
		}
		mag := math.Sqrt(pow) / (specN / 4)
		db := 20 * math.Log10(mag+1e-9)
		lvl := clamp((db+55)/55, 0, 1)
		g.spec[b] = math.Max(lvl, g.spec[b]*0.86)
	}
}

// ---------------------------------------------------------------------
// draw
// ---------------------------------------------------------------------

func (g *Game) Draw(screen *ebiten.Image) {
	if g.calmOpen() {
		g.drawCalm(screen)
		return
	}
	if g.remixOpen() {
		g.drawRemix(screen)
		return
	}
	screen.Fill(colBG)

	drawText(screen, "TECHNOFORGE", 24, 8, 30, colText, false)
	drawText(screen, "real-time techno synth  -  Go + Ebitengine", 262, 22, 14, colDim, false)
	g.drawCredit(screen)

	for _, b := range g.buttons {
		g.drawButton(screen, b)
	}
	drawText(screen, fmt.Sprintf("SEED %d", g.seed), 638, 73, 16, colText, true)
	drawText(screen, "EXPORT:", 572, 113, 14, colDim, false)

	g.drawGrid(screen)
	g.drawVisuals(screen)
	g.drawSliders(screen)
	g.drawInfo(screen)

	drawText(screen, g.getStatus(), 24, 714, 14, colDim, false)
	if g.about.open {
		g.drawAbout(screen)
	}
}

// Normal grey buttons: raised when up, sunken while pressed. On/off buttons
// stay sunken and light a small green lamp while they are on.
var (
	btnFace  = color.RGBA{74, 77, 92, 255}
	btnHover = color.RGBA{88, 92, 110, 255}
	btnDown  = color.RGBA{44, 46, 57, 255}
	btnLight = color.RGBA{132, 136, 158, 255}
	btnDark  = color.RGBA{22, 23, 30, 255}
	lampOn   = color.RGBA{80, 255, 120, 255}
	lampOff  = color.RGBA{40, 42, 52, 255}
)

func (g *Game) drawButton(dst *ebiten.Image, b *Button) {
	on := b.active != nil && b.active()
	drawNormalButton(dst, b.x, b.y, b.w, b.h, b.label(), 15, b.active != nil, on, b.flash > 0, b.enabled == nil || b.enabled())
}

func drawNormalButton(dst *ebiten.Image, x, y, w, h float64, label string, size int, toggle, on, flash, enabled bool) {
	mx, my := ebiten.CursorPosition()
	hover := enabled && inRect(float64(mx), float64(my), x, y, w, h)
	down := on || flash || (hover && ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft))
	face, tl, br := btnFace, btnLight, btnDark
	if hover {
		face = btnHover
	}
	if down {
		face, tl, br = btnDown, btnDark, btnLight
	}
	fillRect(dst, x-1, y-1, w+2, h+2, color.RGBA{0, 0, 0, 255}, 1)
	fillRect(dst, x, y, w, h, br, 1)
	fillRect(dst, x, y, w-2, h-2, tl, 1)
	fillRect(dst, x+2, y+2, w-4, h-4, face, 1)
	off := 0.0
	if down {
		off = 1
	}
	c := colText
	if !enabled {
		c = color.RGBA{112, 115, 130, 255}
	}
	if on {
		c = colWhite
	}
	ty := y + h/2 - float64(size)*0.62
	if toggle {
		ty -= 2
		lw := math.Min(26, w-14)
		lamp := lampOff
		if on {
			lamp = lampOn
		}
		fillRect(dst, x+(w-lw)/2+off, y+h-7+off, lw, 3, lamp, 1)
	}
	drawText(dst, label, x+(w-textWidth(label, size, false))/2+off, ty+off, size, c, false)
}

func (g *Game) drawGrid(dst *ebiten.Image) {
	step, _, _ := g.eng.Position()
	if !g.eng.Playing() {
		step = -1
	}

	for r := 0; r < 6; r++ {
		y := rowTop(r)
		h := cellH
		if r == 5 {
			h = bassH
		}
		drawText(dst, rowNames[r], 24, y+h/2-9, 14, rowColors[r], false)

		for i := 0; i < 16; i++ {
			x := cellX(i)
			bg := colOff
			if (i/4)%2 == 0 {
				bg = colOffAlt
			}
			fillRect(dst, x, y, cellW, h, bg, 1)

			if r < 5 {
				if *g.cell(r, i) {
					c := rowColors[r]
					fillRect(dst, x-3, y-3, cellW+6, h+6, c, 0.16)
					fillRect(dst, x, y, cellW, h, c, 1)
					fillRect(dst, x+3, y+3, cellW-6, 5, colWhite, 0.25)
				}
			} else {
				n := g.pat.Bass[i]
				if n.On {
					c := rowColors[5]
					if n.Accent {
						c = colAccent
					}
					bh := 6 + float64(n.Semi)/24*30
					fillRect(dst, x-3, y-3, cellW+6, h+6, c, 0.12)
					fillRect(dst, x+3, y+h-3-bh, cellW-6, bh, c, 1)
					drawText(dst, noteName(g.prm.Root, n.Semi), x+4, y+1, 12, colText, true)
					if n.Accent {
						drawText(dst, "A", x+cellW-12, y+1, 12, colAccent, true)
					}
					if n.Slide && i < 15 {
						gap := cellX(i+1) - (x + cellW)
						fillRect(dst, x+cellW, y+h-14, gap, 8, c, 1)
					}
				}
			}

			if i == step {
				fillRect(dst, x, y, cellW, h, colWhite, 0.22)
			}
		}
	}
	// playhead marker
	if step >= 0 {
		fillRect(dst, cellX(step), rowY0-10, cellW, 4, colWhite, 0.9)
	}
}

func (g *Game) drawVisuals(dst *ebiten.Image) {
	// LED spectrum
	const leds = 10
	bw := 920.0 / float64(nBands)
	for b := 0; b < nBands; b++ {
		on := int(g.spec[b]*leds + 0.5)
		x := 24 + float64(b)*bw
		for k := 0; k < leds; k++ {
			y := 526 - float64(k+1)*9
			c := color.RGBA{60, 255, 120, 255}
			if k >= 8 {
				c = color.RGBA{255, 70, 70, 255}
			} else if k >= 6 {
				c = color.RGBA{255, 210, 60, 255}
			}
			a := 0.10
			if k < on {
				a = 1
			}
			fillRect(dst, x, y, bw-4, 7, c, a)
		}
	}

	// scope
	const sx, sw, my = 972.0, 184.0, 481.0
	fillRect(dst, sx, my, sw, 1, colDim, 0.5)
	cols := int(sw / 2)
	per := len(g.scopeBuf) / cols
	for c := 0; c < cols; c++ {
		peak := 0.0
		for i := c * per; i < (c+1)*per; i++ {
			peak = math.Max(peak, math.Abs(float64(g.scopeBuf[i])))
		}
		h := math.Max(1, peak*46)
		fillRect(dst, sx+float64(c)*2, my-h, 1.5, h*2, color.RGBA{70, 220, 255, 255}, 0.9)
	}
}

func (g *Game) drawSliders(dst *ebiten.Image) {
	heads := [3]string{"DRUMS", "BASS", "MIX / FX"}
	for c, h := range heads {
		drawText(dst, h, 24+float64(c)*390, 546, 13, colAccent, false)
	}
	for _, s := range g.sliders {
		s.draw(dst)
	}
}

func (s *Slider) draw(dst *ebiten.Image) {
	drawText(dst, s.label, s.x, s.y+3, 13, colDim, false)
	tx := s.x + sliderTrackX
	fillRect(dst, tx, s.y+11, sliderTrackW, 4, colOff, 1)
	t := (*s.ptr - s.min) / (s.max - s.min)
	t = math.Max(0, math.Min(1, t))
	fillRect(dst, tx, s.y+11, sliderTrackW*t, 4, rowColors[2], 0.9)
	fillRect(dst, tx+sliderTrackW*t-5, s.y+3, 10, 20, colText, 1)
	drawText(dst, s.format(*s.ptr), s.x+sliderTrackX+sliderTrackW+14, s.y+4, 13, colText, true)
}

func (g *Game) drawInfo(dst *ebiten.Image) {
	x := 972.0
	line := func(y float64, k, v string) {
		drawText(dst, k, x, y, 13, colDim, false)
		drawText(dst, v, x+62, y, 13, colText, true)
	}
	bars := 4
	secs := 0.0
	if g.prm.Mode == 1 {
		bars = g.prm.BuildBars + g.prm.DropBars
	}
	if g.prm.Mode == 2 {
		bars = g.songBars
	}
	secs = float64(bars) * 240 / g.prm.BPM

	line(150, "STYLE", styleNames[g.style])
	line(170, "SEED", fmt.Sprintf("%d", g.seed))
	line(190, "BPM", fmt.Sprintf("%.0f", g.prm.BPM))
	if g.prm.Mode == 1 {
		line(210, "MODE", fmt.Sprintf("BUILD+DROP %d+%d", g.prm.BuildBars, g.prm.DropBars))
		line(230, "LENGTH", fmt.Sprintf("%d bars = %.1f s", bars, secs))
	} else if g.prm.Mode == 2 {
		ph := 8
		if g.prm.Phrase == 16 {
			ph = 16
		}
		line(210, "MODE", fmt.Sprintf("SONG, new /%d bars", ph))
		line(230, "LENGTH", fmt.Sprintf("%d bars = %.0f s", bars, secs))
	} else {
		line(210, "MODE", "LOOP")
		line(230, "LENGTH", fmt.Sprintf("1 bar = %.2f s", 240/g.prm.BPM))
	}
	now := "-"
	if g.eng.Playing() {
		_, bar, drop := g.eng.Position()
		if g.prm.Mode == 2 {
			kind, _, sb, sl := g.eng.SongPos()
			now = fmt.Sprintf("%s %d/%d", kind, sb+1, sl)
		} else if g.prm.Mode == 1 {
			if drop {
				now = fmt.Sprintf("DROP %d/%d", bar-g.prm.BuildBars+1, g.prm.DropBars)
			} else {
				now = fmt.Sprintf("BUILD %d/%d", bar+1, g.prm.BuildBars)
			}
		} else {
			now = fmt.Sprintf("BAR %d/4", bar+1)
		}
	}
	line(250, "NOW", now)
	if g.style == StyleLearned {
		name := g.learnName
		if len(name) > 17 {
			name = name[:16] + "~"
		}
		line(268, "SONG", name)
	}

	help := []string{
		"CLICK / DRAG   draw steps",
		"BASS  drag up/down = pitch",
		"BASS  right-click = accent",
		"BASS  shift+click = slide",
		"WHEEL on slider = fine tune",
		"SPACE play/stop    R reroll",
		"A = randomize everything",
		"L / drop .xm .mod .it = learn",
		"N = NEW SONG    M = REMIX",
		"[ ]  = SONG length",
	}
	for i, h := range help {
		drawText(dst, h, x, 290+float64(i)*15, 12, colDim, false)
	}
}

func (g *Game) Layout(outW, outH int) (int, int) { return winW, winH }

// ---------------------------------------------------------------------
// live audio
// ---------------------------------------------------------------------

// liveReader feeds the engine's output to Ebitengine as 16-bit stereo PCM.
type liveReader struct {
	eng  *Engine
	l, r []float32
}

func (lr *liveReader) Read(p []byte) (int, error) {
	n := len(p) / 4
	if n == 0 {
		return 0, nil
	}
	if cap(lr.l) < n {
		lr.l = make([]float32, n)
		lr.r = make([]float32, n)
	}
	l, r := lr.l[:n], lr.r[:n]
	lr.eng.Render(l, r)
	for i := 0; i < n; i++ {
		a, b := toInt16(l[i]), toInt16(r[i])
		p[i*4+0] = byte(a)
		p[i*4+1] = byte(uint16(a) >> 8)
		p[i*4+2] = byte(b)
		p[i*4+3] = byte(uint16(b) >> 8)
	}
	return n * 4, nil
}

var keepAlive *audio.Player // must stay referenced or audio stops

func main() {
	eng := NewEngine()

	audioErr := ""
	ctx := audio.NewContext(SampleRate)
	player, err := ctx.NewPlayer(&liveReader{eng: eng})
	if err != nil {
		audioErr = "No audio output: " + err.Error()
		log.Println(audioErr)
	} else {
		player.SetBufferSize(audioBufferMs * time.Millisecond)
		player.Play()
		keepAlive = player
	}

	initGfx()
	ebiten.SetWindowSize(winW, winH)
	ebiten.SetWindowTitle(AppName)
	setAppIcon()
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	game := NewGame(eng)
	if audioErr != "" {
		game.setStatus(audioErr + "  (WAV export still works)")
	}
	if err := ebiten.RunGame(game); err != nil {
		log.Fatal(err)
	}
}
