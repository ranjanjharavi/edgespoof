package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDoctorExitStatus(t *testing.T) {
	const healthy = "127.0.0.1 localhost\n255.255.255.255 broadcasthost\n::1 localhost\n"

	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{"healthy", healthy, ""},
		{"warnings only", "127.0.0.1 localhost\n", ""},
		{"error", healthy + "300.1.1.1 bad.example\n", "Errors: 1. Warnings: 0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "hosts")
			if err := os.WriteFile(path, []byte(tt.content), 0644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("EDGESPOOF_HOSTS_PATH", path)

			err := run([]string{"doctor"})
			if tt.wantErr == "" && err != nil {
				t.Errorf("run(doctor) error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("run(doctor) error = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}
