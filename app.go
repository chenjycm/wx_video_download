package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"wx_channel/internal/api"
	"wx_channel/internal/config"
	"wx_channel/internal/detection"
	"wx_channel/internal/interceptor"
	"wx_channel/internal/interceptor/proxy"
	"wx_channel/internal/liteapp"
	"wx_channel/internal/manager"
	"wx_channel/internal/officialaccount"
	"wx_channel/pkg/certificate"
	"wx_channel/pkg/system"
)

// ServiceInfo 提供给桌面窗口的基础信息。
type ServiceInfo struct {
	Running        bool   `json:"running"`
	APIBase        string `json:"apiBase"`
	CertInstalled  bool   `json:"certInstalled"`
	DownloadDir    string `json:"downloadDir"`
	ConfigFilepath string `json:"configFilepath"`
}

// App 管理 Wails 窗口与本地 API、代理服务的生命周期。
type App struct {
	ctx       context.Context
	cfg       *config.Config
	certFiles *certificate.CertFileAndKeyFile
	logger    *zerolog.Logger

	mu             sync.Mutex
	running        bool
	stop_ch        chan struct{}
	manager        *manager.ServerManager
	apiServer      *api.APIServer
	interceptorSrv *interceptor.InterceptorServer
}

func NewApp(cfg *config.Config, certFiles *certificate.CertFileAndKeyFile) *App {
	return &App{
		cfg:       cfg,
		certFiles: certFiles,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) beforeClose(ctx context.Context) bool {
	_ = a.StopServices()
	return false
}

func (a *App) shutdown(ctx context.Context) {
	_ = a.StopServices()
}

// GetServiceInfo 返回窗口渲染所需的服务与配置信息。
func (a *App) GetServiceInfo() ServiceInfo {
	cert_installed := false
	if a.certFiles != nil {
		cert_installed, _ = certificate.CheckHasCertificate(a.certFiles.Name)
	}

	a.mu.Lock()
	running := a.running
	a.mu.Unlock()

	api_cfg := api.NewAPIConfig(a.cfg, false)
	return ServiceInfo{
		Running:        running,
		APIBase:        fmt.Sprintf("http://%s:%d", api_cfg.Hostname, api_cfg.Port),
		CertInstalled:  cert_installed,
		DownloadDir:    api_cfg.DownloadDir,
		ConfigFilepath: a.cfg.FullPath,
	}
}

// CheckCertificate 检查根证书是否已经安装。
func (a *App) CheckCertificate() bool {
	if a.certFiles == nil {
		return false
	}
	existing, err := certificate.CheckHasCertificate(a.certFiles.Name)
	return err == nil && existing
}

// GetLiteAppStatus 检测微信视频号是否启用了 LiteApp 本地渲染灰度。
// 开启时视频号页面不经过系统代理，本工具无法注入识别。
func (a *App) GetLiteAppStatus() liteapp.EngineConfigStatus {
	return liteapp.CheckEngineConfigs()
}

// FixLiteAppConfig 关闭微信视频号 LiteApp 灰度开关（自动备份原配置）。
// 修复后需要重启微信并重新打开视频号页面才生效。
func (a *App) FixLiteAppConfig() (string, error) {
	fixed, err := liteapp.DisableFinder()
	if err != nil {
		return "", fmt.Errorf("关闭 LiteApp 灰度失败：%w", err)
	}
	if len(fixed) == 0 {
		return "未发现开启 LiteApp 灰度的配置，无需修复", nil
	}
	return fmt.Sprintf("已修复 %d 个配置文件，请重启微信后重新打开视频号页面", len(fixed)), nil
}

// InstallCertificate 安装 HTTPS 拦截所需的根证书。
func (a *App) InstallCertificate() error {
	if a.certFiles == nil {
		return errors.New("证书未初始化")
	}
	if err := certificate.InstallCertificate(a.certFiles.Cert); err != nil {
		return fmt.Errorf("安装证书失败：%w", err)
	}
	return nil
}

// SelectDownloadDirectory 打开系统目录选择器，取消选择时返回空字符串。
func (a *App) SelectDownloadDirectory(currentDir string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("桌面窗口尚未初始化")
	}
	options := runtime.OpenDialogOptions{
		Title: "选择下载文件夹",
	}
	if currentDir != "" {
		options.DefaultDirectory = currentDir
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, options)
	if err != nil {
		return "", fmt.Errorf("打开目录选择器失败：%w", err)
	}
	return dir, nil
}

// OpenDownloadDirectory 使用系统文件管理器打开下载目录。
func (a *App) OpenDownloadDirectory(dir string) error {
	if dir == "" {
		return errors.New("下载目录为空")
	}
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("下载目录不存在：%w", err)
	}
	if err := system.Open(dir); err != nil {
		return fmt.Errorf("打开下载目录失败：%w", err)
	}
	return nil
}

// ShowDownloadFile 在文件管理器中定位已完成下载的视频文件。
func (a *App) ShowDownloadFile(filePath string) error {
	if filePath == "" {
		return errors.New("下载文件路径为空")
	}
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("下载文件不存在：%w", err)
	}
	if err := system.ShowInExplorer(filePath); err != nil {
		return fmt.Errorf("打开下载文件所在文件夹失败：%w", err)
	}
	return nil
}

// CopyVideoLink 将视频号页面地址写入系统剪贴板。
func (a *App) CopyVideoLink(link string) error {
	if link == "" {
		return errors.New("视频链接为空")
	}
	if err := runtime.ClipboardSetText(a.ctx, link); err != nil {
		return fmt.Errorf("复制视频链接失败：%w", err)
	}
	return nil
}

// StartServices 同时启动 API 服务与代理服务。
func (a *App) StartServices() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.running {
		return errors.New("服务已在运行")
	}
	if a.logger == nil {
		if err := a.setupLogger(); err != nil {
			return err
		}
	}

	api_cfg := api.NewAPIConfig(a.cfg, false)
	interceptor_cfg := interceptor.NewInterceptorSettings(a.cfg)
	official_cfg := officialaccount.NewOfficialAccountConfig(a.cfg, false)
	interceptor_cfg.DownloadMaxRunning = api_cfg.MaxRunning

	mgr := manager.NewServerManager()
	api_srv := api.NewAPIServer(api_cfg, a.logger)
	interceptor_srv := interceptor.NewInterceptorServer(interceptor_cfg, a.certFiles)
	if !official_cfg.Disabled {
		interceptor_srv.Interceptor.AddPostPlugin(officialaccount.CreateOfficialAccountInterceptorPlugin(official_cfg, interceptor.Assets))
		interceptor_srv.Interceptor.AddPostPlugin(&proxy.Plugin{
			Match: "official.weixin.qq.com",
			Target: &proxy.TargetConfig{
				Protocol: official_cfg.RemoteServerProtocol,
				Host:     official_cfg.RemoteServerHostname,
				Port:     official_cfg.RemoteServerPort,
			},
		})
	}
	mgr.RegisterServer(api_srv)
	mgr.RegisterServer(interceptor_srv)
	interceptor_srv.Interceptor.AddVariable("downloadMaxRunning", api_cfg.MaxRunning)
	interceptor_srv.Interceptor.AddVariable("downloadDir", api_cfg.DownloadDir)

	stop_ch := make(chan struct{})
	a.stop_ch = stop_ch
	if err := mgr.StartServer("api"); err != nil {
		return fmt.Errorf("启动 API 服务失败：%w", err)
	}
	if err := mgr.StartServer("interceptor"); err != nil {
		a.stopServers(mgr, interceptor_srv)
		return fmt.Errorf("启动代理服务失败：%w", err)
	}

	a.manager = mgr
	a.apiServer = api_srv
	a.interceptorSrv = interceptor_srv
	a.running = true

	// LiteApp 注入依赖 libpag SDK 从网络重新加载，启动时异步清理
	// XWeb 缓存（按微信版本标记，只清一次）。微信运行中时轮询等待
	// 微信退出后自动完成清理。
	go func() {
		version_ctx, version_cancel := context.WithTimeout(context.Background(), 10*time.Second)
		version := liteapp.WeChatVersion(version_ctx)
		version_cancel()
		if version == "" {
			version = "app-" + a.cfg.Version
		}
		for {
			clean_ctx, clean_cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			result, err := liteapp.CleanSDKCache(clean_ctx, version, func() (bool, error) {
				return liteapp.WeChatRunning(clean_ctx)
			})
			clean_cancel()
			if err != nil {
				a.logger.Warn().Err(err).Msg("LiteApp SDK 缓存清理失败")
				return
			}
			if result.Deferred {
				a.logger.Info().Msg("微信正在运行，等待微信退出后自动清理 LiteApp SDK 缓存")
				select {
				case <-time.After(5 * time.Second):
					continue
				case <-a.stop_ch:
					return
				}
			}
			for _, dir := range result.BackupDirs {
				a.logger.Info().Str("backup", dir).Msg("已移走 LiteApp SDK 缓存")
			}
			return
		}
	}()
	return nil
}

// StopServices 停止服务，并确保系统代理被恢复。
func (a *App) StopServices() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.running {
		return nil
	}

	if a.stop_ch != nil {
		close(a.stop_ch)
		a.stop_ch = nil
	}
	err := a.stopServers(a.manager, a.interceptorSrv)
	detection.DefaultStore.FailRunningDownloads("服务已停止，请重新发起下载")
	a.running = false
	a.manager = nil
	a.apiServer = nil
	a.interceptorSrv = nil
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "service-stopped")
	}
	return err
}

func (a *App) setupLogger() error {
	if err := os.MkdirAll(a.cfg.RootDir, 0755); err != nil {
		return fmt.Errorf("创建配置目录失败：%w", err)
	}
	log_file, err := os.OpenFile(filepath.Join(a.cfg.RootDir, "app.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		return fmt.Errorf("创建日志文件失败：%w", err)
	}
	logger := zerolog.New(log_file).With().Timestamp().Logger()
	a.logger = &logger
	return nil
}

func (a *App) stopServers(mgr *manager.ServerManager, interceptor_srv *interceptor.InterceptorServer) error {
	if mgr == nil {
		return nil
	}

	var stop_errors []error
	if err := mgr.StopServer("interceptor"); err != nil {
		stop_errors = append(stop_errors, fmt.Errorf("关闭代理服务失败：%w", err))
	}
	if err := mgr.StopServer("api"); err != nil {
		stop_errors = append(stop_errors, fmt.Errorf("关闭 API 服务失败：%w", err))
	}

	// 即使服务关闭报错，也兜底关闭系统代理，避免影响用户网络。
	if interceptor_srv != nil {
		cfg := interceptor_srv.Interceptor.Settings
		_ = system.DisableProxy(system.ProxySettings{
			Device:   cfg.ProxyDevice,
			Hostname: cfg.ProxyServerHostname,
			Port:     fmt.Sprintf("%d", cfg.ProxyServerPort),
		})
	}
	return errors.Join(stop_errors...)
}
