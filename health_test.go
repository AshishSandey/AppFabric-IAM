package iam_test

import (
	"net/http"
	"testing"
	"time"
)

func TestKeycloakReady(t *testing.T) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://localhost:8081/realms/master/.well-known/openid-configuration")
	if err != nil {
		t.Fatalf("expected Keycloak discovery endpoint to be reachable: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 from Keycloak discovery, got %d", resp.StatusCode)
	}
}
