package tui

import "github.com/Tushar-CodeSpace/rtx"

// Theme defines a modern layered dark UI palette provided via rtx.Context.
type Theme struct {
	Name      string
	Primary   rtx.Color
	Accent    rtx.Color
	Up        rtx.Color
	Warn      rtx.Color
	Down      rtx.Color
	Text      rtx.Color
	Dim       rtx.Color
	Muted     rtx.Color
	BorderDim rtx.Color
	BorderAct rtx.Color
	RowHi     rtx.Color
	Surface   rtx.Color
	CardBg    rtx.Color
	HeaderBg  rtx.Color
}

var (
	pitchGreenTheme = Theme{
		Name:      "PitchGreen",
		Primary:   rtx.ParseHex("#22C55E"),
		Accent:    rtx.ParseHex("#34D399"),
		Up:        rtx.ParseHex("#4ADE80"),
		Warn:      rtx.ParseHex("#F59E0B"),
		Down:      rtx.ParseHex("#EF4444"),
		Text:      rtx.ParseHex("#ECFDF5"),
		Dim:       rtx.ParseHex("#4B6358"),
		Muted:     rtx.ParseHex("#86A898"),
		BorderDim: rtx.ParseHex("#0F3D28"),
		BorderAct: rtx.ParseHex("#34D399"),
		RowHi:     rtx.ParseHex("#092619"),
		Surface:   rtx.ParseHex("#000000"),
		CardBg:    rtx.ParseHex("#040906"),
		HeaderBg:  rtx.ParseHex("#06110B"),
	}

	tokyoNightTheme = Theme{
		Name:      "TokyoNight",
		Primary:   rtx.ParseHex("#7AA2F7"),
		Accent:    rtx.ParseHex("#2AC3DE"),
		Up:        rtx.ParseHex("#9ECE6A"),
		Warn:      rtx.ParseHex("#E0AF68"),
		Down:      rtx.ParseHex("#F7768E"),
		Text:      rtx.ParseHex("#C0CAF5"),
		Dim:       rtx.ParseHex("#565F89"),
		Muted:     rtx.ParseHex("#9AA5CE"),
		BorderDim: rtx.ParseHex("#292E42"),
		BorderAct: rtx.ParseHex("#7AA2F7"),
		RowHi:     rtx.ParseHex("#1F263D"),
		Surface:   rtx.ParseHex("#0D101B"),
		CardBg:    rtx.ParseHex("#131726"),
		HeaderBg:  rtx.ParseHex("#161B2E"),
	}

	emeraldTheme = Theme{
		Name:      "EmeraldNOC",
		Primary:   rtx.ParseHex("#34D399"),
		Accent:    rtx.ParseHex("#22D3EE"),
		Up:        rtx.ParseHex("#22C55E"),
		Warn:      rtx.ParseHex("#F59E0B"),
		Down:      rtx.ParseHex("#EF4444"),
		Text:      rtx.ParseHex("#E5E7EB"),
		Dim:       rtx.ParseHex("#6B7280"),
		Muted:     rtx.ParseHex("#9CA3AF"),
		BorderDim: rtx.ParseHex("#1F4E46"),
		BorderAct: rtx.ParseHex("#34D399"),
		RowHi:     rtx.ParseHex("#0F2922"),
		Surface:   rtx.ParseHex("#07110E"),
		CardBg:    rtx.ParseHex("#0B1915"),
		HeaderBg:  rtx.ParseHex("#0E211C"),
	}

	amberTheme = Theme{
		Name:      "AmberOps",
		Primary:   rtx.ParseHex("#F59E0B"),
		Accent:    rtx.ParseHex("#FBBF24"),
		Up:        rtx.ParseHex("#22C55E"),
		Warn:      rtx.ParseHex("#FB923C"),
		Down:      rtx.ParseHex("#EF4444"),
		Text:      rtx.ParseHex("#F3F4F6"),
		Dim:       rtx.ParseHex("#78716C"),
		Muted:     rtx.ParseHex("#A8A29E"),
		BorderDim: rtx.ParseHex("#453216"),
		BorderAct: rtx.ParseHex("#F59E0B"),
		RowHi:     rtx.ParseHex("#2B1D0A"),
		Surface:   rtx.ParseHex("#100B05"),
		CardBg:    rtx.ParseHex("#181108"),
		HeaderBg:  rtx.ParseHex("#21170B"),
	}

	nordTheme = Theme{
		Name:      "NordFrost",
		Primary:   rtx.ParseHex("#88C0D0"),
		Accent:    rtx.ParseHex("#81A1C1"),
		Up:        rtx.ParseHex("#A3BE8C"),
		Warn:      rtx.ParseHex("#EBCB8B"),
		Down:      rtx.ParseHex("#BF616A"),
		Text:      rtx.ParseHex("#ECEFF4"),
		Dim:       rtx.ParseHex("#616E88"),
		Muted:     rtx.ParseHex("#D8DEE9"),
		BorderDim: rtx.ParseHex("#2E3440"),
		BorderAct: rtx.ParseHex("#88C0D0"),
		RowHi:     rtx.ParseHex("#27303F"),
		Surface:   rtx.ParseHex("#161A22"),
		CardBg:    rtx.ParseHex("#1D222D"),
		HeaderBg:  rtx.ParseHex("#232936"),
	}

	nocThemes = []Theme{pitchGreenTheme, tokyoNightTheme, amberTheme, nordTheme}
)

var themeCtx = rtx.CreateContext(pitchGreenTheme)
