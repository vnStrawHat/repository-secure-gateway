package main

import (
	"testing"

	"rsg/internal/platform/config"
)

func TestScanAddress(t *testing.T) {
	for _, c := range []struct {
		listen, cert, host string
		insecure           bool
	}{
		{":8080", "", "127.0.0.1:8080", false},
		{"0.0.0.0:8080", "", "127.0.0.1:8080", false},
		{"[::]:8080", "", "127.0.0.1:8080", false},
		{"127.0.0.1:9000", "", "127.0.0.1:9000", false},
		{"localhost:9000", "", "localhost:9000", false},
		{"10.1.2.3:8080", "", "10.1.2.3:8080", true},
		{":8443", "c.pem", "127.0.0.1:8443", true},
	} {
		cfg := config.Config{Listen: c.listen}
		cfg.TLS.Cert = c.cert
		if host, insecure := scanAddress(cfg); host != c.host || insecure != c.insecure {
			t.Errorf("%s: %s %v", c.listen, host, insecure)
		}
	}
}
