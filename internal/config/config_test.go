package config

import "testing"

func TestNotifierEnabled(t *testing.T) {
	if (&Config{}).NotifierEnabled() {
		t.Fatal("empty API_TOKEN should disable notifier")
	}
	if (&Config{APIToken: "   "}).NotifierEnabled() {
		t.Fatal("whitespace API_TOKEN should disable notifier")
	}
	if !(&Config{APIToken: "https://example.com/push"}).NotifierEnabled() {
		t.Fatal("non-empty API_TOKEN should enable notifier")
	}
	var nilCfg *Config
	if nilCfg.NotifierEnabled() {
		t.Fatal("nil config should disable notifier")
	}
}
