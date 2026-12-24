package accountapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	globalCommunityConversationID = "00000000-0000-4000-8000-000000000001"
	maxCommunityMessageBytes = 4000
	maxCommunityAttachmentBytes = 8 << 20
	maxCommunityRequestBytes = 20 << 20
	maxCommunityAttachments = 4
)

type CommunityUpload struct {
	FileName string
	ContentType string
	Data []byte
}

type CommunityAttachment struct {
	ID string `json:"id"`
	FileName string `json:"file_name"`
	ContentType string `json:"content_type"`
	ByteSize int64 `json:"byte_size"`
	DownloadURL string `json:"download_url"`
}

type CommunityMessage struct {
	ID int64 `json:"id"`
	SenderType string `json:"sender_type"`
	SenderName string `json:"sender_name"`
	Body string `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	Attachments []CommunityAttachment `json:"attachments"`
}

type CommunityConversation struct {
	ID string `json:"id"`
	Kind string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	Status string `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
	LastMessageAt time.Time `json:"last_message_at"`
	LastMessage string `json:"last_message,omitempty"`
}

type CommunityAttachmentDownload struct {
	FileName string
	ContentType string
	Data []byte
}

type CommunityStore interface {
	CreateSupportTicket(context.Context, string, string, string, []CommunityUpload) (CommunityConversation, CommunityMessage, error)
	ListSupportTickets(context.Context, string) ([]CommunityConversation, error)
	ListAdminSupportTickets(context.Context, string) ([]CommunityConversation, error)
	ListCommunityMessages(context.Context, string, *AdminIdentity, string, int64, int) ([]CommunityMessage, error)
	SendCommunityMessage(context.Context, string, *AdminIdentity, string, string, []CommunityUpload) (CommunityMessage, error)
	UpdateSupportTicketStatus(context.Context, AdminIdentity, string, string) (CommunityConversation, error)
	GetCommunityAttachment(context.Context, string, *AdminIdentity, string) (CommunityAttachmentDownload, error)
}

var (
	ErrCommunityUnauthorized = errors.New("community session is invalid")
	ErrCommunityNotFound = errors.New("community conversation not found")
	ErrCommunityForbidden = errors.New("community conversation access denied")
	ErrCommunityClosed = errors.New("support ticket is closed")
	ErrCommunityDisabled = errors.New("global chat is disabled by administrator")
	ErrCommunityInvalid = errors.New("community request is invalid")
)

func (s *PostgresStore) communityAccountID(ctx context.Context, token string) (string,error) {
	if strings.TrimSpace(token)=="" || len(token)>256 { return "",ErrCommunityUnauthorized }
	hash:=sha256.Sum256([]byte(token))
	var accountID string
	err:=s.db.QueryRowContext(ctx,`SELECT a.id::text FROM account_sessions x
		JOIN accounts a ON a.id=x.account_id
		WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE`,hash[:]).Scan(&accountID)
	if errors.Is(err,sql.ErrNoRows) { return "",ErrCommunityUnauthorized }
	if err!=nil { return "",fmt.Errorf("resolve community account: %w",err) }
	return accountID,nil
}

func validateCommunityUploads(uploads []CommunityUpload) error {
	if len(uploads)>maxCommunityAttachments { return ErrCommunityInvalid }
	total:=0
	for _,upload:=range uploads {
		if len(upload.Data)==0 || len(upload.Data)>maxCommunityAttachmentBytes { return ErrCommunityInvalid }
		total+=len(upload.Data)
		if total>maxCommunityRequestBytes { return ErrCommunityInvalid }
		if upload.FileName=="" || len(upload.FileName)>180 { return ErrCommunityInvalid }
		switch upload.ContentType {
		case "image/jpeg","image/png","image/webp","image/gif","application/pdf","text/plain":
		default: return ErrCommunityInvalid
		}
	}
	return nil
}

func (s *PostgresStore) insertCommunityAttachments(ctx context.Context, tx *sql.Tx, messageID int64, uploads []CommunityUpload) ([]CommunityAttachment,error) {
	if err:=validateCommunityUploads(uploads);err!=nil { return nil,err }
	result:=make([]CommunityAttachment,0,len(uploads))
	for _,upload:=range uploads {
		sum:=sha256.Sum256(upload.Data)
		var item CommunityAttachment
		err:=tx.QueryRowContext(ctx,`INSERT INTO support_message_attachments(message_id,file_name,content_type,byte_size,sha256,data)
			VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text,file_name,content_type,byte_size`,
			messageID,upload.FileName,upload.ContentType,len(upload.Data),sum[:],upload.Data).
			Scan(&item.ID,&item.FileName,&item.ContentType,&item.ByteSize)
		if err!=nil { return nil,fmt.Errorf("save community attachment: %w",err) }
		item.DownloadURL="/api/v1/chat/attachments/"+item.ID
		result=append(result,item)
	}
	return result,nil
}

func (s *PostgresStore) CreateSupportTicket(ctx context.Context, token, subject, body string, uploads []CommunityUpload) (CommunityConversation,CommunityMessage,error) {
	subject=strings.TrimSpace(subject); body=strings.TrimSpace(body)
	if len(subject)<3 || len(subject)>160 || len(body)>maxCommunityMessageBytes || (body==""&&len(uploads)==0) || validateCommunityUploads(uploads)!=nil { return CommunityConversation{},CommunityMessage{},ErrCommunityInvalid }
	accountID,err:=s.communityAccountID(ctx,token); if err!=nil { return CommunityConversation{},CommunityMessage{},err }
	tx,err:=s.db.BeginTx(ctx,nil); if err!=nil { return CommunityConversation{},CommunityMessage{},fmt.Errorf("begin support ticket: %w",err) }; defer tx.Rollback()
	var conversation CommunityConversation
	err=tx.QueryRowContext(ctx,`INSERT INTO support_conversations(kind,account_id,subject,status)
		VALUES('ticket',$1::uuid,$2,'waiting_support')
		RETURNING id::text,kind,subject,status,updated_at,last_message_at`,accountID,subject).
		Scan(&conversation.ID,&conversation.Kind,&conversation.Subject,&conversation.Status,&conversation.UpdatedAt,&conversation.LastMessageAt)
	if err!=nil { return CommunityConversation{},CommunityMessage{},fmt.Errorf("create support ticket: %w",err) }
	message,err:=s.insertCommunityMessage(ctx,tx,conversation.ID,"customer",accountID,"",body,uploads)
	if err!=nil { return CommunityConversation{},CommunityMessage{},err }
	if err=tx.Commit();err!=nil { return CommunityConversation{},CommunityMessage{},fmt.Errorf("commit support ticket: %w",err) }
	conversation.LastMessage=body
	return conversation,message,nil
}

func (s *PostgresStore) ListSupportTickets(ctx context.Context, token string) ([]CommunityConversation,error) {
	accountID,err:=s.communityAccountID(ctx,token); if err!=nil { return nil,err }
	rows,err:=s.db.QueryContext(ctx,`SELECT c.id::text,c.kind,c.subject,c.status,c.updated_at,c.last_message_at,
		COALESCE((SELECT m.body FROM support_messages m WHERE m.conversation_id=c.id ORDER BY m.id DESC LIMIT 1),'')
		FROM support_conversations c WHERE c.kind='ticket' AND c.account_id=$1::uuid
		ORDER BY c.last_message_at DESC LIMIT 100`,accountID)
	if err!=nil { return nil,fmt.Errorf("list support tickets: %w",err) }; defer rows.Close()
	result:=make([]CommunityConversation,0)
	for rows.Next(){ var item CommunityConversation; if err:=rows.Scan(&item.ID,&item.Kind,&item.Subject,&item.Status,&item.UpdatedAt,&item.LastMessageAt,&item.LastMessage);err!=nil{return nil,err}; result=append(result,item) }
	if err:=rows.Err();err!=nil{return nil,err}
	return result,nil
}

func (s *PostgresStore) ListAdminSupportTickets(ctx context.Context,status string) ([]CommunityConversation,error) {
	status=strings.TrimSpace(status)
	if status!="" { switch status {case "open","waiting_customer","waiting_support","resolved","closed":default:return nil,ErrCommunityInvalid} }
	rows,err:=s.db.QueryContext(ctx,`SELECT c.id::text,c.kind,c.subject,c.status,c.updated_at,c.last_message_at,
		COALESCE((SELECT m.body FROM support_messages m WHERE m.conversation_id=c.id ORDER BY m.id DESC LIMIT 1),'')
		FROM support_conversations c WHERE c.kind='ticket' AND ($1='' OR c.status=$1)
		ORDER BY CASE WHEN c.status IN ('open','waiting_support') THEN 0 ELSE 1 END,c.last_message_at DESC LIMIT 500`,status)
	if err!=nil{return nil,fmt.Errorf("list administrator support tickets: %w",err)}; defer rows.Close()
	result:=make([]CommunityConversation,0)
	for rows.Next(){var item CommunityConversation;if err:=rows.Scan(&item.ID,&item.Kind,&item.Subject,&item.Status,&item.UpdatedAt,&item.LastMessageAt,&item.LastMessage);err!=nil{return nil,err};result=append(result,item)}
	if err:=rows.Err();err!=nil{return nil,err};return result,nil
}

func (s *PostgresStore) insertCommunityMessage(ctx context.Context,tx *sql.Tx,conversationID,senderType,accountID,adminID,body string,uploads []CommunityUpload)(CommunityMessage,error){
	if len(body)>maxCommunityMessageBytes || (strings.TrimSpace(body)==""&&len(uploads)==0) || validateCommunityUploads(uploads)!=nil {return CommunityMessage{},ErrCommunityInvalid}
	var account any; if accountID!="" {account=accountID}
	var admin any; if adminID!="" {admin=adminID}
	var item CommunityMessage
	err:=tx.QueryRowContext(ctx,`INSERT INTO support_messages(conversation_id,sender_type,sender_account_id,sender_admin_id,body)
		VALUES($1::uuid,$2,$3::uuid,$4::uuid,$5) RETURNING id,sender_type,body,created_at`,
		conversationID,senderType,account,admin,body).Scan(&item.ID,&item.SenderType,&item.Body,&item.CreatedAt)
	if err!=nil{return CommunityMessage{},fmt.Errorf("save community message: %w",err)}
	item.Attachments,err=s.insertCommunityAttachments(ctx,tx,item.ID,uploads);if err!=nil{return CommunityMessage{},err}
	if senderType=="customer" {
		_,err=tx.ExecContext(ctx,`UPDATE support_conversations SET updated_at=now(),last_message_at=now(),status=CASE WHEN kind='ticket' THEN 'waiting_support' ELSE status END WHERE id=$1::uuid`,conversationID)
	}else{
		_,err=tx.ExecContext(ctx,`UPDATE support_conversations SET updated_at=now(),last_message_at=now(),status=CASE WHEN kind='ticket' THEN 'waiting_customer' ELSE status END WHERE id=$1::uuid`,conversationID)
	}
	if err!=nil{return CommunityMessage{},fmt.Errorf("update conversation activity: %w",err)}
	if senderType=="customer" {item.SenderName="Вы"} else {item.SenderName="Поддержка"}
	return item,nil
}

func (s *PostgresStore) authorizeCommunityConversation(ctx context.Context,tx *sql.Tx,conversationID,accountID string,admin *AdminIdentity)(string,error){
	var kind,owner string
	err:=tx.QueryRowContext(ctx,`SELECT kind,COALESCE(account_id::text,'') FROM support_conversations WHERE id=$1::uuid`,conversationID).Scan(&kind,&owner)
	if errors.Is(err,sql.ErrNoRows){return "",ErrCommunityNotFound};if err!=nil{return "",err}
	if kind=="global" {if accountID==""&&admin==nil{return "",ErrCommunityUnauthorized};return kind,nil}
	if admin!=nil {
		if !AdminHasPermission(admin.Role,"support.read"){return "",ErrCommunityForbidden}
		return kind,nil
	}
	if accountID==""{return "",ErrCommunityUnauthorized};if owner!=accountID{return "",ErrCommunityForbidden}
	return kind,nil
}

func (s *PostgresStore) SendCommunityMessage(ctx context.Context,token string,admin *AdminIdentity,conversationID,body string,uploads []CommunityUpload)(CommunityMessage,error){
	body=strings.TrimSpace(body)
	if len(body)>maxCommunityMessageBytes||(body==""&&len(uploads)==0)||validateCommunityUploads(uploads)!=nil{return CommunityMessage{},ErrCommunityInvalid}
	accountID:=""
	var err error
	if admin==nil {accountID,err=s.communityAccountID(ctx,token);if err!=nil{return CommunityMessage{},err}}
	tx,err:=s.db.BeginTx(ctx,nil);if err!=nil{return CommunityMessage{},err};defer tx.Rollback()
	kind,err:=s.authorizeCommunityConversation(ctx,tx,conversationID,accountID,admin);if err!=nil{return CommunityMessage{},err}
	if kind=="global" && admin==nil {
		// Share the global conversation row with customer sends. Admin setting
		// changes take an exclusive lock on the same row, so no send can race
		// past a completed disable operation.
		var lockedID string
		if err=tx.QueryRowContext(ctx,`SELECT id::text FROM support_conversations WHERE id=$1::uuid AND kind='global' FOR SHARE`,conversationID).Scan(&lockedID);err!=nil {
			if errors.Is(err,sql.ErrNoRows){return CommunityMessage{},ErrCommunityNotFound}
			return CommunityMessage{},err
		}
		var enabled bool
		err=tx.QueryRowContext(ctx,`SELECT enabled FROM support_chat_settings WHERE singleton=TRUE`).Scan(&enabled)
		if err!=nil && !errors.Is(err,sql.ErrNoRows){return CommunityMessage{},fmt.Errorf("read global chat setting: %w",err)}
		if err==nil && !enabled{return CommunityMessage{},ErrCommunityDisabled}
	}
	var status string
	if kind=="ticket" {if err=tx.QueryRowContext(ctx,`SELECT status FROM support_conversations WHERE id=$1::uuid FOR UPDATE`,conversationID).Scan(&status);err!=nil{return CommunityMessage{},err};if status=="closed"{return CommunityMessage{},ErrCommunityClosed}}
	senderType:="customer";adminID:=""
	if admin!=nil {senderType="admin";adminID=admin.ID}
	item,err:=s.insertCommunityMessage(ctx,tx,conversationID,senderType,accountID,adminID,body,uploads);if err!=nil{return CommunityMessage{},err}
	if err=tx.Commit();err!=nil{return CommunityMessage{},fmt.Errorf("commit community message: %w",err)}
	return item,nil
}

func (s *PostgresStore) ListCommunityMessages(ctx context.Context,token string,admin *AdminIdentity,conversationID string,afterID int64,limit int)([]CommunityMessage,error){
	if limit<1||limit>100{limit=50};if afterID<0{return nil,ErrCommunityInvalid}
	accountID:=""
	var err error
	if admin==nil {accountID,err=s.communityAccountID(ctx,token);if err!=nil{return nil,err}}
	tx,err:=s.db.BeginTx(ctx,&sql.TxOptions{ReadOnly:true});if err!=nil{return nil,err};defer tx.Rollback()
	_,err=s.authorizeCommunityConversation(ctx,tx,conversationID,accountID,admin);if err!=nil{return nil,err}
	rows,err:=tx.QueryContext(ctx,`SELECT m.id,m.sender_type,m.body,m.created_at,
		CASE WHEN m.sender_type='customer' THEN COALESCE(a.username,'Пользователь')
		     WHEN m.sender_type='admin' THEN COALESCE(u.email,'Поддержка') ELSE 'Система' END
		FROM support_messages m LEFT JOIN accounts a ON a.id=m.sender_account_id
		LEFT JOIN admin_users u ON u.id=m.sender_admin_id
		WHERE m.conversation_id=$1::uuid AND m.id>$2 ORDER BY m.id ASC LIMIT $3`,conversationID,afterID,limit)
	if err!=nil{return nil,fmt.Errorf("list community messages: %w",err)}
	result:=make([]CommunityMessage,0)
	for rows.Next(){var item CommunityMessage;if err:=rows.Scan(&item.ID,&item.SenderType,&item.Body,&item.CreatedAt,&item.SenderName);err!=nil{rows.Close();return nil,err};item.Attachments=[]CommunityAttachment{};result=append(result,item)}
	if err:=rows.Err();err!=nil{rows.Close();return nil,err};rows.Close()
	for i:=range result{
		attachments,err:=tx.QueryContext(ctx,`SELECT id::text,file_name,content_type,byte_size FROM support_message_attachments WHERE message_id=$1 ORDER BY created_at,id`,result[i].ID)
		if err!=nil{return nil,err}
		for attachments.Next(){var item CommunityAttachment;if err:=attachments.Scan(&item.ID,&item.FileName,&item.ContentType,&item.ByteSize);err!=nil{attachments.Close();return nil,err};item.DownloadURL="/api/v1/chat/attachments/"+item.ID;result[i].Attachments=append(result[i].Attachments,item)}
		if err:=attachments.Err();err!=nil{attachments.Close();return nil,err};attachments.Close()
	}
	if err=tx.Commit();err!=nil{return nil,err};return result,nil
}

func (s *PostgresStore) UpdateSupportTicketStatus(ctx context.Context,admin AdminIdentity,conversationID,status string)(CommunityConversation,error){
	switch status{case "open","waiting_customer","waiting_support","resolved","closed":default:return CommunityConversation{},ErrCommunityInvalid}
	tx,err:=s.db.BeginTx(ctx,nil);if err!=nil{return CommunityConversation{},err};defer tx.Rollback()
	var item CommunityConversation
	err=tx.QueryRowContext(ctx,`UPDATE support_conversations SET status=$2,updated_at=now()
		WHERE id=$1::uuid AND kind='ticket'
		RETURNING id::text,kind,subject,status,updated_at,last_message_at`,conversationID,status).
		Scan(&item.ID,&item.Kind,&item.Subject,&item.Status,&item.UpdatedAt,&item.LastMessageAt)
	if errors.Is(err,sql.ErrNoRows){return CommunityConversation{},ErrCommunityNotFound};if err!=nil{return CommunityConversation{},err}
	if _,err=tx.ExecContext(ctx,`INSERT INTO admin_audit_events(actor_admin_id,actor_email,actor_role,action,resource_type,resource_id,details)
		VALUES($1::uuid,$2,$3,'support.ticket.status','support_ticket',$4,jsonb_build_object('status',$5::text))`,admin.ID,admin.Email,admin.Role,conversationID,status);err!=nil{return CommunityConversation{},fmt.Errorf("audit support ticket status: %w",err)}
	if err=tx.Commit();err!=nil{return CommunityConversation{},err};return item,nil
}

func (s *PostgresStore) GetCommunityAttachment(ctx context.Context,token string,admin *AdminIdentity,attachmentID string)(CommunityAttachmentDownload,error){
	accountID:=""
	var err error
	if admin==nil {accountID,err=s.communityAccountID(ctx,token);if err!=nil{return CommunityAttachmentDownload{},err}}
	var conversationID,owner,kind string
	var file CommunityAttachmentDownload
	err=s.db.QueryRowContext(ctx,`SELECT c.id::text,COALESCE(c.account_id::text,''),c.kind,a.file_name,a.content_type,a.data
		FROM support_message_attachments a JOIN support_messages m ON m.id=a.message_id
		JOIN support_conversations c ON c.id=m.conversation_id WHERE a.id=$1::uuid`,attachmentID).
		Scan(&conversationID,&owner,&kind,&file.FileName,&file.ContentType,&file.Data)
	if errors.Is(err,sql.ErrNoRows){return CommunityAttachmentDownload{},ErrCommunityNotFound};if err!=nil{return CommunityAttachmentDownload{},err}
	if kind=="ticket" {
		if admin==nil&&owner!=accountID{return CommunityAttachmentDownload{},ErrCommunityForbidden}
		if admin!=nil&&!AdminHasPermission(admin.Role,"support.read"){return CommunityAttachmentDownload{},ErrCommunityForbidden}
	}
	return file,nil
}

func (a *API) communityStore(w http.ResponseWriter) CommunityStore {
	store,ok:=a.store.(CommunityStore);if !ok{writeError(w,http.StatusNotImplemented,"central community storage requires PostgreSQL");return nil};return store
}

func (a *API) registerCommunityRoutes(m *http.ServeMux){
	m.HandleFunc("GET /api/v1/account/support/tickets",a.customerSupportTickets)
	m.HandleFunc("POST /api/v1/account/support/tickets",a.createCustomerSupportTicket)
	m.HandleFunc("GET /api/v1/account/support/tickets/{conversationID}/messages",a.customerCommunityMessages)
	m.HandleFunc("POST /api/v1/account/support/tickets/{conversationID}/messages",a.customerCommunityMessage)
	m.HandleFunc("GET /api/v1/chat/global/messages",a.customerGlobalMessages)
	m.HandleFunc("POST /api/v1/chat/global/messages",a.customerGlobalMessage)
	m.HandleFunc("GET /api/v1/chat/attachments/{attachmentID}",a.customerCommunityAttachment)
}

func (a *API) adminDeleteSupportTicket(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
	store:=a.communityStore(w);if store==nil{return};controls,ok:=store.(CommunityAdminControls);if !ok{writeError(w,http.StatusNotImplemented,"support administration requires PostgreSQL");return}
	if err:=controls.DeleteSupportTicket(r.Context(),identity,r.PathValue("conversationID"));err!=nil{writeCommunityError(w,err);return}
	writeJSON(w,http.StatusOK,map[string]bool{"deleted":true})
}
func (a *API) adminGlobalChatSettings(w http.ResponseWriter,r *http.Request){
	store:=a.communityStore(w);if store==nil{return};controls,ok:=store.(CommunityAdminControls);if !ok{writeError(w,http.StatusNotImplemented,"global chat controls require PostgreSQL");return}
	enabled,err:=controls.GlobalChatEnabled(r.Context());if err!=nil{writeError(w,http.StatusServiceUnavailable,"could not load global chat setting");return}
	writeJSON(w,http.StatusOK,map[string]bool{"enabled":enabled})
}
func (a *API) adminUpdateGlobalChatSettings(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
	var in struct{Enabled *bool `json:"enabled"`};if decodeBody(w,r,&in)!=nil||in.Enabled==nil{writeError(w,http.StatusBadRequest,"enabled must be a boolean");return}
	store:=a.communityStore(w);if store==nil{return};controls,ok:=store.(CommunityAdminControls);if !ok{writeError(w,http.StatusNotImplemented,"global chat controls require PostgreSQL");return}
	if err:=controls.SetGlobalChatEnabled(r.Context(),identity,*in.Enabled);err!=nil{writeError(w,http.StatusServiceUnavailable,"could not update global chat setting");return}
	writeJSON(w,http.StatusOK,map[string]bool{"enabled":*in.Enabled})
}
func (a *API) adminClearGlobalChat(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
	store:=a.communityStore(w);if store==nil{return};controls,ok:=store.(CommunityAdminControls);if !ok{writeError(w,http.StatusNotImplemented,"global chat controls require PostgreSQL");return}
	count,err:=controls.ClearGlobalChat(r.Context(),identity);if err!=nil{writeError(w,http.StatusServiceUnavailable,"could not clear global chat");return}
	writeJSON(w,http.StatusOK,map[string]int64{"deleted_messages":count})
}

func (a *API) registerAdminCommunityRoutes(m *http.ServeMux){
	m.Handle("GET /api/v1/admin/support/tickets",a.requireAdminPermission("support.read",http.HandlerFunc(a.adminSupportTickets)))
	m.Handle("PATCH /api/v1/admin/support/tickets/{conversationID}",a.requireAdminPermission("support.write",http.HandlerFunc(a.adminUpdateSupportTicket)))
	m.Handle("DELETE /api/v1/admin/support/tickets/{conversationID}",a.requireAdminPermission("support.write",http.HandlerFunc(a.adminDeleteSupportTicket)))
	m.Handle("GET /api/v1/admin/support/tickets/{conversationID}/messages",a.requireAdminPermission("support.read",http.HandlerFunc(a.adminCommunityMessages)))
	m.Handle("POST /api/v1/admin/support/tickets/{conversationID}/messages",a.requireAdminPermission("support.write",http.HandlerFunc(a.adminCommunityMessage)))
	m.Handle("GET /api/v1/admin/chat/global/messages",a.requireAdminPermission("support.read",http.HandlerFunc(a.adminGlobalMessages)))
	m.Handle("POST /api/v1/admin/chat/global/messages",a.requireAdminPermission("support.write",http.HandlerFunc(a.adminGlobalMessage)))
	m.Handle("GET /api/v1/admin/chat/global/settings",a.requireAdminPermission("support.read",http.HandlerFunc(a.adminGlobalChatSettings)))
	m.Handle("PUT /api/v1/admin/chat/global/settings",a.requireAdminPermission("support.write",http.HandlerFunc(a.adminUpdateGlobalChatSettings)))
	m.Handle("DELETE /api/v1/admin/chat/global/messages",a.requireAdminPermission("support.write",http.HandlerFunc(a.adminClearGlobalChat)))
	m.Handle("GET /api/v1/admin/support/attachments/{attachmentID}",a.requireAdminPermission("support.read",http.HandlerFunc(a.adminCommunityAttachment)))
}
func readCommunityTicketRequest(w http.ResponseWriter,r *http.Request)(string,string,[]CommunityUpload,error){
	r.Body=http.MaxBytesReader(w,r.Body,maxCommunityRequestBytes)
	contentType:=strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"),";")[0]))
	var subject,body string
	uploads:=make([]CommunityUpload,0)
	if contentType=="multipart/form-data"{
		if err:=r.ParseMultipartForm(maxCommunityRequestBytes);err!=nil{return "", "", nil, ErrCommunityInvalid}
		subject=strings.TrimSpace(r.FormValue("subject"))
		body=strings.TrimSpace(r.FormValue("body"))
		files:=r.MultipartForm.File["files"]
		if len(files)>maxCommunityAttachments{return "", "", nil, ErrCommunityInvalid}
		for _,header:=range files{
			upload,err:=readCommunityUpload(header);if err!=nil{return "", "", nil, err}
			uploads=append(uploads,upload)
		}
	}else{
		var in struct{Subject string `json:"subject"`;Body string `json:"body"`}
		if err:=decodeBody(w,r,&in);err!=nil{return "", "", nil, ErrCommunityInvalid}
		subject=strings.TrimSpace(in.Subject);body=strings.TrimSpace(in.Body)
	}
	if len(subject)<3||len(subject)>160||len(body)>maxCommunityMessageBytes||(body==""&&len(uploads)==0)||validateCommunityUploads(uploads)!=nil{
		return "", "", nil, ErrCommunityInvalid
	}
	return subject,body,uploads,nil
}

func readCommunityMessageRequest(w http.ResponseWriter,r *http.Request)(string,[]CommunityUpload,error){
	r.Body=http.MaxBytesReader(w,r.Body,maxCommunityRequestBytes)
	contentType:=strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"),";")[0]))
	if contentType=="multipart/form-data"{
		if err:=r.ParseMultipartForm(maxCommunityRequestBytes);err!=nil{return "",nil,ErrCommunityInvalid}
		body:=strings.TrimSpace(r.FormValue("body"))
		files:=r.MultipartForm.File["files"]
		if len(files)>maxCommunityAttachments{return "",nil,ErrCommunityInvalid}
		uploads:=make([]CommunityUpload,0,len(files))
		for _,header:=range files{
			upload,err:=readCommunityUpload(header);if err!=nil{return "",nil,err};uploads=append(uploads,upload)
		}
		if len(body)>maxCommunityMessageBytes||(body==""&&len(uploads)==0){return "",nil,ErrCommunityInvalid}
		return body,uploads,nil
	}
	var in struct{Body string `json:"body"`}
	if err:=decodeBody(w,r,&in);err!=nil{return "",nil,ErrCommunityInvalid}
	in.Body=strings.TrimSpace(in.Body)
	if in.Body==""||len(in.Body)>maxCommunityMessageBytes{return "",nil,ErrCommunityInvalid}
	return in.Body,nil,nil
}

func readCommunityUpload(header *multipart.FileHeader)(CommunityUpload,error){
	if header==nil||header.Size<1||header.Size>maxCommunityAttachmentBytes{return CommunityUpload{},ErrCommunityInvalid}
	file,err:=header.Open();if err!=nil{return CommunityUpload{},ErrCommunityInvalid};defer file.Close()
	data,err:=io.ReadAll(io.LimitReader(file,maxCommunityAttachmentBytes+1));if err!=nil||len(data)==0||len(data)>maxCommunityAttachmentBytes{return CommunityUpload{},ErrCommunityInvalid}
	contentType:=http.DetectContentType(data)
	if strings.HasPrefix(contentType,"text/plain") { contentType="text/plain" }
	switch contentType{case "image/jpeg","image/png","image/webp","image/gif","application/pdf","text/plain":default:return CommunityUpload{},ErrCommunityInvalid}
	name:=filepath.Base(strings.ReplaceAll(header.Filename,"\\","/"))
	var safe strings.Builder
	for _,r:=range name{if unicode.IsControl(r)||r=='/'||r=='\\'{continue};safe.WriteRune(r)}
	name=strings.TrimSpace(safe.String())
	if name==""||len(name)>180{name="attachment"}
	return CommunityUpload{FileName:name,ContentType:contentType,Data:data},nil
}

func parseCommunityCursor(r *http.Request)(int64,int){
	after,_:=strconv.ParseInt(r.URL.Query().Get("after_id"),10,64)
	limit,_:=strconv.Atoi(r.URL.Query().Get("limit"))
	if limit==0{limit=50};return after,limit
}

func (a *API) customerSupportTickets(w http.ResponseWriter,r *http.Request){
	token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
	store:=a.communityStore(w);if store==nil{return}
	items,err:=store.ListSupportTickets(r.Context(),token);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusOK,map[string]any{"tickets":items})
}
func (a *API) createCustomerSupportTicket(w http.ResponseWriter,r *http.Request){
	token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
	store:=a.communityStore(w);if store==nil{return}
	subject,body,uploads,err:=readCommunityTicketRequest(w,r)
	if err!=nil{writeCommunityError(w,err);return}
	conversation,message,err:=store.CreateSupportTicket(r.Context(),token,subject,body,uploads);if err!=nil{writeCommunityError(w,err);return}
	writeJSON(w,http.StatusCreated,map[string]any{"ticket":conversation,"message":message})
}
func (a *API) customerCommunityMessages(w http.ResponseWriter,r *http.Request){
	token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return};store:=a.communityStore(w);if store==nil{return}
	after,limit:=parseCommunityCursor(r);items,err:=store.ListCommunityMessages(r.Context(),token,nil,r.PathValue("conversationID"),after,limit);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusOK,map[string]any{"messages":items})
}
func (a *API) customerCommunityMessage(w http.ResponseWriter,r *http.Request){
	token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return};store:=a.communityStore(w);if store==nil{return}
	body,uploads,err:=readCommunityMessageRequest(w,r);if err!=nil{writeCommunityError(w,err);return}
	item,err:=store.SendCommunityMessage(r.Context(),token,nil,r.PathValue("conversationID"),body,uploads);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusCreated,item)
}
func (a *API) customerGlobalMessages(w http.ResponseWriter,r *http.Request){
	token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return};store:=a.communityStore(w);if store==nil{return}
	after,limit:=parseCommunityCursor(r);items,err:=store.ListCommunityMessages(r.Context(),token,nil,globalCommunityConversationID,after,limit);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusOK,map[string]any{"messages":items})
}
func (a *API) customerGlobalMessage(w http.ResponseWriter,r *http.Request){
	token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return};store:=a.communityStore(w);if store==nil{return}
	controls,ok:=store.(CommunityAdminControls);if !ok{writeError(w,http.StatusServiceUnavailable,"global chat controls are unavailable");return}
	enabled,err:=controls.GlobalChatEnabled(r.Context());if err!=nil{writeError(w,http.StatusServiceUnavailable,"global chat is temporarily unavailable");return}
	if !enabled{writeError(w,http.StatusForbidden,"global chat is disabled by administrator");return}
	body,uploads,err:=readCommunityMessageRequest(w,r);if err!=nil{writeCommunityError(w,err);return}
	item,err:=store.SendCommunityMessage(r.Context(),token,nil,globalCommunityConversationID,body,uploads);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusCreated,item)
}
func (a *API) customerCommunityAttachment(w http.ResponseWriter,r *http.Request){
	token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return};store:=a.communityStore(w);if store==nil{return}
	file,err:=store.GetCommunityAttachment(r.Context(),token,nil,r.PathValue("attachmentID"));if err!=nil{writeCommunityError(w,err);return}
	serveCommunityAttachment(w,file)
}

func (a *API) adminSupportTickets(w http.ResponseWriter,r *http.Request){
	store:=a.communityStore(w);if store==nil{return};items,err:=store.ListAdminSupportTickets(r.Context(),r.URL.Query().Get("status"));if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusOK,map[string]any{"tickets":items})
}
func (a *API) adminUpdateSupportTicket(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return};store:=a.communityStore(w);if store==nil{return}
	var in struct{Status string `json:"status"`};if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid ticket status");return}
	item,err:=store.UpdateSupportTicketStatus(r.Context(),identity,r.PathValue("conversationID"),in.Status);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusOK,item)
}
func (a *API) adminCommunityMessages(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return};store:=a.communityStore(w);if store==nil{return}
	after,limit:=parseCommunityCursor(r);items,err:=store.ListCommunityMessages(r.Context(),"",&identity,r.PathValue("conversationID"),after,limit);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusOK,map[string]any{"messages":items})
}
func (a *API) adminCommunityMessage(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return};store:=a.communityStore(w);if store==nil{return}
	body,uploads,err:=readCommunityMessageRequest(w,r);if err!=nil{writeCommunityError(w,err);return}
	item,err:=store.SendCommunityMessage(r.Context(),"",&identity,r.PathValue("conversationID"),body,uploads);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusCreated,item)
}
func (a *API) adminGlobalMessages(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return};store:=a.communityStore(w);if store==nil{return}
	after,limit:=parseCommunityCursor(r);items,err:=store.ListCommunityMessages(r.Context(),"",&identity,globalCommunityConversationID,after,limit);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusOK,map[string]any{"messages":items})
}
func (a *API) adminGlobalMessage(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return};store:=a.communityStore(w);if store==nil{return}
	body,uploads,err:=readCommunityMessageRequest(w,r);if err!=nil{writeCommunityError(w,err);return}
	item,err:=store.SendCommunityMessage(r.Context(),"",&identity,globalCommunityConversationID,body,uploads);if err!=nil{writeCommunityError(w,err);return};writeJSON(w,http.StatusCreated,item)
}
func (a *API) adminCommunityAttachment(w http.ResponseWriter,r *http.Request){
	identity,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return};store:=a.communityStore(w);if store==nil{return}
	file,err:=store.GetCommunityAttachment(r.Context(),"",&identity,r.PathValue("attachmentID"));if err!=nil{writeCommunityError(w,err);return};serveCommunityAttachment(w,file)
}

func serveCommunityAttachment(w http.ResponseWriter,file CommunityAttachmentDownload){
	w.Header().Set("Content-Type",file.ContentType)
	disposition:="attachment";if strings.HasPrefix(file.ContentType,"image/"){disposition="inline"}
	w.Header().Set("Content-Disposition",fmt.Sprintf("%s; filename=%q",disposition,strings.ReplaceAll(file.FileName,"\"","")))
	w.Header().Set("Cache-Control","private, no-store")
	w.Header().Set("X-Content-Type-Options","nosniff")
	w.Header().Set("Content-Length",strconv.Itoa(len(file.Data)))
	w.WriteHeader(http.StatusOK);_,_=w.Write(file.Data)
}

func writeCommunityError(w http.ResponseWriter,err error){
	switch{
	case errors.Is(err,ErrCommunityUnauthorized):writeError(w,http.StatusUnauthorized,"session expired or revoked")
	case errors.Is(err,ErrCommunityNotFound):writeError(w,http.StatusNotFound,"conversation or attachment not found")
	case errors.Is(err,ErrCommunityForbidden):writeError(w,http.StatusForbidden,"conversation access denied")
	case errors.Is(err,ErrCommunityClosed):writeError(w,http.StatusConflict,"support ticket is closed")
	case errors.Is(err,ErrCommunityDisabled):writeError(w,http.StatusForbidden,"global chat is disabled by administrator")
	case errors.Is(err,ErrCommunityInvalid):writeError(w,http.StatusBadRequest,"invalid message, attachment or status")
	default:writeError(w,http.StatusInternalServerError,"community service is temporarily unavailable")
	}
}
