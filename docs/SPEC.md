# SPEC — Multi-tenant IAM: Single Shared Keycloak Deployment & Control Plane Adapter

- **Feature:** `FEAT-20261206-multi-tenant-iam-keycloak-compatible-service`
- **Author:** architect
- **Inputs:** `PRD.md`, `company/memory/decisions/0002-iam-architecture.md`
- **Stage:** design
- **Status:** complete

## Summary

This specification implements a zero-custom-auth IAM architecture for our multi-tenant PaaS platform. Rather than writing thousands of lines of bespoke Go cryptographic, JWT, and OIDC protocol code, we deploy a **single shared Keycloak instance** that hosts isolated realms for all pooled SaaS tenants (~600 MB RAM total). The Go control plane implements a lightweight HTTP adapter (`internal/iam/keycloak`) that communicates with Keycloak's native Super Admin (`master` realm) to automate tenant realm provisioning, initial admin user seeding, freemium user quota enforcement, and lifecycle suspension. Tenant applications and end-users interact directly with Keycloak's native OIDC and Tenant Admin REST APIs.

---

## Architecture

```
                               ┌─────────────────────────────────────────────────────────────┐
                               │                    SHARED KEYCLOAK CLUSTER                  │
                               │                                                             │
  CONTROL PLANE (Go)           │   ┌──────────────────────────────────────────────────────┐  │
┌────────────────────────────┐ │   │                     master realm                     │  │
│ Control-Plane Server       │ │   │                 (Super Admin Plane)                  │  │
│ - Tenant Service           │─┼──▶│ POST /admin/realms       (Provision Realm)           │  │
│ - Keycloak Adapter         │ │   │ PUT  /admin/realms/{id}  (Freeze / Disable)          │  │
│   (internal/iam/keycloak)  │ │   │ GET  /admin/realms/{id}/users/count (Quota Check)    │  │
└────────────────────────────┘ │   └──────────────────────────┬───────────────────────────┘  │
                               │                              │ provisions / manages         │
                               │           ┌──────────────────┴──────────────────┐           │
                               │           ▼                                     ▼           │
                               │   ┌────────────────────────┐            ┌─────────────────┐ │
                               │   │   realm: tenant-acme   │            │ realm: tenant-b │ │
                               │   │                        │            │                 │ │
TENANT APPS & USERS            │   │ Native Endpoints:      │            │ Native Endpoints│ │
┌────────────────────────────┐ │   │ • /protocol/openid-... │            │ • OIDC / Tokens │ │
│ Direct Tenant Traffic      │─┼──▶│ • /certs (JWKS Keyset) │            │ • JWKS / Certs  │ │
│ (React/Mobile/Backend API) │ │   │ • /admin/realms/{id}/..│            │ • User Mgmt     │ │
└────────────────────────────┘ │   └────────────────────────┘            └─────────────────┘ │
                               └─────────────────────────────────────────────────────────────┘
```

---

## 1. Keycloak Deployment Configuration

Added as a service in `company-shell/docker-compose.yml` (shares network with n8n and host bridge):

```yaml
  keycloak:
    image: quay.io/keycloak/keycloak:26.0.7
    container_name: company-shell-keycloak
    command: start-dev --http-port=8081
    environment:
      - KEYCLOAK_ADMIN=admin
      - KEYCLOAK_ADMIN_PASSWORD=admin
      - KC_HEALTH_ENABLED=true
    ports:
      - "8081:8081"
    restart: unless-stopped
```

- **Health check URL:** `http://localhost:8081/health/ready` (returns 200 OK).
- **Master Admin Base URL:** `http://localhost:8081/admin/realms`.
- **Public Tenant Base URL:** `http://localhost:8081/realms/{realm}`.

---

## 2. Go Control Plane Adapter (`internal/iam/keycloak`)

The Go control plane interacts with Keycloak via a focused adapter interface:

```go
type ProvisionRealmRequest struct {
    RealmID     string `json:"realm_id"`     // e.g. "tenant-01hq..."
    DisplayName string `json:"display_name"` // e.g. "Acme Corp"
    AdminEmail  string `json:"admin_email"`  // e.g. "owner@acme.com"
    AdminPass   string `json:"admin_pass"`   // initial temporary password
}

type ProvisionRealmResponse struct {
    RealmID      string `json:"realm_id"`
    ClientID     string `json:"client_id"`
    IssuerURL    string `json:"issuer_url"`
    AdminUserID  string `json:"admin_user_id"`
}

type Client interface {
    // ProvisionRealm creates the tenant realm, default client, and seeds the tenant admin user.
    ProvisionRealm(ctx context.Context, req ProvisionRealmRequest) (*ProvisionRealmResponse, error)
    
    // SetRealmEnabled enables or disables the realm (freezes/suspends tenant auth).
    SetRealmEnabled(ctx context.Context, realmID string, enabled bool) error
    
    // GetUserCount checks the current number of users in the realm for quota enforcement.
    GetUserCount(ctx context.Context, realmID string) (int, error)
    
    // DeleteRealm permanently removes the realm on tenant deletion.
    DeleteRealm(ctx context.Context, realmID string) error
}
```

### Keycloak API Calls Executed by the Adapter:

1. **Master Token Acquisition:**
   - `POST /realms/master/protocol/openid-connect/token`
   - Form parameters: `grant_type=password&client_id=admin-cli&username=admin&password=admin`
   - Returns Bearer JWT, cached and refreshed before expiry.

2. **Realm Creation:**
   - `POST /admin/realms`
   - Header: `Authorization: Bearer <master_token>`
   - Body:
     ```json
     {
       "id": "tenant-01hq",
       "realm": "tenant-01hq",
       "displayName": "Acme Corp",
       "enabled": true,
       "registrationAllowed": false,
       "resetPasswordAllowed": true
     }
     ```
   - Status: `201 Created` (`409 Conflict` if realm already exists).

3. **Tenant Admin Seeding:**
   - `POST /admin/realms/{realm}/users`
   - Body: `{"username": "admin", "email": "owner@acme.com", "enabled": true}`
   - Sets password via `PUT /admin/realms/{realm}/users/{id}/reset-password`.
   - Assigns role `realm-admin` from client `realm-management` so this user has full admin power over this tenant realm, and zero power over anything else.

4. **Quota Inspection (Freemium Cap ≤ 30 users):**
   - `GET /admin/realms/{realm}/users/count`
   - Returns integer count. If `count >= 30` on freemium tier, control plane blocks user creation requests.

5. **Tenant Suspension:**
   - `PUT /admin/realms/{realm}` with body `{"enabled": false}`.
   - Immediately revokes all active sessions and rejects all incoming token requests for that tenant.

---

## 3. Tenant Application Direct Contract

Tenant applications do not proxy through the Go control plane; they speak standard OIDC directly to Keycloak:

1. **Discovery:** `GET http://localhost:8081/realms/{realm}/.well-known/openid-configuration`
2. **JWKS (Local verification):** `GET http://localhost:8081/realms/{realm}/protocol/openid-connect/certs`
3. **Headless User Login:**
   - `POST http://localhost:8081/realms/{realm}/protocol/openid-connect/token`
   - Body: `grant_type=password&client_id=admin-cli&username=admin&password=...`
   - Returns standard `{ "access_token": "...", "refresh_token": "...", "expires_in": 300 }`.
4. **User Info:** `GET http://localhost:8081/realms/{realm}/protocol/openid-connect/userinfo` with Bearer token.

---

## 4. Failure Modes

| Failure | Detection | Action | Caller sees |
|---|---|---|---|
| Keycloak container unreachable | Adapter HTTP client timeout / dial error | Retry with exponential backoff (3 attempts) | 503 Service Unavailable ("IAM provider unavailable") |
| Master token expired | HTTP 401 on Admin REST API call | Invalidate cached token, re-authenticate against `master` realm | Transparent retry |
| Duplicate realm ID | Keycloak returns 409 Conflict | Return `ErrAlreadyExists` | 409 Conflict ("tenant realm already exists") |
| User exceeds 30-user quota | `GetUserCount` returns ≥ 30 | Refuse user creation | 403 Forbidden ("freemium user limit reached (30)") |
| Tenant payment failure | Stripe / Admin webhook fires | Call `SetRealmEnabled(false)` | Realm disabled; users get 400 `invalid_grant` on login |

---

## 5. Acceptance Criteria (testable)

| ID | Criterion | Verified by |
|---|---|---|
| AC-1 | Keycloak service runs and is healthy | `Invoke-WebRequest http://localhost:8081/health/ready` returns HTTP 200. |
| AC-2 | Master realm token acquisition | `internal/iam/keycloak_test.go` verifies admin token issuance from `/realms/master/.../token`. |
| AC-3 | Automated tenant realm provisioning | Calling `client.ProvisionRealm(...)` creates the realm; `GET /admin/realms/{id}` returns HTTP 200. Duplicate creation returns ErrAlreadyExists. |
| AC-4 | Tenant admin seeding & credentials | Seeded admin user can authenticate via `POST /realms/{realm}/protocol/openid-connect/token` and receive a valid JWT access token. |
| AC-5 | Quota count inspection | Creating users and calling `GetUserCount` returns accurate count matching Keycloak state. |
| AC-6 | Tenant freeze / suspension | Calling `SetRealmEnabled(realm, false)` disables the realm; subsequent token requests return HTTP 400/401 `invalid_grant`. |

---

## 6. Sizing and Tasks Breakdown

Total custom code: ~250 lines in Go (`internal/iam/keycloak.go` + tests) + docker compose service entry.  
Estimated engineering time: ~3–4 hours total (well within the ≤ 8h single feature limit).
