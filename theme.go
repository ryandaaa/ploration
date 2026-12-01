package main

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"ploration/internal/model"
)

type palette struct {
	dark bool
	mono bool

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
	sidebar:       ui.Hex("#eaecef"),
	text:          ui.Hex("#1b1c20"),
	textMuted:     ui.Hex("#525460"),
	textFaint:     ui.Hex("#60626e"),
	rowHover:      ui.RGBA(0, 0, 0, 0.05),
	rowSelected:   ui.Hex("#ffffff"),
	rowSelBorder:  ui.RGBA(0, 0, 0, 0.09),
	card:          ui.Hex("#ffffff"),
	cardBorder:    ui.RGBA(0, 0, 0, 0.09),
	cardShadow:    ui.RGBA(0, 0, 0, 0.06),
	cardShadow2:   ui.RGBA(0, 0, 0, 0.03),
	floatShadow:   ui.RGBA(18, 20, 28, 0.16),
	control:       ui.Hex("#ffffff"),
	controlHover:  ui.Hex("#f2f4f7"),
	controlShadow: true,
	divider:       ui.RGBA(0, 0, 0, 0.08),
	chip:          ui.RGBA(0, 0, 0, 0.055),
	accent:        ui.Hex("#2553d6"),
	attention:     ui.Hex("#9e6105"),
	attnSoft:      ui.RGBA(214, 134, 18, 0.14),
	danger:        ui.Hex("#c62e2a"),
	dangerSoft:    ui.RGBA(198, 46, 42, 0.12),
	success:       ui.Hex("#167942"),
	overlay:       ui.RGBA(12, 14, 22, 0.24),
	popover:       ui.Hex("#ffffff"),
	kbd:           ui.RGBA(0, 0, 0, 0.065),
	hlYellow:      ui.RGBA(253, 224, 71, 0.42),
	hlMint:        ui.RGBA(110, 231, 183, 0.40),
	hlRose:        ui.RGBA(253, 164, 175, 0.42),
	hlSky:         ui.RGBA(125, 211, 252, 0.42),
}

var darkPalette = palette{
	dark:         true,
	sidebar:      ui.Hex("#131418"),
	text:         ui.Hex("#eceef2"),
	textMuted:    ui.Hex("#b0b3be"),
	textFaint:    ui.Hex("#9396a4"),
	rowHover:     ui.RGBA(255, 255, 255, 0.06),
	rowSelected:  ui.RGBA(255, 255, 255, 0.11),
	rowSelBorder: ui.RGBA(255, 255, 255, 0.09),
	card:         ui.Hex("#1c1d22"),
	cardBorder:   ui.RGBA(255, 255, 255, 0.10),
	cardShadow:   ui.RGBA(0, 0, 0, 0.36),
	cardShadow2:  ui.RGBA(0, 0, 0, 0.20),
	floatShadow:  ui.RGBA(0, 0, 0, 0.48),
	edge:         ui.RGBA(255, 255, 255, 0.09),
	edgeHigh:     ui.RGBA(255, 255, 255, 0.14),
	control:      ui.Hex("#2b2d35"),
	controlHover: ui.Hex("#363842"),
	divider:      ui.RGBA(255, 255, 255, 0.09),
	chip:         ui.RGBA(255, 255, 255, 0.085),
	accent:       ui.Hex("#6b93ff"),
	attention:    ui.Hex("#f0a33a"),
	attnSoft:     ui.RGBA(240, 163, 58, 0.16),
	danger:       ui.Hex("#ff736b"),
	dangerSoft:   ui.RGBA(255, 115, 107, 0.16),
	success:      ui.Hex("#4fd17a"),
	overlay:      ui.RGBA(0, 0, 0, 0.50),
	popover:      ui.Hex("#22232a"),
	kbd:          ui.RGBA(255, 255, 255, 0.09),
	hlYellow:     ui.RGBA(250, 204, 21, 0.28),
	hlMint:       ui.RGBA(52, 211, 153, 0.28),
	hlRose:       ui.RGBA(251, 113, 133, 0.28),
	hlSky:        ui.RGBA(56, 189, 248, 0.28),
}

type washDef struct {
	id          string
	name        string
	lightBg     ui.Color
	darkBg      ui.Color
	accentLight ui.Color
	accentDark  ui.Color
}

var washOrder = []string{"mono", "paper", "plain", "mist", "meadow", "tide", "dune", "dusk", "apricot", "aurora", "rex"}

var washDefs = map[string]washDef{
	"mono": {
		id: "mono", name: "Monochrome",
		lightBg: ui.Hex("#efefef"), darkBg: ui.Hex("#121214"),
		accentLight: ui.Hex("#1b1c20"), accentDark: ui.Hex("#e4e6eb"),
	},
	"paper": {
		id: "paper", name: "Paper",
		lightBg: ui.Hex("#f2f3f5"), darkBg: ui.Hex("#141519"),
		accentLight: ui.Hex("#2553d6"), accentDark: ui.Hex("#6b93ff"),
	},
	"plain": {
		id: "plain", name: "Plain",
		lightBg: ui.Hex("#eaecef"), darkBg: ui.Hex("#131418"),
		accentLight: ui.Hex("#2553d6"), accentDark: ui.Hex("#6b93ff"),
	},
	"mist": {
		id: "mist", name: "Sky Mist",
		lightBg: ui.Hex("#eaf1fb"), darkBg: ui.Hex("#141b26"),
		accentLight: ui.Hex("#3b6fd8"), accentDark: ui.Hex("#8eb2ff"),
	},
	"meadow": {
		id: "meadow", name: "Mint Pastel",
		lightBg: ui.Hex("#e8f5ee"), darkBg: ui.Hex("#121e19"),
		accentLight: ui.Hex("#1f8555"), accentDark: ui.Hex("#72dfb0"),
	},
	"tide": {
		id: "tide", name: "Seafoam",
		lightBg: ui.Hex("#e6f3f6"), darkBg: ui.Hex("#111d22"),
		accentLight: ui.Hex("#147c94"), accentDark: ui.Hex("#72d6eb"),
	},
	"dune": {
		id: "dune", name: "Butter Cream",
		lightBg: ui.Hex("#f6f0e3"), darkBg: ui.Hex("#1d1a14"),
		accentLight: ui.Hex("#9d6822"), accentDark: ui.Hex("#ebc07a"),
	},
	"dusk": {
		id: "dusk", name: "Lavender",
		lightBg: ui.Hex("#f0ebf8"), darkBg: ui.Hex("#191523"),
		accentLight: ui.Hex("#7b4db8"), accentDark: ui.Hex("#c9a8ff"),
	},
	"apricot": {
		id: "apricot", name: "Blush Peach",
		lightBg: ui.Hex("#f9ece9"), darkBg: ui.Hex("#201616"),
		accentLight: ui.Hex("#b85650"), accentDark: ui.Hex("#f4a39e"),
	},
	"aurora": {
		id: "aurora", name: "Matcha Pastel",
		lightBg: ui.Hex("#edf4e8"), darkBg: ui.Hex("#151d14"),
		accentLight: ui.Hex("#477d2f"), accentDark: ui.Hex("#9cd97e"),
	},
	"rex": {
		id: "rex", name: "Sakura Mist",
		lightBg: ui.Hex("#f6ebf3"), darkBg: ui.Hex("#1e161d"),
		accentLight: ui.Hex("#a1467e"), accentDark: ui.Hex("#eb9cd0"),
	},
}

type look struct {
	pal *palette
	bg  ui.Color
}

var currentWash atomic.Pointer[string]

func setActiveWash(wash string) {
	if _, ok := washDefs[wash]; !ok {
		wash = "paper"
	}
	w := wash
	currentWash.Store(&w)
}

func activeLook(c *ui.Context) *look {
	dark := c.Theme().Dark
	wKey := "paper"
	if p := currentWash.Load(); p != nil {
		wKey = *p
	}
	w, ok := washDefs[wKey]
	if !ok {
		w = washDefs["paper"]
	}
	bg := w.lightBg
	pal := lightPalette
	pal.mono = w.id == "mono"
	pal.sidebar = bg
	pal.accent = w.accentLight
	if dark {
		bg = w.darkBg
		pal = darkPalette
		pal.mono = w.id == "mono"
		pal.sidebar = bg
		pal.accent = w.accentDark
	}
	return &look{pal: &pal, bg: bg}
}

func onAccent(pal *palette) ui.Color {
	if pal.mono && pal.dark {
		return ui.Hex("#141519")
	}
	return ui.Hex("#ffffff")
}

func backdrop(c *ui.Context, _ ui.Element) *palette {
	l := activeLook(c)
	c.Root().Background(l.bg)
	return l.pal
}

func readerSurfaceColors(rt model.ReaderTheme, pal *palette) (bg, fg, muted ui.Color) {
	switch rt {
	case model.ReaderSepia:
		return ui.Hex("#f7efe1"), ui.Hex("#3a2c1c"), ui.Hex("#6b5944")
	case model.ReaderDark:
		return ui.Hex("#1c1d22"), ui.Hex("#eceef2"), ui.Hex("#b0b3be")
	case model.ReaderLight:
		return ui.Hex("#ffffff"), ui.Hex("#1b1c20"), ui.Hex("#525460")
	default:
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
	if pal != nil && pal.mono {
		return pal.textMuted
	}
	switch mt {
	case model.MediaVideo:
		return ui.Hex("#7c5cff")
	case model.MediaMusic:
		return ui.Hex("#e14b7a")
	case model.MediaPDF:
		return ui.Hex("#d9483b")
	case model.MediaWord:
		return ui.Hex("#1e64d8")
	case model.MediaMarkdown:
		return ui.Hex("#2563eb")
	case model.MediaText:
		return ui.Hex("#0ea5e9")
	case model.MediaEPUB:
		return ui.Hex("#15803d")
	case model.MediaImage:
		return pal.success
	default:
		return pal.accent
	}
}
