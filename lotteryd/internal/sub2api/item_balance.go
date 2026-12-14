package sub2api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lotteryd/internal/effects"
	"lotteryd/internal/lottery"
	"net/http"
	"strconv"
)

func (c *Client) ApplyItemBalance(ctx context.Context, token string, request effects.BalanceRequest) error {
	return c.applyBalance(ctx, token, "/api/v1/internal/items/balance", request)
}

func (c *Client) ApplyEmberPayout(ctx context.Context, token string, winner lottery.Winner) error {
	return c.applyBalance(ctx, token, "/api/v1/internal/ember/payout", map[string]any{
		"winner_id": winner.ID, "activity_id": winner.ActivityID, "user_id": winner.UserID,
		"amount": strconv.FormatFloat(winner.Value, 'f', -1, 64),
	})
}

func (c *Client) applyBalance(ctx context.Context, token, path string, request any) error {
	if token == "" {
		return errors.New("internal token required")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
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
		return fmt.Errorf("balance settlement HTTP %d: invalid response", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK || result.Code != 0 {
		return fmt.Errorf("balance settlement HTTP %d: %s", resp.StatusCode, result.Message)
	}
	return nil
}
