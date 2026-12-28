package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/xmdhs/banxunlei/internal/engine"
	"github.com/xmdhs/banxunlei/internal/store"
)

func TestReloadConfig(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	oldPath := configPath
	t.Cleanup(func() { configPath = oldPath })
	configPath = filepath.Join(dir, "config.json")
	cfg := DefaultConfig()
	cfg.WebUI.Token = "original"
	if err := SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app := &appState{cfg: cfg, store: st, rootCtx: ctx}
	app.btnClient, err = app.initBTN(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	app.eng, err = engine.New(ctx, st, app.btnClient, app.toEngineOptions(cfg))
	if err != nil {
		t.Fatal(err)
	}
	badLogin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("Fails.")) }))
	defer badLogin.Close()
	reload := func(c Config) error {
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return app.reloadConfig(ctx, raw)
	}
	for name, change := range map[string]func(*Config){
		"清空令牌":    func(c *Config) { c.WebUI.Token = "   " },
		"修改监听地址":  func(c *Config) { c.WebUI.Listen = ":8765" },
		"停用界面":    func(c *Config) { c.WebUI.Enabled = false },
		"修改数据库目录": func(c *Config) { c.DataDir = "./other" },
		"无效正则":    func(c *Config) { c.Rules.ClientNameBlacklist = []string{`{"method":"REGEX","content":"["}`} },
		"登录失败":    func(c *Config) { c.Root = badLogin.URL },
	} {
		t.Run(name, func(t *testing.T) {
			changed := cfg
			changed.WebUI.Token = "modified"
			change(&changed)
			if reload(changed) == nil {
				t.Fatal("应拒绝此次配置")
			}
			disk, _, err := LoadConfig(configPath)
			if err != nil {
				t.Fatal(err)
			}
			if app.getConfig().WebUI.Token != "original" || disk.WebUI.Token != "original" {
				t.Fatal("失败后不应改变配置")
			}
		})
	}
	updated := cfg
	updated.WebUI.Token = "rotated"
	updated.ScanIntervalSeconds = 20
	updated.BTN.ForceIPv4 = true
	savedPath := configPath
	configPath = dir
	if reload(updated) == nil || app.getConfig().WebUI.Token != "original" {
		t.Fatal("保存失败后配置不应生效")
	}
	configPath = savedPath
	if err := reload(updated); err != nil {
		t.Fatal(err)
	}
	disk, changed, err := LoadConfig(configPath)
	if err != nil || changed || disk.WebUI.Token != "rotated" || app.getConfig().ScanIntervalSeconds != 20 || !disk.BTN.ForceIPv4 || !app.getConfig().BTN.ForceIPv4 {
		t.Fatal("配置未生效或未正确保存", err)
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("配置文件权限过宽: %v", info.Mode())
	}
}
