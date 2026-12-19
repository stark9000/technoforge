// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// appicon.go - the picture in the window title bar and on the taskbar.
// The icon of the .exe file itself comes from icon_windows_*.syso, which
// "go build" adds by itself (made from icon/technoforge.rc).

import (
	"bytes"
	"embed"
	"image"
	"image/png"

	"github.com/hajimehoshi/ebiten/v2"
)

//go:embed icon/*.png
var iconFiles embed.FS

func setAppIcon() {
	var imgs []image.Image
	for _, n := range []string{"16", "32", "48", "256"} {
		if b, err := iconFiles.ReadFile("icon/icon" + n + ".png"); err == nil {
			if im, err := png.Decode(bytes.NewReader(b)); err == nil {
				imgs = append(imgs, im)
			}
		}
	}
	ebiten.SetWindowIcon(imgs)
}
