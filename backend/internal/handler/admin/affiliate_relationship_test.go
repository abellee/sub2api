package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type relationshipRepoStub struct {
	service.AffiliateRepository
	bind, unbind [][2]int64
	err          error
}

func (r *relationshipRepoStub) BindInviter(_ context.Context, inviteeID, inviterID int64) (bool, error) {
	r.bind = append(r.bind, [2]int64{inviteeID, inviterID})
	return false, r.err
}
func (r *relationshipRepoStub) UnbindInviter(_ context.Context, inviteeID, inviterID int64) error {
	r.unbind = append(r.unbind, [2]int64{inviteeID, inviterID})
	return r.err
}

func TestAdminAffiliateRelationships(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, method, path, body string
		err                      error
		status                   int
		bind, unbind             int
	}{
		{"bind", http.MethodPost, "/invites", `{"invitee_id":3,"inviter_id":2}`, nil, 200, 1, 0},
		{"same_account", http.MethodPost, "/invites", `{"invitee_id":2,"inviter_id":2}`, nil, 400, 0, 0},
		{"same_device", http.MethodPost, "/invites", `{"invitee_id":3,"inviter_id":2}`, service.ErrAffiliateSameUser, 400, 1, 0},
		{"invalid", http.MethodPost, "/invites", `{"invitee_id":-1,"inviter_id":2}`, nil, 400, 0, 0},
		{"unbind", http.MethodDelete, "/invites/3?inviter_id=2", "", nil, 200, 0, 1},
		{"stale_unbind", http.MethodDelete, "/invites/3?inviter_id=2", "", service.ErrAffiliateRelationshipChanged, 409, 0, 1},
		{"missing_expected_inviter", http.MethodDelete, "/invites/3", "", nil, 400, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &relationshipRepoStub{err: tc.err}
			h := NewAffiliateHandler(service.NewAffiliateService(repo, nil, nil, nil), nil)
			router := gin.New()
			router.POST("/invites", h.BindInviter)
			router.DELETE("/invites/:invitee_id", h.UnbindInviter)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, tc.status, recorder.Code, recorder.Body.String())
			require.Len(t, repo.bind, tc.bind)
			require.Len(t, repo.unbind, tc.unbind)
			for _, pair := range append(repo.bind, repo.unbind...) {
				require.Equal(t, [2]int64{3, 2}, pair)
			}
		})
	}
}
