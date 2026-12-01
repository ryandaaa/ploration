package main

import (
	"github.com/egoist/mygo/ui"

	"ploration/internal/model"
)

func svgIcon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	sidebarIcon      = svgIcon(`<rect x="1.75" y="2.5" width="12.5" height="11" rx="2"/><path d="M5.75 2.5v11"/>`)
	sidebarRightIcon = svgIcon(`<rect x="1.75" y="2.5" width="12.5" height="11" rx="2"/><path d="M10.25 2.5v11"/>`)
	plusIcon         = svgIcon(`<path d="M8 3v10M3 8h10"/>`)
	folderIcon       = svgIcon(`<path d="M2 4.5a1.5 1.5 0 0 1 1.5-1.5h2.7l1.3 1.5H12.5A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5z"/>`)
	searchIcon       = svgIcon(`<circle cx="7" cy="7" r="4.25"/><path d="M10.2 10.2 13.75 13.75"/>`)
	gearIcon         = svgIcon(`<circle cx="8" cy="8" r="2.1"/><path d="M6.8 1.9h2.4l.4 1.6a4.8 4.8 0 0 1 1.2.7l1.5-.6 1.2 2.1-1.1 1.1c.1.4.2.8.2 1.2s-.1.8-.2 1.2l1.1 1.1-1.2 2.1-1.5-.6c-.4.3-.8.5-1.2.7l-.4 1.6H6.8l-.4-1.6a4.8 4.8 0 0 1-1.2-.7l-1.5.6-1.2-2.1 1.1-1.1A4.8 4.8 0 0 1 3.4 8c0-.4.1-.8.2-1.2L2.5 5.7l1.2-2.1 1.5.6c.4-.3.8-.5 1.2-.7z"/>`)
	playIcon         = svgIcon(`<path d="M4.5 3.2 12.8 8l-8.3 4.8z" fill="currentColor" stroke="none"/>`)
	pauseIcon        = svgIcon(`<rect x="4" y="3.2" width="2.7" height="9.6" rx="0.8" fill="currentColor" stroke="none"/><rect x="9.3" y="3.2" width="2.7" height="9.6" rx="0.8" fill="currentColor" stroke="none"/>`)
	nextIcon         = svgIcon(`<path d="M3.5 3.6 9.8 8l-6.3 4.4z" fill="currentColor" stroke="none"/><path d="M11.8 3.6v8.8" stroke-width="1.7"/>`)
	prevIcon         = svgIcon(`<path d="M12.5 3.6 6.2 8l6.3 4.4z" fill="currentColor" stroke="none"/><path d="M4.2 3.6v8.8" stroke-width="1.7"/>`)
	shuffleIcon      = svgIcon(`<path d="M2 4.5h2.5l6.5 7H14M12 9.5l2 2-2 2M14 4.5h-3l-1.8 1.9M2 11.5h2.5l1.8-1.9M12 2.5l2 2-2 2"/>`)
	repeatIcon       = svgIcon(`<path d="M11.5 2.5 13.5 4.5 11.5 6.5"/><path d="M2.5 8V6a1.5 1.5 0 0 1 1.5-1.5h9.5"/><path d="M4.5 13.5 2.5 11.5 4.5 9.5"/><path d="M13.5 8v2a1.5 1.5 0 0 1-1.5 1.5H2.5"/>`)
	volumeIcon       = svgIcon(`<path d="M2.5 6.3h2.3l3.2-2.8v9l-3.2-2.8H2.5z"/><path d="M10.7 5.5a3.5 3.5 0 0 1 0 5M12.5 3.8a6 6 0 0 1 0 8.4"/>`)
	muteIcon         = svgIcon(`<path d="M2.5 6.3h2.3l3.2-2.8v9l-3.2-2.8H2.5z"/><path d="M10.5 6l3.5 4M14 6l-3.5 4"/>`)
	bookmarkIcon     = svgIcon(`<path d="M4 2.5h8a1 1 0 0 1 1 1v10.2l-5-3-5 3V3.5a1 1 0 0 1 1-1z"/>`)
	highlightIcon    = svgIcon(`<path d="m9.8 2.8 3.4 3.4-6.4 6.4H3.4V9.2z"/><path d="M2.5 13.8h11"/>`)
	noteIcon         = svgIcon(`<rect x="2.8" y="2.2" width="10.4" height="11.6" rx="1.5"/><path d="M5.2 5.6h5.6M5.2 8.2h5.6M5.2 10.8h3.6"/>`)
	filmIcon         = svgIcon(`<rect x="2" y="3" width="12" height="10" rx="1.5"/><path d="M6.5 6.2 10.3 8l-3.8 1.8z" fill="currentColor" stroke="none"/>`)
	musicIcon        = svgIcon(`<circle cx="5.2" cy="11.8" r="1.9"/><circle cx="11.5" cy="10.4" r="1.9"/><path d="M7.1 11.8V4.2l6.3-1.4v7.6"/>`)
	pdfIcon          = svgIcon(`<path d="M3.5 2h6l3 3v9H3.5z"/><path d="M9.5 2v3h3M5.5 8.5h5M5.5 11h3.5"/>`)
	wordIcon         = svgIcon(`<path d="M3.5 2h6l3 3v9H3.5z"/><path d="M9.5 2v3h3M5 7.5h6M5 10h6M5 12.2h4"/>`)
	codeIcon         = svgIcon(`<path d="M5.5 5 2.2 8l3.3 3M10.5 5l3.3 3-3.3 3M9 3.5l-2 9"/>`)
	markdownIcon     = svgIcon(`<rect x="1.8" y="3" width="12.4" height="10" rx="1.5"/><path d="M4 10.5V5.5l2 2.4 2-2.4v5M10.5 5.5v5M9 9l1.5 1.5L12 9"/>`)
	bookIcon         = svgIcon(`<path d="M2.5 3.2A1.7 1.7 0 0 1 4.2 2H8v11.5H4.2a1.7 1.7 0 0 0-1.7 1.2zM13.5 3.2A1.7 1.7 0 0 0 11.8 2H8v11.5h3.8a1.7 1.7 0 0 1 1.7 1.2z"/>`)
	fileIcon         = svgIcon(`<path d="M3.5 2h6l3 3v9H3.5z"/><path d="M9.5 2v3h3"/>`)
	chevronLeftIcon  = svgIcon(`<path d="m10 3.5-4.5 4.5 4.5 4.5"/>`)
	chevronRightIcon = svgIcon(`<path d="m6 3.5 4.5 4.5L6 12.5"/>`)
	chevronDownIcon  = svgIcon(`<path d="m4 6 4 4 4-4"/>`)
	closeIcon        = svgIcon(`<path d="M4 4l8 8M12 4l-8 8"/>`)
	trashIcon        = svgIcon(`<path d="M3 4.2h10M6.2 4.2V2.6h3.6v1.6M4.5 4.2l.6 9.2h5.8l.6-9.2"/>`)
	sunIcon          = svgIcon(`<circle cx="8" cy="8" r="2.8"/><path d="M8 1.8v1.3M8 12.9v1.3M1.8 8h1.3M12.9 8h1.3M3.6 3.6l.9.9M11.5 11.5l.9.9M12.4 3.6l-.9.9M4.5 11.5l-.9.9"/>`)
	moonIcon         = svgIcon(`<path d="M12.8 9.8A5.2 5.2 0 0 1 6.2 3.2a5.2 5.2 0 1 0 6.6 6.6z"/>`)
	paletteIcon      = svgIcon(`<circle cx="8" cy="8" r="5.6"/><circle cx="6.2" cy="6.2" r=".8" fill="currentColor"/><circle cx="9.8" cy="6.2" r=".8" fill="currentColor"/><circle cx="5.8" cy="9.4" r=".8" fill="currentColor"/>`)
	zoomInIcon       = svgIcon(`<circle cx="7" cy="7" r="4.2"/><path d="M10.2 10.2 13.6 13.6M5 7h4M7 5v4"/>`)
	zoomOutIcon      = svgIcon(`<circle cx="7" cy="7" r="4.2"/><path d="M10.2 10.2 13.6 13.6M5 7h4"/>`)
	homeIcon         = svgIcon(`<path d="M2.5 7.5 8 2.8l5.5 4.7"/><path d="M4 6.5v6.8h8V6.5"/>`)
	minIcon          = svgIcon(`<path d="M3.5 8h9"/>`)
	maxIcon          = svgIcon(`<rect x="3.5" y="3.5" width="9" height="9" rx="1"/>`)
	upIcon           = svgIcon(`<path d="M8 12.5V3.5M4.5 7 8 3.5 11.5 7"/>`)
	refreshIcon      = svgIcon(`<path d="M13 8a5 5 0 1 1-1.3-3.4"/><path d="M13 2.8v2.7h-2.7"/>`)
	copyIcon         = svgIcon(`<rect x="5.5" y="5.5" width="8" height="8" rx="1.2"/><path d="M10.5 5.5V3.7A1.2 1.2 0 0 0 9.3 2.5H3.7A1.2 1.2 0 0 0 2.5 3.7v5.6a1.2 1.2 0 0 0 1.2 1.2h1.8"/>`)
	cutIcon          = svgIcon(`<circle cx="4.5" cy="11.8" r="1.7"/><circle cx="11.5" cy="11.8" r="1.7"/><path d="M5.7 10.5 12 3M10.3 10.5 4 3"/>`)
	pasteIcon        = svgIcon(`<rect x="3.5" y="3.5" width="9" height="10.5" rx="1.4"/><path d="M6 2.5h4v1.8H6z"/>`)
	renameIcon       = svgIcon(`<path d="M10.5 3 13 5.5 6 12.5H3.5V10z"/><path d="M2.5 13.8h11"/>`)
	zipIcon          = svgIcon(`<rect x="3" y="2.2" width="10" height="11.6" rx="1.4"/><path d="M8 2.2v11.6M6.8 4.6h1.2M8 6.4h1.2M6.8 8.2h1.2M8 10h1.2"/>`)
	infoIcon         = svgIcon(`<circle cx="8" cy="8" r="5.8"/><path d="M8 7.2v4.2M8 4.8h.01"/>`)
	eyeIcon          = svgIcon(`<path d="M1.8 8s2.3-4.2 6.2-4.2S14.2 8 14.2 8s-2.3 4.2-6.2 4.2S1.8 8 1.8 8z"/><circle cx="8" cy="8" r="1.8"/>`)
	pinIcon          = svgIcon(`<path d="M5.2 3h5.6l-.8 3.8 2 1.8v1.2H4V8.6l2-1.8zM8 9.8v4"/>`)
	driveIcon        = svgIcon(`<rect x="2" y="4" width="12" height="8" rx="1.5"/><path d="M2 9h12M11 6.5h1"/>`)
	imageIcon        = svgIcon(`<rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.4"/><circle cx="5.6" cy="6" r="1.1"/><path d="m3 12 3.2-3.2 2.4 2.2 2-2.2 2.4 3.2"/>`)
	detailsViewIcon  = svgIcon(`<path d="M2.5 4h11M2.5 8h11M2.5 12h11"/>`)
	listViewIcon     = svgIcon(`<circle cx="3.2" cy="4" r="0.8" fill="currentColor"/><circle cx="3.2" cy="8" r="0.8" fill="currentColor"/><circle cx="3.2" cy="12" r="0.8" fill="currentColor"/><path d="M5.5 4h8M5.5 8h8M5.5 12h8"/>`)
	gridViewIcon     = svgIcon(`<rect x="2.5" y="2.5" width="4.5" height="4.5" rx="1"/><rect x="9" y="2.5" width="4.5" height="4.5" rx="1"/><rect x="2.5" y="9" width="4.5" height="4.5" rx="1"/><rect x="9" y="9" width="4.5" height="4.5" rx="1"/>`)
	sortAscIcon      = svgIcon(`<path d="M4.5 10 8 6l3.5 4"/>`)
	sortDescIcon     = svgIcon(`<path d="M4.5 6 8 10l3.5-4"/>`)
	checkIcon        = svgIcon(`<path d="M3.2 8.2 6.5 11.5 12.8 4.8"/>`)
	moreIcon         = svgIcon(`<circle cx="3.5" cy="8" r="1" fill="currentColor"/><circle cx="8" cy="8" r="1" fill="currentColor"/><circle cx="12.5" cy="8" r="1" fill="currentColor"/>`)
	cameraIcon       = svgIcon(`<path d="M2.2 5.2h2.2l1-1.7h5.2l1 1.7h2.2a1.2 1.2 0 0 1 1.2 1.2v6a1.2 1.2 0 0 1-1.2 1.2H2.2A1.2 1.2 0 0 1 1 12.4v-6a1.2 1.2 0 0 1 1.2-1.2z"/><circle cx="8" cy="9.2" r="2.3"/>`)
	fullscreenIcon   = svgIcon(`<path d="M2.5 6V2.5H6M10 2.5h3.5V6M13.5 10v3.5H10M6 13.5H2.5V10"/>`)
	captionsIcon     = svgIcon(`<rect x="1.8" y="3" width="12.4" height="10" rx="1.6"/><path d="M6.8 6.5a1.8 1.8 0 0 0-2.4 1.5 1.8 1.8 0 0 0 2.4 1.5M11.8 6.5a1.8 1.8 0 0 0-2.4 1.5 1.8 1.8 0 0 0 2.4 1.5"/>`)
	slidersIcon      = svgIcon(`<path d="M3 4h10M3 8h10M3 12h10"/><circle cx="5.5" cy="4" r="1.3" fill="currentColor"/><circle cx="10.5" cy="8" r="1.3" fill="currentColor"/><circle cx="7" cy="12" r="1.3" fill="currentColor"/>`)
)

func mediaIcon(mt model.MediaType) *ui.SVG {
	switch mt {
	case model.MediaVideo:
		return filmIcon
	case model.MediaMusic:
		return musicIcon
	case model.MediaPDF:
		return pdfIcon
	case model.MediaWord:
		return wordIcon
	case model.MediaMarkdown:
		return markdownIcon
	case model.MediaText:
		return codeIcon
	case model.MediaEPUB:
		return bookIcon
	case model.MediaImage:
		return imageIcon
	default:
		return fileIcon
	}
}

func suiteModeIcon(mode model.SuiteMode) *ui.SVG {
	switch mode {
	case model.ModeWave:
		return musicIcon
	case model.ModeVids:
		return filmIcon
	case model.ModeRead:
		return bookIcon
	case model.ModeLens:
		return imageIcon
	default:
		return folderIcon
	}
}
