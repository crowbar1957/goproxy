package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"os"
	"strings"
)

type ProxyServer struct {
	logger       *Logger
	rewriter     *Rewriter
	transport    *transportRouter
	reverseProxy *httputil.ReverseProxy
	defaultIndex []byte
}

func NewProxyServer(config Config, logger *Logger) (*ProxyServer, error) {
	transport, err := newTransportRouter(config)
	if err != nil {
		return nil, err
	}
	server := &ProxyServer{
		logger:    logger,
		rewriter:  NewRewriter(config.HTMLBaseURL),
		transport: transport,
	}
	server.loadDefaultIndex("index.html")
	server.reverseProxy = &httputil.ReverseProxy{
		Director:       server.directRequest,
		Transport:      transport,
		ModifyResponse: server.modifyResponse,
		ErrorHandler:   server.handleProxyError,
	}
	return server, nil
}

func (s *ProxyServer) loadDefaultIndex(path string) {
	content, err := os.ReadFile(path)
	if err == nil {
		s.defaultIndex = content
		s.logger.Info("已加载默认首页: %s", path)
		return
	}
	if !os.IsNotExist(err) {
		s.logger.Error("读取默认首页 %s 失败: %v", path, err)
	}
}

func (s *ProxyServer) Handler() http.Handler {
	var handler http.Handler = http.HandlerFunc(s.serveHTTP)
	handler = s.loggingMiddleware(handler)
	return s.recoverMiddleware(handler)
}

func (s *ProxyServer) serveHTTP(writer http.ResponseWriter, request *http.Request) {
	route, recognized, err := ParseRequestRoute(request.URL.Path)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if !recognized {
		s.serveDefaultIndex(writer, request)
		return
	}
	route.Target.RawQuery = request.URL.RawQuery
	route.Target.ForceQuery = request.URL.ForceQuery
	request = request.WithContext(withRouteContext(request, route))
	s.reverseProxy.ServeHTTP(writer, request)
}

func (s *ProxyServer) directRequest(request *http.Request) {
	info, ok := request.Context().Value(routeContextKey{}).(routeContext)
	if !ok || info.Route.Target == nil {
		s.logger.Error("请求缺少有效路由信息")
		return
	}
	target := *info.Route.Target
	request.Header.Set("Accept-Encoding", "gzip, deflate")
	request.URL.Scheme = target.Scheme
	request.URL.Host = target.Host
	request.URL.Path = target.Path
	request.URL.RawPath = target.RawPath
	request.URL.RawQuery = target.RawQuery
	request.URL.ForceQuery = target.ForceQuery
	request.URL.Fragment = ""
	request.Host = target.Host
}

func (s *ProxyServer) serveDefaultIndex(writer http.ResponseWriter, request *http.Request) {
	if s.defaultIndex == nil {
		http.Error(writer, "请在路径中指定目标 URL，例如 /http://example.com", http.StatusBadRequest)
		return
	}
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.Header().Set("Content-Length", fmt.Sprint(len(s.defaultIndex)))
	writer.WriteHeader(http.StatusOK)
	if request.Method != http.MethodHead {
		_, _ = writer.Write(s.defaultIndex)
	}
}

func (s *ProxyServer) modifyResponse(response *http.Response) error {
	if response.StatusCode == http.StatusNotModified || !isRewritableResponse(response) {
		return nil
	}
	info, ok := response.Request.Context().Value(routeContextKey{}).(routeContext)
	if !ok || info.Route.Target == nil {
		return nil
	}
	target := info.Route.Target.String()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("读取响应体失败 [%s]: %w", target, err)
	}
	if err := response.Body.Close(); err != nil {
		s.logger.Debug("关闭响应体失败 [%s]: %v", target, err)
	}
	body, err = decompress(body, response.Header.Get("Content-Encoding"))
	if err != nil {
		return fmt.Errorf("解压响应体失败 [%s]: %w", target, err)
	}

	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	markup := isMarkupContentType(contentType)
	rewritten := s.rewriter.Rewrite(body, info.Route.Target, info.Route.Policy, markup)
	s.logger.Debug("改写 %s: %d -> %d bytes", target, len(body), len(rewritten))
	setResponseBody(response, rewritten)
	return nil
}

func isRewritableResponse(response *http.Response) bool {
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	if isMarkupContentType(contentType) || strings.Contains(contentType, "text/css") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(response.Request.URL.Path), ".css")
}

func isMarkupContentType(contentType string) bool {
	contentType = strings.ToLower(contentType)
	return strings.Contains(contentType, "html") || strings.Contains(contentType, "xml")
}

func setResponseBody(response *http.Response, body []byte) {
	response.Header.Del("Content-Encoding")
	response.Header.Set("Content-Length", fmt.Sprint(len(body)))
	response.ContentLength = int64(len(body))
	response.Body = io.NopCloser(bytes.NewReader(body))
}

func decompress(body []byte, encoding string) ([]byte, error) {
	var reader io.ReadCloser
	var err error
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "", "identity":
		return body, nil
	case "gzip":
		reader, err = gzip.NewReader(bytes.NewReader(body))
	case "deflate", "zlib":
		reader, err = zlib.NewReader(bytes.NewReader(body))
	default:
		return body, nil
	}
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

func (s *ProxyServer) handleProxyError(writer http.ResponseWriter, request *http.Request, err error) {
	s.logger.Error("代理错误 [%s %s]: %v", request.Method, request.URL.Path, err)
	http.Error(writer, "代理错误: "+friendlyProxyError(err), http.StatusBadGateway)
}

func (s *ProxyServer) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		s.logger.Info("请求: %s %s", request.Method, request.URL.Path)
		next.ServeHTTP(writer, request)
	})
}

func (s *ProxyServer) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("请求处理 panic [%s]: %v", request.URL.Path, recovered)
				http.Error(writer, fmt.Sprintf("内部错误: %v", recovered), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(writer, request)
	})
}
