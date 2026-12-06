package iam_test

import (
	"context"
	"testing"
	"time"

	"github.com/AshishSandey/AppFabric-IAM"
)

func TestMasterTokenAcquisition(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := iam.Config{
		BaseURL:       "http://localhost:8081",
		AdminUsername: "admin",
		AdminPassword: "admin",
	}

	client, err := iam.NewClient(cfg)
	if err != nil {
		t.Fatalf("unexpected NewClient error: %v", err)
	}

	token, err := client.GetMasterToken(ctx)
	if err != nil {
		t.Fatalf("expected token acquisition to succeed, got error: %v", err)
	}

	if token == "" {
		t.Fatalf("expected non-empty master admin token")
	}

	// Verify caching: second call returns the same token without error
	token2, err := client.GetMasterToken(ctx)
	if err != nil {
		t.Fatalf("expected cached token retrieval to succeed: %v", err)
	}
	if token != token2 {
		t.Fatalf("expected token caching to return identical token")
	}

	// Test invalid credentials error
	badCfg := iam.Config{
		BaseURL:       "http://localhost:8081",
		AdminUsername: "admin",
		AdminPassword: "wrongpassword",
	}
	badClient, err := iam.NewClient(badCfg)
	if err != nil {
		t.Fatalf("unexpected NewClient error: %v", err)
	}

	_, err = badClient.GetMasterToken(ctx)
	if err == nil {
		t.Fatalf("expected error on invalid admin credentials, got nil")
	}
}
