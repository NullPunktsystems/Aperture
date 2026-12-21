# Aperture 3-Minute Blank-Canvas Build Guide

Build a complete fixed-wing airframe from **Blank Canvas** using the STK-UI workflow.

## 1. Add a Fuselage

1. Start in the **Design** workspace on **Blank Canvas**.
2. Click **+ Fuselage** in the bottom-left toolbar (or **+ Part** when extended tools are shown).
3. Select the fuselage to open **Fuselage Loft & End Caps** in the right-hand **Inspector**.

## 2. Shape Nose and Tail Caps

1. Under **Front Cap**, click **Round** (options: `Open | Flat | Point | Round | Ogive`).
2. Under **Rear Cap**, click **Point**.
3. Switching from `Open` or `Flat` initializes cap length to half the end station's max radius.
4. Drag the **Cap Length** sliders under **Front Cap** and **Rear Cap** to tune the nose and tailcone. Each slider drag commits as one `Ctrl+Z` undo step.
   - Cap length sliders hide when `Open` or `Flat` is selected.

## 3. Sculpt Cross-Sections (2D CSE & 3D Shape Mode)

1. In **Fuselage Loft & End Caps**, click **Edit Cross-Section (2D)**.
2. Click a preset in the top strip: `Ellipse | Chine | Super | Square`.
   - Selecting `Super` reveals the **Sharpness** slider.
   - Use **Prev** / **Next** to step between stations, or **+ Sta** / **Extrude** to add stations.
3. Click **Edit Shape (3D)** in the Inspector (or **3D Shape** in CSE) to drag station handles in the 3D viewport:
   - `+Y` handle: station **Width**
   - `+Z` handle: station **Top** height
   - `-Z` handle: station **Bottom** height
   - Front/rear pull handles: cap lengths
4. Press `Esc` once to exit **2D Cross-Section Editor**, and `Esc` again to exit **3D Shape Mode**. Your fuselage stays selected and the 3D Transform Gizmo returns.
   - The 3D Transform Gizmo hides while 2D CSE or 3D Shape Mode is active so handles never collide.

## 4. Add Main Wing and Control Surfaces

1. Click **+ Wing** to add a symmetric main wing.
2. Press `G` (Move) to drag the wing along the fuselage, or expand **Position (CAD Origin)** in the Inspector.
3. Adjust **Wingspan**, **Root Chord**, **Tip Chord**, **LE Sweep**, and **Dihedral** under **Wing Planform (Selected Wing)**.
4. Double-click the wing in the 3D viewport to enter Wing Shape Mode and drag LE, TE, and Tip handles. Press `Esc` when done.
5. Expand **Control Surfaces & Responses** in the Inspector and click **+ Ail** (or **+ Flap** / **+ Elevon**) to attach control surfaces.

## 5. Add Horizontal and Vertical Tail

1. Click **+ Wing** for the horizontal stabilizer, move it aft with `G`, reduce span and chord, and add **+ Elev** under **Control Surfaces & Responses**.
2. Click **+ Wing** again for the vertical fin. Press `R` (Rotate) to set 90 deg roll (`RotationDeg = 90°`), position it at the tail, and add **+ Rud**.
   - For a V-Tail, keep a symmetric tail wing and raise **Dihedral** (for example `35°`) instead of rotating 90 deg.

## 6. Essential Hotkeys

| Key | Action |
|---|---|
| `G` / `R` / `S` | Move / Rotate / Scale gizmo tool |
| `F` | Fit camera to aircraft |
| `Home` / `Shift+R` | Reset camera to default Iso view |
| `1` / `2` / `3` / `7` | Snap camera to Front / Right / Top / Iso |
| `W` / `X` / `Q` | Toggle Wireframe / X-Ray / Quad CAD view |
| `Del` / `Backspace` | Delete selected component (or CSE vertex) |
| `Esc` | Step back: input -> overlay -> drag -> 2D CSE -> 3D Shape -> Select -> deselect |
| `Ctrl+Z` | Undo last edit |
| `Ctrl+Shift+Z` / `Ctrl+Y` | Redo |
| `Ctrl+S` / `Ctrl+Shift+S` | Save / Save As |
| `Ctrl+K` | Open Command Palette |
