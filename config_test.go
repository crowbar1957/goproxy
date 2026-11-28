package main

import "testing"

func TestLoadConfigSNICheckDefaultsAndOverride(t *testing.T) {
	t.Setenv("PROXY_URL", "http://127.0.0.1:7890")
	t.Setenv("HTML_BASE_URL", "http://127.0.0.1:8081")
	t.Setenv("PORT", "8080")
	t.Setenv("LOG_LEVEL", "INFO")

	t.Setenv("SNI_CHECK", "")
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !config.SNICheck {
		t.Fatal("SNI_CHECK should default to true")
	}

	t.Setenv("SNI_CHECK", "false")
	config, err = LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.SNICheck {
		t.Fatal("SNI_CHECK=false should disable explicit SNI verification")
	}
}
