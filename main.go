package main

import (
	"flag"
	"fmt"
	"os"

	"cfmon/internal/cf"
	"cfmon/internal/config"
	"cfmon/internal/tui"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	demo := flag.Bool("demo", false, "Jalankan dengan data simulasi untuk preview UI")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Gagal membaca config: %v\n", err)
		os.Exit(1)
	}

	client := cf.NewClient(cfg, *demo)
	p := tea.NewProgram(tui.NewModel(cfg, client), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error menjalankan TUI: %v\n", err)
		os.Exit(1)
	}
}
