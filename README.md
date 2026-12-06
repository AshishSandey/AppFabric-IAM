# AppFabric-IAM

> Multi-tenant Identity & Access Management (IAM) engine and Go SDK with Keycloak 26 compatibility, zero-custom-auth overhead, and SaaS realm isolation.

Part of the [**AppFabric**](https://github.com/AshishSandey/AppFabric) platform ecosystem by [**Company**](https://github.com/AshishSandey/Company).

---

## Architecture: The Three-Plane Model

AppFabric-IAM partitions identity concerns into three distinct planes:

```
┌────────────────────────────────────────────────────────────────────────┐
│ 1. CONTROL PLANE API  (/admin/realms)                                  │
│    Audience: Platform Operator / Super Admin                           │
│    Scope: Tenant realm provisioning, lifecycle, tier routing, quotas   │
├────────────────────────────────────────────────────────────────────────┤
│ 2. TENANT ADMIN API   (/admin/realms/{realm}/...)                      │
│    Audience: Tenant Developer / Tenant Administrator                   │
│    Scope: Realm users, credentials, OIDC clients, secrets, roles       │
├────────────────────────────────────────────────────────────────────────┤
│ 3. RUNTIME API        (/realms/{realm}/...)                            │
│    Audience: End-Users, Client Apps (SPA/Mobile), Tenant Services      │
│    Scope: OIDC discovery, JWKS verification, token grants, logout      │
└────────────────────────────────────────────────────────────────────────┘
```

1. **Control Plane (`/admin/realms`):** Automated tenant realm provisioning, lifecycle suspension (`enabled: false`), and freemium quota checks (30-user cap).
2. **Tenant Admin (`/admin/realms/{realm}`):** Native Keycloak user management, credential resets, and client app registration.
3. **Runtime API (`/realms/{realm}`):** Standards-compliant OpenID Connect token issuance (`password`, `client_credentials`, `refresh_token`), profile claims, and JWKS public keyset for **offline wire-speed token verification**.

---

## Quickstart

### 1. Start the Shared Keycloak Instance
```bash
docker compose up -d
```
Keycloak starts on port `8081` with health checks at `/realms/master/.well-known/openid-configuration`.

### 2. Run the Go Test Suite
```bash
go test -v ./...
```

---

## Go SDK Usage

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/AshishSandey/AppFabric-IAM"
)

func main() {
	client, err := iam.NewClient(iam.Config{
		BaseURL:       "http://localhost:8081",
		AdminUsername: "admin",
		AdminPassword: "admin",
	})
	if err != nil {
		log.Fatal(err)
	}

	// 1. Provision an isolated tenant realm
	resp, err := client.ProvisionRealm(context.Background(), iam.ProvisionRealmRequest{
		RealmID:       "tenant-acme",
		DisplayName:   "Acme Corporation",
		AdminEmail:    "admin@acme.com",
		AdminPassword: "SecretAdminPassword123!",
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Provisioned Realm: %s | Issuer: %s\n", resp.RealmID, resp.IssuerURL)

	// 2. Check user quota
	count, _ := client.GetUserCount(context.Background(), "tenant-acme")
	fmt.Printf("Current users: %d (Freemium cap: 30)\n", count)

	// 3. Suspend tenant on payment issue
	_ = client.SetRealmEnabled(context.Background(), "tenant-acme", false)
}
```

---

## Documentation
- **[Three-Plane Architecture (ADR 0002)](docs/ARCHITECTURE.md)**
- **[Technical Specification](docs/SPEC.md)**
- **[Product Requirements Document](docs/PRD.md)**
