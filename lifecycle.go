package iam

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

func (c *Client) GetUserCount(ctx context.Context, realm string) (int, error) {
	token, err := c.GetMasterToken(ctx)
	if err != nil {
		return 0, fmt.Errorf("get master token: %w", err)
	}

	url := fmt.Sprintf("%s/admin/realms/%s/users/count", c.cfg.BaseURL, realm)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return 0, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return 0, fmt.Errorf("get user count failed (status %d): %s", resp.StatusCode, string(b))
	}

	var count int
	if err := json.NewDecoder(resp.Body).Decode(&count); err != nil {
		return 0, fmt.Errorf("decode user count: %w", err)
	}

	return count, nil
}

func (c *Client) SetRealmEnabled(ctx context.Context, realm string, enabled bool) error {
	token, err := c.GetMasterToken(ctx)
	if err != nil {
		return fmt.Errorf("get master token: %w", err)
	}

	payload, err := json.Marshal(map[string]any{
		"realm":   realm,
		"enabled": enabled,
	})
	if err != nil {
		return err
	}

	url := fmt.Sprintf("%s/admin/realms/%s", c.cfg.BaseURL, realm)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("update realm failed (status %d): %s", resp.StatusCode, string(b))
	}

	return nil
}

func (c *Client) DeleteRealm(ctx context.Context, realm string) error {
	token, err := c.GetMasterToken(ctx)
	if err != nil {
		return fmt.Errorf("get master token: %w", err)
	}

	url := fmt.Sprintf("%s/admin/realms/%s", c.cfg.BaseURL, realm)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("delete realm failed (status %d): %s", resp.StatusCode, string(b))
	}

	return nil
}
