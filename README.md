<p align="center"><img src="icon/icon256.png" width="110" alt="TechnoForge icon"></p>

# TechnoForge

**Sponsored by [digimetz](https://digimetz.com)**

A small Windows music maker that writes calm background songs for your videos. Pick a mode,
press one button, save a WAV. You don't need to know anything about music or sound engineering.

It is also a live techno synth with a step sequencer, and it can remix tracker files.
It is written in Go, and its own songs use no samples: every sound is calculated.

![The NEW SONG screen playing a finished song](screenshots/new-song.png)

## Make a song in four steps

1. Press **NEW SONG** and pick a mode:

   | Mode | Sound |
   |---|---|
   | **CALM ORBIT** | relaxed beat, soft melody |
   | **PIXEL NIGHT** | steady beat, retro computer notes |
   | **SOFT CLOUDS** | very calm bells, no drums |

2. Change the length (30 seconds to 15 minutes), speed, mood or drums if you like.
3. Press **MAKE NEW SONG**. It writes a different song each time and plays it.
4. Press **SAVE WAV**. The song goes into the `exports` folder, ready for your video editor.

More on this screen:

- **SURPRISE ME** chooses the mode, mood, speed and drums for you.
- **SAME TUNE, NEW SETTINGS** keeps a tune you like and changes its length, speed or mood.
- **MAKE ONE LIKE A SONG FILE** reads only the speed and mood of an `.xm`, `.mod` or `.it`
  file, then writes a new song.
- **PREVIOUS / NEXT** goes through your last 50 songs, even after a restart.

## Techno synth

Draw drums and bass on the grid and turn the sliders while it plays. Use LOOP, BUILD+DROP or
SONG (a whole arranged track), then export a WAV of up to 5 minutes.

![The main screen with the step grid, spectrum and sliders](screenshots/main.png)

## Remix tracker files

Open an `.xm` or `.mod` file, change its speed, key, melody or drums, mute channels, and save
it as a new module or a WAV. Older XM files that use Amiga frequencies can't be opened here.

![The REMIX screen with settings, channels and instruments](screenshots/remix.png)

A remix is still based on someone else's music, so check its licence before you publish one.
For videos, use NEW SONG.

## Build

You need Windows and [Go](https://go.dev/dl) 1.22 or newer. Download this project and
double-click `build.bat`. It makes `technoforge.exe`. No C compiler or internet connection is
needed, because the libraries are included.

## Shortcut keys

| Key | What it does |
|---|---|
| Space | play / stop |
| N | NEW SONG screen |
| M | REMIX screen |
| R | new random techno pattern |
| A | randomize everything (techno) |
| F1 | About |

Every button and setting is explained in the [manual](MANUAL.md).

## Licence

Copyright 2026 Saliya Ruchiranga. Development sponsored by **digimetz** (https://digimetz.com).

TechnoForge is under the [MIT License](LICENSE). You may use, change, share and sell it. Keep
the copyright and licence text in every copy. Please also keep the "Sponsored by digimetz" credit.

The libraries and fonts it uses were made by other people and keep their own licences. They are
listed, with the full texts, in [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt). If you
share only the exe, put `LICENSE` and `THIRD-PARTY-LICENSES.txt` next to it.

"digimetz" is a trade name of its owner. The licence gives no right to use it beyond saying
where the work comes from; modified versions must not suggest that digimetz made or endorses them.
