# PRD — Multi-tenant IAM: Single Shared Keycloak Deployment & Control Plane Adapter

- **Feature:** `FEAT-20261206-multi-tenant-iam-keycloak-compatible-service`
- **Owner:** owner
- **Stage:** intake
- **Priority:** P1
- **Tier:** review (see `approvals.yaml`)
- **Status:** complete

## Problem

Tenants running on our PaaS platform require identity, user management, and authentication services with strict data isolation. Building a bespoke in-house IAM engine in Go duplicates thousands of lines of security-sensitive crypto, OIDC protocol handlers, and user management logic, while risking subtle incompatibilities with standard Keycloak SDKs. Conversely, deploying a separate Keycloak container per tenant requires over 1 GB RAM per tenant, making SaaS pooling cost-prohibitive. We need a minimal-code architecture that runs a **single shared Keycloak deployment** serving all SaaS pooled tenants through native Keycloak realm isolation, controlled by a lightweight Go adapter in our control plane.

## Users and job

| User | What they are trying to do | Today's workaround |
|---|---|---|
| Platform Admin | Automatically provision and configure an isolated IAM realm when a tenant is created | Manually configure Keycloak via the browser console or use bespoke scripts |
| Tenant Developer | Manage users, passwords, and register OIDC client apps directly via native Keycloak REST APIs and SDKs | Write custom auth logic or pay per-MAU external SaaS rates |
| Tenant End-User | Authenticate via standard OIDC token endpoints and receive valid JWTs | None (unsupported on platform) |

## Success looks like

- [ ] A single shared Keycloak container runs in local docker compose (~600 MB RAM total for all SaaS tenants).
- [ ] Go Control Plane automatically provisions a Keycloak realm when a new tenant is created via `POST /api/v1/tenants`.
- [ ] Initial tenant admin user is seeded with administrative permissions scoped strictly to their own realm.
- [ ] Direct Keycloak access for tenants: applications authenticate against Keycloak's native `/realms/{realm}/protocol/openid-connect/*` endpoints with zero custom proxy overhead.
- [ ] Quota check: Control plane can inspect realm user counts and enforce the locked Phase 0 freemium cap (30 IAM users).
- [ ] Tenant suspension: Freezing a tenant in the control plane disables the Keycloak realm (`enabled: false`), immediately halting all logins for that tenant.

## Non-goals

- Building custom Go cryptographic signing, password hashing, or OIDC token endpoints from scratch (Keycloak handles this natively).
- Hosting custom Freemarker login themes in this slice (headless API / standard Keycloak UI used).
- Multi-region Keycloak clustering (single shared container/instance in Phase 0).
- Enterprise LDAP or external IdP federation setup (supported natively by Keycloak later).

## Acceptance criteria (feature)

1. **AC-1 (Keycloak Shared Service):** Keycloak runs as a single shared container with health check endpoint responding with HTTP 200.
2. **AC-2 (Control Plane Master Authentication):** The Go control plane can authenticate against Keycloak's `master` realm using service credentials and obtain an admin token.
3. **AC-3 (Automated Realm Provisioning):** When `tenant.Service.Create` executes in the control plane, the Keycloak adapter creates a corresponding realm via `POST /admin/realms` with isolated keys and default client scopes.
4. **AC-4 (Tenant Admin Seeding):** Realm provisioning creates the initial tenant admin user with `realm-admin` privileges under the tenant's realm.
5. **AC-5 (Direct OIDC Verification):** The provisioned tenant realm can issue tokens via Keycloak's native `POST /realms/{realm}/protocol/openid-connect/token` (`grant_type=password`) and serve public keys at `/certs`.
6. **AC-6 (Tenant Lifecycle Sync & Quota Check):** Control plane can query realm user count (verifying cap ≤ 30 users) and disable the realm via `PUT /admin/realms/{realm}` (`enabled: false`), which causes subsequent token requests to fail with 400/401.

## Constraints

- Timeline: 1 sprint (Phase 0 feasibility).
- Must not break: Existing tenant API endpoints in `phase0/control-plane/internal/api/tenants.go`.
- Related decisions / ADRs: `company/memory/decisions/0002-iam-architecture.md` (Pivoted to Single Shared Keycloak Deployment + Thin Go Control Plane Adapter).
- Minimal custom code constraint: No custom crypto or OIDC endpoints; leverage native Keycloak REST APIs.

## Open questions

| Question | Owner | Blocking? |
|---|---|---|
| Keycloak container image tag? | Architect | No (`quay.io/keycloak/keycloak:26.0` standard) |
| Local persistence for Keycloak in dev? | Architect | No (H2 dev-mode in memory or shared Postgres container) |
