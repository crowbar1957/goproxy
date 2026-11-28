package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

type routeContextKey struct{}

type routeContext struct {
	Route ParsedRoute
}

type transportKey struct {
	useProxy  bool
	sniMode   SNIMode
	sniDomain string
	targetHost string
	checkSNI  bool
}

type transportRouter struct {
	config       Config
	defaultProxy *http.Transport
	socksDialer  proxy.Dialer
	mu           sync.Mutex
	transports   map[transportKey]*http.Transport
}

func newTransportRouter(config Config) (*transportRouter, error) {
	router := &transportRouter{
		config:     config,
		transports: make(map[transportKey]*http.Transport),
	}
	transport := newBaseTransport()
	switch config.ProxyURL.Scheme {
	case "http", "https":
		transport.Proxy = http.ProxyURL(config.ProxyURL)
	case "socks5":
		dialer, err := proxy.FromURL(config.ProxyURL, proxy.Direct)
		if err != nil {
			return nil, fmt.Errorf("创建 SOCKS5 代理拨号器失败: %w", err)
		}
		router.socksDialer = dialer
		transport.DialContext = router.dialSOCKS
	default:
		return nil, fmt.Errorf("不支持的代理协议: %s", config.ProxyURL.Scheme)
	}
	router.defaultProxy = transport
	return router, nil
}

func newBaseTransport() *http.Transport {
	return &http.Transport{
		DisableCompression:  true,
		MaxIdleConns:        1000,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
}

func (r *transportRouter) RoundTrip(request *http.Request) (*http.Response, error) {
	info, ok := request.Context().Value(routeContextKey{}).(routeContext)
	if !ok || info.Route.Target == nil {
		return nil, fmt.Errorf("请求缺少路由策略")
	}
	policy := info.Route.Policy
	if policy.UseProxy && policy.SNIMode == SNIDefault {
		return r.defaultProxy.RoundTrip(request)
	}
	transport, err := r.policyTransport(info.Route)
	if err != nil {
		return nil, err
	}
	return transport.RoundTrip(request)
}

func (r *transportRouter) policyTransport(route ParsedRoute) (*http.Transport, error) {
	key := transportKey{
		useProxy:   route.Policy.UseProxy,
		sniMode:    route.Policy.SNIMode,
		sniDomain:  route.Policy.SNIDomain,
		targetHost: route.Target.Hostname(),
		checkSNI:   r.config.SNICheck,
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if transport := r.transports[key]; transport != nil {
		return transport, nil
	}

	transport := newBaseTransport()
	transport.DialContext = r.policyDialContext(route.Policy)
	transport.DialTLSContext = r.policyDialTLSContext(route.Policy, route.Target.Hostname())
	if route.Policy.UseProxy && (r.config.ProxyURL.Scheme == "http" || r.config.ProxyURL.Scheme == "https") {
		transport.Proxy = func(request *http.Request) (*url.URL, error) {
			// HTTPS is tunnelled by DialTLSContext so its TLS settings can be request-specific.
			if request.URL.Scheme == "http" {
				return r.config.ProxyURL, nil
			}
			return nil, nil
		}
	}
	r.transports[key] = transport
	return transport, nil
}

func (r *transportRouter) dialSOCKS(ctx context.Context, network, address string) (net.Conn, error) {
	if contextDialer, ok := r.socksDialer.(proxy.ContextDialer); ok {
		return contextDialer.DialContext(ctx, network, address)
	}
	return r.socksDialer.Dial(network, address)
}

func (r *transportRouter) policyDialContext(policy RoutePolicy) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if policy.UseProxy && r.config.ProxyURL.Scheme == "socks5" {
			return r.dialSOCKS(ctx, network, address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
}

func (r *transportRouter) policyDialTLSContext(policy RoutePolicy, targetHost string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		var connection net.Conn
		var err error
		switch {
		case !policy.UseProxy:
			connection, err = (&net.Dialer{}).DialContext(ctx, network, address)
		case r.config.ProxyURL.Scheme == "socks5":
			connection, err = r.dialSOCKS(ctx, network, address)
		case r.config.ProxyURL.Scheme == "http" || r.config.ProxyURL.Scheme == "https":
			connection, err = r.connectHTTPProxy(ctx, address)
		default:
			err = fmt.Errorf("不支持的代理协议: %s", r.config.ProxyURL.Scheme)
		}
		if err != nil {
			return nil, err
		}

		tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
		switch policy.SNIMode {
		case SNIDefault:
			tlsConfig.ServerName = targetHost
		case SNIDisabled:
			tlsConfig.ServerName = ""
		case SNICustom:
			tlsConfig.ServerName = policy.SNIDomain
		}

		if policy.SNIMode != SNIDefault {
			// Explicit SNI modes use a separate verifier so the verified name remains the target host.
			tlsConfig.InsecureSkipVerify = true // Verification is performed below when SNI_CHECK is enabled.
			if r.config.SNICheck {
				tlsConfig.VerifyConnection = func(state tls.ConnectionState) error {
					return verifyPeerForHost(state, targetHost)
				}
			}
		}

		tlsConnection := tls.Client(connection, tlsConfig)
		if err := tlsConnection.HandshakeContext(ctx); err != nil {
			_ = connection.Close()
			return nil, err
		}
		return tlsConnection, nil
	}
}

func (r *transportRouter) connectHTTPProxy(ctx context.Context, targetAddress string) (net.Conn, error) {
	proxyURL := r.config.ProxyURL
	connection, err := (&net.Dialer{}).DialContext(ctx, "tcp", proxyURL.Host)
	if err != nil {
		return nil, err
	}
	if proxyURL.Scheme == "https" {
		proxyTLS := tls.Client(connection, &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: proxyURL.Hostname(),
		})
		if err := proxyTLS.HandshakeContext(ctx); err != nil {
			_ = connection.Close()
			return nil, err
		}
		connection = proxyTLS
	}

	connectRequest := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: targetAddress},
		Host:   targetAddress,
		Header: make(http.Header),
	}
	if proxyURL.User != nil {
		password, _ := proxyURL.User.Password()
		connectRequest.Header.Set("Proxy-Authorization", "Basic "+basicAuth(proxyURL.User.Username(), password))
	}
	if err := connectRequest.Write(connection); err != nil {
		_ = connection.Close()
		return nil, err
	}

	reader := bufio.NewReader(connection)
	response, err := http.ReadResponse(reader, connectRequest)
	if err != nil {
		_ = connection.Close()
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		_ = connection.Close()
		return nil, fmt.Errorf("上游代理 CONNECT 失败: %s", response.Status)
	}
	_ = response.Body.Close()
	if reader.Buffered() > 0 {
		connection = &bufferedConn{Conn: connection, reader: reader}
	}
	return connection, nil
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(data []byte) (int, error) {
	return c.reader.Read(data)
}

func basicAuth(username, password string) string {
	return base64String(username + ":" + password)
}

func verifyPeerForHost(state tls.ConnectionState, hostname string) error {
	if len(state.PeerCertificates) == 0 {
		return fmt.Errorf("TLS 服务端未提供证书")
	}
	intermediates := x509.NewCertPool()
	for _, certificate := range state.PeerCertificates[1:] {
		intermediates.AddCert(certificate)
	}
	_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{
		DNSName:       hostname,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	return err
}

var _ io.ReadWriteCloser = (*bufferedConn)(nil)
