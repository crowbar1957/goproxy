package main

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

type SNIMode uint8

const (
	SNIDefault SNIMode = iota
	SNIDisabled
	SNICustom
)

type RoutePolicy struct {
	UseProxy   bool
	SNIMode    SNIMode
	SNIDomain  string
	PathPrefix string
}

type ParsedRoute struct {
	Target *url.URL
	Policy RoutePolicy
}

// ParseRequestRoute parses known control prefixes and the target URL in the remaining path.
// recognized is false only for paths that should fall back to the local landing page.
func ParseRequestRoute(path string) (route ParsedRoute, recognized bool, err error) {
	raw := strings.TrimPrefix(path, "/")
	policy := RoutePolicy{UseProxy: true}
	targetRaw := raw
	customPrefix := false

	switch {
	case strings.HasPrefix(raw, "PROXY/NOSNI/"):
		recognized = true
		policy.UseProxy, policy.SNIMode = true, SNIDisabled
		policy.PathPrefix = "PROXY/NOSNI/"
		targetRaw = strings.TrimPrefix(raw, "PROXY/NOSNI/")
	case strings.HasPrefix(raw, "PROXY/SNI/"):
		recognized, customPrefix = true, true
		policy.UseProxy, policy.SNIMode = true, SNICustom
		targetRaw = strings.TrimPrefix(raw, "PROXY/SNI/")
		policy.SNIDomain, targetRaw, err = splitAndValidateSNI(targetRaw)
		policy.PathPrefix = "PROXY/SNI/" + policy.SNIDomain + "/"
	case strings.HasPrefix(raw, "PROXY/"):
		recognized = true
		policy.UseProxy = true
		policy.PathPrefix = "PROXY/"
		targetRaw = strings.TrimPrefix(raw, "PROXY/")
	case strings.HasPrefix(raw, "NOSNI/"):
		recognized = true
		policy.UseProxy, policy.SNIMode = false, SNIDisabled
		policy.PathPrefix = "NOSNI/"
		targetRaw = strings.TrimPrefix(raw, "NOSNI/")
	case strings.HasPrefix(raw, "SNI/"):
		recognized, customPrefix = true, true
		policy.UseProxy, policy.SNIMode = false, SNICustom
		targetRaw = strings.TrimPrefix(raw, "SNI/")
		policy.SNIDomain, targetRaw, err = splitAndValidateSNI(targetRaw)
		policy.PathPrefix = "SNI/" + policy.SNIDomain + "/"
	}
	if err != nil {
		return ParsedRoute{}, true, err
	}
	if !recognized {
		policy = RoutePolicy{UseProxy: true}
	}

	target, err := parseTargetURL(targetRaw)
	if err != nil {
		if recognized || customPrefix {
			return ParsedRoute{}, true, err
		}
		return ParsedRoute{}, false, nil
	}
	return ParsedRoute{Target: target, Policy: policy}, true, nil
}

func splitAndValidateSNI(value string) (domain string, target string, err error) {
	domain, target, found := strings.Cut(value, "/")
	if !found || target == "" {
		return "", "", fmt.Errorf("SNI 路径必须包含域名和目标 URL")
	}
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	if err := validateSNIDomain(domain); err != nil {
		return "", "", err
	}
	return domain, target, nil
}

func validateSNIDomain(domain string) error {
	if domain == "" || len(domain) > 253 || net.ParseIP(domain) != nil {
		return fmt.Errorf("SNI 域名无效: %s", domain)
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("SNI 域名无效: %s", domain)
		}
		for _, char := range label {
			if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '-' {
				return fmt.Errorf("SNI 域名无效: %s", domain)
			}
		}
	}
	return nil
}

func parseTargetURL(raw string) (*url.URL, error) {
	if strings.HasPrefix(raw, "http:/") && !strings.HasPrefix(raw, "http://") {
		raw = "http://" + strings.TrimPrefix(raw, "http:/")
	} else if strings.HasPrefix(raw, "https:/") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + strings.TrimPrefix(raw, "https:/")
	}

	target, err := url.Parse(raw)
	if err != nil || target.Host == "" || target.Hostname() == "" {
		return nil, fmt.Errorf("目标 URL 无效: %s", raw)
	}
	target.Scheme = strings.ToLower(target.Scheme)
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("目标 URL 协议无效: %s", target.Scheme)
	}
	if strings.HasSuffix(target.Host, ":") {
		return nil, fmt.Errorf("目标 URL 端口无效: %s", target.Host)
	}
	if port := target.Port(); port != "" {
		value, parseErr := strconv.Atoi(port)
		if parseErr != nil || value < 1 || value > 65535 {
			return nil, fmt.Errorf("目标 URL 端口无效: %s", port)
		}
	}
	return target, nil
}
