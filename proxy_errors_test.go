package main

import (
	"crypto/x509"
	"errors"
	"io"
	"net"
	"syscall"
	"testing"
)

func TestFriendlyProxyError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "DNS lookup failure",
			err:  &net.DNSError{Err: "no such host", Name: "missing.example", IsNotFound: true},
			want: "域名无法解析",
		},
		{
			name: "connection refused",
			err:  &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED},
			want: "连接被拒绝",
		},
		{
			name: "EOF",
			err:  io.EOF,
			want: "远端提前关闭了连接（EOF）",
		},
		{
			name: "untrusted certificate",
			err:  x509.UnknownAuthorityError{Cert: &x509.Certificate{}},
			want: "目标站点证书不受信任",
		},
		{
			name: "CONNECT rejected",
			err:  &proxyConnectError{status: "407 Proxy Authentication Required"},
			want: "上游代理未能建立 CONNECT 隧道（407 Proxy Authentication Required）",
		},
		{
			name: "unknown error",
			err:  errors.New("unexpected failure"),
			want: "请求未能完成",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := friendlyProxyError(test.err); got != test.want {
				t.Errorf("friendlyProxyError() = %q, want %q", got, test.want)
			}
		})
	}
}
