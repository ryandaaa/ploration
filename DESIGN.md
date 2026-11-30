# WannaWave File Explorer & Media Workspace Design Spec

Reading this as: desktop & mobile file manager with integrated local media/document viewers for technical and everyday computer users, in a crisp Kero-inspired flat surface language, dial `ENERGY 1 / RHYTHM 2 / MOTION 1`.

## Liveliness Dials & Levers

- **ENERGY 1 (Calm)**: Utility-first desktop chrome with zero decorative gradients, zero glow, and fast-scanning file rows.
- **RHYTHM 2 (Balanced)**: Distinct structural zones (Navigation Pane on flat matte rail, Explorer Toolbar + Breadcrumb + File Canvas in crisp card, Inspector/Preview Pane on subtle inset pane, Status Bar anchored at bottom).
- **MOTION 1 (Hover/Active/Focus)**: Deterministic press/hover state transitions, inline feedback, no looping pulses.
- **One focal point per screen**: Active tab workspace (either the File Explorer listing/selection surface OR the active media/document reader inside that tab).
- **One deliberate accent**: Single functional focus/selection accent (`#2553D6` light / `#6B93FF` dark) reserved for active tab bar indicator, primary affirmative action, active nav selection, and keyboard focus outline. Zero rainbow washes.
- **Identity motif**: Solid matte chrome rail framing a crisp bordered document canvas, unified by 1px hairline separation and consistent key-shortcut badges (`Ctrl+...`, `F2`, `Alt+P`).

## Purpose-Gate Decisions (R-31 One-Line Justifications)

- **Color (Zero Gradients, Solid Neutral Surfaces)**: All window backdrops, headers, cards, and borders use flat solid fills because gradients distract from high-density file metadata, folder hierarchy, and media thumbnails, and per explicit user requirement.
- **Layout (Explorer-First Tabbed Shell)**: Center workspace opens directly into File Explorer tabs where double-clicking a supported media file pushes onto the tab's Back/Forward history so navigation and reading share one spatial context.
- **Typography (System UI Sans + Tabular Metrics)**: File names use regular/semibold system UI sans for fast scanning, while file sizes, timestamps, and counters use monospace tabular digits so columns align vertically.
- **Spacing (Dense Desktop Rows vs 44px+ Mobile Targets)**: Desktop uses compact 30px Details rows for scanning large directories without wasted vertical space, while `< 720dp` mobile viewports expand touch rows/buttons to >= 44px to prevent mistaps.
- **Cards & Elevation (Border + Hairline Shadow Only)**: Elevated modals and context menus use crisp 1px borders (`divider`/`cardBorder`) and understated shadows to separate transient dialogs from the flat Explorer list without floating-card slop.
- **Icons (Functional File/Media Glyphs + Thumbnails Only)**: Icons map directly to folder vs file extension/media type (video, music, PDF, markdown, EPUB, archive, generic file) or show rendered content thumbnails (image, PDF page 1, EPUB cover); zero decorative sparkles or marketing icons.

## Flat Color Palette (WCAG AA Checked >= 4.5:1)

- **Light Default (`Paper`)**:
  - Rail / Backdrop: `#EAECEF`
  - Primary Surface (Card / List): `#FFFFFF`
  - Inset Surface (Inspector / Preview): `#F4F5F8`
  - Primary Text: `#1B1C20` on `#FFFFFF` (16.9:1)
  - Secondary Text: `#525460` on `#FFFFFF` (7.4:1)
  - Faint Meta Text: `#60626E` on `#FFFFFF` (6.0:1)
  - Accent: `#2553D6` on `#FFFFFF` (6.5:1)
  - Danger: `#C62E2A`, Success: `#167942`, Attention: `#9E6105`
- **Dark Theme**:
  - Rail / Backdrop: `#131418`
  - Primary Surface (Card / List): `#1C1D22`
  - Inset Surface (Inspector / Preview): `#23252C`
  - Primary Text: `#ECEEF2` on `#1C1D22` (14.4:1)
  - Secondary Text: `#B0B3BE` on `#1C1D22` (7.9:1)
  - Faint Meta Text: `#9396A4` on `#1C1D22` (5.5:1)
  - Accent: `#6B93FF` on `#1C1D22` (5.8:1)
- **Selectable Flat Tints** (Paper, Slate, Mist, Meadow, Dusk, Tide, Apricot, Sand, Plain): Each applies a single flat matte backdrop tint + matching single AA-safe accent color; zero `LinearGradient` or radial glow anywhere.

## Responsive Reflow & States

- **Desktop (`>= 960dp`)**: 3-zone shell (`Navigation Pane` + `Explorer Tabs/Content` + `Preview/Inspector Pane`), persistent Explorer Status Bar.
- **Tablet / Compact (`720dp..959dp`)**: Right Preview Pane collapses into toggleable drawer/overlay so Explorer Details columns keep full legibility.
- **Mobile (`< 720dp`)**: Navigation Pane opens from Drawer (`Menu`), Explorer rows resize to >= 44px height with Selection-mode checkbox + sticky bottom action bar (Copy, Move, Rename, Delete, More) and zero horizontal clipping.
- **Required States (R-27)**: Distinct views for Loading ("Loading directory..."), Empty Folder (explanation + New Folder action), Empty Search ("No items match '<query>'" + Clear search), and Access Denied / Error (explicit OS reason + Go Up / Retry action).
