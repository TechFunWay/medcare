package main

import (
	"flag"
	"fmt"
	"os"

	// 内嵌时区数据库：飞牛等精简系统上未必装了 tzdata，业务时区固定北京时间，
	// 不能让 LoadLocation 因为缺少系统时区文件而失败。
	_ "time/tzdata"

	"smallgo/server/config"
	"smallgo/server/daemon"
	"smallgo/server/server"

	// Blank-import apps so their init() registers routes with the app registry.
	// Add your own apps here.
	_ "smallgo/server/medcare"
	_ "smallgo/server/qrcode"
)

func main() {
	// 交互式 setup 与后台守护子命令（app-setup 规范）。只识别第一个参数为
	// 子命令的场景；-port / -version / reset-admin-password 等原有前台启动
	// 方式一律落到后面的 config.Parse() 老路径，不受影响。
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "setup":
			if err := daemon.RunSetup(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "配置失败：", err)
				os.Exit(1)
			}
			return
		case "start", "stop", "restart", "status":
			configPath := daemon.DefaultConfigPath()
			var err error
			switch os.Args[1] {
			case "start":
				fs := flag.NewFlagSet("start", flag.ContinueOnError)
				open := fs.Bool("open", false, "启动后打开浏览器")
				if parseErr := fs.Parse(os.Args[2:]); parseErr != nil {
					if parseErr == flag.ErrHelp {
						return
					}
					err = parseErr
				} else {
					err = daemon.Start(configPath, *open)
				}
			case "stop":
				err = daemon.Stop(configPath)
			case "restart":
				err = daemon.Restart(configPath)
			case "status":
				err = daemon.Status(configPath)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "操作失败：", err)
				os.Exit(1)
			}
			return
		}
	}
	// Local .env files are a development convenience only: values already
	// supplied by Docker, fnOS or the process environment always take priority.
	config.LoadDotEnv(".env", "server/.env")
	config.Parse()
	server.Start()
}
