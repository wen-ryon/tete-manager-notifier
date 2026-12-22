package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wen-ryon/tete-manager-notifier/internal/config"
	"github.com/wen-ryon/tete-manager-notifier/internal/db"
	"github.com/wen-ryon/tete-manager-notifier/internal/mqtt"
	"github.com/wen-ryon/tete-manager-notifier/internal/telemetry"
)

func main() {
	cfg := config.Load()

	// 初始化日志
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	notifierStatus := "已开启"
	if !cfg.NotifierEnabled() {
		notifierStatus = "已关闭（未配置 API_TOKEN）"
	}
	telemetryStatus := "已关闭"
	if cfg.TelemetryEnabled {
		telemetryStatus = "已开启"
	}
	log.Printf("🚀 服务启动 | CarID: %d | 特特管家通知: %s | 实时遥测仪表盘: %s", cfg.CarID, notifierStatus, telemetryStatus)
	if !cfg.NotifierEnabled() && !cfg.TelemetryEnabled {
		log.Println("⚠️ 推送通知（API_TOKEN）与实时遥测（TELEMETRY_ENABLED）均未启用，服务将仅保持空闲监听")
	}

	// 初始化数据库
	if err := db.Init(cfg); err != nil {
		log.Fatalf("❌ 数据库连接失败: %v", err)
	}
	log.Println("✅ 数据库连接成功")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var agg *telemetry.Aggregator
	var telemetryDone chan struct{}
	if cfg.TelemetryEnabled {
		agg = telemetry.NewAggregator(cfg.CarID, cfg.TelemetryUnitPrice, telemetry.DBAnchorProvider{})
		srv, err := telemetry.NewServer(agg, cfg.TelemetryToken, time.Duration(cfg.TelemetryPushIntervalMs)*time.Millisecond)
		if err != nil {
			log.Fatalf("❌ 遥测推送服务初始化失败: %v", err)
		}
		telemetryDone = make(chan struct{})
		go func() {
			defer close(telemetryDone)
			log.Printf("✅ 实时遥测服务已启动，监听地址: %s", cfg.TelemetryListenAddr)
			if err := srv.ListenAndServe(ctx, cfg.TelemetryListenAddr); err != nil {
				log.Printf("❌ 实时遥测服务异常退出: %v", err)
			}
		}()
	}

	// 初始化 MQTT 客户端并启动订阅
	mqttClient := mqtt.NewClient(cfg, agg)
	if err := mqttClient.Connect(); err != nil {
		log.Fatalf("❌ MQTT 连接失败: %v", err)
	}

	log.Println("✅ MQTT 订阅已启动，等待车辆状态变化...")

	// 优雅退出
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Println("🛑 收到停止信号，正在优雅退出...")
	cancel()
	mqttClient.Disconnect()
	if telemetryDone != nil {
		<-telemetryDone
	}
	fmt.Println("👋 程序已退出")
}
