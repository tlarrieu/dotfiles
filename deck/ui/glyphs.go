package ui

// The glyphs drawn by what's here; an app's own are its own
const (
	// kitty's own drawings, as its box's: a dot, and those a line joins from
	// under it, from its left, from both, from over it, from over and under.
	// Escaped: no font shows them
	GlyphBullet     = "\uf5ee"
	GlyphBulletTie  = "\uf5f6"
	GlyphBulletEnd  = "\uf5f2"
	GlyphBulletBend = "\uf5fe"
	GlyphBulletLast = "\uf5f8"
	GlyphBulletOn   = "\uf5fa"

	// A row under another it links to (a checkout, a ticket, an issue),
	// drawn as a tree: GlyphLinkLast ends a unit
	GlyphLinkFirst = "╭─" // the first of the tickets pull requests share
	GlyphLinkTee   = "├─"
	GlyphLinkLast  = "╰─"

	GlyphNote           = "" // a callout's: > [!NOTE]
	GlyphTip            = "" // > [!TIP]
	GlyphImportant      = "" // > [!IMPORTANT]
	GlyphWarning        = "" // > [!WARNING]
	GlyphCaution        = "" // > [!CAUTION]
	GlyphHexagon        = "󰋙" // md hexagon outline
	GlyphHexagonOn      = "󰫈" // md hexagon slice 6
	GlyphHexagonChecked = "󰁘" // md arrow right bold hexagon outline
	GlyphTelescope      = "" // fae telescope: a picker's filter
	GlyphPaperclip      = "󰏢" // md paperclip: a file attached
)
