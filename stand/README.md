# Macro Deck desk stand for the Kindle 10th generation

A 3D-printable desk stand that turns a Kindle 10th generation (2019, model J9G29R, "KT4") into a Macro Deck control panel. It holds the Kindle in portrait or landscape at 65° from the desk and leaves a channel for the micro-USB cable. The Macro Deck wordmark logo sits in the front face as inlays: the letters and the buttons of the mark are printed separately in their own colours and pressed or glued into pockets.

![Overview](previews/00_overview.png)

## Files

| Path | What it is |
| --- | --- |
| `macro_deck_kindle_stand.py` | Parametric source. Pure Python 3, no packages. Running it rebuilds everything in `output/`. |
| `render_previews.py` | Renders `previews/*.png` with a Kindle-sized placeholder (uses ImageMagick's `magick` to write PNG). |
| `assets/macro-deck-wordmark-print.svg` | Print geometry of the logo (see [Logo](#logo)). |
| `output/macro-deck-kindle-stand_P1S-3-plates.3mf` | **Ready to print.** Bambu Studio project for a P1S with AMS on three plates: stand, logo mark, wordmark. One colour per plate, no wipe tower. |
| `output/macro-deck-kindle-stand_P1S-project.3mf` | Bambu Studio project with stand and inlays on one plate (16 colour changes, 1.6 mm wipe tower). Filament 1 black PLA Basic (stand), 2 white PLA Matte (text), 4 blue-purple PLA Silk (mark), 4 walls. |
| `output/macro-deck-kindle-stand_print-plate.3mf` | The same plate as the generator writes it (geometry and filament slots only, no print settings). |
| `output/stand_body.3mf`, `stand_body.stl` | The stand, single colour, with the logo pockets in the front face. |
| `output/inlays_3-colour.3mf` | All inlay pieces on their own plate: letters on filament 1 (white), blue buttons on 2, purple buttons on 3. |
| `output/inlays_2-colour.3mf` | Letters on filament 1 (white), the whole mark on filament 2 (one colour, for example brand blue). |
| `output/inlay_all_one_colour.stl` | All pieces as one STL, for a single colour (white letters and a white mark). |
| `output/inlay_wordmark_text.stl`, `inlay_mark.stl`, `inlay_mark_blue.stl`, `inlay_mark_purple.stl` | The inlay groups as separate STLs. |
| `previews/` | Rendered previews. |

## Fit and design

- **Kindle size.** 160 x 113 x 8.7 mm, from iFixit's [Kindle 10 page](https://www.ifixit.com/Device/Kindle_10), which also gives model J9G29R. The slot is 9.3 mm wide (0.3 mm clearance on each side).
- **Micro-USB port.** The power button, charging LED and micro-USB port all sit on the bottom edge, with the port to the right of the button and LED ([iFixit charging port guide](https://www.ifixit.com/Guide/Kindle+10+Charging+Port+Replacement/180159), step 9). No source gives the exact position in millimetres, so the stand does not rely on one: PCWorld only says "right of center" for the power button. On the real device the USB port sits off-centre, with the LED and then the power button next to it. So in portrait the Kindle rests only on two pads at the outer ends (|x| = 44 to 62 mm from centre, so only its outer ~10 mm on each side). The middle 88 mm of the bottom edge is open over a 28 mm deep cavity: the USB plug, the LED and the power button are free wherever they sit, and the button is never pressed. Measured on the real device, the power button is about 30 mm from the centre, so it has about 10 mm of room to the pad. If on your Kindle the power button is more than 44 mm from the centre, raise `pad_inner` (the distance from the centre where the pads start) to at most about 50 mm.
- **Cable route.** The plug goes down into the cavity. The cable drops through a 14 x 10 mm channel in the centre to the desk and runs out the back under the backrest. The channel is big enough to thread the plug end through from behind. In landscape, the port is on the left side of the Kindle, where nothing covers it.
- **Portrait and landscape.** One slot takes both. In landscape (top edge pointing right, the client's default), the Kindle's right-side bezel rests on the ledge. The stand is 124 mm wide, so the 160 mm Kindle overhangs about 18 mm on each side.
- **Touch area stays free.** The front lip rises only 4.5 mm above the resting edge, inside the bezel (about 23 mm at the bottom in portrait, about 10.8 mm on the side in landscape). There are no side walls and nothing in front of the screen, so swipes from every edge and the status bar at the top work. The bezel figures are approximate, and the lip height is the `lip_h` parameter.
- **Stability.** A long rear tail (reaching 95 mm behind the Kindle's resting edge) and the solid block under the lip keep the stand from tipping backwards. Printed as below, the body weighs about 153 g. It takes about 1.7 N into the screen near the top in portrait (3.0 N in landscape) to tip the stand backwards, far more than a capacitive tap. For extra margin there are four ballast pockets under the tail (21 x 89 x 6 mm each, 45 cm³ in all). Filled with steel (washers, nuts, steel shot) and glue they add about 200 g. Put rubber feet or a felt sheet underneath against sliding.
- **Size.** 124 x 123 x 110 mm (W x D x H). Fits the X1, P1, A1 and A1 mini beds. The 3MFs place it at the centre of a 256 mm plate; on an A1 mini press Arrange (A).

![Side profile](previews/03_side_profile.png)

## Logo

The logo is the Macro Deck wordmark logo from the Branding repository (`Assets/14_Wordmark-Logo`, public asset `wordmark-logo-dark`), at 96 x 18 mm, centred in the slanted front face.

- **Text.** The outlined Anta "Macro Deck" path, unchanged.
- **Mark.** The seven buttons are rebuilt from `brand-guidelines.json` (`logo.mark.grid`, `buttonRadius`) as flat rounded rectangles, without glow, graph, slider or gradients. A printer cannot reproduce glow or gradients.
- **Colours.** White wordmark on a dark body, matching the dark theme (`typography.wordmark.colorOnDark` = `#ffffff` on `backgroundDark`).
- **Clear space.** The guidelines ask for 22 % of the mark's width (4.0 mm here) on every side. The logo has 14 mm free to the left and right, and 11.5 mm above and below.
- **Size.** Strokes are 1.34 mm and the gaps between the buttons are 0.86 mm, both above the 0.4 mm nozzle's minimum.

**About the coloured mark.** The 3-colour inlays fill the buttons with solid brand blue `#2196f3` and purple `#a877f7`, the dominant colour of each button's gradient. The 2-colour inlays print the whole mark in one colour. The guidelines say "Do not recolour the mark or change its gradients", and a print cannot reproduce gradients. So a coloured mark is an approximation and needs your sign-off as brand owner. A white mark (all inlays white, like the single-colour tray icon) stays within the guidelines.

![Front face with inlays](previews/05_front_logo_inlays.png)

### How the inlays work

- **Pockets.** The front face has one pocket per piece, 1.6 mm deep: 10 letters and 7 buttons. The counters of "o", "D" and "e" stay as islands in the pockets, so those letters are rings.
- **Pieces.** Each piece is 1.6 mm thick, so it sits flush with the front face. They are printed visible side up and read correctly on the plate. They are spread 35 % wider than in the logo, so they don't fuse together, but they keep the logo's arrangement. That makes them easy to put in the right order.
- **Clearance.** The pockets are 0.15 mm larger than the pieces on every side (`inlay_clearance`). The pieces then go in by hand, and a drop of glue holds them.
  - For a press fit without glue, use 0.10.
  - If your printer runs large, use 0.20.
  - Leave Bambu Studio's elephant foot compensation on (default 0.15 mm). The first layer goes into the pocket first, and without compensation it spreads and no longer fits.

![Inlay pieces on the print plate](previews/07_inlay_pieces_print_plate.png)

## Printing (Bambu Lab, Bambu Studio)

### Quickest: the finished project (3 plates, no wipe tower)

Open `output/macro-deck-kindle-stand_P1S-3-plates.3mf` (File > Open Project). The project is set up for a P1S with AMS. Every plate prints in one colour, so there are no colour changes and no wipe tower:

| Plate | Content | Filament | Time | Material |
| --- | --- | --- | --- | --- |
| 1 | Kindle stand | 1, black PLA Basic | 2 h 53 min | 144 g |
| 2 | Logo mark (7 buttons) | 4, blue-purple PLA Silk | 8 min | 0.6 g |
| 3 | Wordmark "Macro Deck" (10 letters) | 2, white PLA Matte | 8 min | 0.5 g |

Settings: 0.20 mm layers, 4 walls, 25 % infill, no supports. If your AMS slots differ, change the filament per object in the object list (Process > Objects > column "Fila."). Bambu Studio sliced all three plates from this file without errors (Slice all).

The two Bambu projects are not generated by the script. After changing parameters, import `stand_body.stl` and the inlay STLs into Bambu Studio again.

`output/macro-deck-kindle-stand_P1S-project.3mf` is the earlier variant with everything on one plate. It has 16 colour changes and a 1.6 mm wipe tower.

### Separately, for other printers

### 1. Stand body (one colour, no wipe tower)

Open `output/stand_body.3mf`.

| Setting | Value |
| --- | --- |
| Material | PLA (Bambu PLA Basic or Matte), black or charcoal. PETG also works. |
| Nozzle / layer height | 0.4 mm / 0.20 mm |
| Walls | 4 |
| Top / bottom layers | 5 / 4 |
| Infill | 25 % gyroid. Raise it to 40 % for a heavier stand if you skip the ballast. |
| Supports | **Off.** The only overhangs are the 65° backrest, short bridges over the cable channel and the ballast pockets, and the 1.6 mm deep upper edges of the logo pockets. |
| Brim | Off. Turn it on if your bed adhesion is poor; the backrest is tall. |
| Orientation | As exported: flat on the base. Do not rotate it. |
| Time / material | About 3 h 30 min and 153 g on an X1C (0.20 mm Standard, 4 walls, 25 % gyroid). |

### 2. Inlays

Open `output/inlays_3-colour.3mf`. Assign filament 1 to white, filament 2 to blue (`#2196f3`, for example Bambu PLA Basic Blue or Cyan) and filament 3 to purple (`#a877f7`, for example a lilac or lavender PLA). Use 0.20 mm layers and 100 % infill (the pieces are only a few lines wide anyway). The plate is 8 layers tall, so the wipe tower only gets 1.6 mm high and the flushes stay small. Time: a few minutes, filament: under 1 g.

- **Without an AMS:** print `inlay_wordmark_text.stl` in white, then `inlay_mark_blue.stl` and `inlay_mark_purple.stl` (or `inlay_mark.stl`) one after the other with a filament change between them. Or print everything in white: `inlay_all_one_colour.stl`.
- **Fewer colours:** `inlays_2-colour.3mf` (white letters, mark in one colour).

### 3. Assembly

1. Peel the pieces off the plate and clean the edges with a deburring tool or a knife if needed.
2. Put a tiny drop of superglue (gel) or a little contact adhesive into each pocket. Press the piece in with its smooth side (the side that was on the plate) facing out.
3. The mark: the wide button goes top left, the tall one in the middle, the small squares around them. Blue and purple alternate as in the preview.

### Ballast (optional)

The four pockets under the rear tail are open at the bottom. Fill them with steel washers, nuts or steel shot set in hot glue or epoxy, or with coins. Then cover the underside with a felt or rubber sheet.

## Changing the design

All dimensions are in the `P` dictionary at the top of `macro_deck_kindle_stand.py`. You can override any of them on the command line:

```bash
python3 macro_deck_kindle_stand.py angle=62 lip_h=3.5 fit=0.25 inlay_clearance=0.1
```

```bash
python3 render_previews.py
```

Useful parameters:

- `angle`: screen angle from the desk, in degrees.
- `fit`: slot clearance per side for the Kindle.
- `lip_h`: how far the lip rises above the resting edge.
- `pad_inner`: where the support pads start. The bottom edge is open between them.
- `plug_room`: free depth below the bottom edge for the micro-USB plug. Use about 15 mm with a right-angle plug.
- `tail_back`: how far the rear tail reaches. Shorter is smaller but less stable.
- `pockets`: turns the ballast pockets on or off.
- `logo_w`: logo width.
- `inlay_depth`: pocket depth, equal to the thickness of the pieces.
- `inlay_clearance`: gap per side between pocket and piece.

The script prints the size, mesh checks (every mesh is closed), the logo's clear space and the stability figures after each run.

## Checks done

- All exported meshes are closed. Bambu Studio 02.09 reports "manifold = yes".
- The body and the inlays each slice in the Bambu Studio command line (X1C, 0.20 mm Standard, 4 walls, 25 % gyroid) with supports off: body 3 h 27 min and 153 g, inlays 8 layers and under 1 g.
- The 3-plate project slices without errors in the Bambu Studio app and on the command line. Each plate loads only its one AMS slot (1, 4, 2), so there are no colour changes and no wipe tower. Total 3 h 9 min, 145 g.
- The combined plate (stand plus 3-colour inlays) was sliced in the Bambu Studio app on the P1S profile without errors or collisions: 3 h 28 min, 153 g, 16 colour changes, wipe tower 1.1 g. Saved as `macro-deck-kindle-stand_P1S-project.3mf`.
- Not test-printed. The micro-USB plug position, the bezel widths, the Kindle fit and the inlay clearance should be checked on the first print. For the clearance, print one letter and its pocket area first if you want to be sure.
