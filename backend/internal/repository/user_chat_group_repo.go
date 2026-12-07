package repository

import (
	"context"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.ChatGroupRepository = (*userRepository)(nil)

func (r *userRepository) GetChatGroupBindingCode(ctx context.Context, userID int64, candidate string, reset bool) (string, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.Client().User.Query().Where(dbuser.IDEQ(userID)).ForUpdate().Only(ctx); err != nil {
		return "", translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	exec := txAwareSQLExecutor(dbent.NewTxContext(ctx, tx), r.sql, r.client)
	rows, err := exec.QueryContext(ctx, `INSERT INTO user_chat_group_binding_codes(user_id,code) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET code=CASE WHEN $3 THEN EXCLUDED.code ELSE user_chat_group_binding_codes.code END RETURNING code`, userID, candidate, reset)
	if err != nil {
		return "", err
	}
	var code string
	if rows.Next() {
		err = rows.Scan(&code)
	} else {
		err = rows.Err()
		if err == nil {
			err = service.ErrUserNotFound
		}
	}
	rows.Close()
	if err != nil {
		return "", err
	}
	return code, tx.Commit()
}

func (r *userRepository) BindChatGroup(ctx context.Context, userID int64, code, memberID, nickname string, now time.Time) (*service.User, bool, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	txCtx := dbent.NewTxContext(ctx, tx)
	exec := txAwareSQLExecutor(txCtx, r.sql, r.client)
	release, err := lockRepositoryScopedKeys(txCtx, tx.Client(), exec, "chat-group-member:"+memberID)
	if err != nil {
		return nil, false, err
	}
	defer release()
	if code != "" {
		rows, queryErr := exec.QueryContext(ctx, `SELECT user_id FROM user_chat_group_binding_codes WHERE code=$1`, code)
		if queryErr != nil {
			return nil, false, queryErr
		}
		if rows.Next() {
			err = rows.Scan(&userID)
		} else {
			err = rows.Err()
			if err == nil {
				err = service.ErrChatGroupBindingCodeInvalid
			}
		}
		rows.Close()
		if err != nil {
			return nil, false, err
		}
	}
	user, err := tx.Client().User.Query().Where(dbuser.IDEQ(userID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, false, translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	if code != "" {
		// Lock the user before consuming the code, matching generation/reset lock order.
		result, deleteErr := exec.ExecContext(ctx, `DELETE FROM user_chat_group_binding_codes WHERE user_id=$1 AND code=$2`, userID, code)
		if deleteErr != nil {
			return nil, false, deleteErr
		}
		count, countErr := result.RowsAffected()
		if countErr != nil {
			return nil, false, countErr
		}
		if count != 1 {
			return nil, false, service.ErrChatGroupBindingCodeInvalid
		}
	}
	other, err := tx.Client().User.Query().Where(dbuser.ChatGroupUserIDEQ(memberID), dbuser.IDNEQ(userID)).Exist(ctx)
	if err != nil {
		return nil, false, err
	}
	if other {
		return nil, false, service.ErrChatGroupMemberConflict
	}
	joined := user.ChatGroupBoundAt == nil || user.ChatGroupLeftAt != nil || user.ChatGroupUserID != memberID
	update := tx.Client().User.UpdateOneID(userID).SetChatGroupUserID(memberID).SetChatGroupJoinedAt(now).SetChatGroupBoundAt(now).ClearChatGroupLeftAt()
	if nickname != "" {
		update.SetNotes(nickname)
	}
	user, err = update.Save(ctx)
	if err != nil {
		return nil, false, err
	}
	if code == "" {
		if _, err = exec.ExecContext(ctx, `DELETE FROM user_chat_group_binding_codes WHERE user_id=$1`, userID); err != nil {
			return nil, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return userEntityToService(user), joined, nil
}

func (r *userRepository) LeaveChatGroup(ctx context.Context, memberID string, now time.Time) (*service.User, bool, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	txCtx := dbent.NewTxContext(ctx, tx)
	release, err := lockRepositoryScopedKeys(txCtx, tx.Client(), txAwareSQLExecutor(txCtx, r.sql, r.client), "chat-group-member:"+memberID)
	if err != nil {
		return nil, false, err
	}
	defer release()
	users, err := tx.Client().User.Query().Where(dbuser.ChatGroupUserIDEQ(memberID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, false, err
	}
	if len(users) == 0 {
		return nil, false, service.ErrUserNotFound
	}
	if len(users) != 1 {
		return nil, false, service.ErrChatGroupMemberConflict
	}
	changed := users[0].ChatGroupLeftAt == nil
	user, err := tx.Client().User.UpdateOneID(users[0].ID).SetChatGroupLeftAt(now).Save(ctx)
	if err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return userEntityToService(user), changed, nil
}

func (r *userRepository) SetChatGroupBinding(ctx context.Context, userID int64, bound bool, now time.Time) (*service.User, bool, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	user, err := tx.Client().User.Query().Where(dbuser.IDEQ(userID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, false, translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	wasBound := user.ChatGroupBoundAt != nil && user.ChatGroupLeftAt == nil
	update := tx.Client().User.UpdateOneID(userID)
	if bound {
		if !wasBound {
			update.SetChatGroupJoinedAt(now).SetChatGroupBoundAt(now).ClearChatGroupLeftAt()
		}
	} else {
		update.SetChatGroupUserID("").ClearChatGroupBoundAt()
		if user.ChatGroupLeftAt == nil {
			update.SetChatGroupLeftAt(now)
		}
	}
	user, err = update.Save(ctx)
	if err != nil {
		return nil, false, err
	}
	exec := txAwareSQLExecutor(dbent.NewTxContext(ctx, tx), r.sql, r.client)
	if _, err = exec.ExecContext(ctx, `DELETE FROM user_chat_group_binding_codes WHERE user_id=$1`, userID); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return userEntityToService(user), wasBound != bound, nil
}
