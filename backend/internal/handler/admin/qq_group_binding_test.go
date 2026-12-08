//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type qqBindingSettings struct{ service.SettingRepository }

func (*qqBindingSettings) GetValue(context.Context, string) (string, error) { return "00123", nil }

type qqBindingUsers struct {
	service.UserRepository
	service.ChatGroupRepository
	written *service.User
}

func (*qqBindingUsers) GetByEmail(_ context.Context, email string) (*service.User, error) {
	return &service.User{ID: 2, Email: email, Notes: "private", Balance: 20}, nil
}
func (r *qqBindingUsers) Update(_ context.Context, user *service.User, fields service.UserUpdateFields) error {
	r.written = user
	return nil
}

func (r *qqBindingUsers) BindChatGroup(_ context.Context, id int64, _ string, memberID, nickname string, now time.Time) (*service.User, bool, error) {
	if id == 0 {
		id = 2
	}
	user := &service.User{ID: id, Email: "user2@qq.com", Notes: "private", ChatGroupUserID: memberID, ChatGroupJoinedAt: &now, ChatGroupBoundAt: &now}
	if nickname != "" {
		user.Notes = nickname
	}
	r.written = user
	return user, true, nil
}

func (r *qqBindingUsers) LeaveChatGroup(_ context.Context, memberID string, now time.Time) (*service.User, bool, error) {
	user := &service.User{ID: 2, ChatGroupUserID: memberID, ChatGroupLeftAt: &now}
	r.written = user
	return user, true, nil
}

func (r *qqBindingUsers) SetChatGroupBinding(_ context.Context, id int64, bound bool, now time.Time) (*service.User, bool, error) {
	user := &service.User{ID: id}
	if bound {
		user.ChatGroupJoinedAt, user.ChatGroupBoundAt = &now, &now
	} else {
		user.ChatGroupLeftAt = &now
	}
	r.written = user
	return user, true, nil
}

func TestQQGroupManualBindingHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		id, body string
		status   int
	}{
		{"2", `{"bound":true}`, 200}, {"2", `{"bound":false}`, 200},
		{"bad", `{"bound":true}`, 400}, {"0", `{"bound":true}`, 400},
		{"2", `{}`, 400}, {"2", `{"bound":null}`, 400}, {"2", `{"bound":"true"}`, 400},
	} {
		repo := &qqBindingUsers{}
		h := &UserHandler{userService: service.NewUserService(repo, nil, nil, nil)}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: tc.id}}
		c.Request = httptest.NewRequest("POST", "/api/v1/admin/users/2/chat-group/binding", strings.NewReader(tc.body))
		c.Request.Header.Set("Content-Type", "application/json")
		h.SetQQGroupBinding(c)
		require.Equal(t, tc.status, w.Code, w.Body.String())
		if tc.status == 200 {
			require.NotNil(t, repo.written)
			require.Contains(t, w.Body.String(), `"chat_group_bound":`+strings.TrimSuffix(strings.TrimPrefix(tc.body, `{"bound":`), "}"))
		} else {
			require.Nil(t, repo.written)
		}
	}
}

func TestQQGroupCodeAndLeaveHandlersValidateAndWrite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		body  string
		leave bool
		code  int
	}{
		{`{"binding_code":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","member_id":"00098","qq_nickname":"昵称"}`, false, 200},
		{`{"binding_code":"invalid","member_id":"00098"}`, false, 400},
		{`{"binding_code":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}`, false, 400},
		{`{"member_id":"00098"}`, true, 200},
		{`{}`, true, 400},
		{`{"member_id":" "}`, true, 400},
	} {
		repo := &qqBindingUsers{}
		h := &UserHandler{userService: service.NewUserService(repo, &qqBindingSettings{}, nil, nil)}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/admin/qqbot/chat-group", strings.NewReader(tc.body))
		c.Request.Header.Set("Content-Type", "application/json")
		if tc.leave {
			h.LeaveQQGroup(c)
		} else {
			h.BindQQGroupByCode(c)
		}
		require.Equal(t, tc.code, w.Code, w.Body.String())
		if tc.code == 200 {
			require.NotNil(t, repo.written)
			if tc.leave {
				require.NotNil(t, repo.written.ChatGroupLeftAt)
			} else {
				require.Equal(t, "昵称", repo.written.Notes)
			}
		} else {
			require.Nil(t, repo.written)
		}
	}
}

func TestQQGroupBindingHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		body string
		code int
	}{
		{`{"qq_email":"user2@qq.com","group_id":"00123","member_id":"00098"}`, 200},
		{`{"qq_email":"user2@qq.com","group_id":"00123","member_id":"00098","qq_nickname":"  群友昵称  "}`, 200},
		{`{"qq_email":"user2@qq.com","group_id":"00123","member_id":"00098","qq_nickname":"  "}`, 200},
		{`{"qq_email":"user2@qq.com","group_id":"wrong","member_id":"00098"}`, 403},
		{`{"qq_email":"user2@qq.com","group_id":"00123"}`, 400},
		{`{"qq_email":"user2@qq.com","group_id":123,"member_id":"00098"}`, 400},
		{`{"qq_email":"user2@example.test","group_id":"00123","member_id":"00098"}`, 200},
		{`{"qq_email":" User2@GMAIL.COM ","group_id":"00123","member_id":"00098"}`, 200},
		{`{"qq_email":"not-an-email","group_id":"00123","member_id":"00098"}`, 400},
	} {
		t.Run(tc.body, func(t *testing.T) {
			repo := &qqBindingUsers{}
			h := &UserHandler{userService: service.NewUserService(repo, &qqBindingSettings{}, nil, nil)}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/qqbot/chat-group/bind", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			h.BindQQGroup(c)
			require.Equal(t, tc.code, w.Code, w.Body.String())
			if tc.code != 200 {
				require.Nil(t, repo.written)
				return
			}
			var envelope struct {
				Data struct {
					UserID   int64     `json:"user_id"`
					MemberID string    `json:"chat_group_user_id"`
					JoinedAt time.Time `json:"chat_group_joined_at"`
					BoundAt  time.Time `json:"chat_group_bound_at"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
			require.EqualValues(t, 2, envelope.Data.UserID)
			require.Equal(t, "00098", envelope.Data.MemberID)
			require.Equal(t, envelope.Data.JoinedAt, envelope.Data.BoundAt)
			if strings.Contains(tc.body, "群友昵称") {
				require.Equal(t, "群友昵称", repo.written.Notes)
			} else {
				require.Equal(t, "private", repo.written.Notes)
			}
			require.NotContains(t, w.Body.String(), "balance")
			require.NotContains(t, w.Body.String(), "private")
		})
	}
}
