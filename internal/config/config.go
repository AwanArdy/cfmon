package config

import (
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type ServicesConfig struct {
	Workers bool `toml:"workers"`
	Pages   bool `toml:"pages"`
	D1      bool `toml:"d1"`
	R2      bool `toml:"r2"`
	Zones   bool `toml:"zones"`
}

type Config struct {
	AccountID  string         `toml:"account_id"`
	APIToken   string         `toml:"api_token"`
	RefreshSec int            `toml:"refresh_sec"`
	Services   ServicesConfig `toml:"services"`
}

func Default() Config {
	return Config{
		RefreshSec: 15,
		Services: ServicesConfig{
			Workers: true,
			Pages:   true,
			D1:      true,
			R2:      true,
			Zones:   true,
		},
	}
}

func Path() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "cfmon", "config.toml")
}

func Load() (Config, error) {
	cfg := Default()
	p := Path()

	if _, err := os.Stat(p); os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		f, createErr := os.Create(p)
		if createErr == nil {
			_ = toml.NewEncoder(f).Encode(cfg)
			_ = f.Close()
		}
	} else {
		if _, err := toml.DecodeFile(p, &cfg); err != nil {
			return cfg, err
		}
	}

	if envAcc := os.Getenv("CF_ACCOUNT_ID"); envAcc != "" {
		cfg.AccountID = envAcc
	}
	if envTok := os.Getenv("CF_API_TOKEN"); envTok != "" {
		cfg.APIToken = envTok
	}
	if cfg.RefreshSec <= 0 {
		cfg.RefreshSec = 15
	}
	return cfg, nil
}
