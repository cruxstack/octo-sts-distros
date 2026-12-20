// Copyright 2025 CruxStack
// SPDX-License-Identifier: Apache-2.0

// Package installer re-exports the installer package from the ghappsetup library
// and provides octo-sts specific configuration.
package installer

import (
	"context"

	"github.com/cruxstack/github-app-setup-go/configstore"
	"github.com/cruxstack/github-app-setup-go/installer"
)

// Re-export types from the library
type (
	Config               = installer.Config
	Handler              = installer.Handler
	Manifest             = installer.Manifest
	HookAttributes       = installer.HookAttributes
	CredentialsSavedFunc = installer.CredentialsSavedFunc
)

// Re-export constants from the library
const (
	EnvGitHubURL = installer.EnvGitHubURL
	EnvGitHubOrg = installer.EnvGitHubOrg
)

// Re-export functions from the library
var (
	NewConfigFromEnv = installer.NewConfigFromEnv
	New              = installer.New
)

// OctoSTSManifest returns the GitHub App manifest with all permissions required for Octo-STS.
func OctoSTSManifest() Manifest {
	return Manifest{
		Name: "octo-sts",
		URL:  "https://github.com/octo-sts/app",
		DefaultPerms: map[string]string{
			// Repository permissions
			"actions":             "write",
			"administration":      "read",
			"checks":              "write",
			"security_events":     "write", // code_scanning_alerts
			"statuses":            "write",
			"contents":            "write",
			"deployments":         "write",
			"discussions":         "write",
			"environments":        "write",
			"issues":              "write",
			"packages":            "write",
			"pages":               "write",
			"repository_projects": "write",
			"pull_requests":       "write",
			"workflows":           "write",
			// Organization permissions
			"organization_api_insights":   "read",
			"organization_administration": "write",
			"organization_events":         "read",
			"members":                     "write",
			"organization_projects":       "write",
		},
		DefaultEvents: []string{
			"pull_request",
		},
		Public: false,
	}
}

// NewOctoSTSConfig creates an installer config pre-configured for Octo-STS.
// It sets the manifest and branding for Octo-STS.
func NewOctoSTSConfig(store configstore.Store) Config {
	cfg := NewConfigFromEnv()
	cfg.Store = stsDomainStore{Store: store}
	cfg.Manifest = OctoSTSManifest()
	cfg.AppDisplayName = "Octo-STS"
	return cfg
}

// stsDomainStore maps CUSTOM_DOMAIN (set by the installer UI) to STS_DOMAIN
// (used by octo-sts) before delegating to the wrapped Store. The mapping lives
// in Save rather than in OnCredentialsSaved because the installer invokes that
// callback only after the credentials have been persisted.
type stsDomainStore struct {
	configstore.Store
}

func (s stsDomainStore) Save(ctx context.Context, creds *configstore.AppCredentials) error {
	if creds != nil {
		if domain := creds.CustomFields["CUSTOM_DOMAIN"]; domain != "" {
			creds.CustomFields["STS_DOMAIN"] = domain
		}
	}
	return s.Store.Save(ctx, creds)
}

// WrapOnCredentialsSaved wraps an existing OnCredentialsSaved callback to also
// trigger a reload after credentials are saved. This is useful for integrating
// the installer with the ghappsetup.Runtime's reload mechanism.
func WrapOnCredentialsSaved(existing CredentialsSavedFunc, reloadFunc func()) CredentialsSavedFunc {
	return func(ctx context.Context, creds *configstore.AppCredentials) error {
		// Call existing callback first (if any)
		if existing != nil {
			if err := existing(ctx, creds); err != nil {
				return err
			}
		}
		// Trigger reload after credentials are saved
		if reloadFunc != nil {
			reloadFunc()
		}
		return nil
	}
}
