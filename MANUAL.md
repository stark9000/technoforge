# TechnoForge manual

Every button and setting in detail. For a quick look, see the [README](README.md).

## Calm songs for videos (NEW SONG button, or N)

Writes a complete new calm song. No sound knowledge needed:

1. **Pick a mode**
   * **CALM ORBIT** - relaxed beat, soft melody (92 BPM)
   * **PIXEL NIGHT** - steady beat, retro computer notes (124 BPM)
   * **SOFT CLOUDS** - very calm bells, no drums (76 BPM)
2. **Change if you like**: LENGTH (30 sec - 15 min), SPEED, MOOD (dreamy / happy), DRUMS.
3. **MAKE NEW SONG** writes it and plays it. Every press gives a different song.
   **SAME TUNE, NEW SETTINGS** keeps the tune and applies the settings on screen.
   **MAKE ONE LIKE A SONG FILE** opens an `.xm`, `.mod` or `.it`, reads only its
   speed and mood (major / minor), picks the closest mode and writes a new song.
   **SURPRISE ME** picks the mode, mood, speed and drums for you.
4. Every song gets a name. **PREVIOUS / NEXT** go through the last 50 songs, also
   after a restart (they are remembered in `calm_songs.json` next to the program).
   VOLUME is for listening only, the saved file is always full level.
   **SAVE WAV** writes the song into the `exports` folder (16-bit 44.1 kHz stereo).

Songs have exactly the chosen length and a fade-out, and are set to a loudness
that suits video sites. The short-clip speed can differ a little from the one
shown, so the song ends on time.

## Using it

| Action | How |
|---|---|
| Play / stop | SPACE or the PLAY button |
| New random pattern | R or REROLL (same SEED + STYLE = same pattern, use < > to step through seeds) |
| Randomize everything | A or the RANDOMIZE button (random style, seed and all sliders except MASTER) |
| Style presets | MINIMAL / ACID / DARK / HARD (sets BPM, filter, kick, FX) |
| Draw drums | click or drag on the grid |
| Bass notes | click = on/off, drag up/down = pitch, right-click = accent, shift+click = slide |
| Fine tune a slider | mouse wheel over it |
| LOOP / BUILD+DROP / SONG | loop one bar forever; riser + clap roll + gap, then a crash and the full beat; or a whole arranged track (see below) |
| FILLS | hat/clap fill on the last bar of every 4 |

Everything changes live while it plays.

## Learning from tracker modules (LEARN / LEARNED)

TechnoForge can study `.xm`, `.mod` and `.it` files and make new patterns that
groove like them.

* Drop module files onto the window, **or** put them in a `modules` folder next
  to the program and press **LEARN** (or `L`).
* It only keeps statistics (which 16th steps the kick / clap / hats / bass use,
  the bass intervals, tempo) in `learned_style.json` - no notes or samples - so
  the file is tiny and the library grows each time you learn more songs.
* **LEARNED** uses the library: each seed picks one song; `R` or `< >` give another.
* **MIX** blends a second song into the first (0 / 25 / 50 %).
* Instruments are recognised by name (kick, snare, hat, bass ...); unnamed ones
  are guessed from the sample itself. Files with no drums or bass are skipped.

## Long tracks that develop (SONG button)

LOOP repeats one bar and BUILD+DROP is one riser + drop. **SONG** plays (and
exports) a whole arranged track built from the groove on screen and the
current style - a built-in one or a learned song:

    INTRO -> BUILD -> GROOVE -> BREAKDOWN -> BUILD -> DROP -> BREAKDOWN -> BUILD -> DROP -> OUTRO

* **Layers come and go**: the intro is kick + hats and adds open hat / perc half
  way, the breakdown has no kick, hats or clap (bass + perc, washed in reverb and
  delay, darker filter), the build has the riser and clap roll, the drop opens
  the filter and starts with a crash, the outro strips back to kick + hats.
* **A fresh pattern every 8 or 16 bars** (buttons **8 BAR** / **16 BAR**). Kick and
  clap stay so the track keeps its identity; the hats/perc and the bass line are
  renewed step by step (hats, then bass, then both), rolled from the same
  generator. In LEARNED style they come from the same learned song.
* **Length**: the longer the track, the more of the story is used. 15-30 s gets
  groove / breakdown / build / drop; about a minute adds intro and outro; 2 min
  and up gets the full structure with a second breakdown and second drop.
* Live, the song is 64 bars long; change it with **[** and **]** (32 - 160 bars).
  The EXPORT buttons (15 s ... 5 m) build the arrangement to the exact length.
* Edit the grid while playing: what you draw becomes the main groove and the
  whole song is rebuilt around it. The same seed always gives the same song.
* Exports in SONG mode are named `..._song8_...` / `..._song16_...`.

## Remix a tracker file (REMIX button, or M)

Open an `.xm` or `.mod`, change it into different music, then save the new
module **and/or** a WAV. Drop a file onto the REMIX screen, or use PREV / NEXT
to walk through the files in the `modules` folder.

| Setting | What it does |
|---|---|
| SPEED | tempo 50 % - 200 % (also scales the song's own tempo changes) |
| TRANSPOSE | shifts melody and bass by -12 ... +12 semitones; drums are never transposed |
| SNAP TO SCALE + KEY | moves every melody/bass note to the nearest note of a scale (minor, major, dorian, phrygian, minor pentatonic, blues) |
| VARY MELODY | changes a chosen percentage of melody notes to neighbouring notes of the key (the song's own key if no scale is picked) |
| DRUMS | KEEP, MUTE, or **TECHNOFORGE DRUMS** - the module's kick / snare / hats / perc samples are swapped for TechnoForge's own synthesised ones, so the result is a hybrid |
| BASS / LEAD | mute them |
| PATTERN ORDER | shuffle the order of the patterns (first and last stay) |
| SEED | same seed = same remix; change it for a different roll |
| CHANNELS | click a channel to mute it |
| INSTRUMENTS | every instrument gets a role (kick, snare, hat, open hat, perc, bass, lead) from its name, how it is played and how its sample sounds. Click a role to correct it - the settings above all work on these roles. |

* **PLAY REMIX / PLAY ORIGINAL / STOP** render the module and play it (space bar
  also plays/stops). **SURPRISE ME** rolls random settings; **RESET** undoes them.
* **SAVE REMIXED FILE** writes a new `.xm` / `.mod` into the `remixes` folder (same
  format as the original; open it in OpenMPT, MilkyTracker, ...). **EXPORT WAV**
  renders the remix into `exports`.
* The original file is never changed. Everything the remix does not touch is
  kept byte for byte (instrument settings, envelopes, sample data, song message),
  so an unchanged module saves out sounding identical.
* `.it` files can be *learned from* but not remixed (only `.xm` and `.mod`).
* Mod/xm files are other people's music - check the licence before you publish
  a remix of one. Drum replacement and muting do not make a file your own.

## Exporting for videos

EXPORT WAV 15 s / 30 s / 1 / 2 / 3 / 5 min writes a 16-bit 44.1 kHz stereo WAV into an
`exports` folder next to where you started the program.

* Exact length: the nearest whole number of bars is chosen and the BPM is nudged
  so those bars last exactly the requested seconds (the status line shows the
  BPM used, e.g. 132 -> 128).
* Seamless loop: the track is rendered twice and the second pass is kept, so
  reverb and delay tails wrap around the loop point.
* Normalised to -1 dBFS.
* In BUILD+DROP mode the file is build-up first half, drop second half.

## Icon

`icon/technoforge.ico` is the icon of the exe. `go build` picks it up from the
`icon_windows_*.syso` files. To use another picture, replace the .ico and run
(MinGW): `windres -O coff -o ../icon_windows_amd64.syso technoforge.rc` in the
`icon` folder. The window picture is `icon/icon16.png` ... `icon256.png`.

## Tweaks

* Crackling on a slow PC? Raise `audioBufferMs` at the top of `main.go`.
* Sounds are in `synth.go`, style rules in `pattern.go`, WAV output in `wav.go`,
  calm songs in `calm.go` (window: `calmui.go`),
  module parsing / learned profiles in `learn.go`, the LEARN window code in `learnui.go`.
