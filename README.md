# Macro Deck on a Kindle

An experiment: a jailbroken Kindle (tested target: Kindle 10th generation, KT4, firmware 5.18.1) as a
Macro Deck 3 device. Not maintained, not published.

## How it works

```
Macro Deck host --(plugin protocol, key images)--> Kindle Bridge plugin --(TCP 8197, JSON lines)--> Kindle client
                <--(press / release)--------------                     <--(touch)------------------
```

- `plugin/` is a Macro Deck 3 plugin (`com.suchbyte.kindle-bridge`). It registers a 3 x 4 layout with
  200 x 200 px keys (exactly 600 x 800), asks the host to render every key as PNG (key images, SDK
  3.1.0-beta.5 or newer) and forwards the pictures to connected Kindles. Taps come back as press and
  release interactions, so Macro Deck decides short press, long press and double tap.
- `client/` is the Kindle side, a static ARMv7 Go binary with no dependencies beyond the standard
  library. It composes the keys into one greyscale frame, shows it with the Kindle's own `eips`,
  reads the touchscreen from `/dev/input` and grabs it so the Kindle UI underneath stays quiet.
- `kindle-root/` mirrors the Kindle USB drive: the binary and launcher in `macrodeck/`, three
  scriptlets in `documents/` that show up as books (start, fullscreen, stop).

## Setup

1. Jailbreak the Kindle (kindlemodding.org, Jailbreak Wizard).
2. Run the plugin: `macrodeck-plugin run --project plugin/src/KindleBridge --host-url http://127.0.0.1:8193 --state-directory .dev-state`
   and approve the pairing prompt in Macro Deck (Developer Mode).
3. Open the Kindle Bridge integration and finish its setup. It shows a pairing token and the
   addresses of this computer.
4. Copy `kindle-root/` onto the Kindle and create `macrodeck/config.json` from
   `config.example.json` with the host address and the token.
5. On the Kindle open the "Macro Deck" book. Hold a finger on the screen for five seconds to quit.

If taps land on the wrong key, check `macrodeck/macrodeck.log` for the raw touch coordinates and set
`swapXY`, `invertX` or `invertY` in `config.json`.

Only changed keys are redrawn; the whole screen flashes once when most keys change at once (a
folder change), which also clears e-ink ghosting. `invertColors` (on by default) swaps dark and light,
because the host renders keys in its own theme and a dark theme looks heavy on e-ink.

## Building the client

```bash
cd client
GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(date +%Y.%m.%d-%H%M)" -o ../kindle-root/macrodeck/macrodeck-kindle .
```

`go run . -dry-run -config config.json` runs it on a computer and writes each frame to `frame.png`.
