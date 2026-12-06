package iam_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AshishSandey/AppFabric-IAM"
)

func TestQuotaAndSuspension(t *testing.T) {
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

	realmSlug := fmt.Sprintf("tenant-lifecycle-%d", time.Now().UnixNano())
	req := iam.ProvisionRealmRequest{
		RealmID:       realmSlug,
		DisplayName:   "Lifecycle Acme Tenant",
		AdminEmail:    "admin@lifecycle.test",
		AdminPassword: "SecretAdminPassword123!",
	}

	_, err = client.ProvisionRealm(ctx, req)
	if err != nil {
		t.Fatalf("failed to provision realm: %v", err)
	}

	// 1. Verify User Count equals 1 (the seeded admin user)
	count, err := client.GetUserCount(ctx, realmSlug)
	if err != nil {
		t.Fatalf("GetUserCount failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected user count 1, got %d", count)
	}

	// 2. Test suspension: disable the realm
	if err := client.SetRealmEnabled(ctx, realmSlug, false); err != nil {
		t.Fatalf("SetRealmEnabled(false) failed: %v", err)
	}

	// Verify that token request fails when realm is disabled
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
		t.Fatalf("token request failed: %v", err)
	}
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode != http.StatusBadRequest && tokenResp.StatusCode != http.StatusUnauthorized && tokenResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 400, 401, or 403 when realm is disabled, got %d", tokenResp.StatusCode)
	}

	// 3. Test re-enabling realm restores login
	if err := client.SetRealmEnabled(ctx, realmSlug, true); err != nil {
		t.Fatalf("SetRealmEnabled(true) failed: %v", err)
	}

	tokenReq2, _ := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	tokenReq2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenResp2, err := httpCli.Do(tokenReq2)
	if err != nil {
		t.Fatalf("token request failed: %v", err)
	}
	defer tokenResp2.Body.Close()

	if tokenResp2.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 after re-enabling realm, got %d", tokenResp2.StatusCode)
	}

	// 4. Test realm deletion
	if err := client.DeleteRealm(ctx, realmSlug); err != nil {
		t.Fatalf("DeleteRealm failed: %v", err)
	}

	// Verify realm is gone (discovery endpoint returns 404)
	discoveryResp, err := httpCli.Get(fmt.Sprintf("http://localhost:8081/realms/%s/.well-known/openid-configuration", realmSlug))
	if err != nil {
		t.Fatalf("discovery request failed: %v", err)
	}
	defer discoveryResp.Body.Close()
	if discoveryResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after deleting realm, got %d", discoveryResp.StatusCode)
	}
}
