package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const (
	ColorOrange = lipgloss.Color("#ff5e1f")
	ColorBlack  = lipgloss.Color("#000000")
	ColorWhite  = lipgloss.Color("#ffffff")
	ColorMuted  = lipgloss.Color("#737373")
	ColorDim    = lipgloss.Color("#3a3a3a")
)

var (
	BannerStyle = lipgloss.NewStyle().
			Background(ColorOrange).
			Foreground(ColorBlack).
			Bold(true)

	TabActiveStyle = lipgloss.NewStyle().
			Background(ColorOrange).
			Foreground(ColorBlack).
			Bold(true).
			Padding(0, 1)

	TabInactiveStyle = lipgloss.NewStyle().
				Foreground(ColorOrange).
				Padding(0, 1)

	OrangeText = lipgloss.NewStyle().Foreground(ColorOrange)
	OrangeBold = lipgloss.NewStyle().Foreground(ColorOrange).Bold(true)
	WhiteText  = lipgloss.NewStyle().Foreground(ColorWhite)
	WhiteBold  = lipgloss.NewStyle().Foreground(ColorWhite).Bold(true)
	MutedText  = lipgloss.NewStyle().Foreground(ColorMuted)
	DimText    = lipgloss.NewStyle().Foreground(ColorDim)

	SelectedRowStyle = lipgloss.NewStyle().
				Background(ColorOrange).
				Foreground(ColorBlack).
				Bold(true)

	WarnBadgeStyle = lipgloss.NewStyle().
			Background(ColorOrange).
			Foreground(ColorBlack).
			Bold(true).
			Padding(0, 1)
)

func padRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func padLeft(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return strings.Repeat(" ", width-w) + s
}

func RenderBox(title, subtitle, body string, width, height int) string {
	if width < 10 {
		width = 10
	}
	innerW := width - 2

	headerLabel := " " + OrangeBold.Render(title) + " "
	if subtitle != "" {
		headerLabel = " " + OrangeBold.Render(title) + OrangeText.Render(" • "+subtitle) + " "
	}

	leftCorner := OrangeText.Render("┌─")
	rightCorner := OrangeText.Render("┐")
	headerW := lipgloss.Width(headerLabel)
	fillLen := innerW - 1 - headerW
	if fillLen < 1 {
		fillLen = 1
	}
	topLine := leftCorner + headerLabel + OrangeText.Render(strings.Repeat("─", fillLen)) + rightCorner

	rawLines := strings.Split(body, "\n")
	innerH := height - 2
	if innerH < len(rawLines) {
		innerH = len(rawLines)
	}

	var rows []string
	rows = append(rows, topLine)
	for i := 0; i < innerH; i++ {
		line := ""
		if i < len(rawLines) {
			line = rawLines[i]
		}
		lineW := lipgloss.Width(line)
		pad := innerW - lineW
		if pad < 0 {
			pad = 0
		}
		rows = append(rows, OrangeText.Render("│")+line+strings.Repeat(" ", pad)+OrangeText.Render("│"))
	}
	bottomLine := OrangeText.Render("└" + strings.Repeat("─", innerW) + "┘")
	rows = append(rows, bottomLine)

	return strings.Join(rows, "\n")
}

func RenderProgressBar(pct, width int, inverted bool) string {
	if width < 4 {
		width = 4
	}
	filled := (pct * width) / 100
	if filled > width {
		filled = width
	}
	empty := width - filled

	if inverted {
		return strings.Repeat("▮", filled) + strings.Repeat("░", empty)
	}
	return OrangeText.Render(strings.Repeat("▮", filled)) + DimText.Render(strings.Repeat("░", empty))
}

func RenderMiniSparkline(values []float64) string {
	blocks := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	var maxVal float64
	for _, v := range values {
		if v > maxVal {
			maxVal = v
		}
	}
	var out strings.Builder
	for _, v := range values {
		idx := 0
		if maxVal > 0 {
			idx = int((v / maxVal) * float64(len(blocks)-1))
		}
		if idx < 0 {
			idx = 0
		}
		if idx >= len(blocks) {
			idx = len(blocks) - 1
		}
		out.WriteString(OrangeBold.Render(string(blocks[idx])) + " ")
	}
	return strings.TrimRight(out.String(), " ")
}

func resampleSeries(values []float64, targetLen int) []float64 {
	if targetLen <= 0 {
		return nil
	}
	if len(values) == 0 {
		return make([]float64, targetLen)
	}
	if len(values) == 1 || targetLen == 1 {
		out := make([]float64, targetLen)
		for i := range out {
			out[i] = values[0]
		}
		return out
	}

	out := make([]float64, targetLen)
	scale := float64(len(values)-1) / float64(targetLen-1)
	for i := 0; i < targetLen; i++ {
		pos := float64(i) * scale
		lo := int(pos)
		hi := lo + 1
		if hi >= len(values) {
			out[i] = values[len(values)-1]
			continue
		}
		frac := pos - float64(lo)
		out[i] = values[lo]*(1-frac) + values[hi]*frac
	}
	return out
}

func RenderSparklineRows(values []float64, rows, targetBars int) []string {
	if rows < 1 {
		rows = 1
	}
	series := resampleSeries(values, targetBars)
	blocks := []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	var maxVal float64
	for _, v := range series {
		if v > maxVal {
			maxVal = v
		}
	}

	builders := make([]strings.Builder, rows)
	maxLevels := float64(rows * 8)

	for _, v := range series {
		norm := 0.0
		if maxVal > 0 {
			norm = (v / maxVal) * maxLevels
		}
		for r := rows - 1; r >= 0; r-- {
			level := int(norm) - (r * 8)
			if level < 0 {
				level = 0
			}
			if level > 8 {
				level = 8
			}
			if v > 0 && r == 0 && level == 0 {
				level = 1
			}
			builders[rows-1-r].WriteString(OrangeBold.Render(string(blocks[level])) + " ")
		}
	}

	out := make([]string, rows)
	for i := 0; i < rows; i++ {
		out[i] = strings.TrimRight(builders[i].String(), " ")
	}
	return out
}
