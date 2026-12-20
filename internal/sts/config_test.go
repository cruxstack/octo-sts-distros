// Copyright 2026 CruxStack
// SPDX-License-Identifier: Apache-2.0

package sts

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/chainguard-dev/clog/slogtest"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-github/v88/github"
	envConfig "github.com/octo-sts/app/pkg/envconfig"
	"github.com/octo-sts/app/pkg/octosts"
	"github.com/octo-sts/app/pkg/provider"

	"github.com/cruxstack/octo-sts-distros/internal/shared"
)

const testIssuer = "https://token.actions.githubusercontent.com"

func newTestToken(t *testing.T) string {
	t.Helper()
	return newTestTokens(t, "octosts")[0]
}

// newTestTokens signs one token per audience with a single key, since the
// test issuer trusts only the most recently registered key.
func newTestTokens(t *testing.T, audiences ...string) []string {
	t.Helper()

	pk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("cannot generate RSA key %v", err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: pk}, nil)
	if err != nil {
		t.Fatalf("jose.NewSigner() = %v", err)
	}
	tokens := make([]string, 0, len(audiences))
	for _, aud := range audiences {
		token, err := josejwt.Signed(signer).Claims(josejwt.Claims{
			Subject:  "foo",
			Issuer:   testIssuer,
			Audience: josejwt.Audience{aud},
			Expiry:   josejwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
		}).Serialize()
		if err != nil {
			t.Fatalf("CompactSerialize failed: %v", err)
		}
		tokens = append(tokens, token)
	}
	provider.AddTestKeySetVerifier(t, testIssuer, &oidc.StaticKeySet{
		PublicKeys: []crypto.PublicKey{pk.Public()},
	})
	return tokens
}

func doExchange(t *testing.T, s *STS, token string, req ExchangeRequest) shared.Response {
	t.Helper()

	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return s.HandleRequest(slogtest.Context(t), shared.Request{
		Type:   shared.RequestTypeHTTP,
		Method: http.MethodPost,
		Path:   "/",
		Headers: shared.NormalizeHeaders(map[string]string{
			"Authorization": "Bearer " + token,
			"Content-Type":  "application/json",
		}),
		Body: body,
	})
}

func tokenOptions(t *testing.T, resp shared.Response) *github.InstallationTokenOptions {
	t.Helper()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HandleRequest failed: status=%d, body=%s", resp.StatusCode, string(resp.Body))
	}
	var exchangeResp ExchangeResponse
	if err := json.Unmarshal(resp.Body, &exchangeResp); err != nil {
		t.Fatalf("Unmarshal response failed: %v", err)
	}
	b, err := base64.StdEncoding.DecodeString(exchangeResp.Token)
	if err != nil {
		t.Fatalf("DecodeString failed: %v", err)
	}
	got := new(github.InstallationTokenOptions)
	if err := json.Unmarshal(b, got); err != nil {
		t.Fatalf("Unmarshal token options failed: %v", err)
	}
	return got
}

func TestExchangePolicyLocation(t *testing.T) {
	atr := newGitHubClient(t, newFakeGitHub())
	token := newTestToken(t)

	s, err := New(atr, Config{
		Domain:        "octosts",
		OrgPolicyRepo: "policy-repo",
		PolicyDir:     "policies/",
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}

	for _, tc := range []struct {
		name       string
		req        ExchangeRequest
		wantStatus int
		want       *github.InstallationTokenOptions
	}{{
		name:       "org scope reads the org policy repo and scopes by repository ID",
		req:        ExchangeRequest{Identity: "ids", Scope: "org"},
		wantStatus: http.StatusOK,
		want: &github.InstallationTokenOptions{
			RepositoryIDs: []int64{42},
			Permissions:   &github.InstallationPermissions{Contents: github.Ptr("write")},
		},
	}, {
		name:       "repo scope reads the policy dir in that repo",
		req:        ExchangeRequest{Identity: "bar", Scope: "org/repo"},
		wantStatus: http.StatusOK,
		want: &github.InstallationTokenOptions{
			Repositories: []string{"repo"},
			Permissions:  &github.InstallationPermissions{Contents: github.Ptr("read")},
		},
	}, {
		name:       "default policy dir is not read",
		req:        ExchangeRequest{Identity: "foo", Scope: "org/repo"},
		wantStatus: http.StatusNotFound,
	}, {
		name:       "default org policy repo is not read",
		req:        ExchangeRequest{Identity: "foo", Scope: "org"},
		wantStatus: http.StatusNotFound,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			resp := doExchange(t, s, token, tc.req)
			if tc.want == nil {
				if resp.StatusCode != tc.wantStatus {
					t.Fatalf("status = %d, want %d, body = %s", resp.StatusCode, tc.wantStatus, string(resp.Body))
				}
				return
			}
			if diff := cmp.Diff(tc.want, tokenOptions(t, resp)); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestExchangeAppPin(t *testing.T) {
	atr := newGitHubClient(t, newFakeGitHub())
	token := newTestToken(t)

	for _, tc := range []struct {
		name       string
		require    bool
		identity   string
		wantStatus int
	}{
		{name: "pinned to this app", identity: "pinned", wantStatus: http.StatusOK},
		{name: "pinned to another app", identity: "pinned-other", wantStatus: http.StatusForbidden},
		{name: "unpinned", identity: "unpinned", wantStatus: http.StatusOK},
		{name: "pin required, pinned to this app", require: true, identity: "pinned", wantStatus: http.StatusOK},
		{name: "pin required, unpinned", require: true, identity: "unpinned", wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := New(atr, Config{
				Domain:        "octosts",
				OrgPolicyRepo: "policy-repo",
				PolicyDir:     "policies",
				AppID:         1234,
				AppSlug:       "octo-sts-test",
				RequireAppPin: tc.require,
			})
			if err != nil {
				t.Fatalf("New() = %v", err)
			}
			resp := doExchange(t, s, token, ExchangeRequest{Identity: tc.identity, Scope: "org"})
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d, body = %s", resp.StatusCode, tc.wantStatus, string(resp.Body))
			}
		})
	}
}

func TestExchangeRejectsBeforePolicyLookup(t *testing.T) {
	atr := newGitHubClient(t, newFakeGitHub())
	token := newTestToken(t)

	for _, tc := range []struct {
		name    string
		allowed []string
		req     ExchangeRequest
	}{
		{name: "nested identity", req: ExchangeRequest{Identity: "sub/foo", Scope: "org/repo"}},
		{name: "traversal identity", req: ExchangeRequest{Identity: "..", Scope: "org/repo"}},
		{name: "issuer not allowed", allowed: []string{"https://issuer.example.com"}, req: ExchangeRequest{Identity: "foo", Scope: "org/repo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := New(atr, Config{Domain: "octosts", AllowedIssuers: tc.allowed})
			if err != nil {
				t.Fatalf("New() = %v", err)
			}
			resp := doExchange(t, s, token, tc.req)
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status = %d, want %d, body = %s", resp.StatusCode, http.StatusBadRequest, string(resp.Body))
			}
		})
	}
}

func TestExchangeAdditionalDomains(t *testing.T) {
	atr := newGitHubClient(t, newFakeGitHub())
	tokens := newTestTokens(t, "sts.example.com", "old.example.com", "other.example.com", "octosts")
	current, old, other, policyAud := tokens[0], tokens[1], tokens[2], tokens[3]

	for _, tc := range []struct {
		name       string
		additional []string
		token      string
		identity   string
		wantStatus int
	}{
		{name: "domain audience", token: current, identity: "domain", wantStatus: http.StatusOK},
		{name: "old audience without additional domains", token: old, identity: "domain", wantStatus: http.StatusForbidden},
		{name: "old audience with additional domains", additional: []string{"old.example.com"}, token: old, identity: "domain", wantStatus: http.StatusOK},
		{name: "domain audience with additional domains", additional: []string{"old.example.com"}, token: current, identity: "domain", wantStatus: http.StatusOK},
		{name: "unlisted audience", additional: []string{"old.example.com"}, token: other, identity: "domain", wantStatus: http.StatusForbidden},
		{name: "policy audience is not widened", additional: []string{"old.example.com"}, token: old, identity: "unpinned", wantStatus: http.StatusForbidden},
		{name: "policy audience still matches", additional: []string{"old.example.com"}, token: policyAud, identity: "unpinned", wantStatus: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := New(atr, Config{
				Domain:            "sts.example.com",
				AdditionalDomains: tc.additional,
				OrgPolicyRepo:     "policy-repo",
				PolicyDir:         "policies",
			})
			if err != nil {
				t.Fatalf("New() = %v", err)
			}
			resp := doExchange(t, s, tc.token, ExchangeRequest{Identity: tc.identity, Scope: "org"})
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d, body = %s", resp.StatusCode, tc.wantStatus, string(resp.Body))
			}
		})
	}
}

func TestNewAdditionalDomains(t *testing.T) {
	atr := newGitHubClient(t, newFakeGitHub())
	s, err := New(atr, Config{
		Domain:            "sts.example.com",
		AdditionalDomains: []string{"", "old.example.com", "sts.example.com", "old.example.com", "api.example.com"},
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	if diff := cmp.Diff([]string{"old.example.com", "api.example.com"}, s.additionalDomains); diff != "" {
		t.Error(diff)
	}
}

func TestCheckAppPin(t *testing.T) {
	s := &STS{appID: 1234, appSlug: "release-bot-prod"}
	strict := &STS{appID: 1234, appSlug: "release-bot-prod", requireAppPin: true}

	for _, tc := range []struct {
		name    string
		sts     *STS
		tp      octosts.TrustPolicy
		wantErr bool
	}{
		{name: "app slug", sts: s, tp: octosts.TrustPolicy{App: "release-bot-prod"}},
		{name: "app id", sts: s, tp: octosts.TrustPolicy{App: "1234"}},
		{name: "other app", sts: s, tp: octosts.TrustPolicy{App: "release-bot"}, wantErr: true},
		{name: "pattern match", sts: s, tp: octosts.TrustPolicy{AppPattern: "release-bot-[a-z]+"}},
		{name: "pattern is anchored", sts: s, tp: octosts.TrustPolicy{AppPattern: "release-bot"}, wantErr: true},
		{name: "pattern alternation is anchored", sts: s, tp: octosts.TrustPolicy{AppPattern: "other|release-bot"}, wantErr: true},
		{name: "unpinned", sts: s, tp: octosts.TrustPolicy{}},
		{name: "unpinned, pin required", sts: strict, tp: octosts.TrustPolicy{}, wantErr: true},
		{name: "pinned, pin required", sts: strict, tp: octosts.TrustPolicy{App: "release-bot-prod"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.sts.checkAppPin(&tc.tp); (err != nil) != tc.wantErr {
				t.Errorf("checkAppPin() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestConfigFromEnv(t *testing.T) {
	atr := newGitHubClient(t, newFakeGitHub())
	base := &envConfig.EnvConfig{AllowedIssuers: []string{testIssuer}}
	app := &envConfig.EnvConfigApp{Domain: "octosts", OrgPolicyRepo: "policy-repo", PolicyDir: "policies"}

	t.Setenv(EnvRequireAppPin, "true")
	t.Setenv(EnvAdditionalDomains, " old.example.com, ,abc123.execute-api.us-east-1.amazonaws.com ")
	got, err := ConfigFromEnv(slogtest.Context(t), atr, 1234, base, app)
	if err != nil {
		t.Fatalf("ConfigFromEnv() = %v", err)
	}
	want := Config{
		Domain:            "octosts",
		AdditionalDomains: []string{"old.example.com", "abc123.execute-api.us-east-1.amazonaws.com"},
		OrgPolicyRepo:     "policy-repo",
		PolicyDir:         "policies",
		AllowedIssuers:    []string{testIssuer},
		AppID:             1234,
		AppSlug:           "octo-sts-test",
		RequireAppPin:     true,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}

	t.Setenv(EnvAdditionalDomains, "")
	got, err = ConfigFromEnv(slogtest.Context(t), atr, 1234, base, app)
	if err != nil {
		t.Fatalf("ConfigFromEnv() = %v", err)
	}
	if got.AdditionalDomains != nil {
		t.Errorf("AdditionalDomains = %q, want none", got.AdditionalDomains)
	}

	t.Setenv(EnvRequireAppPin, "yes please")
	if _, err := ConfigFromEnv(slogtest.Context(t), atr, 1234, base, app); err == nil {
		t.Error("ConfigFromEnv() with an invalid bool succeeded, want error")
	}
}
