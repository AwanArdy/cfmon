package tui

import (
	"fmt"
	"strings"
	"time"

	"cfmon/internal/cf"
	"cfmon/internal/config"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type tickMsg time.Time
type dataMsg struct {
	snap cf.Snapshot
	err  error
}

type Model struct {
	cfg         config.Config
	client      *cf.Client
	snap        cf.Snapshot
	period      cf.Period
	activeTab   int
	selectedRow int
	showHelp    bool
	loading     bool
	width       int
	height      int
}

var tabs = []string{
	"1 Overview",
	"2 Workers",
	"3 Pages",
	"4 D1",
	"5 R2",
	"6 Domains",
}

func NewModel(cfg config.Config, client *cf.Client) Model {
	return Model{
		cfg:     cfg,
		client:  client,
		period:  cf.Period24h,
		loading: true,
		width:   124,
		height:  44,
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.fetchCmd(), m.tickCmd())
}

func (m Model) fetchCmd() tea.Cmd {
	return func() tea.Msg {
		snap, err := m.client.Fetch(m.period)
		return dataMsg{snap: snap, err: err}
	}
}

func (m Model) tickCmd() tea.Cmd {
	return tea.Tick(time.Duration(m.cfg.RefreshSec)*time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tickMsg:
		return m, tea.Batch(m.fetchCmd(), m.tickCmd())

	case dataMsg:
		m.loading = false
		if msg.err == nil {
			m.snap = msg.snap
			if m.selectedRow >= len(m.snap.Quotas) {
				m.selectedRow = 0
			}
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "tab":
			m.activeTab = (m.activeTab + 1) % len(tabs)
		case "1", "2", "3", "4", "5", "6":
			m.activeTab = int(msg.String()[0] - '1')
		case "up", "k":
			if m.selectedRow > 0 {
				m.selectedRow--
			}
		case "down", "j":
			if m.selectedRow < len(m.snap.Quotas)-1 {
				m.selectedRow++
			}
		case "enter":
			if m.activeTab == 0 && m.selectedRow < len(m.snap.Quotas) {
				m.activeTab = m.snap.Quotas[m.selectedRow].TabTarget
			}
		case "t":
			if m.period == cf.Period24h {
				m.period = cf.PeriodCycle
			} else {
				m.period = cf.Period24h
			}
			m.loading = true
			return m, m.fetchCmd()
		case "r":
			m.loading = true
			return m, m.fetchCmd()
		case "?":
			m.showHelp = !m.showHelp
		}
	}
	return m, nil
}

func (m Model) View() string {
	w := m.width
	if w < 96 {
		w = 96
	}

	availH := m.height
	if availH < 34 {
		availH = 34
	}

	// Hitung tinggi tiap bagian agar total baris tepat memenuhi tinggi terminal (availH)
	kpiH := 8
	if availH >= 40 {
		kpiH = 9
	}

	eventH := 6
	if availH >= 46 {
		eventH = 7
	}

	// 3 baris tetap = banner (1) + navbar (1) + footer (1)
	midH := availH - 3 - kpiH - eventH
	if midH < 18 {
		midH = 18
	}

	var sections []string
	sections = append(sections, m.renderBanner(w))
	sections = append(sections, m.renderNavBar(w))

	if m.showHelp {
		sections = append(sections, m.renderHelp(w, availH-3))
	} else {
		switch m.activeTab {
		case 0:
			sections = append(sections, m.renderKPIRow(w, kpiH))
			sections = append(sections, m.renderMiddleGrid(w, midH))
			sections = append(sections, m.renderEventLog(w, eventH))
		default:
			sections = append(sections, m.renderDrillDown(w, availH-3))
		}
	}

	sections = append(sections, m.renderFooter(w))
	return strings.Join(sections, "\n")
}

func (m Model) renderBanner(w int) string {
	left := " ▲ CFMON / CLOUDFLARE USAGE MONITOR"
	ts := time.Now().Format("02 Jan 2006 15:04 WITA")
	right := fmt.Sprintf("acct: %s  •  plan: %s  •  %s ", m.snap.AccountName, m.snap.PlanName, ts)
	space := w - lipgloss.Width(left) - lipgloss.Width(right)
	if space < 1 {
		space = 1
	}
	return BannerStyle.Width(w).Render(left + strings.Repeat(" ", space) + right)
}

func (m Model) renderNavBar(w int) string {
	var leftTabs []string
	for i, t := range tabs {
		if i == m.activeTab {
			leftTabs = append(leftTabs, TabActiveStyle.Render(t))
		} else {
			leftTabs = append(leftTabs, TabInactiveStyle.Render(t))
		}
	}
	left := strings.Join(leftTabs, " ")

	statusDot := WhiteBold.Render("● LIVE")
	if m.loading {
		statusDot = OrangeBold.Render("◌ SYNCING")
	}
	right := fmt.Sprintf("%s %s  %s  %s %s  %s  %s",
		OrangeText.Render("period:"),
		WhiteBold.Render(string(m.period)),
		OrangeText.Render("•"),
		OrangeText.Render("refresh:"),
		WhiteBold.Render(fmt.Sprintf("%ds", m.cfg.RefreshSec)),
		OrangeText.Render("•"),
		statusDot,
	)

	space := w - lipgloss.Width(left) - lipgloss.Width(right)
	if space < 1 {
		space = 1
	}
	return left + strings.Repeat(" ", space) + right
}

func (m Model) renderKPIRow(w, height int) string {
	gap := 2
	cardW := (w - (gap * 3)) / 4

	c1 := m.renderKPICard("REQUESTS",
		cf.FormatCompact(float64(m.snap.TotalRequests)),
		fmt.Sprintf("▲ %.1f%% vs yesterday", m.snap.RequestsDelta),
		m.snap.RequestsSeries, cardW, height)

	c2 := m.renderKPICard("BANDWIDTH",
		cf.FormatBytes(m.snap.TotalBandwidthBytes),
		fmt.Sprintf("▲ %.1f%% • cache hit %.1f%%", m.snap.BandwidthDelta, m.snap.CacheHitPct),
		m.snap.BandwidthSeries, cardW, height)

	c3 := m.renderKPICard("WORKERS CPU",
		fmt.Sprintf("%s ms", cf.FormatCompact(m.snap.WorkersCPUMs)),
		fmt.Sprintf("▼ %.1f%% • p99 %.1f ms", abs(m.snap.WorkersCPUDelta), m.snap.WorkersCPUP99Ms),
		m.snap.CPUSeries, cardW, height)

	c4 := m.renderKPICard("ERRORS 5xx",
		fmt.Sprintf("%.2f%%", m.snap.Error5xxPct),
		fmt.Sprintf("▲ %.2fpt • %s responses", m.snap.Error5xxDelta, cf.FormatCompact(float64(m.snap.Error5xxCount))),
		m.snap.Error5xxSeries, cardW, height)

	spacer := strings.Repeat(" ", gap)
	return lipgloss.JoinHorizontal(lipgloss.Top, c1, spacer, c2, spacer, c3, spacer, c4)
}

func (m Model) renderKPICard(title, bigVal, subLine string, series []float64, width, height int) string {
	innerH := height - 2
	sparkRows := 2
	if innerH >= 7 {
		sparkRows = 3
	}

	// Hitung jumlah batang agar memenuhi lebar kartu dengan margin kiri & kanan 2 spasi
	targetBars := (width - 5) / 2
	if targetBars < 8 {
		targetBars = 8
	}

	big := lipgloss.NewStyle().Foreground(ColorWhite).Bold(true).Render("  " + bigVal)
	sub := "  " + OrangeText.Render(subLine)

	lines := []string{big, sub}

	// Taruh sisa ruang kosong di tengah agar teks naik ke atas dan grafik turun rapat ke bawah
	gapRows := innerH - 2 - sparkRows
	for i := 0; i < gapRows; i++ {
		lines = append(lines, "")
	}

	for _, r := range RenderSparklineRows(series, sparkRows, targetBars) {
		lines = append(lines, "  "+r)
	}

	return RenderBox(title, "", strings.Join(lines, "\n"), width, height)
}

func (m Model) renderMiddleGrid(w, midH int) string {
	gap := 2
	leftW := (w - gap) / 2
	rightW := w - gap - leftW

	// Alokasikan tinggi lebih besar untuk panel grafik REQUESTS / HOUR
	domainsH := 10
	if midH >= 25 {
		domainsH = 11
	}
	chartH := midH - domainsH

	leftPanel := m.renderQuotasPanel(leftW, midH)
	topRight := m.renderTrafficChart(rightW, chartH)
	botRight := m.renderTopDomains(rightW, domainsH)
	rightCol := lipgloss.JoinVertical(lipgloss.Left, topRight, botRight)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, strings.Repeat(" ", gap), rightCol)
}

func (m Model) renderQuotasPanel(width, height int) string {
	barW := width - 58
	if barW < 14 {
		barW = 14
	}
	if barW > 30 {
		barW = 30
	}

	var lines []string
	lines = append(lines, "")
	header := "  " +
		OrangeText.Render(padRight("SERVICE", 17)) + " " +
		OrangeText.Render(padRight("USAGE / LIMIT", 18)) + " " +
		OrangeText.Render(padRight("UTILIZATION", barW)) + "  " +
		OrangeText.Render(padLeft("%", 4)) + "  " +
		OrangeText.Render(padRight("STATE", 6))
	lines = append(lines, header, "")

	for i, q := range m.snap.Quotas {
		pct := q.Percent()
		state := "OK"
		if q.IsWarn() {
			state = "WARN"
		}
		usageCol := fmt.Sprintf("%s / %s", q.UsedText, q.LimitText)
		pctCol := fmt.Sprintf("%d%%", pct)
		selected := i == m.selectedRow
		bar := RenderProgressBar(pct, barW, selected)

		if selected {
			plainRow := "▶ " +
				padRight(q.Service, 17) + " " +
				padRight(usageCol, 18) + " " +
				bar + "  " +
				padLeft(pctCol, 4) + "  " +
				padRight(" "+state, 6)
			lines = append(lines, SelectedRowStyle.Width(width-2).Render(plainRow))
		} else {
			stateRendered := WhiteText.Render(padRight(" "+state, 6))
			if q.IsWarn() {
				stateRendered = WarnBadgeStyle.Render(state)
			}
			rowTxt := "  " +
				WhiteText.Render(padRight(q.Service, 17)) + " " +
				WhiteText.Render(padRight(usageCol, 18)) + " " +
				bar + "  " +
				WhiteText.Render(padLeft(pctCol, 4)) + "  " +
				stateRendered
			lines = append(lines, rowTxt)
		}

		if i < len(m.snap.Quotas)-1 {
			lines = append(lines, "")
		}
	}

	innerH := height - 2
	for len(lines) < innerH-2 {
		lines = append(lines, "")
	}
	legend := fmt.Sprintf("  %s used   %s free   %s at 75%%+",
		OrangeText.Render("█"),
		DimText.Render("░"),
		WarnBadgeStyle.Render("WARN"),
	)
	lines = append(lines, legend)

	return RenderBox("SERVICE QUOTAS", "free tier cycle", strings.Join(lines, "\n"), width, height)
}

func (m Model) renderTrafficChart(width, height int) string {
	blocks := []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	vals := m.snap.HourlyRequests
	var maxV float64
	for _, v := range vals {
		if v > maxV {
			maxV = v
		}
	}
	if maxV == 0 {
		maxV = 1
	}

	innerH := height - 2
	barRows := innerH - 6
	if barRows < 3 {
		barRows = 3
	}

	// Overhead kiri 11 kolom ("  " + 6 label + " ┤ "), sisa ruang dipakai penuh untuk batang grafik
	const labelW = 6
	chartW := width - 15
	numCols := chartW / 2
	if numCols < 12 {
		numCols = 12
	}

	sampled := resampleSeries(vals, numCols)
	chartRows := make([]strings.Builder, barRows)
	maxLevels := float64(barRows * 8)

	for _, v := range sampled {
		norm := (v / maxV) * maxLevels
		for r := barRows - 1; r >= 0; r-- {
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
			chartRows[barRows-1-r].WriteString(OrangeBold.Render(string(blocks[level])) + " ")
		}
	}

	axisW := numCols * 2
	lines := []string{""}
	for r := 0; r < barRows; r++ {
		switch r {
		case 0:
			lines = append(lines, fmt.Sprintf("  %s %s %s",
				MutedText.Render(padLeft(cf.FormatCompact(maxV), labelW)),
				MutedText.Render("┤"),
				chartRows[r].String(),
			))
		case barRows / 2:
			lines = append(lines, fmt.Sprintf("  %s %s %s",
				MutedText.Render(padLeft(cf.FormatCompact(maxV/2), labelW)),
				MutedText.Render("┤"),
				chartRows[r].String(),
			))
		default:
			lines = append(lines, fmt.Sprintf("  %s %s %s",
				padLeft("", labelW),
				MutedText.Render("│"),
				chartRows[r].String(),
			))
		}
	}

	// Rentangkan label timestamp dari ujung kiri sampai ujung kanan sumbu X
	ticks := []string{"00:00", "06:00", "12:00", "18:00", "now"}
	tsBuf := []rune(strings.Repeat(" ", axisW))
	for idx, lbl := range ticks {
		pos := (idx * (axisW - len(lbl))) / (len(ticks) - 1)
		for j, ch := range lbl {
			if pos+j < len(tsBuf) {
				tsBuf[pos+j] = ch
			}
		}
	}

	lines = append(lines,
		fmt.Sprintf("  %s %s", MutedText.Render(padLeft("0", labelW)), MutedText.Render("┴─"+strings.Repeat("─", axisW))),
		strings.Repeat(" ", 11)+MutedText.Render(string(tsBuf)),
		"",
		fmt.Sprintf("  %s %s %s %s    %s %s    %s %s",
			MutedText.Render("peak"), OrangeBold.Render(cf.FormatCompact(float64(m.snap.PeakReq))),
			MutedText.Render("@"), WhiteText.Render(m.snap.PeakHour),
			MutedText.Render("avg"), OrangeBold.Render(cf.FormatCompact(float64(m.snap.AvgReq))),
			MutedText.Render("now"), OrangeBold.Render(cf.FormatCompact(float64(m.snap.NowReq))),
		),
	)

	return RenderBox("REQUESTS / HOUR", "24h", strings.Join(lines, "\n"), width, height)
}

func (m Model) renderTopDomains(width, height int) string {
	barW := width - 42
	if barW < 14 {
		barW = 14
	}
	if barW > 34 {
		barW = 34
	}

	var lines []string
	lines = append(lines, "")
	if len(m.snap.TopDomains) == 0 {
		lines = append(lines, MutedText.Render("  No custom domains / zones enabled"))
	} else {
		limit := 4
		if len(m.snap.TopDomains) < limit {
			limit = len(m.snap.TopDomains)
		}
		for i := 0; i < limit; i++ {
			d := m.snap.TopDomains[i]
			bar := RenderProgressBar(d.SharePct, barW, false)
			row := "  " +
				WhiteText.Render(padRight(d.Name, 22)) + " " +
				bar + "  " +
				WhiteText.Render(padLeft(cf.FormatCompact(float64(d.Requests)), 6)) + "  " +
				OrangeBold.Render(padLeft(fmt.Sprintf("%d%%", d.SharePct), 3))
			lines = append(lines, row)
			if i < limit-1 {
				lines = append(lines, "")
			}
		}
	}
	return RenderBox("TOP CUSTOM DOMAINS", "by requests", strings.Join(lines, "\n"), width, height)
}

func (m Model) renderEventLog(w, height int) string {
	var lines []string
	if height >= 7 {
		lines = append(lines, "")
	}
	for _, ev := range m.snap.Events {
		lvl := WhiteBold.Render(fmt.Sprintf("%-4s", ev.Level))
		if ev.Level == "WARN" || ev.Level == "ERR" {
			lvl = OrangeBold.Render(fmt.Sprintf("%-4s", ev.Level))
		}
		lines = append(lines, fmt.Sprintf("  %s  %s  %s",
			OrangeText.Render(ev.Time),
			lvl,
			WhiteText.Render(ev.Message),
		))
	}
	return RenderBox("EVENT LOG", "", strings.Join(lines, "\n"), w, height)
}

func (m Model) renderDrillDown(w, height int) string {
	var lines []string
	lines = append(lines, "")
	switch m.activeTab {
	case 1:
		lines = append(lines, WhiteBold.Render("  WORKERS FREE TIER SUMMARY"))
		lines = append(lines, fmt.Sprintf("  Requests: %s / 100K daily   |   CPU Time: %.1f ms   |   p99: %.1f ms",
			cf.FormatCompact(float64(m.snap.TotalRequests)), m.snap.WorkersCPUMs, m.snap.WorkersCPUP99Ms))
	case 2:
		lines = append(lines, WhiteBold.Render("  CLOUDFLARE PAGES PROJECTS"))
		for _, p := range m.snap.PagesProjects {
			lines = append(lines, fmt.Sprintf("  • %-24s %-28s [%s]", p.Name, p.Subdomain+".pages.dev", p.DeployState))
		}
	case 3:
		lines = append(lines, WhiteBold.Render("  D1 DATABASES"))
		for _, db := range m.snap.D1Databases {
			lines = append(lines, fmt.Sprintf("  • %-24s UUID: %s   Size: %s", db.Name, db.UUID, cf.FormatBytes(db.SizeBytes)))
		}
	case 4:
		lines = append(lines, WhiteBold.Render("  R2 STORAGE BUCKETS"))
		for _, b := range m.snap.R2Buckets {
			lines = append(lines, fmt.Sprintf("  • %-24s Created: %s", b.Name, b.CreatedAt))
		}
	case 5:
		lines = append(lines, WhiteBold.Render("  CUSTOM DOMAINS & ZONES"))
		for _, d := range m.snap.TopDomains {
			lines = append(lines, fmt.Sprintf("  • %-26s Status: %-10s Requests: %s (%d%%)",
				d.Name, strings.ToUpper(d.Status), cf.FormatCompact(float64(d.Requests)), d.SharePct))
		}
	}
	lines = append(lines, "", MutedText.Render("  Tekan [1] atau [Tab] untuk kembali ke Overview"))
	return RenderBox(strings.ToUpper(tabs[m.activeTab]), "drill-down detail", strings.Join(lines, "\n"), w, height)
}

func (m Model) renderHelp(w, height int) string {
	lines := []string{
		"",
		"  Config file : " + config.Path(),
		"  [1-6 / Tab] : Pindah antar tab Overview, Workers, Pages, D1, R2, dan Domains",
		"  [↑ / ↓]     : Pilih baris kuota layanan di panel Service Quotas",
		"  [Enter]     : Masuk ke detail layanan yang sedang dipilih",
		"  [t]         : Ganti rentang waktu (last 24h <-> billing cycle)",
		"  [r]         : Tarik data terbaru sekarang",
		"  [? / q]     : Tutup bantuan / Keluar dari aplikasi",
	}
	return RenderBox("KEYBINDINGS & CONFIG", "", strings.Join(lines, "\n"), w, height)
}

func (m Model) renderFooter(w int) string {
	left := fmt.Sprintf(" %s %s  %s %s  %s %s  %s %s  %s %s",
		WhiteBold.Render("↑↓"), OrangeText.Render("select"),
		WhiteBold.Render("↵"), OrangeText.Render("drill-down"),
		WhiteBold.Render("tab"), OrangeText.Render("next tab"),
		WhiteBold.Render("1-6"), OrangeText.Render("view"),
		WhiteBold.Render("t"), OrangeText.Render("period"),
	)
	right := fmt.Sprintf("%s %s  %s %s  %s %s ",
		WhiteBold.Render("r"), OrangeText.Render("refresh"),
		WhiteBold.Render("?"), OrangeText.Render("help"),
		WhiteBold.Render("q"), OrangeText.Render("quit"),
	)
	space := w - lipgloss.Width(left) - lipgloss.Width(right)
	if space < 1 {
		space = 1
	}
	return left + strings.Repeat(" ", space) + right
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
