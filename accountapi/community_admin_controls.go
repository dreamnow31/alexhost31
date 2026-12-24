package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type CommunityAdminControls interface {
	DeleteSupportTicket(context.Context, AdminIdentity, string) error
	SetGlobalChatEnabled(context.Context, AdminIdentity, bool) error
	GlobalChatEnabled(context.Context) (bool, error)
	ClearGlobalChat(context.Context, AdminIdentity) (int64, error)
}

func (s *PostgresStore) DeleteSupportTicket(ctx context.Context, admin AdminIdentity, conversationID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	var exists bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM support_conversations WHERE id=$1::uuid AND kind='ticket')`, conversationID).Scan(&exists)
	if err != nil { return err }
	if !exists { return ErrCommunityNotFound }
	if _, err = tx.ExecContext(ctx, `DELETE FROM support_conversations WHERE id=$1::uuid AND kind='ticket'`, conversationID); err != nil {
		return fmt.Errorf("delete support ticket: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO admin_audit_events(actor_admin_id,actor_email,actor_role,action,resource_type,resource_id,details)
		VALUES($1::uuid,$2,$3,'support.ticket.delete','support_ticket',$4,'{}'::jsonb)`, admin.ID, admin.Email, admin.Role, conversationID); err != nil {
		return fmt.Errorf("audit support ticket deletion: %w", err)
	}
	return tx.Commit()
}

func (s *PostgresStore) GlobalChatEnabled(ctx context.Context) (bool, error) {
	var enabled bool
	err := s.db.QueryRowContext(ctx, `SELECT enabled FROM support_chat_settings WHERE singleton=TRUE`).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) { return true, nil }
	if err != nil { return false, fmt.Errorf("read global chat setting: %w", err) }
	return enabled, nil
}

func (s *PostgresStore) SetGlobalChatEnabled(ctx context.Context, admin AdminIdentity, enabled bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	var lockedID string
	if err = tx.QueryRowContext(ctx, `SELECT id::text FROM support_conversations WHERE id=$1::uuid AND kind='global' FOR UPDATE`, globalCommunityConversationID).Scan(&lockedID); err != nil {
		return fmt.Errorf("lock global chat for settings update: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO support_chat_settings(singleton,enabled,updated_at,updated_by)
		VALUES(TRUE,$1,now(),$2::uuid)
		ON CONFLICT(singleton) DO UPDATE SET enabled=EXCLUDED.enabled,updated_at=now(),updated_by=EXCLUDED.updated_by`, enabled, admin.ID); err != nil {
		return fmt.Errorf("update global chat setting: %w", err)
	}
	action := "chat.global.disable"
	if enabled { action = "chat.global.enable" }
	if _, err = tx.ExecContext(ctx, `INSERT INTO admin_audit_events(actor_admin_id,actor_email,actor_role,action,resource_type,resource_id,details)
		VALUES($1::uuid,$2,$3,$4,'global_chat','00000000-0000-4000-8000-000000000001',jsonb_build_object('enabled',$5::boolean))`, admin.ID, admin.Email, admin.Role, action, enabled); err != nil {
		return fmt.Errorf("audit global chat setting: %w", err)
	}
	return tx.Commit()
}

func (s *PostgresStore) ClearGlobalChat(ctx context.Context, admin AdminIdentity) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { return 0, err }
	defer tx.Rollback()
	var lockedID string
	if err = tx.QueryRowContext(ctx, `SELECT id::text FROM support_conversations WHERE id=$1::uuid AND kind='global' FOR UPDATE`, globalCommunityConversationID).Scan(&lockedID); err != nil {
		return 0, fmt.Errorf("lock global chat for clearing: %w", err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM support_messages WHERE conversation_id=$1::uuid`, globalCommunityConversationID)
	if err != nil { return 0, fmt.Errorf("clear global chat: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return 0, err }
	if _, err = tx.ExecContext(ctx, `UPDATE support_conversations SET updated_at=now(),last_message_at=now() WHERE id=$1::uuid AND kind='global'`, globalCommunityConversationID); err != nil { return 0, err }
	if _, err = tx.ExecContext(ctx, `INSERT INTO admin_audit_events(actor_admin_id,actor_email,actor_role,action,resource_type,resource_id,details)
		VALUES($1::uuid,$2,$3,'chat.global.clear','global_chat','00000000-0000-4000-8000-000000000001',jsonb_build_object('deleted_messages',$4::bigint))`, admin.ID, admin.Email, admin.Role, count); err != nil {
		return 0, fmt.Errorf("audit global chat clear: %w", err)
	}
	if err = tx.Commit(); err != nil { return 0, err }
	return count, nil
}
