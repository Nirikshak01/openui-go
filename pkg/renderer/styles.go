package renderer

import "github.com/charmbracelet/lipgloss"

// Matte monochrome + electric accent palette.
var (
	ColorBg       = lipgloss.Color("#111318")
	ColorSurface  = lipgloss.Color("#181B22")
	ColorSurface2 = lipgloss.Color("#1F2430")
	ColorBorder   = lipgloss.Color("#2D3343")
	ColorAccent   = lipgloss.Color("#7AA2F7")
	ColorAccentHi = lipgloss.Color("#E0AF68")
	ColorPurple   = lipgloss.Color("#BB9AF7")
	ColorCyan     = lipgloss.Color("#7DCFFF")
	ColorText     = lipgloss.Color("#E2E6F0")
	ColorMuted    = lipgloss.Color("#7A8299")
	ColorSuccess  = lipgloss.Color("#9ECE6A")
	ColorWarning  = lipgloss.Color("#E0AF68")
	ColorDanger   = lipgloss.Color("#F7768E")
	ColorCode     = lipgloss.Color("#FF9E64")

	ChartPalette = []lipgloss.Color{
		ColorAccent,
		ColorSuccess,
		ColorWarning,
		ColorPurple,
		ColorCyan,
		ColorDanger,
	}

	StyleCard = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Padding(1, 2)

	StyleCardCompact = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(ColorBorder).
				Padding(0, 1)

	StyleCardSunk = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(ColorBorder).
			Background(ColorSurface).
			Padding(0, 1)

	StyleModalBox = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(ColorAccentHi).
			Padding(1, 2)

	StyleStatBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Padding(0, 1)

	StyleHeader = lipgloss.NewStyle().
			Foreground(ColorAccent).
			Bold(true)

	StyleSubtitle = lipgloss.NewStyle().
			Foreground(ColorMuted).
			Italic(true)

	StyleText = lipgloss.NewStyle().
			Foreground(ColorText)

	StyleBold = lipgloss.NewStyle().
			Foreground(ColorText).
			Bold(true)

	StyleMuted = lipgloss.NewStyle().
			Foreground(ColorMuted)

	StyleDivider = lipgloss.NewStyle().
			Foreground(ColorBorder)

	StyleStatLabel = lipgloss.NewStyle().
			Foreground(ColorMuted)

	StyleStatVal = lipgloss.NewStyle().
			Foreground(ColorText).
			Bold(true)

	StyleStatUp = lipgloss.NewStyle().
			Foreground(ColorSuccess).
			Bold(true)

	StyleStatDown = lipgloss.NewStyle().
			Foreground(ColorDanger).
			Bold(true)

	StyleBadgeNeutral = lipgloss.NewStyle().
				Foreground(ColorText).
				Background(lipgloss.Color("#292E3D")).
				Padding(0, 1)

	StyleBadgeInfo = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#111318")).
			Background(ColorAccent).
			Bold(true).
			Padding(0, 1)

	StyleBadgeSuccess = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#111318")).
				Background(ColorSuccess).
				Bold(true).
				Padding(0, 1)

	StyleBadgeWarning = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#111318")).
				Background(ColorWarning).
				Bold(true).
				Padding(0, 1)

	StyleBadgeDanger = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#FFFFFF")).
				Background(ColorDanger).
				Bold(true).
				Padding(0, 1)

	StyleCodeBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Padding(0, 1).
			Foreground(ColorCode)

	StyleButtonPrimary = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#111318")).
				Background(ColorAccent).
				Bold(true).
				Padding(0, 1)

	StyleButtonSecondary = lipgloss.NewStyle().
				Foreground(ColorAccent).
				Border(lipgloss.RoundedBorder()).
				BorderForeground(ColorBorder).
				Padding(0, 1)

	StyleButtonTertiary = lipgloss.NewStyle().
				Foreground(ColorMuted).
				Padding(0, 1)

	StyleButtonSuccess = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#111318")).
				Background(ColorSuccess).
				Bold(true).
				Padding(0, 1)

	StyleButtonDanger = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#FFFFFF")).
				Background(ColorDanger).
				Bold(true).
				Padding(0, 1)

	StyleButtonActive = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#111318")).
				Background(ColorSuccess).
				Bold(true).
				Underline(true).
				Padding(0, 1)

	StyleButtonDisabled = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#4C5366")).
				Background(ColorSurface2).
				Padding(0, 1)

	StyleFocus = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#111318")).
			Background(ColorAccentHi).
			Bold(true).
			Padding(0, 1)

	StyleChip = lipgloss.NewStyle().
			Foreground(ColorText).
			Background(ColorSurface2).
			Padding(0, 1)

	StyleChipSelected = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#111318")).
				Background(ColorAccent).
				Bold(true).
				Padding(0, 1)

	StyleInput = lipgloss.NewStyle().
			Foreground(ColorText).
			Border(lipgloss.NormalBorder()).
			BorderForeground(ColorBorder).
			Padding(0, 1)

	StyleInputFocus = lipgloss.NewStyle().
			Foreground(ColorAccentHi).
			Border(lipgloss.NormalBorder()).
			BorderForeground(ColorAccentHi).
			Padding(0, 1)

	StyleTableHeader = lipgloss.NewStyle().
				Foreground(ColorAccentHi).
				Bold(true)

	StyleTableBorder = lipgloss.NewStyle().
				Foreground(ColorBorder)

	StyleError = lipgloss.NewStyle().
			Foreground(ColorDanger).
			Bold(true)
)
