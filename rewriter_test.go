package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestRewriteKeepsRoutePolicyAndTargetPort(t *testing.T) {
	target, err := url.Parse("https://www.example.com:8443/page/index.html")
	if err != nil {
		t.Fatal(err)
	}
	rewriter := NewRewriter("http://proxy.local:8080")
	policy := RoutePolicy{UseProxy: true, SNIMode: SNIDisabled, PathPrefix: "PROXY/NOSNI/"}
	got := string(rewriter.Rewrite([]byte(`<a href="/asset.css"><img src="https://example.com:9443/image.png">`), target, policy, true))
	for _, expected := range []string{
		`http://proxy.local:8080/PROXY/NOSNI/https://www.example.com:8443/asset.css`,
		`http://proxy.local:8080/PROXY/NOSNI/https://example.com:9443/image.png`,
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("rewritten HTML %q does not contain %q", got, expected)
		}
	}
}

func TestRewriteCSSKeepsCustomSNIPolicy(t *testing.T) {
	target, err := url.Parse("https://www.example.com:8443/styles/site.css")
	if err != nil {
		t.Fatal(err)
	}
	rewriter := NewRewriter("http://proxy.local")
	policy := RoutePolicy{UseProxy: false, SNIMode: SNICustom, SNIDomain: "cdn.example.com", PathPrefix: "SNI/cdn.example.com/"}
	got := string(rewriter.Rewrite([]byte(`a{background:url('/img/bg.png')}`), target, policy, false))
	expected := `http://proxy.local/SNI/cdn.example.com/https://www.example.com:8443/img/bg.png`
	if !strings.Contains(got, expected) {
		t.Fatalf("rewritten CSS %q does not contain %q", got, expected)
	}
}
