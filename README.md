# Macro Deck for Kindle

Turn a jailbroken Kindle e-reader into a Macro Deck 3 device. Macro Deck renders the keys and widgets,
the Kindle Bridge plugin sends them over the local network, and a small client on the Kindle shows
them on the e-ink screen and sends taps back.

<p align="center">
  <img src="docs/kindle-deck.jpg" alt="A Kindle on a printed Macro Deck stand, showing a deck with media, clock, weather, volume and button widgets" width="720">
</p>

> [!WARNING]
> **This is a demo, not a product.** It shows what is possible with Macro Deck 3. It is not meant
> for end users, it is not production ready, and it can have bugs that need a terminal to fix.
> Use it only if you know your way around a jailbroken Kindle, SSH or USB file access, and the
> Macro Deck developer tools.

## Disclaimer

Jailbreaking a Kindle and running unofficial software on it is done entirely at your own risk. A
failed jailbreak, a wrong file in the wrong place or a bug in this client can leave the device in an
unusable state, void your warranty or lose your books. The author accepts no responsibility for any
damage to your Kindle, your computer or your data, whether it comes from this project, from the
jailbreak or from following these instructions. See [LICENSE](LICENSE).

This project is not affiliated with or endorsed by Amazon. Kindle is a trademark of Amazon.com, Inc.

## What it does

- Shows any Macro Deck profile on the Kindle: buttons, widgets and folders, rendered by the host in
  greyscale and kept at the correct aspect ratio.
- Refreshes only the keys that changed, with a full flash on folder changes and every 15 minutes to
  clear e-ink ghosting.
- Turns dark themes into black on white, so the deck stays readable without a backlight.
- Supports portrait and landscape, folder swipes like the Companion app, and long presses.
- Reports the Kindle's battery to Macro Deck and lets actions control the front light and orientation.
- Finds computers running the plugin on its own and pairs with a six-digit code, so no config file
  has to be edited.

Tested on a Kindle 10th generation (KT4, 600 x 800 screen) with firmware 5.18.1. Other models with a
touchscreen may work, but have not been tried.

## How it works

```
Macro Deck host  --key images-->  Kindle Bridge plugin  --TCP 8197, JSON lines-->  Kindle client
                 <--press/release--                     <--touch, battery--------
```

| Folder | What it contains |
| --- | --- |
| [`plugin/`](plugin) | The Kindle Bridge plugin for Macro Deck 3 (`com.suchbyte.kindle-bridge`), written in C#. |
| [`client/`](client) | The Kindle client: a single static ARMv7 binary in Go, standard library only. |
| [`kindle-root/`](kindle-root) | Files that go onto the Kindle's USB drive: the launcher and three entries that show up as books. |
| [`stand/`](stand) | A 3D printable desk stand with the Macro Deck wordmark, for a Bambu Lab P1S or similar. |

## Installation

Every [release](../../releases) contains the plugin, the Kindle files and the stand.

1. **Jailbreak the Kindle.** Follow the guide on [kindlemodding.org](https://kindlemodding.org) for
   your model and firmware. This project needs nothing beyond the jailbreak itself.
2. **Install the plugin.** Download `com.suchbyte.kindle-bridge-<version>.macroDeckPlugin` and install
   it in Macro Deck 3.1.0-beta.5 or newer. Then open the Kindle Bridge integration and finish its
   setup.
3. **Copy the client.** Unzip `macro-deck-kindle-<version>.zip` and copy its contents onto the
   Kindle's USB drive, so that `macrodeck/` and `documents/` land in the drive's root.
4. **Start it.** Eject the Kindle and open the book called **Macro Deck** in the library.
5. **Pair.** The Kindle lists every computer on the network that runs the plugin. Pick yours, and
   type the code Macro Deck shows. You can also enter an address by hand.

To quit, tap the cross in the top right corner, or open the **Macro Deck Stop** book. **Macro Deck
(Fullscreen)** stops the Kindle interface completely while the deck runs, which avoids any overlap
with the Kindle's own screens but takes a few seconds longer to come back.

### Optional settings

The client runs without any configuration. To give the Kindle a different name or fix a touchscreen
that reports mirrored coordinates, copy `macrodeck/config.example.json` to `macrodeck/config.json`
and change the values:

| Setting | Default | Effect |
| --- | --- | --- |
| `name` | `Kindle` | The name Macro Deck shows for this device. |
| `swapXY`, `invertX`, `invertY` | `false` | Touch calibration, if taps land on the wrong key. |
| `invertColors` | `true` | Swaps dark and light, so a dark theme becomes black on white. |
| `landscapeCounterClockwise` | `false` | Rotates landscape the other way round. |

## Troubleshooting

- **The Kindle cannot find the computer.** Check that both are on the same network and that the
  firewall allows TCP 8197 and UDP 8198. If the list says "no plugin", Macro Deck runs but the Kindle
  Bridge plugin is not installed or not set up.
- **The Kindle screen shows parts of the library.** Close and start the deck again, or use the
  fullscreen entry.
- **Something else goes wrong.** `macrodeck/macrodeck.log` on the Kindle drive has the client's log,
  and the About page in the hosts screen lists the client's diagnostics.

## Building from source

The [release workflow](.github/workflows/release.yaml) builds everything when a version tag is
pushed:

```bash
git tag v1.0.0
```

```bash
git push origin v1.0.0
```

To build by hand, you need Go 1.25, the .NET 10 SDK and the `macrodeck-plugin` CLI.

```bash
cd client && GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../kindle-root/macrodeck/macrodeck-kindle .
```

```bash
macrodeck-plugin build --source plugin/src/KindleBridge --output dist
```

`go run . -dry-run` in `client/` runs the client on a computer and writes every frame to
`frame.png`. For plugin development, see [plugin/README.md](plugin/README.md).

## License

[MIT](LICENSE). The Macro Deck wordmark in the client and the stand belongs to Macro Deck.
