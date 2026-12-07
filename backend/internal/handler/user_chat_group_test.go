package handler

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type chatGroupCodeRepo struct {
	service.UserRepository
	service.ChatGroupRepository
	userID int64
	reset  bool
}

func (r *chatGroupCodeRepo) GetChatGroupBindingCode(_ context.Context, userID int64, candidate string, reset bool) (string, error) {
	r.userID, r.reset = userID, reset
	return candidate, nil
}

func TestChatGroupBindingCodeOnlyUsesAuthenticatedUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, authenticated := range []bool{false, true} {
		for _, reset := range []bool{false, true} {
			repo := &chatGroupCodeRepo{}
			h := &UserHandler{userService: service.NewUserService(repo, nil, nil, nil)}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/api/v1/user/chat-group/binding-code?user_id=999", nil)
			if authenticated {
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
			}
			if reset {
				h.ResetChatGroupBindingCode(c)
			} else {
				h.GetChatGroupBindingCode(c)
			}
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			if authenticated {
				require.Equal(t, 200, w.Code)
				require.EqualValues(t, 2, repo.userID)
				require.Equal(t, reset, repo.reset)
				require.Contains(t, w.Body.String(), "binding_code")
			} else {
				require.Equal(t, 401, w.Code)
				require.Zero(t, repo.userID)
			}
		}
	}
}
