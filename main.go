package main

import (
	"log"
	"net/http"
)

func main() {
	if err := Run(); err != nil {
		log.Fatal(err)
	}
}

func Run() error {
	config, err := LoadConfig()
	if err != nil {
		return err
	}

	logger := NewLogger(config.LogLevel)
	server, err := NewProxyServer(config, logger)
	if err != nil {
		return err
	}

	address := "0.0.0.0:" + config.Port
	logger.Info("启动地址: %s", address)
	logger.Info("上游代理: %s", config.ProxyRaw)
	logger.Info("HTML 改写地址: %s", config.HTMLBaseURL)
	logger.Info("SNI 证书检查: %t", config.SNICheck)
	return http.ListenAndServe(address, server.Handler())
}
