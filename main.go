package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xmdhs/banxunlei/internal/btn"
	"github.com/xmdhs/banxunlei/internal/engine"
	"github.com/xmdhs/banxunlei/internal/rules"
	"github.com/xmdhs/banxunlei/internal/store"
	"github.com/xmdhs/banxunlei/internal/web"
	"github.com/xmdhs/banxunlei/qbittorrent"
)

var (
	configPath string
	appVersion = "2.0.0"
)

func init() {
	flag.StringVar(&configPath, "c", "config.json", "path to config.json")
}

type appState struct {
	operations sync.Mutex
	wake       chan struct{}
	mu         sync.RWMutex
	cfg        Config
	qbit          *qbittorrent.Qbit
	btnClient     *btn.Client
	reportHistory *btn.ReportHistory
	eng           *engine.Engine
	store      *store.Store
	webServer  *web.Server
	httpClient *http.Client
	rootCtx    context.Context
}

func (a *appState) getConfig() Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

func (a *appState) getQbit() *qbittorrent.Qbit {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.qbit
}

func (a *appState) setQbit(q *qbittorrent.Qbit) {
	a.mu.Lock()
	a.qbit = q
	a.mu.Unlock()
}

func (a *appState) getBTN() *btn.Client {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.btnClient
}

func (a *appState) toEngineOptions(cfg Config) engine.Options {
	dlID := "qBittorrent"
	if b := a.getBTN(); b != nil && strings.TrimSpace(cfg.Root) != "" {
		dlID = btn.AnonymizeDownloader(cfg.Root, b.InstallationID())
	}
	return engine.Options{
		DownloaderID:        dlID,
		BanDuration:         time.Duration(cfg.BanDurationHours) * time.Hour,
		ExternalBanListURL:  cfg.ExternalBanListURL,
		UseJavaDefaults:     cfg.Rules.UseJavaDefaults,
		EnableBuiltinRules:  cfg.Rules.EnableBuiltinRules,
		AutoRangeBan:        cfg.Rules.AutoRangeBan,
		AntiVampire:         cfg.Rules.AntiVampire,
		MultiDialing:        cfg.Rules.MultiDialing,
		IdleConnection:      cfg.Rules.IdleConnection,
		PeerIDBlacklist:     cfg.Rules.PeerIDBlacklist,
		ClientNameBlacklist: cfg.Rules.ClientNameBlacklist,
		PCB:                 cfg.Rules.PCB,
	}
}

func (a *appState) loginQbit(ctx context.Context, cfg Config) (*qbittorrent.Qbit, error) {
	if cfg.Root == "" {
		return nil, errors.New("qBittorrent Root URL is empty")
	}
	// 失败由下一轮扫描重试，避免热重载时重复提交错误凭据。
	return qbittorrent.Login(ctx, cfg.Root, http.Client{Timeout: 15 * time.Second}, cfg.UserName, cfg.PassWord)
}

func (a *appState) initBTN(ctx context.Context, cfg Config) (*btn.Client, error) {
	var b *btn.Client
	var err error
	b, err = btn.NewClient(ctx, btn.Options{
		Enabled:       cfg.BTN.Enabled,
		ConfigURL:     cfg.BTN.ConfigURL,
		AppID:         cfg.BTN.AppID,
		AppSecret:     cfg.BTN.AppSecret,
		Submit:        cfg.BTN.Submit,
		ForceIPv4:     cfg.BTN.ForceIPv4,
		AppVersion:    appVersion,
		ReportHistory: a.reportHistory,
		OnAllowListUpdate: func(allowList *rules.IPList) {
			a.operations.Lock()
			defer a.operations.Unlock()
			if a.getBTN() == b {
				a.eng.UnbanByAllowList(a.rootCtx, a.getQbit(), allowList)
			}
		},
	}, a.store)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (a *appState) reloadConfig(ctx context.Context, raw json.RawMessage) error {
	a.operations.Lock()
	defer a.operations.Unlock()
	oldCfg := a.getConfig()
	newCfg := DefaultConfig()
	if err := json.Unmarshal(raw, &newCfg); err != nil {
		return fmt.Errorf("无效的 JSON 配置: %w", err)
	}
	if newCfg.DataDir != oldCfg.DataDir ||
		newCfg.WebUI.Enabled != oldCfg.WebUI.Enabled ||
		newCfg.WebUI.Listen != oldCfg.WebUI.Listen ||
		web.NormalizeBasePath(newCfg.WebUI.BasePath) != web.NormalizeBasePath(oldCfg.WebUI.BasePath) {
		return errors.New("DataDir、WebUI.Enabled、WebUI.Listen 和 WebUI.BasePath 需直接修改配置文件并重启")
	}
	newCfg.WebUI.Token = strings.TrimSpace(newCfg.WebUI.Token)
	if newCfg.WebUI.Enabled && newCfg.WebUI.Token == "" {
		return errors.New("WebUI.Token 不能为空")
	}
	if newCfg.ScanIntervalSeconds <= 0 || newCfg.BanDurationHours <= 0 {
		return errors.New("扫描间隔和封禁时长必须为正数")
	}
	if newCfg.BTN.ConfigURL == "" {
		newCfg.BTN.ConfigURL = DefaultConfig().BTN.ConfigURL
	}
	newCfg.Rules.AutoRangeBan.FillDefaults()
	newCfg.Rules.AntiVampire.FillDefaults()
	newCfg.Rules.MultiDialing.FillDefaults()
	newCfg.Rules.IdleConnection.FillDefaults()
	newCfg.Rules.PCB.FillDefaults()
	apply, err := a.eng.PrepareOptions(a.toEngineOptions(newCfg))
	if err != nil {
		return err
	}
	q := a.getQbit()
	if newCfg.Root != oldCfg.Root || newCfg.UserName != oldCfg.UserName || newCfg.PassWord != oldCfg.PassWord {
		q, err = a.loginQbit(ctx, newCfg)
		if err != nil {
			return fmt.Errorf("qBittorrent 登录失败，未保存配置: %w", err)
		}
	}
	oldBTN := a.getBTN()
	newBTN := oldBTN
	if newCfg.BTN != oldCfg.BTN {
		newBTN, err = a.initBTN(ctx, newCfg)
		if err != nil {
			return fmt.Errorf("初始化 BTN: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := SaveConfig(configPath, newCfg); err != nil {
		return fmt.Errorf("保存配置: %w", err)
	}
	if oldBTN != newBTN && oldBTN != nil {
		oldBTN.Stop()
	}
	apply()
	a.mu.Lock()
	a.cfg = newCfg
	a.qbit = q
	a.btnClient = newBTN
	a.mu.Unlock()
	if a.webServer != nil {
		a.webServer.SetToken(newCfg.WebUI.Token)
	}
	if oldBTN != newBTN {
		a.eng.SetBTNClient(newBTN)
		newBTN.Start(a.rootCtx)
	}
	select {
	case a.wake <- struct{}{}:
	default:
	}
	if newCfg.ExternalBanListURL != oldCfg.ExternalBanListURL {
		go func() {
			n, err := a.eng.UpdateExternalList(a.rootCtx, a.httpClient)
			if err != nil {
				log.Printf("[ExternalList] reload failed: %v", err)
				return
			}
			log.Printf("[ExternalList] reloaded %d rules", n)
		}()
	}

	return nil
}

func main() {
	flag.Parse()

	cfg, changed, err := LoadConfig(configPath)
	if err != nil {
		log.Fatalf("load config %s: %v", configPath, err)
	}
	if changed {
		if err := SaveConfig(configPath, cfg); err != nil {
			log.Fatalf("无法保存生成的 WebUI Token: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbPath := filepath.Join(cfg.DataDir, "banxunlei.db")
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open sqlite store %s: %v", dbPath, err)
	}
	defer st.Close()

	app := &appState{
		cfg:           cfg,
		store:         st,
		reportHistory: btn.NewReportHistory(btn.DefaultReportHistoryCapacity),
		httpClient:    &http.Client{Timeout: 20 * time.Second},
		rootCtx:       ctx,
		wake:          make(chan struct{}, 1),
	}

	btnClient, err := app.initBTN(ctx, cfg)
	if err != nil {
		log.Fatalf("init BTN client: %v", err)
	}
	app.btnClient = btnClient
	eng, err := engine.New(ctx, st, btnClient, app.toEngineOptions(cfg))
	if err != nil {
		log.Fatalf("init engine: %v", err)
	}
	app.eng = eng
	defer func() { app.getBTN().Stop() }()

	if q, err := app.loginQbit(ctx, cfg); err != nil {
		log.Printf("[qBittorrent] initial login failed (will retry in scan loop): %v", err)
	} else {
		app.setQbit(q)
		log.Printf("[qBittorrent] connected to %s", cfg.Root)
	}

	btnClient.Start(ctx)
	if cfg.ExternalBanListURL != "" {
		if n, err := eng.UpdateExternalList(ctx, app.httpClient); err != nil {
			log.Printf("[ExternalList] initial load failed: %v", err)
		} else {
			log.Printf("[ExternalList] loaded %d IP rules", n)
		}
	}

	// Periodic external list sync & PCB cleanup
	go func() {
		extTicker := time.NewTicker(12 * time.Hour)
		pcbTicker := time.NewTicker(1 * time.Hour)
		defer extTicker.Stop()
		defer pcbTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-extTicker.C:
				if app.getConfig().ExternalBanListURL == "" {
					continue
				}
				n, err := eng.UpdateExternalList(ctx, app.httpClient)
				if err != nil {
					log.Printf("[ExternalList] update failed: %v", err)
				} else {
					log.Printf("[ExternalList] updated %d IP rules", n)
				}
			case <-pcbTicker.C:
				curCfg := app.getConfig()
				eng.CleanupPCB(ctx)
				eng.CleanupSwarm(ctx)
				eng.CleanupBanHistory(ctx, curCfg.BanHistoryRetentionDays, curCfg.BTN.Enabled && curCfg.BTN.Submit)
			}
		}
	}()

	// Optional embedded WebUI
	if cfg.WebUI.Enabled {
		ws := web.NewServerWithBasePath(cfg.WebUI.Listen, cfg.WebUI.Token, cfg.WebUI.BasePath, st, web.Hooks{
			GetOverview: func(rctx context.Context) (web.OverviewData, error) {
				now := time.Now()
				todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
				activeIPs, totalBans, todayBans, err := st.CountStats(rctx, now.UnixMilli(), todayStart)
				if err != nil {
					return web.OverviewData{}, err
				}
				lastAt, lastErr := eng.LastScanInfo()
				curCfg := app.getConfig()
				var btnStatus btn.NetworkStatus
				if b := app.getBTN(); b != nil {
					btnStatus = b.Status()
				}
				activeSnap := eng.ActiveSnapshot()
				return web.OverviewData{
					ActiveIPs:      activeIPs,
					TotalBans:      totalBans,
					TodayBans:      todayBans,
					ExternalRules:  eng.ExternalRuleCount(),
					ActiveTorrents: activeSnap.TotalTorrents,
					ActivePeers:    activeSnap.TotalPeers,
					LastScanAt:     lastAt,
					LastScanError:  lastErr,
					QBConnected:    app.getQbit() != nil,
					QBRoot:         curCfg.Root,
					BTN:            btnStatus,
				}, nil
			},
			GetActiveTorrents: func() any {
				return eng.ActiveSnapshot()
			},
			GetRules: func() any {
				return eng.RulesSnapshot()
			},
			GetBTNClient: app.getBTN,
			ManualBanIP: func(rctx context.Context, ip, reason string, duration time.Duration) error {
				app.operations.Lock()
				defer app.operations.Unlock()
				return eng.ManualBanIP(rctx, app.getQbit(), ip, reason, duration)
			},
			UnbanIP: func(rctx context.Context, ip string) error {
				app.operations.Lock()
				defer app.operations.Unlock()
				return eng.UnbanIP(rctx, app.getQbit(), ip)
			},
			UnbanAll: func(rctx context.Context) (int64, error) {
				app.operations.Lock()
				defer app.operations.Unlock()
				return eng.UnbanAll(rctx, app.getQbit())
			},
			GetConfig: func() (any, error) {
				return app.getConfig(), nil
			},
			UpdateConfig: app.reloadConfig,
		})
		app.webServer = ws
		go func() {
			log.Printf("[WebUI] listening on http://%s%s/", cfg.WebUI.Listen, web.NormalizeBasePath(cfg.WebUI.BasePath))
			if err := ws.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("[WebUI] server error: %v", err)
			}
		}()
		defer func() {
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = ws.Shutdown(shutCtx)
		}()
	}

	// Main scan loop
	for {
		app.scan(ctx)
		interval := max(2*time.Second, time.Duration(app.getConfig().ScanIntervalSeconds)*time.Second)
		select {
		case <-ctx.Done():
			log.Println("shutting down banxunlei...")
			return
		case <-app.wake:
		case <-time.After(interval):
		}
	}
}

// 扫描期间不切换下载器或上报策略，防止旧连接写入新配置的结果。
func (a *appState) scan(ctx context.Context) {
	a.operations.Lock()
	defer a.operations.Unlock()
	cfg := a.getConfig()
	q := a.getQbit()
	if q == nil {
		var err error
		q, err = a.loginQbit(ctx, cfg)
		if err != nil {
			log.Printf("[qBittorrent] 登录失败: %v", err)
			return
		}
		a.setQbit(q)
	}
	sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := a.eng.Scan(sctx, q); err != nil {
		log.Printf("[Scan] error: %v", err)
		var ec qbittorrent.ErrStatusNotOk
		if errors.As(err, &ec) && (int(ec) == http.StatusForbidden || int(ec) == http.StatusUnauthorized) {
			a.setQbit(nil)
		}
	}
}
