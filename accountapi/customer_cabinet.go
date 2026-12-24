package accountapi

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

const (
	customerSessionCookieName = "alexhost31_session"
	customerCSRFCookieName = "alexhost31_csrf"
)

const customerCabinetHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Личный кабинет — AlexHost31</title><link rel="stylesheet" href="/cabinet/style.css"><script src="/cabinet/app.js" defer></script></head>
<body><header><a class="brand" href="/cabinet"><span>A</span><b>AlexHost31</b></a><span class="header-caption">Личный кабинет · Поддержка</span><button id="logout" class="ghost" hidden>Выйти</button></header>
<main><section class="intro"><p>ЦЕНТРАЛЬНАЯ ПОДДЕРЖКА</p><h1>Помощь и общение</h1><div>Обращения, ответы специалистов и общий чат пользователей всех VPN-локаций в одном месте.</div></section>
<div id="notice" role="status" hidden></div>
<section id="login" class="panel login"><h2>Вход в личный кабинет</h2><p>Используйте логин и пароль AlexHost31.</p><form id="loginForm"><label>Логин<input id="username" autocomplete="username" required></label><label>Пароль<input id="password" type="password" autocomplete="current-password" required></label><button>Войти</button></form></section>
<section id="workspace" hidden><div class="accountbar"><div><span class="online-dot"></span><b id="accountLabel">Аккаунт</b><small id="accountPlan"></small></div><div class="sync">Сообщения синхронизируются между всеми серверами</div></div>
<section id="speedPanel" class="panel speed-panel" hidden><div class="speed-heading"><div><h2>Скорость VPN</h2><p>Общее ограничение для всех устройств аккаунта</p></div><span class="speed-tag">Настройки сети</span></div><div class="speed-controls"><label>Устройство для подтверждения<select id="speedDevice"></select></label><label>Ограничение скорости<select id="speedValue"><option value="0">Без ограничений</option><option value="0.1">0,1 Мбит/с</option><option value="0.2">0,2 Мбит/с</option><option value="0.5">0,5 Мбит/с</option><option value="1">1 Мбит/с</option><option value="2">2 Мбит/с</option><option value="5">5 Мбит/с</option><option value="10">10 Мбит/с</option><option value="20">20 Мбит/с</option><option value="50">50 Мбит/с</option><option value="100">100 Мбит/с</option></select></label><button id="applySpeed" type="button">Применить</button></div><small id="speedHint">Ограничение применяется к VPN-подключениям аккаунта в текущей локации.</small></section>
<nav class="tabs"><button id="ticketsTab" class="tab active">Мои обращения</button><button id="globalTab" class="tab">Общий чат <span class="shared">Все локации</span></button></nav>
<div class="layout"><aside id="ticketSidebar" class="panel sidebar"><div class="side-head"><div><h2>Обращения</h2><small>История общения с поддержкой</small></div><button id="newTicket" class="small">＋ Новое</button></div><div id="ticketList" class="ticket-list"></div></aside>
<section class="panel conversation"><div class="conversation-head"><div><h2 id="conversationTitle">Выберите обращение</h2><small id="conversationSubtitle">Переписка будет отображаться здесь</small></div><span id="statusPill" class="status" hidden></span></div>
<div id="messages" class="messages"><div class="empty">Выберите обращение или откройте общий чат.</div></div>
<div id="newTicketForm" class="new-ticket" hidden><label>Тема обращения<input id="ticketSubject" maxlength="160" placeholder="Например, не подключается VPN"></label><label>Сообщение<textarea id="ticketBody" maxlength="4000" rows="3" placeholder="Опишите проблему..."></textarea></label><label>Файлы и скриншоты<input id="ticketFiles" type="file" accept="image/jpeg,image/png,image/webp,image/gif,application/pdf,text/plain" multiple><small>До 4 файлов, каждый до 8 МБ. Можно отправить только вложение с описанием в теме.</small></label><div class="compose-actions"><button id="createTicket" type="button">Создать обращение</button><button id="cancelTicket" class="ghost" type="button">Отмена</button></div></div>
<form id="messageForm" class="composer" hidden><div class="composer-tools"><button id="emojiToggle" type="button" class="tool" aria-label="Смайлы">☺</button><label class="tool file-tool" for="files">＋<input id="files" type="file" accept="image/jpeg,image/png,image/webp,image/gif,application/pdf,text/plain" multiple hidden></label><span id="fileNames" class="file-names"></span></div><div id="emojiPicker" class="emoji-picker" hidden></div><div class="compose-row"><textarea id="messageBody" rows="2" maxlength="4000" placeholder="Напишите сообщение..." aria-label="Сообщение"></textarea><button id="send" type="submit">Отправить</button></div><small class="compose-hint">Можно прикрепить до 4 файлов или скриншотов, каждый до 8 МБ.</small></form>
</section></div></section><footer>AlexHost31 · Безопасная переписка · Общая история на всех локациях</footer></main></body></html>`

const customerCabinetCSS = `
:root{color-scheme:dark;--bg:#09111e;--panel:#111d2e;--panel2:#17263a;--line:#283b54;--text:#eaf1fa;--muted:#91a5bf;--blue:#77b2ff;--green:#63d7a9;--bubble:#1a2a40}
*{box-sizing:border-box}body{margin:0;background:radial-gradient(ellipse at 12% 0%,#1b3454 0,transparent 42%),var(--bg);color:var(--text);font:15px/1.5 Inter,Segoe UI,Arial,sans-serif}
header{height:66px;padding:0 max(18px,calc((100vw - 1200px)/2));display:flex;align-items:center;gap:15px;border-bottom:1px solid var(--line);background:#0b1727eF;position:sticky;top:0;z-index:5}.brand{display:flex;align-items:center;gap:10px;color:var(--text);text-decoration:none}.brand span{display:grid;place-items:center;width:34px;height:34px;border-radius:11px;background:linear-gradient(145deg,#448fee,#285ca8);font-weight:850}.brand b{font-size:15px}.header-caption{color:var(--muted);font-size:13px}.ghost{margin-left:auto;background:transparent;border:1px solid var(--line);color:#c6d6e9;border-radius:9px;padding:8px 13px;cursor:pointer}
main{max-width:1200px;margin:auto;padding:30px 20px}.intro{margin-bottom:20px}.intro p{font-size:10px;letter-spacing:.16em;color:var(--blue);font-weight:800;margin:0 0 7px}.intro h1{font-size:30px;line-height:1.2;margin:0 0 7px}.intro div,.panel>p{font-size:13px;color:var(--muted)}.panel{background:linear-gradient(180deg,#142238,#111c2c);border:1px solid var(--line);border-radius:16px;box-shadow:0 14px 40px #0002}.login{max-width:420px;padding:22px}.login h2{margin:0 0 4px;font-size:19px}.login p{margin:0 0 16px}.login form{display:grid;gap:12px}
label{display:flex;flex-direction:column;gap:6px;color:#cbd8e8;font-size:13px}input,textarea{width:100%;background:#0b1626;border:1px solid #344962;border-radius:10px;padding:11px 12px;color:var(--text);font:inherit;resize:vertical}input:focus,textarea:focus{outline:2px solid #73aeff44;border-color:var(--blue)}button{border:0;border-radius:10px;padding:10px 15px;background:linear-gradient(135deg,#4c98f4,#3473c6);color:#fff;font-weight:700;cursor:pointer}button:disabled{opacity:.5;cursor:default}
#notice{padding:11px 14px;margin:12px 0;border-radius:10px;background:#1a304b;border:1px solid #365a83}#notice.error{background:#351f29;border-color:#784050;color:#ffdce3}#notice.success{background:#102e2a;border-color:#286b56;color:#c8f6e2}
.accountbar{display:flex;justify-content:space-between;align-items:center;padding:11px 14px;border:1px solid var(--line);border-radius:12px;background:#101d2e;margin-bottom:12px}.accountbar small{display:block;color:var(--muted);font-size:11px}.online-dot{display:inline-block;width:8px;height:8px;border-radius:50%;background:var(--green);margin-right:9px}.sync{font-size:11px;color:var(--muted)}
.speed-panel{padding:16px 18px;margin:0 0 13px}.speed-heading{display:flex;align-items:center;justify-content:space-between;gap:10px}.speed-heading h2{font-size:17px;margin:0}.speed-heading p{margin:3px 0 0;color:var(--muted);font-size:11px}.speed-tag{font-size:10px;color:#a8cdf7;background:#1a3554;border:1px solid #345b83;border-radius:20px;padding:5px 9px}.speed-controls{display:grid;grid-template-columns:minmax(180px,1fr) minmax(160px,.7fr) auto;align-items:end;gap:10px;margin-top:14px}.speed-controls select{width:100%;background:#0b1626;border:1px solid #344962;border-radius:10px;padding:11px 12px;color:var(--text);font:inherit}.speed-controls button{min-height:43px;white-space:nowrap}.speed-panel>small{display:block;color:var(--muted);font-size:10px;margin-top:9px}@media(max-width:620px){.speed-controls{grid-template-columns:1fr}.speed-controls button{width:100%}.speed-heading{align-items:flex-start}}
.tabs{display:flex;gap:7px;margin:13px 0}.tab{background:#142239;border:1px solid var(--line);color:#aebfd3}.tab.active{background:#234a77;border-color:#477db7;color:white}.shared{font-size:10px;opacity:.8;margin-left:4px}
.layout{display:grid;grid-template-columns:310px minmax(0,1fr);gap:13px;min-height:570px}.sidebar{padding:15px;min-height:570px}.side-head{display:flex;align-items:center;justify-content:space-between;gap:8px}.side-head h2{font-size:17px;margin:0}.side-head small{color:var(--muted);font-size:11px}.small{padding:7px 10px;font-size:12px}.ticket-list{display:grid;gap:7px;margin-top:15px}.ticket{width:100%;text-align:left;background:#101b2b;border:1px solid #263950;padding:11px;border-radius:11px;color:var(--text)}.ticket.selected{border-color:#5c9ce5;background:#1b3049}.ticket strong{display:block;font-size:13px}.ticket small{display:block;color:var(--muted);font-size:11px;margin-top:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.ticket .ticket-status{display:inline-block;color:#a8c9f3;font-size:10px;margin-top:7px}
.conversation{display:flex;flex-direction:column;min-width:0;min-height:570px;overflow:hidden}.conversation-head{padding:15px 18px;border-bottom:1px solid var(--line);display:flex;align-items:center;justify-content:space-between}.conversation-head h2{font-size:17px;margin:0}.conversation-head small{color:var(--muted);font-size:11px}.status{border-radius:20px;background:#1b3d34;color:#85e4bd;padding:4px 9px;font-size:10px}.messages{flex:1;min-height:320px;max-height:62vh;overflow:auto;padding:18px;display:flex;flex-direction:column;gap:11px;background:linear-gradient(180deg,#0d1828,#0b1524)}.empty{margin:auto;color:var(--muted);text-align:center;font-size:13px;max-width:320px}.message{max-width:min(82%,620px);align-self:flex-start;background:var(--bubble);border:1px solid #2a405c;border-radius:14px 14px 14px 4px;padding:10px 12px;overflow-wrap:anywhere}.message.mine{align-self:flex-end;background:#17385b;border-color:#315d89;border-radius:14px 14px 4px 14px}.message .meta{display:flex;gap:10px;align-items:center;color:#a8bdd5;font-size:10px;margin-bottom:5px}.message .body{white-space:pre-wrap;font-size:13px}.attachments{display:flex;flex-wrap:wrap;gap:7px;margin-top:9px}.attachments a{color:#b9d8ff;font-size:11px;text-decoration:none}.attachments img{display:block;max-width:220px;max-height:180px;border-radius:9px;border:1px solid #49627d;object-fit:cover}.new-ticket{padding:15px;border-top:1px solid var(--line);display:grid;gap:10px}.compose-actions{display:flex;gap:8px}.compose-actions .ghost{margin-left:0}.composer{padding:12px 15px;border-top:1px solid var(--line);background:#111e30}.composer-tools{display:flex;align-items:center;gap:8px;margin-bottom:8px}.tool{display:grid;place-items:center;width:32px;height:30px;border-radius:8px;background:#223a58;border:1px solid #3a5879;color:#d4e6fb;font-size:17px;cursor:pointer}.file-tool{cursor:pointer}.file-names{font-size:10px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.compose-row{display:flex;gap:9px;align-items:flex-end}.compose-row textarea{min-height:46px;max-height:130px}.compose-row button{min-height:44px}.compose-hint{display:block;color:#8095af;font-size:10px;margin-top:6px}.emoji-picker{display:flex;flex-wrap:wrap;gap:4px;padding:8px;background:#0d1929;border:1px solid var(--line);border-radius:10px;margin:0 0 8px;max-width:330px}.emoji-picker button{background:transparent;padding:5px;font-size:19px}
footer{text-align:center;color:#71849e;font-size:11px;padding:24px}
@media(max-width:760px){header{padding:0 12px}.header-caption{display:none}main{padding:22px 10px}.intro h1{font-size:25px}.layout{grid-template-columns:1fr}.sidebar{min-height:0}.ticket-list{max-height:190px;overflow:auto}.conversation{min-height:530px}.messages{max-height:55vh}.accountbar{align-items:flex-start;gap:8px;flex-direction:column}.message{max-width:92%}}
`

const customerCabinetJS = `
(function(){
"use strict";
var el=function(id){return document.getElementById(id)};
var state={csrf:"",account:null,mode:"tickets",ticketId:"",after:0,poll:null,files:[],speedPending:null};
var emojis=["😀","😃","😄","😁","😅","😂","🙂","😉","😊","😍","🥰","😎","🤔","🙃","😢","😭","😡","👍","👎","👏","🙏","🔥","❤️","💙","🎉","🚀","✅","❗","👋","🤝"];
var say=function(message,type){var n=el("notice");n.textContent=message;n.className=type||"";n.hidden=!message};
var cookie=function(name){var m=document.cookie.match(new RegExp("(?:^|; )"+name+"=([^;]*)"));return m?decodeURIComponent(m[1]):""};
var api=async function(path,options){
 options=options||{};var method=options.method||"GET";var headers={"Accept":"application/json"};if(options.body&&!(options.body instanceof FormData))headers["Content-Type"]="application/json";if(method!=="GET"&&method!=="HEAD"){headers["X-CSRF-Token"]=state.csrf||cookie("alexhost31_csrf")}
 Object.assign(headers,options.headers||{});var response=await fetch(path,{method:method,headers:headers,body:options.body instanceof FormData?options.body:(options.body?JSON.stringify(options.body):undefined),credentials:"same-origin",cache:"no-store"});
 var data={};try{data=await response.json()}catch(e){}if(!response.ok)throw new Error(data.message||("Ошибка HTTP "+response.status));return data;
};
var date=function(v){var d=new Date(v);return isNaN(d.getTime())?"":d.toLocaleString("ru-RU",{day:"2-digit",month:"2-digit",hour:"2-digit",minute:"2-digit"})};
var statusText=function(s){return ({open:"Открыто",waiting_customer:"Нужен ваш ответ",waiting_support:"Ожидает поддержки",resolved:"Решено",closed:"Закрыто"})[s]||s};
var clear=function(node){while(node.firstChild)node.removeChild(node.firstChild)};
var showWorkspace=function(account){state.account=account;el("login").hidden=true;el("workspace").hidden=false;el("logout").hidden=false;el("accountLabel").textContent=account.username||"Аккаунт";el("accountPlan").textContent=account.plan_name||"Личный кабинет";loadSpeedPolicy().catch(function(){});};
var renderTickets=function(items){var list=el("ticketList");clear(list);if(!items.length){var empty=document.createElement("div");empty.className="empty";empty.textContent="Пока нет обращений. Нажмите «Новое», чтобы написать в поддержку.";list.appendChild(empty);return}items.forEach(function(ticket){var b=document.createElement("button");b.type="button";b.className="ticket"+(state.ticketId===ticket.id&&state.mode==="tickets"?" selected":"");var title=document.createElement("strong");title.textContent=ticket.subject||"Обращение";var preview=document.createElement("small");preview.textContent=ticket.last_message||"Нет сообщений";var status=document.createElement("span");status.className="ticket-status";status.textContent=statusText(ticket.status)+" · "+date(ticket.last_message_at);b.appendChild(title);b.appendChild(preview);b.appendChild(status);b.addEventListener("click",function(){selectTicket(ticket)});list.appendChild(b)})};
var renderMessage=function(item){var wrap=document.createElement("article");wrap.className="message"+(item.sender_type==="customer"?" mine":"");var meta=document.createElement("div");meta.className="meta";var sender=document.createElement("b");sender.textContent=item.sender_name||"Пользователь";var time=document.createElement("span");time.textContent=date(item.created_at);meta.appendChild(sender);meta.appendChild(time);wrap.appendChild(meta);if(item.body){var body=document.createElement("div");body.className="body";body.textContent=item.body;wrap.appendChild(body)}if(item.attachments&&item.attachments.length){var files=document.createElement("div");files.className="attachments";item.attachments.forEach(function(file){var a=document.createElement("a");a.href=file.download_url;a.target="_blank";a.rel="noopener noreferrer";a.textContent=file.file_name+" ("+Math.ceil(file.byte_size/1024)+" КБ)";if(file.content_type.indexOf("image/")===0){var img=document.createElement("img");img.src=file.download_url;img.alt=file.file_name;a.textContent="";a.appendChild(img)}files.appendChild(a)});wrap.appendChild(files)}el("messages").appendChild(wrap)};
var loadTickets=async function(){var data=await api("/api/v1/account/support/tickets");renderTickets(data.tickets||[])};
var conversationPath=function(){return state.mode==="global"?"/api/v1/chat/global/messages":"/api/v1/account/support/tickets/"+encodeURIComponent(state.ticketId)+"/messages"};
var loadMessages=async function(reset){if(state.mode==="tickets"&&!state.ticketId)return;if(reset){state.after=0;clear(el("messages"))}var path=conversationPath()+"?after_id="+state.after+"&limit=80";var data=await api(path);var messages=data.messages||[];if(reset&&!messages.length){var empty=document.createElement("div");empty.className="empty";empty.textContent="Сообщений пока нет. Напишите первое сообщение.";el("messages").appendChild(empty)}messages.forEach(function(m){renderMessage(m);state.after=Math.max(state.after,m.id||0)});if(messages.length){el("messages").scrollTop=el("messages").scrollHeight}};
var setMode=function(mode){state.mode=mode;state.ticketId="";state.after=0;el("ticketsTab").classList.toggle("active",mode==="tickets");el("globalTab").classList.toggle("active",mode==="global");el("ticketSidebar").hidden=mode==="global";el("conversationTitle").textContent=mode==="global"?"Общий чат":"Выберите обращение";el("conversationSubtitle").textContent=mode==="global"?"Единый чат пользователей всех VPN-серверов":"История общения с поддержкой";el("statusPill").hidden=true;el("newTicketForm").hidden=true;el("messageForm").hidden=mode!=="global";clear(el("messages"));if(mode==="global"){loadMessages(true).catch(function(e){say(e.message,"error")})}else{loadTickets().catch(function(e){say(e.message,"error")})}};
var selectTicket=function(ticket){state.mode="tickets";state.ticketId=ticket.id;state.after=0;el("ticketsTab").classList.add("active");el("globalTab").classList.remove("active");el("ticketSidebar").hidden=false;el("conversationTitle").textContent=ticket.subject||"Обращение";el("conversationSubtitle").textContent="Переписка с поддержкой · "+date(ticket.created_at||ticket.last_message_at);el("statusPill").hidden=false;el("statusPill").textContent=statusText(ticket.status);el("newTicketForm").hidden=true;el("messageForm").hidden=ticket.status==="closed";loadTickets().catch(function(){});loadMessages(true).catch(function(e){say(e.message,"error")})};
var loadSpeedPolicy=async function(){try{var policy=await api("/api/v1/account/speed-limit");var devices=await api("/api/v1/account/devices");var list=devices.devices||[];if(!list.length&&!policy.device_id){el("speedPanel").hidden=true;return}var select=el("speedDevice");clear(select);list.forEach(function(device){var option=document.createElement("option");option.value=device.id;option.textContent=device.display_name||device.platform||device.id;select.appendChild(option)});if(policy.device_id&&!list.some(function(d){return d.id===policy.device_id})){var pendingDevice=document.createElement("option");pendingDevice.value=policy.device_id;pendingDevice.textContent="Устройство незавершённой операции";select.appendChild(pendingDevice)}if(policy.device_id)select.value=policy.device_id;el("speedValue").value=String(policy.speed_mbps||0);state.speedPending=policy.state==="pending"&&policy.idempotency_key?{key:policy.idempotency_key,deviceId:policy.device_id,speed:Number(policy.speed_mbps)}:null;el("applySpeed").textContent=state.speedPending?"Повторить применение":"Применить";el("speedHint").textContent=state.speedPending?"Есть незавершённая операция. Повторите её с теми же параметрами; новый запрос пока не создавайте.":"Ограничение применяется ко всем VPN-подключениям аккаунта в текущей локации.";el("speedPanel").hidden=false;updateSpeedControls()}catch(e){el("speedPanel").hidden=true}};var updateSpeedControls=function(){var pending=!!state.speedPending;el("speedDevice").disabled=pending;el("speedValue").disabled=pending;el("applySpeed").disabled=false};var applySpeedPolicy=async function(){var deviceId=el("speedDevice").value,speed=Number(el("speedValue").value);if(!deviceId){say("Сначала зарегистрируйте устройство.","error");return}if(state.speedPending&&(state.speedPending.deviceId!==deviceId||state.speedPending.speed!==speed)){say("Сначала повторите незавершённую операцию с прежними параметрами.","error");return}if(!state.speedPending){state.speedPending={key:crypto.randomUUID(),deviceId:deviceId,speed:speed}}el("applySpeed").disabled=true;el("speedHint").textContent="Применяем настройку…";try{await api("/api/v1/account/speed-limit",{method:"POST",body:{device_id:state.speedPending.deviceId,idempotency_key:state.speedPending.key,speed_mbps:state.speedPending.speed}});state.speedPending=null;await loadSpeedPolicy();say("Ограничение скорости обновлено.","success")}catch(e){el("speedHint").textContent="Операция не подтверждена. Нажмите «Повторить применение» — будет использован тот же идентификатор операции.";el("applySpeed").textContent="Повторить применение";say(e.message,"error")}finally{updateSpeedControls()}};\nvar poll=function(){if(state.poll)clearInterval(state.poll);state.poll=setInterval(function(){if(document.hidden)return;loadMessages(false).catch(function(){})},3000)};
var send=async function(event){event.preventDefault();var text=el("messageBody").value.trim();var files=el("files").files;if(!text&&!files.length)return;var form=new FormData();form.append("body",text);Array.from(files).forEach(function(f){form.append("files",f,f.name)});var path=state.mode==="global"?"/api/v1/chat/global/messages":"/api/v1/account/support/tickets/"+encodeURIComponent(state.ticketId)+"/messages";el("send").disabled=true;try{await api(path,{method:"POST",body:form});el("messageBody").value="";el("files").value="";el("fileNames").textContent="";await loadMessages(false);if(state.mode==="tickets")await loadTickets()}catch(e){say(e.message,"error")}finally{el("send").disabled=false}};
var createTicket=async function(){var subject=el("ticketSubject").value.trim(),body=el("ticketBody").value.trim(),files=Array.from(el("ticketFiles").files);if(subject.length<3||(!body&&!files.length)){say("Укажите тему и сообщение или приложите файл.","error");return}if(files.length>4||files.some(function(f){return f.size>8*1024*1024})){say("Допустимо до 4 файлов размером не более 8 МБ каждый.","error");return}var form=new FormData();form.append("subject",subject);form.append("body",body);files.forEach(function(f){form.append("files",f,f.name)});el("createTicket").disabled=true;try{var data=await api("/api/v1/account/support/tickets",{method:"POST",body:form});el("ticketSubject").value="";el("ticketBody").value="";el("ticketFiles").value="";el("newTicketForm").hidden=true;await loadTickets();selectTicket(data.ticket);say("Обращение создано.","success")}catch(e){say(e.message,"error")}finally{el("createTicket").disabled=false}};
var init=async function(){try{var c=await api("/cabinet/auth/csrf");state.csrf=c.csrf_token||cookie("alexhost31_csrf");var summary=await api("/api/v1/account/summary");showWorkspace(summary);setMode("tickets");poll()}catch(e){el("login").hidden=false}};
el("loginForm").addEventListener("submit",async function(e){e.preventDefault();try{await api("/cabinet/auth/login",{method:"POST",body:{username:el("username").value,password:el("password").value}});el("password").value="";var account=await api("/api/v1/account/summary");showWorkspace(account);say("Вход выполнен.","success");setMode("tickets");poll()}catch(err){say(err.message,"error")}});
el("logout").addEventListener("click",async function(){try{await api("/cabinet/auth/logout",{method:"POST",body:{}})}catch(e){}if(state.poll)clearInterval(state.poll);location.reload()});
el("ticketsTab").addEventListener("click",function(){setMode("tickets")});el("globalTab").addEventListener("click",function(){setMode("global")});el("applySpeed").addEventListener("click",applySpeedPolicy);
el("newTicket").addEventListener("click",function(){state.mode="tickets";el("newTicketForm").hidden=false;el("messageForm").hidden=true;el("conversationTitle").textContent="Новое обращение";el("conversationSubtitle").textContent="Ответ поступит в этот чат";el("statusPill").hidden=true;clear(el("messages"))});
el("cancelTicket").addEventListener("click",function(){el("newTicketForm").hidden=true});el("createTicket").addEventListener("click",createTicket);el("messageForm").addEventListener("submit",send);
el("files").addEventListener("change",function(){var files=Array.from(el("files").files);if(files.length>4){say("Можно прикрепить не более четырёх файлов.","error");el("files").value="";files=[]}if(files.some(function(f){return f.size>8*1024*1024})){say("Размер одного файла не должен превышать 8 МБ.","error");el("files").value="";files=[]}el("fileNames").textContent=files.map(function(f){return f.name}).join(", ")});
el("emojiToggle").addEventListener("click",function(){var picker=el("emojiPicker");picker.hidden=!picker.hidden;if(!picker.childElementCount)emojis.forEach(function(emoji){var b=document.createElement("button");b.type="button";b.textContent=emoji;b.addEventListener("click",function(){var input=el("messageBody");var start=input.selectionStart,end=input.selectionEnd;input.value=input.value.slice(0,start)+emoji+input.value.slice(end);input.focus();input.selectionStart=input.selectionEnd=start+emoji.length});picker.appendChild(b)})});
init();
})();`

func (a *API) registerCustomerCabinetRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /cabinet", a.serveCustomerCabinet)
	m.HandleFunc("GET /cabinet/style.css", a.serveCustomerCabinetCSS)
	m.HandleFunc("GET /cabinet/app.js", a.serveCustomerCabinetJS)
	m.HandleFunc("GET /cabinet/auth/csrf", a.customerCabinetCSRF)
	m.HandleFunc("POST /cabinet/auth/login", a.customerCabinetLogin)
	m.HandleFunc("POST /cabinet/auth/logout", a.customerCabinetLogout)
}

func (a *API) serveCustomerCabinet(w http.ResponseWriter, _ *http.Request) {
	serveCustomerCabinetAsset(w, "text/html; charset=utf-8", customerCabinetHTML)
}
func (a *API) serveCustomerCabinetCSS(w http.ResponseWriter, _ *http.Request) {
	serveCustomerCabinetAsset(w, "text/css; charset=utf-8", customerCabinetCSS)
}
func (a *API) serveCustomerCabinetJS(w http.ResponseWriter, _ *http.Request) {
	serveCustomerCabinetAsset(w, "application/javascript; charset=utf-8", customerCabinetJS)
}
func serveCustomerCabinetAsset(w http.ResponseWriter, contentType, body string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (a *API) customerCabinetCSRF(w http.ResponseWriter, r *http.Request) {
	token := ""
	if cookie, err := r.Cookie(customerCSRFCookieName); err == nil && len(cookie.Value) >= 32 && len(cookie.Value) <= 128 {
		token = cookie.Value
	} else {
		var err error
		token, err = randomToken(32)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not initialize request verification")
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: customerCSRFCookieName, Value: token, Path: "/", MaxAge: int(sessionTTL.Seconds()), Secure: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]string{"csrf_token": token})
}

func validCustomerCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(customerCSRFCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	header := r.Header.Get("X-CSRF-Token")
	if header == "" || len(header) != len(cookie.Value) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(header), []byte(cookie.Value)) == 1
}

func (a *API) customerCabinetLogin(w http.ResponseWriter, r *http.Request) {
	if !validCustomerCSRF(r) {
		writeError(w, http.StatusForbidden, "request verification failed")
		return
	}
	if !a.rateCheck(w, r, a.limiter, "customer-cabinet-login") {
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if decodeBody(w, r, &in) != nil || strings.TrimSpace(in.Username) == "" || in.Password == "" {
		if !a.rateFail(w, r, a.limiter, "customer-cabinet-login") {
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	token, err := a.store.Authenticate(in.Username, in.Password)
	if err != nil {
		if !a.rateFail(w, r, a.limiter, "customer-cabinet-login") {
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if !a.rateSuccess(w, r, a.limiter, "customer-cabinet-login") {
		_ = a.store.RevokeToken(token)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: customerSessionCookieName, Value: token, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) customerCabinetLogout(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if err := a.store.RevokeToken(token); err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke session")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: customerSessionCookieName, Value: "", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
