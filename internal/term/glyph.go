package term

// Kind is a status glyph.
type Kind int

// The status vocabulary of every screen.
const (
	OK   Kind = iota // success: green ✓
	Warn             // warning: yellow !
	Err              // error: red ✗
	Skip             // skipped or not applicable: dim –
	Info             // information: cyan i
)

// Glyph returns the status glyph for k, coloured by s. Colour never changes
// the glyph itself, so it is not colour-only information; with s.ASCII the
// glyphs are ok, !, x, - and i.
func (s Style) Glyph(k Kind) string {
	var color, uni, ascii string
	switch k {
	case OK:
		color, uni, ascii = s.G, "✓", "ok"
	case Warn:
		color, uni, ascii = s.Y, "!", "!"
	case Err:
		color, uni, ascii = s.R, "✗", "x"
	case Skip:
		color, uni, ascii = s.D, "–", "-"
	case Info:
		color, uni, ascii = s.C, "i", "i"
	}
	g := uni
	if s.ASCII {
		g = ascii
	}
	return color + g + s.O
}
