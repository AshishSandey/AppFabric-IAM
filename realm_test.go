package iam_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AshishSandey/AppFabric-IAM"
)

func TestProvisionRealmAndSeedAdmin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	client, err := iam.NewClient(iam.Config{
		BaseURL:       "http://localhost:8081",
		AdminUsername: "admin",
		AdminPassword: "admin",
	})
	if err != nil {
		t.Fatalf("unexpected NewClient error: %v", err)
	}

	realmSlug := fmt.Sprintf("tenant-test-%d", time.Now().UnixNano())
	req := iam.ProvisionRealmRequest{
		RealmID:       realmSlug,
		DisplayName:   "Test Acme Tenant",
		AdminEmail:    "admin@acme.test",
		AdminPassword: "SecretAdminPassword123!",
	}

	// 1. Provision realm and seed admin
	resp, err := client.ProvisionRealm(ctx, req)
	if err != nil {
		t.Fatalf("expected ProvisionRealm to succeed: %v", err)
	}

	if resp.RealmID != realmSlug {
		t.Errorf("expected RealmID %s, got %s", realmSlug, resp.RealmID)
	}
	if resp.AdminUserID == "" {
		t.Errorf("expected non-empty AdminUserID")
	}

	expectedIssuer := fmt.Sprintf("http://localhost:8081/realms/%s", realmSlug)
	if resp.IssuerURL != expectedIssuer {
		t.Errorf("expected IssuerURL %s, got %s", expectedIssuer, resp.IssuerURL)
	}

	// 2. Duplicate realm creation returns ErrAlreadyExists
	_, err = client.ProvisionRealm(ctx, req)
	if !errors.Is(err, iam.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists on duplicate realm creation, got: %v", err)
	}

	// 3. Test that the seeded admin user can authenticate via Keycloak's native OIDC token endpoint
	tokenEndpoint := fmt.Sprintf("http://localhost:8081/realms/%s/protocol/openid-connect/token", realmSlug)
	form := url.Values{
		"client_id":  {"admin-cli"},
		"grant_type": {"password"},
		"username":   {"admin"},
		"password":   {"SecretAdminPassword123!"},
	}

	tokenReq, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("failed to create token request: %v", err)
	}
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	httpCli := &http.Client{Timeout: 5 * time.Second}
	tokenResp, err := httpCli.Do(tokenReq)
	if err != nil {
		t.Fatalf("failed to execute token request: %v", err)
	}
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(tokenResp.Body)
		t.Fatalf("expected status 200 from tenant token endpoint, got %d: %s", tokenResp.StatusCode, string(b))
	}

	// 4. Verify JWKS certs endpoint is accessible for offline token verification
	certsEndpoint := fmt.Sprintf("http://localhost:8081/realms/%s/protocol/openid-connect/certs", realmSlug)
	certsResp, err := httpCli.Get(certsEndpoint)
	if err != nil {
		t.Fatalf("failed to get JWKS certs: %v", err)
	}
	defer certsResp.Body.Close()

	if certsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 from JWKS certs endpoint, got %d", certsResp.StatusCode)
	}
}
