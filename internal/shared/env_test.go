// Copyright 2026 CruxStack
// SPDX-License-Identifier: Apache-2.0

package shared

import (
	"os"
	"path/filepath"
	"testing"
)

// setEnv sets each key, registering the original value for restore so
// variables SetupEnvMapping sets don't leak into other tests.
func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range []string{"STORAGE_DIR", "GITHUB_APP_ID", "GITHUB_APP_IDS", "KMS_KEY", "KMS_KEYS", "GITHUB_APP_PRIVATE_KEY", "APP_SECRET_CERTIFICATE_ENV_VAR"} {
		t.Setenv(k, env[k])
	}
}

func TestSetupEnvMappingPluralNames(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want map[string]string
	}{
		{
			name: "copies singular names",
			env:  map[string]string{"GITHUB_APP_ID": "123", "KMS_KEY": "projects/p/key"},
			want: map[string]string{"GITHUB_APP_IDS": "123", "KMS_KEYS": "projects/p/key"},
		},
		{
			name: "keeps plural names",
			env:  map[string]string{"GITHUB_APP_ID": "123", "GITHUB_APP_IDS": "456", "KMS_KEY": "old", "KMS_KEYS": "new"},
			want: map[string]string{"GITHUB_APP_IDS": "456", "KMS_KEYS": "new"},
		},
		{
			name: "leaves plural names unset",
			env:  map[string]string{},
			want: map[string]string{"GITHUB_APP_IDS": "", "KMS_KEYS": ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t, tt.env)
			SetupEnvMapping()
			for k, want := range tt.want {
				if got := os.Getenv(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
		})
	}
}

func TestSetupEnvMappingEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("GITHUB_APP_ID=123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setEnv(t, map[string]string{"STORAGE_DIR": path})

	SetupEnvMapping()

	if got := os.Getenv("GITHUB_APP_IDS"); got != "123" {
		t.Errorf("GITHUB_APP_IDS = %q, want %q", got, "123")
	}
}
