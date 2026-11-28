package main

import "testing"

func TestParseRequestRoute(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		useProxy   bool
		sniMode    SNIMode
		sniDomain  string
		prefix     string
		port       string
	}{
		{name: "legacy defaults to proxy", path: "/https://example.com:8443/a", useProxy: true, sniMode: SNIDefault, port: "8443"},
		{name: "explicit proxy", path: "/PROXY/https://example.com:8443/a", useProxy: true, sniMode: SNIDefault, prefix: "PROXY/", port: "8443"},
		{name: "direct without SNI", path: "/NOSNI/https://example.com:8443/a", useProxy: false, sniMode: SNIDisabled, prefix: "NOSNI/", port: "8443"},
		{name: "direct custom SNI", path: "/SNI/cdn.example.com/https://example.com:8443/a", useProxy: false, sniMode: SNICustom, sniDomain: "cdn.example.com", prefix: "SNI/cdn.example.com/", port: "8443"},
		{name: "proxy without SNI", path: "/PROXY/NOSNI/https://example.com:8443/a", useProxy: true, sniMode: SNIDisabled, prefix: "PROXY/NOSNI/", port: "8443"},
		{name: "proxy custom SNI", path: "/PROXY/SNI/cdn.example.com/https://example.com:8443/a", useProxy: true, sniMode: SNICustom, sniDomain: "cdn.example.com", prefix: "PROXY/SNI/cdn.example.com/", port: "8443"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			route, recognized, err := ParseRequestRoute(test.path)
			if err != nil || !recognized {
				t.Fatalf("ParseRequestRoute() = recognized %t, err %v", recognized, err)
			}
			if route.Policy.UseProxy != test.useProxy || route.Policy.SNIMode != test.sniMode ||
				route.Policy.SNIDomain != test.sniDomain || route.Policy.PathPrefix != test.prefix {
				t.Fatalf("unexpected policy: %+v", route.Policy)
			}
			if route.Target.Port() != test.port {
				t.Fatalf("target port = %q, want %q", route.Target.Port(), test.port)
			}
		})
	}
}

func TestParseRequestRouteRejectsInvalidSNI(t *testing.T) {
	for _, path := range []string{
		"/SNI/not_a_domain/https://example.com/",
		"/PROXY/SNI/-invalid.example/https://example.com/",
		"/SNI/127.0.0.1/https://example.com/",
	} {
		if _, recognized, err := ParseRequestRoute(path); !recognized || err == nil {
			t.Errorf("ParseRequestRoute(%q) = recognized %t, err %v; want an error", path, recognized, err)
		}
	}
}

func TestParseRequestRouteFallsBackForUnrecognizedPath(t *testing.T) {
	if _, recognized, err := ParseRequestRoute("/not-a-target"); recognized || err != nil {
		t.Fatalf("unexpected result: recognized %t, err %v", recognized, err)
	}
}
