// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// remixui.go - the REMIX screen. Open it with the REMIX button (or M), load
// an .xm / .mod (drop it on the window or pick from the 'modules' folder),
// change it, listen, then save the new module file and/or a WAV.

import (
	"fmt"
	"image/color"
	"io/fs"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const remixDir = "remixes"

type rmRow struct {
	label    string
	val      func() string
	dec, inc func()
}

type remixState struct {
	open  bool
	name  string // file name of the loaded module
	orig  *trkModule
	roles []RoleInfo
	chRol []RemixRole
	opts  RemixOpts

	files   []string
	fileIdx int
	scroll  int

	btns   []*Button
	rows   []rmRow
	busy   atomic.Bool
	pcmCh  chan []byte
	job    atomic.Int64 // goes up on every STOP, so a late render is not played
	player *audio.Player
	built  bool

	playingRemix bool
}

var rmRoleCols = [...]color.RGBA{
	{90, 94, 120, 255},   // none
	{255, 90, 90, 255},   // kick
	{255, 170, 40, 255},  // snare
	{255, 235, 90, 255},  // hat
	{200, 235, 90, 255},  // open hat
	{90, 255, 150, 255},  // perc
	{80, 160, 255, 255},  // bass
	{200, 120, 255, 255}, // lead
}

var rmRoleShort = [...]string{"-", "K", "S", "H", "O", "P", "B", "L"}

// ---------------------------------------------------------------- opening / loading

func (g *Game) remixOpen() bool { return g.rm != nil && g.rm.open }

func (g *Game) remixToggle() {
	if g.rm == nil {
		g.rm = &remixState{opts: DefaultRemix(), pcmCh: make(chan []byte, 1)}
	}
	rm := g.rm
	rm.open = !rm.open
	if !rm.open {
		rm.stopPlayback()
		return
	}
	g.eng.SetPlaying(false) // the live synth is silent while remixing
	select {
	case <-rm.pcmCh:
	default:
	}
	if !rm.built {
		g.buildRemixUI()
		rm.built = true
	}
	g.remixScanFolder()
	if rm.orig == nil {
		if len(rm.files) > 0 {
			g.remixLoadFile(rm.files[0])
		} else {
			g.setStatus("Drop an .xm or .mod file onto this window to remix it (or put files in the 'modules' folder).")
		}
	}
}

func (g *Game) remixScanFolder() {
	rm := g.rm
	rm.files = nil
	ents, err := os.ReadDir(modulesDir)
	if err != nil {
		return
	}
	for _, e := range ents {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !e.IsDir() && (ext == ".xm" || ext == ".mod") {
			rm.files = append(rm.files, filepath.Join(modulesDir, e.Name()))
		}
	}
	sort.Strings(rm.files)
}

func (g *Game) remixLoadFile(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		g.setStatus("Could not read " + path)
		return
	}
	g.remixLoad(filepath.Base(path), b)
	for i, f := range g.rm.files {
		if f == path {
			g.rm.fileIdx = i
		}
	}
}

func (g *Game) remixLoad(name string, data []byte) {
	rm := g.rm
	m, err := TrkRead(data)
	if err != nil {
		g.setStatus(name + ": " + err.Error())
		return
	}
	rm.stopPlayback()
	rm.name, rm.orig = name, m
	seed := rm.opts.Seed
	rm.opts = DefaultRemix()
	rm.opts.Seed = seed
	rm.roles = AnalyseRoles(m, nil)
	rm.scroll = 0

	// the typical role of each channel (for the labels on the mute buttons)
	count := make([][rmRoleCount]int, m.Channels)
	m.walkCells(func(pat, row, ch int, c trkNote, inst int) {
		if c.Note >= 1 && c.Note <= 96 && inst >= 1 && inst <= len(rm.roles) {
			count[ch][rm.roles[inst-1].Role]++
		}
	})
	rm.chRol = make([]RemixRole, m.Channels)
	for c := range count {
		best := RmNone
		for r := RmKick; r < rmRoleCount; r++ {
			if count[c][r] > count[c][best] {
				best = r
			}
		}
		rm.chRol[c] = best
	}
	g.setStatus(fmt.Sprintf("Loaded %s - change things on the left, then PLAY REMIX.", name))
}

func (g *Game) remixDrop(fsys fs.FS) {
	var name string
	var data []byte
	fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		ext := strings.ToLower(filepath.Ext(p))
		if err != nil || d.IsDir() || data != nil || (ext != ".xm" && ext != ".mod" && ext != ".it") {
			return nil
		}
		if b, e := fs.ReadFile(fsys, p); e == nil {
			name, data = filepath.Base(p), b
		}
		return nil
	})
	if data == nil {
		g.setStatus("Drop an .xm or .mod file to remix.")
		return
	}
	g.remixLoad(name, data)
}

// ---------------------------------------------------------------- building the controls

func (rm *remixState) addBtn(x, y, w, h float64, label string, active func() bool, click func(), col color.RGBA) {
	rm.btns = append(rm.btns, &Button{x: x, y: y, w: w, h: h,
		label: func() string { return label }, active: active, click: click, col: col})
}

func cycle(p *int, n, d int) { *p = ((*p+d)%n + n) % n }

func (g *Game) buildRemixUI() {
	rm := g.rm
	o := &rm.opts
	cyan := color.RGBA{70, 220, 255, 255}
	green := color.RGBA{90, 255, 150, 255}
	orange := color.RGBA{255, 170, 40, 255}
	steps := func(p *int, lo, hi, d int) (func(), func()) {
		return func() { *p = max(lo, *p-d) }, func() { *p = min(hi, *p+d) }
	}
	cyc := func(p *int, n int) (func(), func()) {
		return func() { cycle(p, n, -1) }, func() { cycle(p, n, 1) }
	}
	var rows []rmRow
	add := func(label string, val func() string, dec, inc func()) {
		rows = append(rows, rmRow{label, val, dec, inc})
	}
	d, i := steps(&o.TempoPct, 50, 200, 10)
	add("SPEED", func() string {
		if rm.orig == nil {
			return "-"
		}
		return fmt.Sprintf("%d%%  %d BPM", o.TempoPct, max(32, min(255, int(math.Round(float64(rm.orig.BPM)*float64(o.TempoPct)/100)))))
	}, d, i)
	d, i = steps(&o.Transpose, -12, 12, 1)
	add("TRANSPOSE", func() string { return fmt.Sprintf("%+d semitones", o.Transpose) }, d, i)
	d, i = cyc(&o.Scale, len(rmScales))
	add("SNAP TO SCALE", func() string { return rmScales[o.Scale].Name }, d, i)
	d, i = cyc(&o.Root, 12)
	add("KEY", func() string {
		if o.Scale == 0 {
			return rmNoteNames[o.Root] + " (needs a scale)"
		}
		return rmNoteNames[o.Root]
	}, d, i)
	d, i = steps(&o.NoteChance, 0, 90, 10)
	add("VARY MELODY", func() string {
		if o.NoteChance == 0 {
			return "OFF"
		}
		return fmt.Sprintf("%d%% of notes", o.NoteChance)
	}, d, i)
	d, i = cyc(&o.Drums, 3)
	add("DRUMS", func() string { return []string{"KEEP", "MUTE", "TECHNOFORGE DRUMS"}[o.Drums] }, d, i)
	d, i = cyc(&o.Bass, 2)
	add("BASS", func() string { return []string{"KEEP", "MUTE"}[o.Bass] }, d, i)
	d, i = cyc(&o.Lead, 2)
	add("LEAD / OTHER", func() string { return []string{"KEEP", "MUTE"}[o.Lead] }, d, i)
	add("PATTERN ORDER", func() string {
		if o.Shuffle {
			return "SHUFFLE"
		}
		return "KEEP"
	}, func() { o.Shuffle = !o.Shuffle }, func() { o.Shuffle = !o.Shuffle })
	add("SEED", func() string { return fmt.Sprint(o.Seed) },
		func() { o.Seed = max(1, o.Seed-1) }, func() { o.Seed++ })
	rm.rows = rows

	for k := range rows {
		k := k
		y := 140 + float64(k)*40
		rm.addBtn(214, y, 34, 32, "-", nil, func() { rows[k].dec() }, cyan)
		rm.addBtn(414, y, 34, 32, "+", nil, func() { rows[k].inc() }, cyan)
	}
	rm.addBtn(24, 552, 170, 34, "SURPRISE ME", nil, g.remixSurprise, orange)
	rm.addBtn(202, 552, 110, 34, "RESET", nil, func() {
		seed := o.Seed
		*o = DefaultRemix()
		o.Seed = seed
		if rm.orig == nil {
			return // nothing loaded yet
		}
		rm.roles = AnalyseRoles(rm.orig, nil)
	}, cyan)

	// module picker
	rm.addBtn(24, 64, 70, 34, "< PREV", nil, func() { g.remixStep(-1) }, cyan)
	rm.addBtn(100, 64, 70, 34, "NEXT >", nil, func() { g.remixStep(1) }, cyan)
	rm.addBtn(1040, 14, 116, 34, "BACK", nil, g.remixToggle, colAccent)

	// actions
	rm.addBtn(24, 654, 160, 42, "PLAY REMIX", func() bool { return rm.playing() && rm.playingRemix }, func() { g.remixPreview(true) }, green)
	rm.addBtn(192, 654, 150, 42, "PLAY ORIGINAL", func() bool { return rm.playing() && !rm.playingRemix }, func() { g.remixPreview(false) }, cyan)
	rm.addBtn(350, 654, 90, 42, "STOP", nil, func() {
		rm.stopPlayback()
		select {
		case <-rm.pcmCh:
		default:
		}
		g.setStatus("Stopped.")
	}, orange)
	rm.addBtn(560, 654, 200, 42, "SAVE REMIXED FILE", nil, g.remixSave, colAccent)
	rm.addBtn(768, 654, 170, 42, "EXPORT WAV", nil, g.remixExportWAV, colAccent)
}

func (g *Game) remixStep(d int) {
	rm := g.rm
	g.remixScanFolder()
	if len(rm.files) == 0 {
		g.setStatus("The 'modules' folder has no .xm / .mod files. Drop a file onto the window instead.")
		return
	}
	rm.fileIdx = ((rm.fileIdx+d)%len(rm.files) + len(rm.files)) % len(rm.files)
	g.remixLoadFile(rm.files[rm.fileIdx])
}

func (g *Game) remixSurprise() {
	rm := g.rm
	if rm.orig == nil {
		return
	}
	o := &rm.opts
	r := rand.New(rand.NewSource(rand.Int63()))
	o.Seed = r.Int63n(9000) + 1
	o.TempoPct = []int{80, 90, 100, 110, 120, 130, 140}[r.Intn(7)]
	o.Transpose = r.Intn(13) - 6
	o.Scale = r.Intn(len(rmScales))
	o.Root = r.Intn(12)
	o.NoteChance = []int{0, 10, 20, 30, 40}[r.Intn(5)]
	o.Drums = r.Intn(3)
	o.Bass, o.Lead = 0, 0
	if r.Intn(5) == 0 {
		o.Bass = 1
	}
	o.Shuffle = r.Intn(3) == 0
	g.setStatus("Random remix settings - press PLAY REMIX to hear them.")
}

// ---------------------------------------------------------------- audio / files

func (rm *remixState) playing() bool { return rm.player != nil && rm.player.IsPlaying() }

func (rm *remixState) stopPlayback() {
	rm.job.Add(1)
	if rm.player != nil {
		rm.player.Pause()
		rm.player.Close()
		rm.player = nil
	}
}

func pcmBytes(l, r []float32) []byte {
	peak := 0.0
	for i := range l {
		peak = math.Max(peak, math.Max(math.Abs(float64(l[i])), math.Abs(float64(r[i]))))
	}
	g := 1.0
	if peak > 0 {
		g = 0.891 / peak
	}
	out := make([]byte, len(l)*4)
	for i := range l {
		a := int16(math.Max(-32767, math.Min(32767, float64(l[i])*g*32767)))
		b := int16(math.Max(-32767, math.Min(32767, float64(r[i])*g*32767)))
		out[i*4], out[i*4+1] = byte(a), byte(a>>8)
		out[i*4+2], out[i*4+3] = byte(b), byte(b>>8)
	}
	return out
}

// buildRemix applies the current settings (never changes the loaded original).
func (rm *remixState) buildRemix() *trkModule {
	return Remix(rm.orig, rm.opts, rm.roles)
}

func (g *Game) remixPreview(remixed bool) {
	rm := g.rm
	if rm.orig == nil {
		g.setStatus("Load a module first.")
		return
	}
	if !rm.busy.CompareAndSwap(false, true) {
		g.setStatus("Still working ...")
		return
	}
	rm.stopPlayback()
	rm.playingRemix = remixed
	job := rm.job.Load()
	orig, opts, roles := rm.orig, rm.opts, append([]RoleInfo(nil), rm.roles...)
	g.setStatus("Rendering ...")
	go func() {
		defer rm.busy.Store(false)
		m := orig
		if remixed {
			m = Remix(orig, opts, roles)
		}
		l, r := RenderModule(m, SampleRate, 480)
		if len(l) == 0 {
			g.setStatus("Nothing to play in this module.")
			return
		}
		if rm.job.Load() != job {
			g.setStatus("Stopped.")
			return
		}
		select { // drop a stale, never-played preview first
		case <-rm.pcmCh:
		default:
		}
		rm.pcmCh <- pcmBytes(l, r)
		g.setStatus(fmt.Sprintf("Playing the %s (%.0f s). BACK or STOP to end.",
			map[bool]string{true: "remix", false: "original"}[remixed], float64(len(l))/SampleRate))
	}()
}

func (g *Game) remixStartPCM(pcm []byte) {
	ctx := audio.CurrentContext()
	if ctx == nil {
		g.setStatus("No audio output available.")
		return
	}
	p := ctx.NewPlayerFromBytes(pcm)
	g.rm.player = p
	p.Play()
}

func (g *Game) remixBaseName() string {
	rm := g.rm
	return fmt.Sprintf("%s_remix%d", strings.TrimSuffix(rm.name, filepath.Ext(rm.name)), rm.opts.Seed)
}

func (g *Game) remixSave() {
	rm := g.rm
	if rm.orig == nil {
		g.setStatus("Load a module first.")
		return
	}
	m := rm.buildRemix()
	b, err := TrkWrite(m)
	if err != nil {
		g.setStatus("Could not save: " + err.Error())
		return
	}
	os.MkdirAll(remixDir, 0o755)
	path := filepath.Join(remixDir, g.remixBaseName()+"."+strings.ToLower(m.Format))
	if err := os.WriteFile(path, b, 0o644); err != nil {
		g.setStatus("Could not save: " + err.Error())
		return
	}
	g.setStatus("Saved " + path + "  - open it in OpenMPT, MilkyTracker or any module player.")
}

func (g *Game) remixExportWAV() {
	rm := g.rm
	if rm.orig == nil {
		g.setStatus("Load a module first.")
		return
	}
	if !rm.busy.CompareAndSwap(false, true) {
		g.setStatus("Still working ...")
		return
	}
	orig, opts, roles := rm.orig, rm.opts, append([]RoleInfo(nil), rm.roles...)
	base := g.remixBaseName()
	g.setStatus("Rendering WAV ...")
	go func() {
		defer rm.busy.Store(false)
		m := Remix(orig, opts, roles)
		l, r := RenderModule(m, SampleRate, 900)
		if len(l) == 0 {
			g.setStatus("Nothing to render in this module.")
			return
		}
		peak := float32(0)
		for i := range l {
			peak = max(peak, float32(math.Abs(float64(l[i]))), float32(math.Abs(float64(r[i]))))
		}
		if peak > 0 {
			k := float32(0.891) / peak
			for i := range l {
				l[i] *= k
				r[i] *= k
			}
		}
		os.MkdirAll("exports", 0o755)
		path := filepath.Join("exports", base+".wav")
		if err := WriteWAV(path, l, r); err != nil {
			g.setStatus("WAV export failed: " + err.Error())
			return
		}
		g.setStatus(fmt.Sprintf("Saved %s  (%.0f s)", path, float64(len(l))/SampleRate))
	}()
}

// ---------------------------------------------------------------- update / draw

// instrument rows shown in the list (only those that are played)
func (rm *remixState) listed() []int {
	var out []int
	for i, ri := range rm.roles {
		if ri.Notes > 0 {
			out = append(out, i)
		}
	}
	return out
}

const (
	rmListX, rmListY, rmListRows, rmListPitch = 560.0, 360.0, 13, 21.0
)

func (g *Game) updateRemix() {
	rm := g.rm
	mx, my := ebiten.CursorPosition()
	fx, fy := float64(mx), float64(my)
	left := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	_, wheel := ebiten.Wheel()

	if files := ebiten.DroppedFiles(); files != nil {
		g.remixDrop(files)
	}
	select {
	case pcm := <-rm.pcmCh:
		g.remixStartPCM(pcm)
	default:
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsKeyJustPressed(ebiten.KeyM) {
		g.remixToggle()
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		if rm.playing() {
			rm.stopPlayback()
		} else {
			g.remixPreview(true)
		}
	}
	pressButtons(rm.btns, fx, fy, left)
	if !rm.open || rm.orig == nil {
		return
	}
	// channel mutes
	if left {
		for c := 0; c < min(rm.orig.Channels, 32); c++ {
			x := 560 + float64(c%8)*74
			y := 152 + float64(c/8)*38
			if inRect(fx, fy, x, y, 70, 32) {
				if rm.opts.MuteCh[c] {
					delete(rm.opts.MuteCh, c)
				} else {
					rm.opts.MuteCh[c] = true
				}
			}
		}
	}
	// instrument list: scroll + click on the role to change it
	list := rm.listed()
	if inRect(fx, fy, rmListX, rmListY, 600, rmListRows*rmListPitch) && wheel != 0 {
		rm.scroll = max(0, min(max(0, len(list)-rmListRows), rm.scroll-int(math.Copysign(1, wheel))))
	}
	if left {
		for k := 0; k < rmListRows && rm.scroll+k < len(list); k++ {
			y := rmListY + float64(k)*rmListPitch
			if inRect(fx, fy, rmListX+300, y, 110, rmListPitch-2) {
				ri := &rm.roles[list[rm.scroll+k]]
				ri.Role = RemixRole((int(ri.Role) + 1) % int(rmRoleCount))
				if ri.Role == ri.Auto {
					delete(rm.opts.RoleOver, ri.Inst)
				} else {
					rm.opts.RoleOver[ri.Inst] = ri.Role
				}
			}
		}
	}
}

func (g *Game) drawRemix(dst *ebiten.Image) {
	rm := g.rm
	dst.Fill(colBG)
	drawText(dst, "REMIX", 24, 8, 30, colText, false)
	drawText(dst, "change a tracker module into different music", 150, 22, 14, colDim, false)
	for _, b := range rm.btns {
		g.drawButton(dst, b)
	}
	if rm.orig == nil {
		drawText(dst, "Drop an .xm or .mod file on this window", 24, 200, 22, colText, false)
		drawText(dst, "or put files in the 'modules' folder and use PREV / NEXT.", 24, 236, 15, colDim, false)
		drawText(dst, "(.it files can be learned from, but not remixed.)", 24, 262, 14, colDim, false)
		drawText(dst, g.getStatus(), 24, 714, 14, colDim, false)
		return
	}
	m := rm.orig
	name := rm.name
	if len(name) > 44 {
		name = name[:44]
	}
	drawText(dst, name, 184, 73, 16, colText, true)
	drawText(dst, fmt.Sprintf("%s   %d channels   %d patterns   %d instruments   %d orders   %d BPM / speed %d",
		m.Format, m.Channels, len(m.Patterns), len(m.Insts), len(m.Orders), m.BPM, m.Speed), 24, 106, 13, colDim, true)

	// left: settings
	for k, row := range rm.rows {
		y := 140 + float64(k)*40
		drawText(dst, row.label, 24, y+7, 14, colDim, false)
		fillRect(dst, 254, y, 154, 32, colOff, 1)
		v := row.val()
		w := textWidth(v, 13, true)
		drawText(dst, v, 254+(154-w)/2, y+8, 13, colText, true)
	}
	changed := "no changes yet"
	if rm.opts.Changed() {
		changed = "settings changed"
	}
	drawText(dst, changed, 330, 563, 13, colDim, false)

	// right: channels
	drawText(dst, "CHANNELS  (click to turn off / on, green = on)", 560, 132, 14, colDim, false)
	for c := 0; c < min(m.Channels, 32); c++ {
		x := 560 + float64(c%8)*74
		y := 152 + float64(c/8)*38
		role := RmNone
		if c < len(rm.chRol) {
			role = rm.chRol[c]
		}
		label := fmt.Sprintf("%d %s", c+1, rmRoleShort[role])
		drawNormalButton(dst, x, y, 70, 32, label, 14, true, !rm.opts.MuteCh[c], false, true)
		fillRect(dst, x+5, y+7, 4, 14, rmRoleCols[role], 1) // colour = what plays here
	}
	if m.Channels > 32 {
		drawText(dst, fmt.Sprintf("(+%d more channels)", m.Channels-32), 560, 300, 12, colDim, false)
	}
	drawText(dst, "K kick  S snare  H hat  O open hat  P perc  B bass  L lead", 560, 314, 12, colDim, false)

	// right: instruments
	drawText(dst, "INSTRUMENTS  (click a role to change it, wheel scrolls)", 560, 336, 14, colDim, false)
	list := rm.listed()
	for k := 0; k < rmListRows && rm.scroll+k < len(list); k++ {
		ri := rm.roles[list[rm.scroll+k]]
		y := rmListY + float64(k)*rmListPitch
		nm := ri.Name
		if len(nm) > 22 {
			nm = nm[:22]
		}
		drawText(dst, fmt.Sprintf("%02d  %s", ri.Inst, nm), rmListX, y+2, 13, colText, true)
		lbl := ri.Role.String()
		if ri.Role != ri.Auto {
			lbl += " *"
		}
		drawNormalButton(dst, rmListX+300, y, 110, rmListPitch-3, lbl, 12, false, false, false, true)
		fillRect(dst, rmListX+305, y+4, 4, rmListPitch-11, rmRoleCols[ri.Role], 1)
		drawText(dst, fmt.Sprintf("x%d", ri.Notes), rmListX+424, y+2, 12, colDim, true)
	}
	if len(list) > rmListRows {
		drawText(dst, fmt.Sprintf("%d-%d of %d", rm.scroll+1, min(len(list), rm.scroll+rmListRows), len(list)), 1060, 336, 12, colDim, false)
	}

	if rm.playing() {
		drawText(dst, "PLAYING", 460, 664, 16, color.RGBA{90, 255, 150, 255}, false)
	}
	drawText(dst, g.getStatus(), 24, 714, 14, colDim, false)
}
