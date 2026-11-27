package domain

import "testing"

func TestFormatServerTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		host string
		ip   string
		want string
	}{
		{name: "name and ip", host: "SRV-01", ip: "10.0.0.5", want: "[SRV-01 | 10.0.0.5]"},
		{name: "name only", host: "SRV-01", ip: "", want: "[SRV-01]"},
		{name: "ip only", host: "", ip: "10.0.0.5", want: "[10.0.0.5]"},
		{name: "both empty", host: "", ip: "", want: "[unknown]"},
		{name: "trims spaces", host: " SRV-02 ", ip: " 192.168.1.2 ", want: "[SRV-02 | 192.168.1.2]"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			id := ServerIdentity{Name: tc.host, IP: tc.ip}
			if got := id.Tag(); got != tc.want {
				t.Errorf("ServerIdentity{%q, %q}.Tag() = %q, want %q", tc.host, tc.ip, got, tc.want)
			}
		})
	}
}
