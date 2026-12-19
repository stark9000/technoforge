// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

//go:build !windows

package main

import "os/exec"

func openFolder(path string) error { return exec.Command("xdg-open", path).Start() }

func openURL(url string) error { return exec.Command("xdg-open", url).Start() }

const canOpenDialog = false

func openSongDialog() string { return "" }
