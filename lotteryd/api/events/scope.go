package events

import (
	"fmt"
	"slices"
)

// Scope controls which users' events are sent to lotteryd.
type Scope struct {
	Mode    string  `json:"mode"`
	UserIDs []int64 `json:"user_ids"`
}

func AllUsersScope() Scope { return Scope{Mode: "all", UserIDs: []int64{}} }

func (s Scope) Validate() error {
	if s.Mode != "all" && s.Mode != "users" {
		return fmt.Errorf("invalid event scope mode")
	}
	if len(s.UserIDs) > 1000 {
		return fmt.Errorf("event scope supports at most 1000 users")
	}
	for _, id := range s.UserIDs {
		if id <= 0 || id > 9007199254740991 {
			return fmt.Errorf("invalid event scope user ID")
		}
	}
	return nil
}

func (s Scope) Allows(userID int64) bool {
	return s.Mode == "all" || (s.Mode == "users" && userID > 0 && slices.Contains(s.UserIDs, userID))
}
