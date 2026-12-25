package common

import (
	"net"
	"testing"
)

func TestIsChinaIP(t *testing.T) {
	tests := []struct {
		ip   string
		want bool
	}{
		{"223.5.5.5", true},
		{"114.114.114.114", true},
		{"2400:3200::1", true},
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"2001:4860:4860::8888", false},
		{"127.0.0.1", false},
		{"192.168.1.1", false},
	}
	for _, tt := range tests {
		ip := net.ParseIP(tt.ip)
		if got := IsChinaIP(ip); got != tt.want {
			t.Errorf("IsChinaIP(%s) = %v, want %v", tt.ip, got, tt.want)
		}
		if got := IsChinaIPString(tt.ip); got != tt.want {
			t.Errorf("IsChinaIPString(%s) = %v, want %v", tt.ip, got, tt.want)
		}
	}
}

func TestIsChinaIPInvalidInput(t *testing.T) {
	if IsChinaIP(nil) {
		t.Fatal("nil IP must not be treated as China")
	}
	if IsChinaIPString("") || IsChinaIPString("not-an-ip") {
		t.Fatal("invalid IP strings must not be treated as China")
	}
}

func TestIsNonPublicIP(t *testing.T) {
	tests := []struct {
		ip   string
		want bool
	}{
		{"127.0.0.1", true},
		{"10.0.0.1", true},
		{"192.168.1.1", true},
		{"100.64.0.1", true},
		{"::1", true},
		{"fc00::1", true},
		{"223.5.5.5", false},
		{"8.8.8.8", false},
	}
	for _, tt := range tests {
		if got := IsNonPublicIP(net.ParseIP(tt.ip)); got != tt.want {
			t.Errorf("IsNonPublicIP(%s) = %v, want %v", tt.ip, got, tt.want)
		}
	}
	if !IsNonPublicIP(nil) {
		t.Fatal("nil IP must be treated as non-public")
	}
}
