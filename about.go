// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// about.go - name, version, sponsor credit and the About dialog.

import (
	"bytes"
	"image/color"
	"image/png"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Version must match the release tag: 1.0.0 here = tag v1.0.0. Change it in
// icon/technoforge.rc too (the version Windows shows for the exe).
const (
	AppName    = "TechnoForge"
	Version    = "1.0.0"
	Sponsor    = "Sponsored by digimetz"
	SponsorURL = "https://digimetz.com"
	Copyright  = "Copyright 2026 Saliya Ruchiranga"
)

const (
	aboutW, aboutH = 600.0, 430.0
	aboutX, aboutY = (winW - aboutW) / 2, (winH - aboutH) / 2
	linkY          = aboutY + 208
	creditX        = 640.0 // the small label on the main screen
	creditY        = 22.0
)

var linkCol = color.RGBA{90, 190, 255, 255}

type aboutState struct {
	open bool
	icon *ebiten.Image
	ok   []*Button
}

func (g *Game) showAbout() {
	a := &g.about
	a.open = true
	if a.ok == nil {
		a.ok = []*Button{{x: aboutX + (aboutW-120)/2, y: aboutY + aboutH - 56, w: 120, h: 36,
			label: func() string { return "OK" }, click: func() { a.open = false }}}
		if b, err := iconFiles.ReadFile("icon/icon256.png"); err == nil {
			if im, err := png.Decode(bytes.NewReader(b)); err == nil {
				a.icon = ebiten.NewImageFromImage(im)
			}
		}
	}
}

func overText(fx, fy, x, y, w float64) bool { return inRect(fx, fy, x-4, y-3, w+8, 24) }

func aboutLink() (label string, x, w float64) {
	label = strings.TrimPrefix(SponsorURL, "https://")
	w = textWidth(label, 16, false)
	return label, aboutX + (aboutW-w)/2, w
}

func (g *Game) updateAbout() {
	mx, my := ebiten.CursorPosition()
	fx, fy := float64(mx), float64(my)
	left := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsKeyJustPressed(ebiten.KeyEnter) {
		g.about.open = false
	}
	if _, x, w := aboutLink(); left && overText(fx, fy, x, linkY, w) {
		_ = openURL(SponsorURL) // no browser: nothing to do about it
	}
	pressButtons(g.about.ok, fx, fy, left)
}

// creditHit: is the mouse on the "Sponsored by" label of the main screen?
func creditHit(fx, fy float64) bool {
	return overText(fx, fy, creditX, creditY, textWidth(Sponsor, 14, false))
}

func (g *Game) drawCredit(dst *ebiten.Image) {
	c := colDim
	mx, my := ebiten.CursorPosition()
	if !g.about.open && creditHit(float64(mx), float64(my)) {
		c = linkCol
	}
	drawText(dst, Sponsor, creditX, creditY, 14, c, false)
}

func (g *Game) drawAbout(dst *ebiten.Image) {
	fillRect(dst, 0, 0, winW, winH, color.RGBA{0, 0, 0, 255}, 0.65)
	fillRect(dst, aboutX-2, aboutY-2, aboutW+4, aboutH+4, btnLight, 1)
	fillRect(dst, aboutX, aboutY, aboutW, aboutH, color.RGBA{26, 27, 38, 255}, 1)
	if im := g.about.icon; im != nil {
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Scale(96.0/256, 96.0/256)
		op.GeoM.Translate(aboutX+36, aboutY+30)
		dst.DrawImage(im, op)
	}
	drawText(dst, AppName, aboutX+156, aboutY+38, 34, colText, false)
	drawText(dst, "Version "+Version, aboutX+158, aboutY+86, 15, colDim, false)

	center := func(s string, y float64, size int, c color.RGBA) {
		drawText(dst, s, aboutX+(aboutW-textWidth(s, size, false))/2, aboutY+y, size, c, false)
	}
	center(Sponsor, 164, 26, colWhite)
	label, x, w := aboutLink()
	drawText(dst, label, x, linkY, 16, linkCol, false)
	fillRect(dst, x, linkY+20, w, 1, linkCol, 1)

	center(Copyright, 256, 15, colText)
	center("Licensed under the MIT License", 280, 15, colText)
	center("See the LICENSE file. Libraries used: see THIRD-PARTY-LICENSES.txt", 304, 14, colDim)
	center("\"digimetz\" is a trade name of its owner. The licence gives no right to use it.", 338, 12, colDim)
	for _, b := range g.about.ok {
		g.drawButton(dst, b)
	}
}
