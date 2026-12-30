package api

import (
	"net"
	"testing"
)

func TestIsPublicIP(t *testing.T) {
	public := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"}
	blocked := []string{
		"127.0.0.1", "::1",
		"10.0.0.1", "172.16.0.1", "192.168.1.1", "fc00::1",
		"169.254.169.254", "fe80::1",
		"0.0.0.0",
		"100.64.0.1", "198.18.0.1",
		"224.0.0.1", "ff02::1",
	}
	for _, s := range public {
		if !isPublicIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be public", s)
		}
	}
	for _, s := range blocked {
		if isPublicIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be blocked", s)
		}
	}
	if isPublicIP(nil) {
		t.Error("expected nil to be blocked")
	}
}

func TestValidateOutboundURL(t *testing.T) {
	ok := []string{"http://example.com/a.jpg", "https://cdn.example.com:8443/x?y=1"}
	for _, s := range ok {
		if _, err := validateOutboundURL(s); err != nil {
			t.Errorf("expected %s valid, got %v", s, err)
		}
	}
	bad := []string{"file:///etc/passwd", "ftp://example.com/x", "javascript:alert(1)", "http:///nohost", "not a url"}
	for _, s := range bad {
		if _, err := validateOutboundURL(s); err == nil {
			t.Errorf("expected %s invalid", s)
		}
	}
}

func TestValidID(t *testing.T) {
	for _, s := range []string{"123", "jm123", "abc_DEF-01"} {
		if !validID(s) {
			t.Errorf("expected %q valid", s)
		}
	}
	for _, s := range []string{"", "../x", "a/b", "a b", "a.b", "..", "a\\b"} {
		if validID(s) {
			t.Errorf("expected %q invalid", s)
		}
	}
}

func TestNormalizeFormat(t *testing.T) {
	cases := map[string]string{"": "jpg", "JPG": "jpg", "jpeg": "jpeg", "png": "png", "webp": "webp"}
	for in, want := range cases {
		got, ok := normalizeFormat(in)
		if !ok || got != want {
			t.Errorf("normalizeFormat(%q) = %q,%v want %q,true", in, got, ok, want)
		}
	}
	for _, in := range []string{"gif", "jpg/../../x", "exe"} {
		if _, ok := normalizeFormat(in); ok {
			t.Errorf("expected %q rejected", in)
		}
	}
}

func TestIsWithin(t *testing.T) {
	if !isWithin("/data/downloads", "/data/downloads/foo_123") {
		t.Error("expected child to be within base")
	}
	for _, target := range []string{"/data/downloads", "/data/downloads2/x", "/data/downloads/../etc", "/etc/passwd"} {
		if isWithin("/data/downloads", target) {
			t.Errorf("expected %q outside base", target)
		}
	}
}

func TestSanitizeFilename(t *testing.T) {
	if got := sanitizeFilename(`a/b\c:d*e?f"g<h>i|j`); got != "a_b_c_d_e_f_g_h_i_j" {
		t.Errorf("unexpected sanitize result: %q", got)
	}
	if got := sanitizeFilename(" .. "); got != "" {
		t.Errorf("expected empty for dot-only name, got %q", got)
	}
	if got := sanitizeFilename("漫画\x00名"); got != "漫画名" {
		t.Errorf("control char not stripped: %q", got)
	}
}
