# 0002. IAM Architecture: Single Shared Keycloak Deployment with Thin Go Control Plane Adapter

- **Status:** accepted
- **Date:** 2026-12-06
- **Deciders:** owner, architect

## Context

Our PaaS platform requires identity, user management, and authentication with strict multi-tenant isolation.
Originally, we evaluated building a custom Go-native mock of Keycloak to avoid container overhead. However,
writing custom cryptography, JWT signing, password hashing, OIDC endpoints, and token revocation requires
thousands of lines of security-sensitive code, introduces drift from real Keycloak SDKs, and replicates
functionality that Keycloak already provides natively.

Keycloak natively includes a **Super Admin (`master` realm)** and complete multi-tenant **Realm isolation**.
By deploying a **single shared Keycloak instance**, all pooled SaaS tenants share one runtime container
(~600 MB RAM total), achieving near-zero incremental cost per tenant while eliminating 95% of custom code.

## Decision

1. **Deploy One Shared Keycloak Container for the SaaS Pool**:
   - A single Keycloak instance (Quay Keycloak container, e.g. `quay.io/keycloak/keycloak:26.0`) serves all pooled tenants.
   - Running in lightweight dev/container mode for local/Phase 0 dev, backed by shared Postgres in Phase 1.
   - Incremental memory cost per tenant is near zero (only metadata and rows, no separate container per tenant).

2. **Leverage Keycloak Native Super Admin (`master` realm)**:
   - The platform control plane connects to the `master` realm using service credentials.
   - Realm provisioning, lifecycle, and tenant user delegation are executed natively via Keycloak's Admin REST API:
     - `POST /admin/realms` — provisions an isolated tenant realm with dedicated keys and scopes.
     - `PUT /admin/realms/{realm}` with `{"enabled": false}` — instantly suspends/freezes a tenant.
     - `DELETE /admin/realms/{realm}` — deprovisions a tenant.
     - `POST /admin/realms/{realm}/users` — seeds initial tenant admin user.

3. **Tenant Traffic Bypasses Custom Code**:
   - Tenant applications and end-users communicate **directly with Keycloak** for:
     - Runtime Auth / OIDC (`/realms/{realm}/protocol/openid-connect/*`)
     - Offline verification keys (`/realms/{realm}/protocol/openid-connect/certs`)
     - Tenant Admin user and client management (`/admin/realms/{realm}/*`)
   - Zero custom authentication or crypto code in the control plane.

4. **Dedicated Infra Option (Enterprise Tier)**:
   - For premium enterprise tenants requiring hardware/container isolation, the control plane provisions
     a dedicated Keycloak instance and routes that tenant's realm to their dedicated URL.

5. **Thin Go Control-Plane Adapter**:
   - The control plane implements a lightweight Go client (`internal/iam/keycloak`) to:
     - Authenticate against Keycloak's `master` realm and manage token refresh.
     - Hook into the tenant provisioning lifecycle (`POST /api/v1/tenants` provisions the Keycloak realm).
     - Enforce platform freemium quotas (e.g. max 30 IAM users per locked decision 5) via Keycloak user count queries.
     - Synchronize tenant suspension on billing failures.

## Alternatives considered

| Option | Why rejected |
|---|---|
| **Custom Go Mock IAM Engine** | Rejected. Requires ~2,500+ lines of bespoke crypto, token revocation, and OIDC protocol code. High maintenance and severe security risk compared to native Keycloak. |
| **Dedicated Keycloak container per tenant for all tiers** | Rejected. > 1 GB RAM per tenant destroys SaaS freemium unit economics. |
| **Third-Party Auth SaaS (Auth0, Clerk)** | Rejected. Expensive per-MAU costs, vendor lock-in, conflicts with self-hosted PaaS mission. |

## Consequences

Positive:
- Total custom IAM code drops from ~2,500 lines to **~250 lines** of clean HTTP adapter code.
- Zero security risk from custom crypto, token signing, or hash implementations.
- 100% fidelity with Keycloak client SDKs and OIDC libraries out of the box.
- One single ~600 MB container hosts hundreds of multi-tenant realms locally and in production.

Negative:
- Docker environment requires running the Keycloak container alongside n8n.
- Control plane must handle Keycloak startup latency and health checks during bootstrap.

## Follow-ups

- Add Keycloak service definition to `company-shell/docker-compose.yml`.
- Implement `internal/iam/keycloak.go` adapter with realm lifecycle and quota methods.
- Wire Keycloak realm provisioning into the tenant service in `phase0/control-plane`.
