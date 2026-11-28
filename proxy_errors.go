package main

import (
	"crypto/x509"
	"errors"
	"io"
	"net"
	"syscall"
)

type proxyConnectError struct {
	status string
}

func (e *proxyConnectError) Error() string {
	return "upstream CONNECT failed: " + e.status
}

func friendlyProxyError(err error) string {
	var connectErr *proxyConnectError
	if errors.As(err, &connectErr) {
		return "上游代理未能建立 CONNECT 隧道（" + connectErr.status + "），请检查代理状态及认证配置"
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "域名无法解析，请检查目标域名或 DNS 配置"
	}

	var unknownAuthority x509.UnknownAuthorityError
	if errors.As(err, &unknownAuthority) {
		return "目标站点证书不受信任，请检查证书链或 SNI_CHECK 配置"
	}
	var hostnameErr x509.HostnameError
	if errors.As(err, &hostnameErr) {
		return "目标站点证书与目标域名不匹配，请检查目标地址和 SNI 配置"
	}
	var invalidCertErr x509.CertificateInvalidError
	if errors.As(err, &invalidCertErr) {
		return "目标站点证书无效或已过期，请检查证书状态"
	}

	var networkErr net.Error
	if errors.As(err, &networkErr) && networkErr.Timeout() {
		return "连接目标或上游代理超时，请检查网络状况后重试"
	}

	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "连接被拒绝，请检查目标地址、端口或上游代理状态"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "目标网络不可达，请检查网络路由或代理配置"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "连接被远端重置或关闭，请检查目标服务或上游代理后重试"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "远端提前关闭了连接（EOF），请检查目标服务或上游代理后重试"
	default:
		return "请求未能完成，请检查目标地址、上游代理和网络连接"
	}
}
