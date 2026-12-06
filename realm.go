package iam

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

var (
	ErrAlreadyExists = errors.New("realm already exists")
	ErrNotFound      = errors.New("entity not found")
)

type ProvisionRealmRequest struct {
	RealmID       string `json:"realm_id"`
	DisplayName   string `json:"display_name"`
	AdminEmail    string `json:"admin_email"`
	AdminPassword string `json:"admin_password"`
}

type ProvisionRealmResponse struct {
	RealmID     string `json:"realm_id"`
	IssuerURL   string `json:"issuer_url"`
	AdminUserID string `json:"admin_user_id"`
}

type keycloakClientRep struct {
	ID       string `json:"id"`
	ClientID string `json:"clientId"`
}

type keycloakRoleRep struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type keycloakUserRep struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

func (c *Client) ProvisionRealm(ctx context.Context, req ProvisionRealmRequest) (*ProvisionRealmResponse, error) {
	if req.RealmID == "" {
		return nil, fmt.Errorf("realm_id is required")
	}

	token, err := c.GetMasterToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get master token: %w", err)
	}

	// 1. Create Realm
	realmPayload := map[string]any{
		"id":          req.RealmID,
		"realm":       req.RealmID,
		"displayName": req.DisplayName,
		"enabled":     true,
	}
	realmBody, err := json.Marshal(realmPayload)
	if err != nil {
		return nil, fmt.Errorf("marshal realm payload: %w", err)
	}

	createRealmURL := fmt.Sprintf("%s/admin/realms", c.cfg.BaseURL)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, createRealmURL, bytes.NewReader(realmBody))
	if err != nil {
		return nil, fmt.Errorf("create realm request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("execute create realm: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusConflict {
		return nil, ErrAlreadyExists
	}
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("create realm failed (status %d): %s", resp.StatusCode, string(b))
	}

	issuerURL := fmt.Sprintf("%s/realms/%s", c.cfg.BaseURL, req.RealmID)
	out := &ProvisionRealmResponse{
		RealmID:   req.RealmID,
		IssuerURL: issuerURL,
	}

	// 2. If admin email and password provided, seed admin user
	if req.AdminEmail != "" && req.AdminPassword != "" {
		userPayload := map[string]any{
			"username":        "admin",
			"email":           req.AdminEmail,
			"firstName":       "Admin",
			"lastName":        "User",
			"enabled":         true,
			"emailVerified":   true,
			"requiredActions": []string{},
			"credentials": []map[string]any{
				{
					"type":      "password",
					"value":     req.AdminPassword,
					"temporary": false,
				},
			},
		}
		userBody, err := json.Marshal(userPayload)
		if err != nil {
			return nil, fmt.Errorf("marshal user payload: %w", err)
		}

		createUserURL := fmt.Sprintf("%s/admin/realms/%s/users", c.cfg.BaseURL, req.RealmID)
		uReq, err := http.NewRequestWithContext(ctx, http.MethodPost, createUserURL, bytes.NewReader(userBody))
		if err != nil {
			return nil, fmt.Errorf("create user request: %w", err)
		}
		uReq.Header.Set("Authorization", "Bearer "+token)
		uReq.Header.Set("Content-Type", "application/json")

		uResp, err := c.httpClient.Do(uReq)
		if err != nil {
			return nil, fmt.Errorf("execute create user: %w", err)
		}
		defer uResp.Body.Close()

		if uResp.StatusCode != http.StatusCreated {
			b, _ := io.ReadAll(uResp.Body)
			return nil, fmt.Errorf("create user failed (status %d): %s", uResp.StatusCode, string(b))
		}

		// Extract User ID from Location header or lookup
		var userID string
		loc := uResp.Header.Get("Location")
		if loc != "" {
			parts := strings.Split(loc, "/")
			userID = parts[len(parts)-1]
		}
		if userID == "" {
			userID, err = c.lookupUserID(ctx, token, req.RealmID, "admin")
			if err != nil {
				return nil, fmt.Errorf("lookup user id: %w", err)
			}
		}
		out.AdminUserID = userID

		// Assign realm-admin role
		if err := c.assignRealmAdminRole(ctx, token, req.RealmID, userID); err != nil {
			return nil, fmt.Errorf("assign realm-admin role: %w", err)
		}
	}

	return out, nil
}

type TenantProvisioner struct {
	client *Client
}

func NewTenantProvisioner(client *Client) *TenantProvisioner {
	return &TenantProvisioner{client: client}
}

func (p *TenantProvisioner) ProvisionRealm(ctx context.Context, slug, name string) (string, string, error) {
	resp, err := p.client.ProvisionRealm(ctx, ProvisionRealmRequest{
		RealmID:       slug,
		DisplayName:   name,
		AdminEmail:    fmt.Sprintf("admin@%s.local", slug),
		AdminPassword: "InitialAdminPassword123!",
	})
	if err != nil {
		return "", "", err
	}
	return resp.RealmID, resp.IssuerURL, nil
}

func (c *Client) lookupUserID(ctx context.Context, token, realm, username string) (string, error) {
	lookupURL := fmt.Sprintf("%s/admin/realms/%s/users?username=%s&exact=true", c.cfg.BaseURL, realm, username)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lookupURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var users []keycloakUserRep
	if err := json.NewDecoder(resp.Body).Decode(&users); err != nil {
		return "", err
	}
	if len(users) == 0 {
		return "", fmt.Errorf("user %s not found in realm %s", username, realm)
	}
	return users[0].ID, nil
}

func (c *Client) assignRealmAdminRole(ctx context.Context, token, realm, userID string) error {
	// Find realm-management client UUID
	clientsURL := fmt.Sprintf("%s/admin/realms/%s/clients?clientId=realm-management", c.cfg.BaseURL, realm)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clientsURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var clients []keycloakClientRep
	if err := json.NewDecoder(resp.Body).Decode(&clients); err != nil {
		return err
	}
	if len(clients) == 0 {
		return fmt.Errorf("realm-management client not found in realm %s", realm)
	}
	clientUUID := clients[0].ID

	// Find realm-admin role
	roleURL := fmt.Sprintf("%s/admin/realms/%s/clients/%s/roles/realm-admin", c.cfg.BaseURL, realm, clientUUID)
	rReq, err := http.NewRequestWithContext(ctx, http.MethodGet, roleURL, nil)
	if err != nil {
		return err
	}
	rReq.Header.Set("Authorization", "Bearer "+token)

	rResp, err := c.httpClient.Do(rReq)
	if err != nil {
		return err
	}
	defer rResp.Body.Close()

	var role keycloakRoleRep
	if err := json.NewDecoder(rResp.Body).Decode(&role); err != nil {
		return err
	}

	// Map role to user
	mapURL := fmt.Sprintf("%s/admin/realms/%s/users/%s/role-mappings/clients/%s", c.cfg.BaseURL, realm, userID, clientUUID)
	rolePayload, err := json.Marshal([]keycloakRoleRep{role})
	if err != nil {
		return err
	}

	mReq, err := http.NewRequestWithContext(ctx, http.MethodPost, mapURL, bytes.NewReader(rolePayload))
	if err != nil {
		return err
	}
	mReq.Header.Set("Authorization", "Bearer "+token)
	mReq.Header.Set("Content-Type", "application/json")

	mResp, err := c.httpClient.Do(mReq)
	if err != nil {
		return err
	}
	defer mResp.Body.Close()

	if mResp.StatusCode != http.StatusNoContent && mResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(mResp.Body)
		return fmt.Errorf("role mapping failed (status %d): %s", mResp.StatusCode, string(b))
	}

	return nil
}
