package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ProxyURL    *url.URL
	ProxyRaw    string
	HTMLBaseURL string
	Port        string
	LogLevel    LogLevel
	SNICheck    bool
}

func LoadConfig() (Config, error) {
	proxyRaw := strings.TrimSpace(os.Getenv("PROXY_URL"))
	if proxyRaw == "" {
		return Config{}, errors.New("未配置代理地址，请通过 PROXY_URL 环境变量配置")
	}
	proxyURL, err := url.Parse(proxyRaw)
	if err != nil || proxyURL.Host == "" {
		return Config{}, fmt.Errorf("代理地址无效: %s", proxyRaw)
	}
	switch strings.ToLower(proxyURL.Scheme) {
	case "http", "https", "socks5":
	default:
		return Config{}, fmt.Errorf("不支持的代理协议: %s（仅支持 http、https、socks5）", proxyURL.Scheme)
	}
	proxyURL.Scheme = strings.ToLower(proxyURL.Scheme)

	htmlBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("HTML_BASE_URL")), "/")
	if htmlBaseURL == "" {
		return Config{}, errors.New("未配置 HTML 改写地址，请通过 HTML_BASE_URL 环境变量配置")
	}
	baseURL, err := url.Parse(htmlBaseURL)
	if err != nil || baseURL.Scheme == "" || baseURL.Host == "" ||
		(baseURL.Scheme != "http" && baseURL.Scheme != "https") {
		return Config{}, fmt.Errorf("HTML 改写地址无效: %s", htmlBaseURL)
	}

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	sniCheck := true
	if value := strings.TrimSpace(os.Getenv("SNI_CHECK")); value != "" {
		sniCheck, err = strconv.ParseBool(value)
		if err != nil {
			return Config{}, fmt.Errorf("SNI_CHECK 取值无效: %s（请使用 true 或 false）", value)
		}
	}

	return Config{
		ProxyURL:    proxyURL,
		ProxyRaw:    proxyRaw,
		HTMLBaseURL: htmlBaseURL,
		Port:        port,
		LogLevel:    ParseLogLevel(os.Getenv("LOG_LEVEL")),
		SNICheck:    sniCheck,
	}, nil
}
