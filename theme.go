package main

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"wannawave/internal/model"
)

type palette struct {
	dark bool

	sidebar      ui.Color
	text         ui.Color
	textMuted    ui.Color
	textFaint    ui.Color
	rowHover     ui.Color
	rowSelected  ui.Color
	rowSelBorder ui.Color

	card        ui.Color
	cardBorder  ui.Color
	cardShadow  ui.Color
	cardShadow2 ui.Color
	floatShadow ui.Color
	edge        ui.Color
	edgeHigh    ui.Color
	control     ui.Color
	controlHover ui.Color
	controlShadow bool
	divider     ui.Color
	chip        ui.Color

	accent   ui.Color
	attention ui.Color
	attnSoft  ui.Color
	danger   ui.Color
	dangerSoft ui.Color
	success  ui.Color

	overlay ui.Color
	popover ui.Color
	kbd     ui.Color

	hlYellow ui.Color
	hlMint   ui.Color
	hlRose   ui.Color
	hlSky    ui.Color
}

var lightPalette = palette{
	sidebar:       ui.Hex("#eceef4"),
	text:          ui.Hex("#1d1d1f"),
	textMuted:     ui.Hex("#6e6e78"),
	textFaint:     ui.Hex("#9d9da8"),
	rowHover:      ui.RGBA(0, 0, 0, 0.045),
	rowSelected:   ui.Hex("#ffffff"),
	rowSelBorder:  ui.RGBA(0, 0, 0, 0.05),
	card:          ui.Hex("#ffffff"),
	cardBorder:    ui.RGBA(0, 0, 0, 0.075),
	cardShadow:    ui.RGBA(0, 0, 0, 0.07),
	cardShadow2:   ui.RGBA(0, 0, 0, 0.035),
	floatShadow:   ui.RGBA(20, 20, 40, 0.16),
	control:       ui.Hex("#ffffff"),
	controlHover:  ui.Hex("#f5f5f8"),
	controlShadow: true,
	divider:       ui.RGBA(0, 0, 0, 0.065),
	chip:          ui.RGBA(0, 0, 0, 0.048),
	accent:        ui.Hex("#3b6cf6"),
	attention:     ui.Hex("#c27b0f"),
	attnSoft:      ui.RGBA(232, 154, 40, 0.14),
	danger:        ui.Hex("#d93a35"),
	dangerSoft:    ui.RGBA(217, 58, 53, 0.12),
	success:       ui.Hex("#1f8f4e"),
	overlay:       ui.RGBA(10, 10, 30, 0.14),
	popover:       ui.Hex("#ffffff"),
	kbd:           ui.RGBA(0, 0, 0, 0.05),
	hlYellow:      ui.RGBA(253, 224, 71, 0.42),
	hlMint:        ui.RGBA(110, 231, 183, 0.40),
	hlRose:        ui.RGBA(253, 164, 175, 0.42),
	hlSky:         ui.RGBA(125, 211, 252, 0.42),
}

var darkPalette = palette{
	dark:         true,
	sidebar:      ui.Hex("#141418"),
	text:         ui.Hex("#ececf0"),
	textMuted:    ui.Hex("#a5a5b0"),
	textFaint:    ui.Hex("#7c7c88"),
	rowHover:     ui.RGBA(255, 255, 255, 0.055),
	rowSelected:  ui.RGBA(255, 255, 255, 0.10),
	rowSelBorder: ui.RGBA(255, 255, 255, 0.06),
	card:         ui.Hex("#202026"),
	cardBorder:   ui.RGBA(255, 255, 255, 0.08),
	cardShadow:   ui.RGBA(0, 0, 0, 0.36),
	cardShadow2:  ui.RGBA(0, 0, 0, 0.22),
	floatShadow:  ui.RGBA(0, 0, 0, 0.50),
	edge:         ui.RGBA(255, 255, 255, 0.08),
	edgeHigh:     ui.RGBA(255, 255, 255, 0.12),
	control:      ui.Hex("#36363e"),
	controlHover: ui.Hex("#42424b"),
	divider:      ui.RGBA(255, 255, 255, 0.075),
	chip:         ui.RGBA(255, 255, 255, 0.075),
	accent:       ui.Hex("#6b93ff"),
	attention:    ui.Hex("#f0a33a"),
	attnSoft:     ui.RGBA(240, 163, 58, 0.16),
	danger:       ui.Hex("#ff6961"),
	dangerSoft:   ui.RGBA(255, 105, 97, 0.16),
	success:      ui.Hex("#4fd17a"),
	overlay:      ui.RGBA(0, 0, 0, 0.42),
	popover:      ui.Hex("#24242b"),
	kbd:          ui.RGBA(255, 255, 255, 0.07),
	hlYellow:     ui.RGBA(250, 204, 21, 0.28),
	hlMint:       ui.RGBA(52, 211, 153, 0.28),
	hlRose:       ui.RGBA(251, 113, 133, 0.28),
	hlSky:        ui.RGBA(56, 189, 248, 0.28),
}

type washDef struct {
	id                  string
	name                string
	light, dark         []string
	lightGlow, darkGlow ui.Color
	accentLight         ui.Color
	accentDark          ui.Color
}

var washOrder = []string{"rex", "paper", "mist", "meadow", "dusk", "tide", "apricot", "aurora", "dune", "plain"}

var washDefs = map[string]washDef{
	"rex": {
		id: "rex", name: "Petal",
		light: []string{"#ebe0f3", "#f3e7f1", "#f7eee4", "#f6efcf"}, lightGlow: ui.RGBA(247, 220, 241, 0.78),
		dark: []string{"#240f1d", "#26111a", "#271610"}, darkGlow: ui.RGBA(142, 58, 110, 0.30),
		accentLight: ui.Hex("#3b6cf6"), accentDark: ui.Hex("#8caeff"),
	},
	"paper": {
		id: "paper", name: "Paper",
		light: []string{"#f4f4f6", "#f6f6f7", "#f8f8f9"}, lightGlow: ui.RGBA(255, 255, 255, 0),
		dark: []string{"#141416", "#151517", "#161618"}, darkGlow: ui.RGBA(90, 120, 200, 0.10),
		accentLight: ui.Hex("#3b6cf6"), accentDark: ui.Hex("#6b93ff"),
	},
	"mist": {
		id: "mist", name: "Mist",
		light: []string{"#e3e9f4", "#ebeff6", "#f1f2f3", "#f2f1ec"}, lightGlow: ui.RGBA(210, 225, 248, 0.75),
		dark: []string{"#0c1628", "#0d1827", "#111b23"}, darkGlow: ui.RGBA(46, 91, 166, 0.30),
		accentLight: ui.Hex("#3165e8"), accentDark: ui.Hex("#6f9cff"),
	},
	"meadow": {
		id: "meadow", name: "Meadow",
		light: []string{"#e2eee5", "#ebf2e7", "#f3f2e2", "#f5f0d6"}, lightGlow: ui.RGBA(214, 240, 222, 0.75),
		dark: []string{"#081c0d", "#101d0c", "#1b1c0b"}, darkGlow: ui.RGBA(6, 113, 50, 0.30),
		accentLight: ui.Hex("#1e7e46"), accentDark: ui.Hex("#4fd17a"),
	},
	"dusk": {
		id: "dusk", name: "Dusk",
		light: []string{"#e4dbf3", "#efdeee", "#f6e3dc", "#f7e6cf"}, lightGlow: ui.RGBA(246, 206, 222, 0.80),
		dark: []string{"#190f2e", "#260f24", "#2d140b"}, darkGlow: ui.RGBA(125, 65, 138, 0.30),
		accentLight: ui.Hex("#8e44ad"), accentDark: ui.Hex("#cb8df0"),
	},
	"tide": {
		id: "tide", name: "Tide",
		light: []string{"#dbebef", "#e3eff1", "#ecf3f0", "#f2f2e8"}, lightGlow: ui.RGBA(194, 232, 238, 0.75),
		dark: []string{"#001b22", "#001e1f", "#0b1e1b"}, darkGlow: ui.RGBA(0, 112, 128, 0.30),
		accentLight: ui.Hex("#0d7c92"), accentDark: ui.Hex("#4cc9e0"),
	},
	"apricot": {
		id: "apricot", name: "Apricot",
		light: []string{"#f5e1d6", "#f8e7dc", "#f8eedf", "#f6f0da"}, lightGlow: ui.RGBA(252, 212, 194, 0.78),
		dark: []string{"#2a1207", "#291507", "#25190a"}, darkGlow: ui.RGBA(151, 62, 22, 0.30),
		accentLight: ui.Hex("#c45b25"), accentDark: ui.Hex("#f59660"),
	},
	"aurora": {
		id: "aurora", name: "Aurora",
		light: []string{"#dbefe8", "#e1ebf2", "#e8e4f4", "#f0e6f1"}, lightGlow: ui.RGBA(198, 238, 224, 0.75),
		dark: []string{"#001f13", "#06192b", "#1e122a"}, darkGlow: ui.RGBA(0, 115, 75, 0.30),
		accentLight: ui.Hex("#168065"), accentDark: ui.Hex("#4cd4b0"),
	},
	"dune": {
		id: "dune", name: "Dune",
		light: []string{"#ede4d8", "#f1e9de", "#f4eee4", "#f3efe8"}, lightGlow: ui.RGBA(242, 222, 194, 0.70),
		dark: []string{"#22190b", "#211a0e", "#201b12"}, darkGlow: ui.RGBA(135, 79, 0, 0.30),
		accentLight: ui.Hex("#9c6318"), accentDark: ui.Hex("#e0a756"),
	},
	"plain": {
		id: "plain", name: "Plain",
		light: []string{"#eceef4", "#eceef4"}, lightGlow: ui.RGBA(0, 0, 0, 0),
		dark: []string{"#141418", "#141418"}, darkGlow: ui.RGBA(0, 0, 0, 0),
		accentLight: ui.Hex("#3b6cf6"), accentDark: ui.Hex("#6b93ff"),
	},
}

type look struct {
	pal        *palette
	base, glow ui.LinearGradient
	plain      bool
}

var currentWash atomic.Pointer[string]

func setActiveWash(wash string) {
	if _, ok := washDefs[wash]; !ok {
		wash = "rex"
	}
	w := wash
	currentWash.Store(&w)
}

func activeLook(c *ui.Context) *look {
	dark := c.Theme().Dark
	wKey := "rex"
	if p := currentWash.Load(); p != nil {
		wKey = *p
	}
	w, ok := washDefs[wKey]
	if !ok {
		w = washDefs["rex"]
	}
	hexes, glow := w.light, w.lightGlow
	pal := lightPalette
	pal.accent = w.accentLight
	if dark {
		hexes, glow = w.dark, w.darkGlow
		pal = darkPalette
		pal.accent = w.accentDark
	}
	stops := make([]ui.GradientStop, len(hexes))
	for i, h := range hexes {
		stops[i] = ui.GradientStop{Color: ui.Hex(h), At: float32(i) / float32(max(len(hexes)-1, 1))}
	}
	return &look{
		pal:   &pal,
		base:  ui.LinearGradient{Angle: 180, Oklab: true, Stops: stops},
		glow:  ui.LinearGradient{Angle: 225, Oklab: true, Stops: []ui.GradientStop{{Color: glow, At: 0}, {Color: glow.Alpha(0), At: 0.55}}},
		plain: w.id == "plain",
	}
}

func backdrop(c *ui.Context, row ui.Element) *palette {
	l := activeLook(c)
	if l.plain {
		c.Root().Background(l.pal.sidebar)
		return l.pal
	}
	c.Root().LinearGradient(l.base)
	row.LinearGradient(l.glow)
	return l.pal
}

func readerSurfaceColors(rt model.ReaderTheme, pal *palette) (bg, fg, muted ui.Color) {
	switch rt {
	case model.ReaderSepia:
		return ui.Hex("#f7efe1"), ui.Hex("#3a2c1c"), ui.Hex("#7a6852")
	case model.ReaderDark:
		return ui.Hex("#1c1c21"), ui.Hex("#e7e7ec"), ui.Hex("#9c9ca8")
	case model.ReaderLight:
		return ui.Hex("#ffffff"), ui.Hex("#18181b"), ui.Hex("#6b6b76")
	default: // ReaderPaper follows active card surface
		if pal.dark {
			return pal.card, pal.text, pal.textMuted
		}
		return ui.Hex("#fcfcfd"), pal.text, pal.textMuted
	}
}

func highlightColorFor(name string, pal *palette) ui.Color {
	switch name {
	case "mint":
		return pal.hlMint
	case "rose":
		return pal.hlRose
	case "sky":
		return pal.hlSky
	default:
		return pal.hlYellow
	}
}

func mediaAccent(mt model.MediaType, pal *palette) ui.Color {
	switch mt {
	case model.MediaVideo:
		return ui.Hex("#7c5cff")
	case model.MediaMusic:
		return ui.Hex("#e14b7a")
	case model.MediaPDF:
		return ui.Hex("#d9483b")
	case model.MediaMarkdown:
		return ui.Hex("#2563eb")
	case model.MediaEPUB:
		return ui.Hex("#15803d")
	default:
		return pal.accent
	}
}
