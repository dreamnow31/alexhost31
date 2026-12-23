package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

var (
	ErrRegistrationEmailOutboxEmpty = errors.New("registration email outbox is empty")
	ErrRegistrationEmailLeaseLost = errors.New("registration email outbox lease lost")
)

type RegistrationEmailDelivery struct {
	ID string
	RegistrationID string
	Recipient string
	Ciphertext []byte
	KeyVersion int
	AttemptCount int
	MaxAttempts int
	LeaseOwner string
}

type RegistrationEmailOutboxStore interface {
	ClaimRegistrationEmail(ctx context.Context, worker string, lease time.Duration) (RegistrationEmailDelivery, error)
	CompleteRegistrationEmail(ctx context.Context, registrationID, worker string) error
	RetryRegistrationEmail(ctx context.Context, registrationID, worker, errorCode string, delay time.Duration) error
}

// ClaimRegistrationEmail leases one message. The email address is joined from
// the pending-registration row and is never duplicated in the outbox table.
func (s *PostgresStore) ClaimRegistrationEmail(ctx context.Context, worker string, lease time.Duration) (RegistrationEmailDelivery, error) {
	worker = strings.TrimSpace(worker)
	if worker == "" || len(worker) > 128 {
		return RegistrationEmailDelivery{}, errors.New("worker id must contain 1-128 characters")
	}
	if lease < 10*time.Second || lease > 5*time.Minute {
		return RegistrationEmailDelivery{}, errors.New("lease duration must be between 10 seconds and 5 minutes")
	}

	// Remove expired pending registrations; the FK removes their obsolete mail.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM pending_account_registrations WHERE expires_at<=now()`); err != nil {
		return RegistrationEmailDelivery{}, fmt.Errorf("expire pending registration email: %w", err)
	}
	// A worker that exhausted its attempts is terminally dead-lettered when its
	// lease expires, rather than remaining stuck in 'sending'.
	if _, err := s.db.ExecContext(ctx, `
		UPDATE registration_email_outbox
		SET status='dead_letter',lease_owner=NULL,lease_expires_at=NULL,
		    last_error_code='attempts_exhausted',updated_at=now()
		WHERE status='sending' AND lease_expires_at<=now()
		  AND attempt_count>=max_attempts`); err != nil {
		return RegistrationEmailDelivery{}, fmt.Errorf("dead-letter exhausted registration email: %w", err)
	}

	var item RegistrationEmailDelivery
	var expires time.Time
	err := s.db.QueryRowContext(ctx, `
		WITH candidate AS (
			SELECT o.id
			FROM registration_email_outbox o
			JOIN pending_account_registrations p ON p.id=o.registration_id
			WHERE p.expires_at>now() AND o.attempt_count<o.max_attempts
			  AND ((o.status='pending' AND o.available_at<=now())
			       OR (o.status='sending' AND o.lease_expires_at<=now()))
			ORDER BY o.available_at,o.created_at,o.id
			LIMIT 1
			FOR UPDATE OF o SKIP LOCKED
		), claimed AS (
			UPDATE registration_email_outbox o
			SET status='sending',lease_owner=$1,
			    lease_expires_at=now()+($2 * interval '1 second'),
			    attempt_count=o.attempt_count+1,updated_at=now()
			FROM candidate c WHERE o.id=c.id
			RETURNING o.id::text,o.registration_id::text,o.encrypted_token,
			          o.key_version,o.attempt_count,o.max_attempts,o.lease_expires_at
		)
		SELECT c.id,c.registration_id,p.email_normalized,c.encrypted_token,
		       c.key_version,c.attempt_count,c.max_attempts,c.lease_expires_at
		FROM claimed c JOIN pending_account_registrations p ON p.id=c.registration_id::uuid`,
		worker, lease.Seconds()).Scan(&item.ID,&item.RegistrationID,&item.Recipient,&item.Ciphertext,
			&item.KeyVersion,&item.AttemptCount,&item.MaxAttempts,&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return RegistrationEmailDelivery{}, ErrRegistrationEmailOutboxEmpty
	}
	if err != nil {
		return RegistrationEmailDelivery{}, fmt.Errorf("claim registration email: %w", err)
	}
	item.LeaseOwner = worker
	return item,nil
}

// CompleteRegistrationEmail clears ciphertext after SMTP acceptance. A stale
// worker cannot acknowledge a message after another worker reclaimed its lease.
func (s *PostgresStore) CompleteRegistrationEmail(ctx context.Context, registrationID, worker string) error {
	result,err:=s.db.ExecContext(ctx,`
		UPDATE registration_email_outbox
		SET status='completed',encrypted_token=''::bytea,completed_at=now(),
		    lease_owner=NULL,lease_expires_at=NULL,last_error_code=NULL,updated_at=now()
		WHERE registration_id=$1::uuid AND status='sending' AND lease_owner=$2
		  AND lease_expires_at>now()`,registrationID,worker)
	if err!=nil{return fmt.Errorf("complete registration email: %w",err)}
	n,err:=result.RowsAffected()
	if err!=nil{return fmt.Errorf("inspect completed registration email: %w",err)}
	if n!=1{return ErrRegistrationEmailLeaseLost}
	return nil
}

// RetryRegistrationEmail persists only a machine-readable error code.
func (s *PostgresStore) RetryRegistrationEmail(ctx context.Context, registrationID, worker, errorCode string, delay time.Duration) error {
	if !outboxErrorCodePattern.MatchString(errorCode){return errors.New("invalid registration email error code")}
	if delay<0 || delay>time.Hour{return errors.New("registration email retry delay must be between 0 and 1 hour")}
	result,err:=s.db.ExecContext(ctx,`
		UPDATE registration_email_outbox
		SET status=CASE WHEN attempt_count>=max_attempts THEN 'dead_letter' ELSE 'pending' END,
		    available_at=now()+($1 * interval '1 second'),
		    lease_owner=NULL,lease_expires_at=NULL,last_error_code=$2,updated_at=now()
		WHERE registration_id=$3::uuid AND status='sending' AND lease_owner=$4
		  AND lease_expires_at>now()`,delay.Seconds(),errorCode,registrationID,worker)
	if err!=nil{return fmt.Errorf("retry registration email: %w",err)}
	n,err:=result.RowsAffected()
	if err!=nil{return fmt.Errorf("inspect registration email retry: %w",err)}
	if n!=1{return ErrRegistrationEmailLeaseLost}
	return nil
}

type RegistrationEmailWorker struct {
	Store RegistrationEmailOutboxStore
	Cipher *RegistrationDeliveryCipher
	SMTP SMTPConfig
	PublicHTTPSOrigin string
	WorkerID string
	Lease time.Duration
}

func (w RegistrationEmailWorker) RunOne(ctx context.Context) (bool,error) {
	if w.Store==nil || w.Cipher==nil || w.WorkerID=="" {
		return false,errors.New("registration email worker is not configured")
	}
	verificationURL,err:=registrationVerificationURL(w.PublicHTTPSOrigin,"validation-token")
	if err!=nil {
		return false,err
	}
	lease:=w.Lease
	if lease==0{lease=45*time.Second}
	item,err:=w.Store.ClaimRegistrationEmail(ctx,w.WorkerID,lease)
	if errors.Is(err,ErrRegistrationEmailOutboxEmpty){return false,nil}
	if err!=nil{return false,err}
	if item.KeyVersion!=1 {
		if retryErr:=w.Store.RetryRegistrationEmail(ctx,item.RegistrationID,w.WorkerID,"unsupported_key_version",time.Hour);retryErr!=nil{return true,retryErr}
		return true,errors.New("registration email uses an unsupported encryption key version")
	}
	token,err:=w.Cipher.Open(item.RegistrationID,item.Recipient,item.Ciphertext)
	if err!=nil {
		if retryErr:=w.Store.RetryRegistrationEmail(ctx,item.RegistrationID,w.WorkerID,"ciphertext_invalid",time.Hour);retryErr!=nil{return true,retryErr}
		return true,errors.New("registration email ciphertext could not be authenticated")
	}
	verificationURL,err=registrationVerificationURL(w.PublicHTTPSOrigin,token)
	if err!=nil {
		if retryErr:=w.Store.RetryRegistrationEmail(ctx,item.RegistrationID,w.WorkerID,"invalid_public_origin",time.Hour);retryErr!=nil{return true,retryErr}
		return true,err
	}
	sendErr:=w.SMTP.SendVerificationEmail(ctx,item.Recipient,verificationURL)
	if sendErr!=nil {
		delay:=registrationEmailRetryDelay(item.AttemptCount)
		if retryErr:=w.Store.RetryRegistrationEmail(ctx,item.RegistrationID,w.WorkerID,"smtp_delivery_failed",delay);retryErr!=nil{return true,retryErr}
		return true,errors.New("registration email delivery failed")
	}
	if err:=w.Store.CompleteRegistrationEmail(ctx,item.RegistrationID,w.WorkerID);err!=nil{return true,err}
	return true,nil
}

func registrationEmailRetryDelay(attempt int) time.Duration {
	if attempt<1{attempt=1}
	delay:=15*time.Second
	for i:=1;i<attempt && delay<30*time.Minute;i++{delay*=2}
	if delay>30*time.Minute{delay=30*time.Minute}
	return delay
}

func registrationVerificationURL(publicOrigin, token string) (string,error) {
	if token=="" || len(token)>128 {
		return "",errors.New("invalid registration verification token")
	}
	origin,err:=url.Parse(publicOrigin)
	if err!=nil || origin.Scheme!="https" || origin.Host=="" || origin.User!=nil ||
		origin.RawQuery!="" || origin.Fragment!="" || (origin.Path!="" && origin.Path!="/") {
		return "",errors.New("registration email public origin must be an HTTPS origin without path, query, or fragment")
	}
	origin.Path="/verify-email"
	fragment:=url.Values{}
	fragment.Set("token",token)
	origin.Fragment=fragment.Encode()
	return origin.String(),nil
}

