package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	APIToken        string
	DBHost          string
	DBUser          string
	DBPass          string
	DBName          string
	DBPort          int
	MQTTHost        string
	MQTTPort        int
	MQTTUser        string
	MQTTPass        string
	CarID           int
	LogLevel        string
	PushDebounceSec int // 推送防抖初始时间，后续会进行3次指数退避重试，按(次数-1)倍增加

	// 实时遥测服务配置（默认关闭，保持向后兼容）
	TelemetryEnabled        bool
	TelemetryListenAddr     string
	TelemetryToken          string
	TelemetryPushIntervalMs int
	TelemetryUnitPrice      float64
}

func Load() *Config {
	_ = godotenv.Load()

	pushIntervalMs := mustInt(os.Getenv("TELEMETRY_PUSH_INTERVAL_MS"), 250)
	if pushIntervalMs < 100 {
		pushIntervalMs = 100
	} else if pushIntervalMs > 5000 {
		pushIntervalMs = 5000
	}

	return &Config{
		APIToken:                strings.TrimSpace(os.Getenv("API_TOKEN")),
		DBHost:                  getEnv("DATABASE_HOST", "database"),
		DBUser:                  getEnv("DATABASE_USER", "teslamate"),
		DBPass:                  os.Getenv("DATABASE_PASS"),
		DBName:                  getEnv("DATABASE_NAME", "teslamate"),
		DBPort:                  mustInt(os.Getenv("DATABASE_PORT"), 5432),
		MQTTHost:                getEnv("MQTT_HOST", "mosquitto"),
		MQTTPort:                mustInt(os.Getenv("MQTT_PORT"), 1883),
		MQTTUser:                os.Getenv("MQTT_USER"),
		MQTTPass:                os.Getenv("MQTT_PASS"),
		CarID:                   mustInt(os.Getenv("CAR_ID"), 1),
		LogLevel:                getEnv("LOG_LEVEL", "info"),
		PushDebounceSec:         mustInt(os.Getenv("PUSH_DEBOUNCE_SECONDS"), 5),
		TelemetryEnabled:        mustBool(os.Getenv("TELEMETRY_ENABLED"), false),
		TelemetryListenAddr:     getEnv("TELEMETRY_LISTEN_ADDR", ":8080"),
		TelemetryToken:          strings.TrimSpace(os.Getenv("TELEMETRY_TOKEN")),
		TelemetryPushIntervalMs: pushIntervalMs,
		TelemetryUnitPrice:      mustFloat(os.Getenv("TELEMETRY_UNIT_PRICE"), 0),
	}
}

// NotifierEnabled 返回是否启用特特管家推送通知（留空 API_TOKEN 时自动关闭）
func (c *Config) NotifierEnabled() bool {
	return c != nil && strings.TrimSpace(c.APIToken) != ""
}

func mustInt(s string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return v
	}
	return def
}

func mustFloat(s string, def float64) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
		return v
	}
	return def
}

func mustBool(s string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func getEnv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
