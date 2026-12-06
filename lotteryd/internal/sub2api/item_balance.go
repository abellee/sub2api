package sub2api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lotteryd/internal/effects"
	"net/http"
)

func (c *Client) ApplyItemBalance(ctx context.Context, token string, request effects.BalanceRequest) error {
	if token == "" {
		return errors.New("internal token required")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/internal/items/balance", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Token", token)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result envelope
	if err = json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&result); err != nil {
		return fmt.Errorf("item balance HTTP %d: invalid response", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK || result.Code != 0 {
		return fmt.Errorf("item balance HTTP %d: %s", resp.StatusCode, result.Message)
	}
	return nil
}
