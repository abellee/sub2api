package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Personal documents remain private to their administrator.
type MonitorConfig struct {
	Revision int64             `json:"revision"`
	Items    []json.RawMessage `json:"items"`
}

type MonitorConfigStore struct {
	db      *sql.DB
	secrets SecretEncryptor
	team    *monitorTeam
}

func NewMonitorConfigStore(db *sql.DB, secrets SecretEncryptor) *MonitorConfigStore {
	return &MonitorConfigStore{db: db, secrets: secrets, team: newMonitorTeam()}
}

func monitorBinding(userID int64, kind string, revision int64) string {
	return fmt.Sprintf("tokenfree-monitor:v1:%d:%s:%d:", userID, kind, revision)
}

func (s *MonitorConfigStore) Load(ctx context.Context, userID int64, kind string) (MonitorConfig, error) {
	var doc MonitorConfig
	var ciphertext string
	err := s.db.QueryRowContext(ctx, "SELECT revision, ciphertext FROM monitor_configs WHERE user_id=$1 AND kind=$2", userID, kind).Scan(&doc.Revision, &ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return MonitorConfig{Items: []json.RawMessage{}}, nil
	}
	if err != nil {
		return doc, err
	}
	plain, err := s.secrets.Decrypt(ciphertext)
	if err != nil {
		return doc, err
	}
	data, ok := strings.CutPrefix(plain, monitorBinding(userID, kind, doc.Revision))
	if !ok {
		return doc, errors.New("monitor configuration binding mismatch")
	}
	err = json.Unmarshal([]byte(data), &doc.Items)
	return doc, err
}

// Compare the revision in the write itself. An empty list keeps its revision
// so an older device cannot silently resurrect deleted credentials.
func (s *MonitorConfigStore) Save(ctx context.Context, userID int64, kind string, doc MonitorConfig) (bool, error) {
	data, err := json.Marshal(doc.Items)
	if err != nil {
		return false, err
	}
	ciphertext, err := s.secrets.Encrypt(monitorBinding(userID, kind, doc.Revision+1) + string(data))
	if err != nil {
		return false, err
	}
	var result sql.Result
	if doc.Revision == 0 {
		result, err = s.db.ExecContext(ctx, "INSERT INTO monitor_configs (user_id, kind, revision, ciphertext) VALUES ($1,$2,1,$3) ON CONFLICT (user_id,kind) DO NOTHING", userID, kind, ciphertext)
	} else {
		result, err = s.db.ExecContext(ctx, "UPDATE monitor_configs SET ciphertext=$1, revision=revision+1 WHERE user_id=$2 AND kind=$3 AND revision=$4", ciphertext, userID, kind, doc.Revision)
	}
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
