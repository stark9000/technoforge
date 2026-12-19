@rem TechnoForge - makes calm songs and techno, and remixes tracker music files.
@rem Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
@rem Licensed under the MIT License; see the LICENSE file.

@echo off
setlocal
cd /d "%~dp0"

where go >nul 2>nul
if errorlevel 1 (
    echo Go is not installed or not in PATH.
    echo Install Go 1.22 or newer from https://go.dev/dl and run this again.
    pause
    exit /b 1
)

echo Building technoforge.exe (offline, using vendor folder) ...
set CGO_ENABLED=0
set GOFLAGS=-mod=vendor
set GOPROXY=off
go build -ldflags "-H=windowsgui -s -w" -o technoforge.exe .
if errorlevel 1 (
    echo.
    echo Build failed.
    pause
    exit /b 1
)

echo.
echo Done: %~dp0technoforge.exe
pause
