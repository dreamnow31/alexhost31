package accountapi

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadCommunityTicketRequestMultipartAttachments(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("subject", "VPN connection problem"); err != nil { t.Fatal(err) }
	if err := writer.WriteField("body", "The connection fails after startup."); err != nil { t.Fatal(err) }
	file, err := writer.CreateFormFile("files", "screen.txt")
	if err != nil { t.Fatal(err) }
	if _, err := file.Write([]byte("diagnostic screenshot text")); err != nil { t.Fatal(err) }
	if err := writer.Close(); err != nil { t.Fatal(err) }

	request := httptest.NewRequest("POST", "/api/v1/account/support/tickets", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	subject, message, uploads, err := readCommunityTicketRequest(response, request)
	if err != nil { t.Fatalf("multipart ticket request rejected: %v", err) }
	if subject != "VPN connection problem" || message != "The connection fails after startup." {
		t.Fatalf("unexpected ticket fields: subject=%q body=%q", subject, message)
	}
	if len(uploads) != 1 || uploads[0].FileName != "screen.txt" || string(uploads[0].Data) != "diagnostic screenshot text" {
		t.Fatalf("unexpected ticket uploads: %+v", uploads)
	}
}

func TestCommunityUploadValidation(t *testing.T) {
	if err:=validateCommunityUploads([]CommunityUpload{{FileName:"screen.txt",ContentType:"text/plain",Data:[]byte("diagnostic")}});err!=nil { t.Fatalf("valid text attachment rejected: %v",err) }
	cases:=[]struct{name string;uploads []CommunityUpload}{
		{"empty",[]CommunityUpload{{FileName:"x.png",ContentType:"image/png"}}},
		{"unsupported",[]CommunityUpload{{FileName:"x.exe",ContentType:"application/octet-stream",Data:[]byte("x")}}},
		{"oversize",[]CommunityUpload{{FileName:"x.txt",ContentType:"text/plain",Data:make([]byte,maxCommunityAttachmentBytes+1)}}},
		{"too many",[]CommunityUpload{{FileName:"1",ContentType:"text/plain",Data:[]byte("1")},{FileName:"2",ContentType:"text/plain",Data:[]byte("2")},{FileName:"3",ContentType:"text/plain",Data:[]byte("3")},{FileName:"4",ContentType:"text/plain",Data:[]byte("4")},{FileName:"5",ContentType:"text/plain",Data:[]byte("5")}}},
	}
	for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){if err:=validateCommunityUploads(tc.uploads);!errors.Is(err,ErrCommunityInvalid){t.Fatalf("error=%v, want ErrCommunityInvalid",err)}})}
}

func TestSupportAdminPermissions(t *testing.T) {
	if !AdminHasPermission("support_admin","support.read")||!AdminHasPermission("support_admin","support.write"){t.Fatal("support_admin must read and reply to support tickets")}
	if !AdminHasPermission("support_readonly","support.read")||AdminHasPermission("support_readonly","support.write"){t.Fatal("support_readonly permissions are not read-only")}
	if !AdminHasPermission("super_admin","support.write"){t.Fatal("super_admin must manage support")}
}

func TestPostgresCommunityIntegrationTicketsGlobalChatAndAttachments(t *testing.T) {
	store:=openRegistrationIntegrationStore(t)
	ctx:=context.Background()
	email1,user1:=uniqueRegistrationIdentity(t);_,user2:=uniqueRegistrationIdentity(t)
	if err:=store.CreateUser(user1,"customer-password-123");err!=nil{t.Fatal(err)}
	if err:=store.CreateUser(user2,"customer-password-456");err!=nil{t.Fatal(err)}
	token1,err:=store.Authenticate(user1,"customer-password-123");if err!=nil{t.Fatal(err)}
	token2,err:=store.Authenticate(user2,"customer-password-456");if err!=nil{t.Fatal(err)}
	account1,err:=store.AccountIDForToken(token1);if err!=nil{t.Fatal(err)}
	account2,err:=store.AccountIDForToken(token2);if err!=nil{t.Fatal(err)}
	var adminID string
	if err:=store.db.QueryRow(`INSERT INTO admin_users(email,password_hash,role,is_active)
		VALUES($1,'integration-test-password-hash','support_admin',TRUE) RETURNING id::text`,email1).Scan(&adminID);err!=nil{t.Fatal(err)}
	admin:=AdminIdentity{ID:adminID,Email:email1,Role:"support_admin"}
	t.Cleanup(func(){
		_,_=store.db.Exec("DELETE FROM support_messages WHERE sender_account_id IN ($1::uuid,$2::uuid) OR sender_admin_id=$3::uuid",account1,account2,adminID)
		_,_=store.db.Exec("DELETE FROM support_conversations WHERE account_id IN ($1::uuid,$2::uuid)",account1,account2)
		_,_=store.db.Exec("DELETE FROM admin_users WHERE id=$1::uuid",adminID)
		_,_=store.db.Exec("DELETE FROM account_sessions WHERE account_id IN ($1::uuid,$2::uuid)",account1,account2)
		_,_=store.db.Exec("DELETE FROM accounts WHERE id IN ($1::uuid,$2::uuid)",account1,account2)
	})
	initialUpload:=CommunityUpload{FileName:"initial-diagnostic.txt",ContentType:"text/plain",Data:[]byte("initial ticket attachment")}
	ticket,first,err:=store.CreateSupportTicket(ctx,token1,"Connection issue","The client cannot connect.",[]CommunityUpload{initialUpload})
	if err!=nil{t.Fatal(err)}
	if ticket.Status!="waiting_support"||first.SenderType!="customer"{t.Fatalf("unexpected ticket/message: %+v %+v",ticket,first)}
	if len(first.Attachments)!=1{t.Fatalf("initial ticket attachments=%d, want 1",len(first.Attachments))}
	initialDownload,err:=store.GetCommunityAttachment(ctx,token1,nil,first.Attachments[0].ID)
	if err!=nil||string(initialDownload.Data)!=string(initialUpload.Data){t.Fatalf("initial ticket attachment download mismatch: %v",err)}
	upload:=CommunityUpload{FileName:"screen.txt",ContentType:"text/plain",Data:[]byte("redacted screenshot diagnostic")}
	customerReply,err:=store.SendCommunityMessage(ctx,token1,nil,ticket.ID,"I attached a screenshot.",[]CommunityUpload{upload})
	if err!=nil{t.Fatal(err)}
	if len(customerReply.Attachments)!=1{t.Fatalf("attachments=%d",len(customerReply.Attachments))}
	attachment:=customerReply.Attachments[0]
	if attachment.ContentType!="text/plain"||attachment.ByteSize!=int64(len(upload.Data)){t.Fatalf("bad attachment metadata: %+v",attachment)}
	if _,err:=store.GetCommunityAttachment(ctx,token2,nil,attachment.ID);!errors.Is(err,ErrCommunityForbidden){t.Fatalf("other account attachment access error=%v",err)}
	download,err:=store.GetCommunityAttachment(ctx,token1,nil,attachment.ID);if err!=nil{t.Fatal(err)}
	if string(download.Data)!=string(upload.Data){t.Fatal("attachment bytes changed")}
	messages,err:=store.ListCommunityMessages(ctx,token1,nil,ticket.ID,0,50);if err!=nil{t.Fatal(err)}
	if len(messages)!=2||len(messages[1].Attachments)!=1{t.Fatalf("unexpected ticket history: %+v",messages)}
	if _,err:=store.ListCommunityMessages(ctx,token2,nil,ticket.ID,0,50);!errors.Is(err,ErrCommunityForbidden){t.Fatalf("other account ticket access error=%v",err)}
	adminReply,err:=store.SendCommunityMessage(ctx,"",&admin,ticket.ID,"We are checking your connection.",nil);if err!=nil{t.Fatal(err)}
	if adminReply.SenderType!="admin"{t.Fatalf("admin reply sender type=%s",adminReply.SenderType)}
	tickets,err:=store.ListAdminSupportTickets(ctx,"waiting_customer");if err!=nil{t.Fatal(err)}
	found:=false;for _,item:=range tickets{if item.ID==ticket.ID{found=true}}
	if !found{t.Fatal("support ticket missing from administrator queue")}
	if _,err:=store.UpdateSupportTicketStatus(ctx,admin,ticket.ID,"closed");err!=nil{t.Fatal(err)}
	if _,err:=store.SendCommunityMessage(ctx,token1,nil,ticket.ID,"This should not be accepted.",nil);!errors.Is(err,ErrCommunityClosed){t.Fatalf("closed ticket send error=%v",err)}
	global,err:=store.SendCommunityMessage(ctx,token1,nil,globalCommunityConversationID,"Hello everyone 👋",nil);if err!=nil{t.Fatal(err)}
	globalHistory,err:=store.ListCommunityMessages(ctx,token2,nil,globalCommunityConversationID,global.ID-1,50);if err!=nil{t.Fatal(err)}
	if len(globalHistory)!=1||globalHistory[0].Body!="Hello everyone 👋"||globalHistory[0].SenderName!=user1{t.Fatalf("global chat was not shared between accounts: %+v",globalHistory)}
	if strings.TrimSpace(globalHistory[0].Body)==""{t.Fatal("emoji message body unexpectedly empty")}
	if _,err:=store.SendCommunityMessage(ctx,"",&admin,globalCommunityConversationID,"Official support notice",nil);err!=nil{t.Fatal(err)}
	controls:=CommunityAdminControls(store)
	if err:=controls.SetGlobalChatEnabled(ctx,admin,false);err!=nil{t.Fatal(err)}
	enabled,err:=controls.GlobalChatEnabled(ctx);if err!=nil||enabled{t.Fatalf("expected chat disabled, enabled=%v err=%v",enabled,err)}
	if _,err:=store.SendCommunityMessage(ctx,token1,nil,globalCommunityConversationID,"This must be blocked while chat is disabled.",nil);!errors.Is(err,ErrCommunityDisabled){t.Fatalf("disabled global chat send error=%v, want ErrCommunityDisabled",err)}
	if _,err:=store.SendCommunityMessage(ctx,"",&admin,globalCommunityConversationID,"Administrator notice while chat is disabled.",nil);err!=nil{t.Fatalf("administrator must retain chat access while disabled: %v",err)}
	if _,err:=controls.ClearGlobalChat(ctx,admin);err!=nil{t.Fatal(err)}
	cleared,err:=store.ListCommunityMessages(ctx,token2,nil,globalCommunityConversationID,0,50);if err!=nil{t.Fatal(err)}
	if len(cleared)!=0{t.Fatalf("expected empty global chat, got %d messages",len(cleared))}
	if err:=controls.SetGlobalChatEnabled(ctx,admin,true);err!=nil{t.Fatal(err)}
	if err:=controls.DeleteSupportTicket(ctx,admin,ticket.ID);err!=nil{t.Fatal(err)}
	if _,err:=store.ListCommunityMessages(ctx,token1,nil,ticket.ID,0,50);!errors.Is(err,ErrCommunityNotFound){t.Fatalf("expected deleted ticket, got %v",err)}
}
