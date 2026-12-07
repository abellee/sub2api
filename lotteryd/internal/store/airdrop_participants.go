package store

import "context"

type AirdropParticipant struct {
	UserID      int64  `json:"user_id"`
	Email       string `json:"email"`
	Notes       string `json:"notes"`
	SearchCount int64  `json:"search_count"`
	WinCount    int64  `json:"win_count"`
}

type AirdropParticipantPage struct {
	Items    []AirdropParticipant `json:"items"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}

// Match the card's current run; committed claims count searches, including empty boxes.
func (s *Store) ListAirdropParticipants(ctx context.Context, configID int64, page int) (AirdropParticipantPage, error) {
	out := AirdropParticipantPage{Items: []AirdropParticipant{}, Page: page, PageSize: 20}
	from := ` FROM airdrop_configs c JOIN LATERAL (` + currentAirdropRunSQL + `) r ON true JOIN airdrop_claims x ON x.run_id=r.id WHERE c.id=$1 AND NOT c.deleted`
	if err := s.db.QueryRowContext(ctx, `SELECT count(DISTINCT x.user_id)`+from, configID).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT x.user_id,count(*),count(*) FILTER (WHERE (x.result->>'won')::boolean)`+from+` GROUP BY x.user_id ORDER BY count(*) DESC,x.user_id LIMIT 20 OFFSET $2`, configID, (page-1)*20)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var participant AirdropParticipant
		if err := rows.Scan(&participant.UserID, &participant.SearchCount, &participant.WinCount); err != nil {
			return out, err
		}
		out.Items = append(out.Items, participant)
	}
	return out, rows.Err()
}
