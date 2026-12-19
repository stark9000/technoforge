// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// learnui.go - the "learn from tracker modules" part of the window:
// loading/saving the learned library, the modules folder, drag & drop.

import (
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
)

const (
	libFile    = "learned_style.json" // what was learned (small, no music in it)
	modulesDir = "modules"            // drop .xm / .mod / .it files in here
)

type srcFile struct {
	name string
	path string // read from disk in the worker when data is nil
	data []byte
}

type learnResult struct {
	songs  []*Profile
	failed int
}

// loadLibrary looks for learned_style.json in the working folder, then next
// to the program.
func loadLibrary() *Library {
	paths := []string{libFile}
	if exe, err := os.Executable(); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(exe), libFile))
	}
	for _, p := range paths {
		if lib, err := LoadLibrary(p); err == nil && len(lib.Usable()) > 0 {
			return lib
		}
	}
	return nil
}

func (g *Game) currentProfile() *Profile {
	if g.lib == nil {
		return nil
	}
	return g.lib.Pick(g.seed, g.blend)
}

func safeLearn(name string, data []byte) (pr *Profile, err error) {
	defer func() {
		if r := recover(); r != nil {
			pr, err = nil, fmt.Errorf("unreadable file")
		}
	}()
	return LearnBytes(name, data)
}

// learnFiles analyses the files in the background and reports through learnCh.
func (g *Game) learnFiles(files []srcFile) {
	if !g.learning.CompareAndSwap(false, true) {
		g.setStatus("Still learning, one moment ...")
		return
	}
	go func() {
		defer g.learning.Store(false)
		var res learnResult
		for i, f := range files {
			g.setStatus(fmt.Sprintf("Learning %d/%d: %s ...", i+1, len(files), filepath.Base(f.name)))
			data := f.data
			if data == nil {
				b, err := os.ReadFile(f.path)
				if err != nil {
					res.failed++
					continue
				}
				data = b
			}
			pr, err := safeLearn(f.name, data)
			if err != nil {
				res.failed++
				continue
			}
			res.songs = append(res.songs, pr)
		}
		g.learnCh <- res
	}()
}

// learnFolder analyses every module in the "modules" folder.
func (g *Game) learnFolder() {
	ents, err := os.ReadDir(modulesDir)
	if err != nil {
		g.setStatus("Make a folder called 'modules' next to the program, put .xm/.mod/.it files in it and press LEARN - or just drop the files onto this window.")
		return
	}
	var files []srcFile
	for _, e := range ents {
		if !e.IsDir() && isModuleFile(e.Name()) {
			files = append(files, srcFile{name: e.Name(), path: filepath.Join(modulesDir, e.Name())})
		}
	}
	if len(files) == 0 {
		g.setStatus("The 'modules' folder has no .xm / .mod / .it files in it.")
		return
	}
	g.learnFiles(files)
}

// handleDrop reads files dropped on the window (they are only valid this frame).
func (g *Game) handleDrop(fsys fs.FS) {
	var files []srcFile
	fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isModuleFile(p) {
			return nil
		}
		if b, e := fs.ReadFile(fsys, p); e == nil {
			files = append(files, srcFile{name: p, data: b})
		}
		return nil
	})
	if len(files) == 0 {
		g.setStatus("Those files are not .xm / .mod / .it tracker modules.")
		return
	}
	g.learnFiles(files)
}

// applyLearned merges new songs into the library, saves it and switches to
// the LEARNED style.
func (g *Game) applyLearned(res learnResult) {
	if len(res.songs) == 0 {
		g.setStatus("Could not find usable music in those files.")
		return
	}
	if g.lib == nil {
		g.lib = &Library{}
	}
	idx := map[string]int{}
	for i, s := range g.lib.Songs {
		idx[strings.ToLower(s.Name)] = i
	}
	for _, s := range res.songs {
		k := strings.ToLower(s.Name)
		if i, ok := idx[k]; ok {
			g.lib.Songs[i] = s
		} else {
			idx[k] = len(g.lib.Songs)
			g.lib.Songs = append(g.lib.Songs, s)
		}
	}
	saveNote := ""
	if err := g.lib.Save(libFile); err != nil {
		saveNote = " (could not save " + libFile + ")"
	}
	g.style = StyleLearned
	ApplyStyle(&g.prm, g.style)
	g.seed = rand.Int63n(900000) + 100000
	g.regen()
	extra := ""
	if res.failed > 0 {
		extra = fmt.Sprintf(", %d file(s) skipped", res.failed)
	}
	g.setStatus(fmt.Sprintf("Learned %d song(s)%s%s - library has %d. Now playing in the style of: %s.  R = another one.",
		len(res.songs), extra, saveNote, len(g.lib.Usable()), g.learnName))
}
