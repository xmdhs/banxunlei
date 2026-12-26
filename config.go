package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/xmdhs/banxunlei/internal/rules"
)

type BTNConfig struct {
	Enabled       bool   `json:"Enabled"`
	ConfigURL     string `json:"ConfigURL"`
	AppID         string `json:"AppID"`
	AppSecret     string `json:"AppSecret"`
	Submit        bool   `json:"Submit"`
	SubmitSwarm   bool   `json:"SubmitSwarm"`
	SubmitPrivate bool   `json:"SubmitPrivate"`
}

type WebUIConfig struct {
	Enabled bool   `json:"Enabled"`
	Listen  string `json:"Listen"`
	Token   string `json:"Token"`
}

type RulesConfig struct {
	UseJavaDefaults     bool            `json:"UseJavaDefaults"`
	EnableBuiltinRules  bool            `json:"EnableBuiltinRules"`
	AutoRangeBan        bool            `json:"AutoRangeBan"`
	PeerIDBlacklist     []string        `json:"PeerIDBlacklist"`
	ClientNameBlacklist []string        `json:"ClientNameBlacklist"`
	PCB                 rules.PCBConfig `json:"PCB"`
}

type Config struct {
	UserName                string      `json:"UserName"`
	PassWord                string      `json:"PassWord"`
	Root                    string      `json:"Root"`
	BanPeerIdReg            string      `json:"BanPeerIdReg"`
	BanClientReg            string      `json:"BanClientReg"`
	ExternalBanListURL      string      `json:"ExternalBanListURL"`
	DataDir                 string      `json:"DataDir"`
	ScanIntervalSeconds     int         `json:"ScanIntervalSeconds"`
	BanDurationHours        int         `json:"BanDurationHours"`
	BanHistoryRetentionDays int         `json:"BanHistoryRetentionDays"`
	BTN                     BTNConfig   `json:"BTN"`
	WebUI                   WebUIConfig `json:"WebUI"`
	Rules                   RulesConfig `json:"Rules"`
}

func DefaultConfig() Config {
	return Config{
		DataDir:                 "./data",
		ScanIntervalSeconds:     10,
		BanDurationHours:        12,
		BanHistoryRetentionDays: 90,
		BTN: BTNConfig{
			Enabled:   false,
			ConfigURL: "https://sparkle.pbh-btn.com/ping/config",
			Submit:    false,
		},
		WebUI: WebUIConfig{
			Enabled: true,
			Listen:  "127.0.0.1:8765",
		},
		Rules: RulesConfig{
			UseJavaDefaults:    true,
			EnableBuiltinRules: true,
			AutoRangeBan:       true,
			PCB:                rules.DefaultPCBConfig(),
		},
	}
}

func LoadConfig(path string) (Config, bool, error) {
	cfg := DefaultConfig()
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, false, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, false, err
	}
	changed := false
	if cfg.DataDir == "" {
		cfg.DataDir = "./data"
	}
	if cfg.ScanIntervalSeconds <= 0 {
		cfg.ScanIntervalSeconds = 10
	}
	if cfg.BanDurationHours <= 0 {
		cfg.BanDurationHours = 12
	}
	if cfg.BTN.ConfigURL == "" {
		cfg.BTN.ConfigURL = "https://sparkle.pbh-btn.com/ping/config"
	}
	if cfg.WebUI.Listen == "" {
		cfg.WebUI.Listen = "127.0.0.1:8765"
	}
	cfg.WebUI.Token = strings.TrimSpace(cfg.WebUI.Token)
	if cfg.WebUI.Enabled && cfg.WebUI.Token == "" {
		cfg.WebUI.Token = randomHex(16)
		changed = true
	}
	cfg.Rules.PCB.FillDefaults()
	return cfg, changed, nil
}

func SaveConfig(path string, cfg Config) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(cfg, "", "    ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
