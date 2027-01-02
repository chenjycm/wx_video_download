package main

import (
	"embed"
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"wx_channel/internal/buildtags"
	"wx_channel/internal/config"
	"wx_channel/pkg/platform"
)

var AppVer = "20270102"
var Mode = "debug"

//go:embed all:frontend
var assets embed.FS

func main() {
	if Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	cfg := config.New(AppVer, Mode)
	if err := cfg.LoadConfig(); err != nil {
		fmt.Printf("加载配置文件失败：%v\n", err)
		return
	}
	need_admin := viper.GetBool("proxy.system") || buildtags.UsingSunnyNet
	if need_admin && platform.NeedAdminPermission() && !platform.IsAdmin() {
		if !platform.RequestAdminPermission() {
			fmt.Println("运行失败，请右键选择「以管理员身份运行」")
			return
		}
		return
	}

	app := NewApp(cfg, config.LoadCertFiles())
	err := wails.Run(&options.App{
		Title:            "微信视频号下载器",
		Width:            420,
		Height:           780,
		MinWidth:         360,
		MinHeight:        560,
		MaxWidth:         520,
		MaxHeight:        1000,
		BackgroundColour: &options.RGBA{R: 250, G: 247, B: 240, A: 1},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		fmt.Printf("启动桌面应用失败：%v\n", err)
	}
}
