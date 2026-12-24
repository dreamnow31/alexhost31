package accountapi

import "net/http"

const wdttImportAdminHTML = `<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Импорт клиентов — AlexHost31</title>
<link rel="stylesheet" href="/admin/import/wdtt/style.css">
<script src="/admin/import/wdtt/app.js" defer></script>
</head>
<body>
<header class="topbar"><div class="brand"><span class="brand-mark">A</span><div><strong>AlexHost31</strong><small>Панель администратора</small></div></div><span class="version">WDTT / qWDTT</span></header>
<main class="shell">
<section class="intro"><p class="eyebrow">МИГРАЦИЯ АККАУНТОВ</p><h1>Импорт клиентов WDTT / qWDTT</h1><p class="lead">Безопасный перенос учётных записей и подписок в AlexHost31. Сначала проверка данных, затем подтверждение импорта.</p></section>
<div id="notice" class="notice" role="status" hidden></div>
<section id="loginPanel" class="panel narrow">
<div class="panel-heading"><div><h2>Вход администратора</h2><p>Используется отдельная учётная запись администратора.</p></div></div>
<form id="loginForm" class="form-grid">
<label>Email администратора<input id="adminEmail" type="email" autocomplete="username" required></label>
<label>Пароль<input id="adminPassword" type="password" autocomplete="current-password" required></label>
<button class="primary" type="submit">Войти</button>
</form>
</section>
<section id="importPanel" hidden>
<section class="panel">
<div class="panel-heading"><div><h2>1. Подключение к источнику</h2><p>Для qWDTT выберите локальный passwords.json: файл обрабатывается в браузере, карта устройств и приватные ключи не отправляются. Старый сервер не изменяется.</p></div><span class="step">01</span></div>
<form id="previewForm" class="form-grid three">
<label>Источник клиентов<select id="sourceProvider"><option value="wdtt">WDTT — логин и пароль панели</option><option value="qwdtt">qWDTT — файл passwords.json</option></select></label>
<label><span id="sourceUrlLabel">URL панели WDTT</span><input id="panelURL" type="url" placeholder="https://vpn.example.com" required></label>
<label id="wdttUsernameField">Логин панели WDTT<input id="wdttUsername" type="text" autocomplete="off" required></label>
<label id="sourceCredentialField"><span id="sourceCredentialLabel">Пароль панели WDTT</span><input id="wdttPassword" type="password" autocomplete="off" required></label>
<label id="qwdttBackupField" hidden>Резервная копия qWDTT<input id="qwdttBackupFile" type="file" accept=".json,application/json"></label>
<div class="form-actions"><button class="primary" type="submit">Проверить и загрузить клиентов</button></div>
</form>
</section>
<section id="previewPanel" class="panel" hidden>
<div class="panel-heading"><div><h2>2. Предварительная проверка</h2><p>Выберите только те записи, которые готовы к переносу.</p></div><span class="step">02</span></div>
<div class="stats" id="previewStats"></div>
<div class="table-wrap"><table><thead><tr><th><input id="selectAll" type="checkbox" aria-label="Выбрать все доступные"></th><th>Клиент</th><th>Статус</th><th>Срок</th><th>Устройства</th><th>Трафик</th><th>Доплата</th><th>Проверка</th></tr></thead><tbody id="previewRows"></tbody></table></div>
<div class="commit-bar">
<label class="plan-field">Тариф AlexHost31<select id="planSelect" required><option value="">Загрузка тарифов…</option></select></label>
<div class="commit-note">Автопродление будет выключено. Баланс и платежи исходной системы не переносятся.</div>
<button id="commitButton" class="primary" type="button" disabled>Импортировать выбранных</button>
</div>
</section>
<section id="resultPanel" class="panel" hidden>
<div class="panel-heading"><div><h2>3. Результат импорта</h2><p>Токены установки пароля показываются один раз. Передайте их пользователям по защищённому каналу.</p></div><span class="step done">03</span></div>
<div id="resultSummary" class="notice success"></div>
<div class="table-wrap"><table><thead><tr><th>Логин AlexHost31</th><th>Отпечаток источника</th><th>Одноразовый токен</th><th>Действует до</th><th></th></tr></thead><tbody id="resultRows"></tbody></table></div>
</section>
<section class="panel recovery">
<div class="panel-heading"><div><h2>Восстановление токена</h2><p>Если ответ импорта потерян, можно выпустить новый токен для ещё не активированного аккаунта.</p></div></div>
<form id="reissueForm" class="form-grid">
<label>Источник (namespace)<input id="sourceNamespace" type="text" placeholder="https://vpn.example.com/wdtt" required></label>
<label>Отпечаток клиента<input id="sourceFingerprint" type="text" minlength="64" maxlength="64" placeholder="64 символа" required></label>
<button class="secondary" type="submit">Выпустить новый токен</button>
</form>
<div id="reissueResult" class="token-result" hidden></div>
</section>
</section>
<section class="safety"><strong>Важно</strong><p>Импорт создаёт центральные аккаунты и подписки. Старые VPN-ключи не копируются: пользователям потребуется установить новый пароль и повторно зарегистрировать устройства. Импорт не создаёт VPN-конфигурации и не списывает деньги.</p></section>
<footer>AlexHost31 · Административный инструмент миграции</footer>
</main>
</body>
</html>`

const wdttImportAdminCSS = `
:root{color-scheme:dark;--bg:#0b1220;--panel:#121d30;--panel2:#17243a;--line:#273750;--text:#e8eef8;--muted:#9aabc2;--blue:#6ca8ff;--green:#55d6a0;--red:#ff8f8f;--amber:#f4c46a}
*{box-sizing:border-box}body{margin:0;background:radial-gradient(ellipse at 15% 0%,#172b49 0,transparent 38%),var(--bg);color:var(--text);font:15px/1.5 Inter,Segoe UI,Arial,sans-serif}
.topbar{height:72px;border-bottom:1px solid var(--line);display:flex;align-items:center;justify-content:space-between;padding:0 max(24px,calc((100vw - 1200px)/2));background:#0d1728e8}
.brand{display:flex;align-items:center;gap:12px}.brand-mark{display:grid;place-items:center;width:38px;height:38px;border-radius:12px;background:linear-gradient(145deg,#4489e9,#2760b2);font-weight:800;font-size:20px}.brand strong,.brand small{display:block}.brand small{color:var(--muted);font-size:12px}.version,.eyebrow,.step{color:var(--blue);font-size:12px;font-weight:700;letter-spacing:.08em}
.shell{max-width:1200px;margin:0 auto;padding:42px 24px 28px}.intro{max-width:760px;margin-bottom:28px}.eyebrow{margin:0 0 8px}.intro h1{font-size:34px;line-height:1.15;margin:0 0 12px}.lead{color:var(--muted);font-size:16px;margin:0}
.panel{background:linear-gradient(180deg,#142137,#111c2e);border:1px solid var(--line);border-radius:18px;padding:24px;margin:18px 0;box-shadow:0 14px 40px #0002}.narrow{max-width:520px}.panel-heading{display:flex;justify-content:space-between;align-items:flex-start;gap:16px;margin-bottom:20px}.panel h2{font-size:19px;margin:0 0 4px}.panel-heading p{margin:0;color:var(--muted);font-size:13px}.step{border:1px solid #35527a;border-radius:9px;padding:5px 9px}.step.done{color:var(--green);border-color:#286b56}
.form-grid{display:grid;grid-template-columns:1fr;gap:14px}.form-grid.three{grid-template-columns:repeat(3,minmax(0,1fr))}.form-grid label,.plan-field{display:flex;flex-direction:column;gap:7px;color:#cbd7e8;font-size:13px;font-weight:600}
input,select{width:100%;min-width:0;background:#0b1525;border:1px solid #344760;border-radius:9px;padding:11px 12px;color:var(--text);font:inherit;outline:none}input:focus,select:focus{border-color:var(--blue);box-shadow:0 0 0 3px #6ca8ff20}input[type=checkbox]{width:17px;height:17px;accent-color:#6ca8ff;padding:0}
button{border:0;border-radius:9px;padding:11px 16px;font:600 14px inherit;cursor:pointer;transition:filter .15s,transform .15s}button:hover{filter:brightness(1.08)}button:active{transform:translateY(1px)}button:disabled{opacity:.45;cursor:not-allowed}.primary{background:linear-gradient(135deg,#4c96f4,#3374cb);color:white}.secondary{background:#243a58;border:1px solid #3c587d;color:#dceaff}.form-actions{grid-column:1/-1}
.notice{border-radius:10px;padding:12px 15px;margin:12px 0;background:#1a2e4a;border:1px solid #35557e;color:#dceaff}.notice.success{background:#102c2a;border-color:#246452;color:#c8f7e2}.notice.error{background:#351f27;border-color:#7c3d4d;color:#ffd9df}
.stats{display:grid;grid-template-columns:repeat(4,1fr);gap:10px;margin-bottom:18px}.stat{padding:13px;border:1px solid var(--line);border-radius:12px;background:#0e192a}.stat strong{display:block;font-size:22px}.stat span{color:var(--muted);font-size:12px}
.table-wrap{overflow:auto;border:1px solid var(--line);border-radius:12px}table{width:100%;border-collapse:collapse;min-width:900px}th,td{text-align:left;padding:11px 12px;border-bottom:1px solid #26364d;vertical-align:top;font-size:13px}th{color:#9fb2cc;background:#0e192a;font-weight:650;white-space:nowrap}tbody tr:last-child td{border-bottom:0}tbody tr:hover{background:#ffffff06}.subtext{display:block;color:var(--muted);font-size:11px;margin-top:3px}.status{display:inline-block;padding:3px 8px;border-radius:20px;font-size:11px;font-weight:700}.status.active{background:#143c34;color:#75e1b5}.status.inactive{background:#392b22;color:#f0c07a}.status.expired{background:#3a2028;color:#ff9eaa}.warning{color:#f3c878;max-width:260px}.ok{color:#73dcb2}
.commit-bar{display:grid;grid-template-columns:minmax(220px,1fr) minmax(200px,1fr) auto;align-items:end;gap:16px;margin-top:18px}.commit-note{font-size:12px;color:var(--muted);align-self:center}
.token-cell{max-width:420px;overflow-wrap:anywhere;font-family:ui-monospace,Consolas,monospace;color:#a8d1ff}.token-result{margin-top:14px;padding:14px;background:#0e192a;border:1px solid var(--line);border-radius:10px;overflow-wrap:anywhere}.copy{padding:6px 9px;background:#263b58;color:#dceaff;font-size:12px}
.recovery{margin-top:22px}.safety{border:1px solid #6b5730;background:#241f16;border-radius:14px;padding:15px 18px;margin:24px 0;color:#e9d8b4}.safety strong{color:var(--amber)}.safety p{margin:5px 0 0;font-size:13px;color:#cbbd9e}footer{text-align:center;color:#71849e;font-size:12px;padding:18px}
@media(max-width:850px){.form-grid.three{grid-template-columns:1fr}.commit-bar{grid-template-columns:1fr}.stats{grid-template-columns:repeat(2,1fr)}.shell{padding:28px 14px}.panel{padding:18px}.intro h1{font-size:28px}}
`

const wdttImportAdminJS = `
(function(){
"use strict";
var adminToken="";
var latestPreview=null;
var lastAccounts=[];
var el=function(id){return document.getElementById(id)};
var notice=function(message,type){var n=el("notice");n.textContent=message;n.className="notice"+(type?" "+type:"");n.hidden=!message};
var request=async function(path,options){
 options=options||{};options.headers=options.headers||{};
 options.headers["Content-Type"]="application/json";
 if(adminToken)options.headers.Authorization="Bearer "+adminToken;
 var response=await fetch(path,options);
 var data={};try{data=await response.json()}catch(e){}
 if(!response.ok)throw new Error(data.error||data.message||("HTTP "+response.status));
 return data;
};
var post=function(path,data){return request(path,{method:"POST",body:JSON.stringify(data)})};
var formatBytes=function(n){if(!n)return "—";var units=["Б","ГБ","ТБ"];var v=Number(n);if(v<1000000000)return Math.round(v/1000000)+" МБ";v/=1000000000;var i=1;while(v>=1000&&i<units.length-1){v/=1000;i++}return v.toFixed(2)+" "+units[i]};
var dateLabel=function(v){if(!v)return "Бессрочно";var d=new Date(v);return isNaN(d.getTime())?"Проверить":d.toLocaleDateString("ru-RU")};
var cell=function(row,value,cls){var td=document.createElement("td");td.textContent=value==null?"—":String(value);if(cls)td.className=cls;row.appendChild(td);return td};
var makeStat=function(label,value){var d=document.createElement("div");d.className="stat";var strong=document.createElement("strong");strong.textContent=String(value);var span=document.createElement("span");span.textContent=label;d.appendChild(strong);d.appendChild(span);return d};
var loadPlans=async function(){
 var data=await request("/api/v1/admin/plans",{method:"GET",headers:{}});
 var select=el("planSelect");select.textContent="";
 var eligible=(data.plans||[]).filter(function(p){return p.is_active&&!p.archived_at&&p.included_devices===5&&p.extra_device_monthly_kopecks===2000});
 if(!eligible.length){var empty=document.createElement("option");empty.value="";empty.textContent="Нет подходящего активного тарифа";select.appendChild(empty);return}
 eligible.forEach(function(p){var o=document.createElement("option");o.value=p.id;o.textContent=p.name+" · "+(p.monthly_price_kopecks/100).toFixed(2)+" ₽/мес · до "+p.max_devices+" устройств";select.appendChild(o)});
};
var renderPreview=function(data){
 latestPreview=data;
 el("previewPanel").hidden=false;
 el("resultPanel").hidden=true;
 el("sourceNamespace").value=data.source_namespace||"";
 var stats=el("previewStats");stats.textContent="";
 stats.appendChild(makeStat("Всего записей",data.total));
 stats.appendChild(makeStat("Можно импортировать",data.importable));
 stats.appendChild(makeStat("Дубликаты",data.duplicates));
 stats.appendChild(makeStat("Требуют проверки",data.invalid+(data.total-data.users.length)));
 var body=el("previewRows");body.textContent="";
 (data.users||[]).forEach(function(u){
  var tr=document.createElement("tr");
  var selectCell=document.createElement("td");
  var check=document.createElement("input");check.type="checkbox";check.className="source-select";check.value=u.source_key||"";check.disabled=!u.importable;check.addEventListener("change",function(){if(check.checked&&document.querySelectorAll(".source-select:checked").length>20){check.checked=false;notice("Один пакет импорта ограничен 20 клиентами. Выполните несколько пакетов.","error")}updateCommitButton()});selectCell.appendChild(check);tr.appendChild(selectCell);
  var name=cell(tr,u.display_name||"Без комментария");var small=document.createElement("span");small.className="subtext";small.textContent=u.username||"Запись не готова";name.appendChild(small);
  var status=cell(tr,u.active?"Активна":"Неактивна");var badge=document.createElement("span");badge.className="status "+(u.expires_at&&new Date(u.expires_at)<new Date()?"expired":(u.active?"active":"inactive"));badge.textContent=u.expires_at&&new Date(u.expires_at)<new Date()?"Истекла":(u.active?"Активна":"Отключена");status.textContent="";status.appendChild(badge);
  cell(tr,dateLabel(u.expires_at));
  cell(tr,(u.bound_devices||0)+" / "+(u.target_device_limit||0));
  cell(tr,(u.traffic_used_known?formatBytes(u.traffic_used_bytes):"Неизвестно")+" / "+(u.quota_bytes?formatBytes(u.quota_bytes):"без лимита"));
  cell(tr,u.extra_device_monthly_kopecks?((u.extra_device_monthly_kopecks/100).toFixed(2)+" ₽/мес"):"—");
  var warning=cell(tr,(u.warnings||[]).join("; ")||"Готово",(u.warnings&&u.warnings.length)?"warning":(u.importable?"ok":"warning"));
  if(!u.importable)check.disabled=true;
  body.appendChild(tr);
 });
 el("selectAll").checked=false;
 el("selectAll").disabled=!data.importable;
 updateCommitButton();
};
var updateCommitButton=function(){
 var count=document.querySelectorAll(".source-select:checked").length;
 el("commitButton").disabled=count===0||count>20||!el("planSelect").value;
 el("commitButton").textContent=count>20?"Снимите выбор: максимум 20":(count?"Импортировать выбранных ("+count+")":"Импортировать выбранных");
};
var showAccounts=function(data){
 lastAccounts=data.accounts||[];
 el("resultPanel").hidden=false;
 el("resultSummary").textContent="Успешно импортировано аккаунтов: "+data.imported+". Токены установки пароля показаны ниже один раз.";
 var body=el("resultRows");body.textContent="";
 lastAccounts.forEach(function(a){
  var tr=document.createElement("tr");cell(tr,a.username);cell(tr,a.source_fingerprint,"token-cell");
  var td=cell(tr,a.setup_token,"token-cell");
  var copy=document.createElement("button");copy.className="copy";copy.type="button";copy.textContent="Копировать";
  copy.addEventListener("click",async function(){try{await navigator.clipboard.writeText(a.setup_token);copy.textContent="Скопировано"}catch(e){copy.textContent="Не удалось скопировать"}});
  td.appendChild(document.createElement("br"));td.appendChild(copy);var setupLink=document.createElement("button");setupLink.className="copy";setupLink.type="button";setupLink.textContent="Копировать ссылку установки";setupLink.addEventListener("click",async function(){var link=window.location.origin+"/setup-password#token="+encodeURIComponent(a.setup_token);try{await navigator.clipboard.writeText(link);setupLink.textContent="Ссылка скопирована"}catch(e){setupLink.textContent="Не удалось скопировать"}});td.appendChild(document.createElement("br"));td.appendChild(setupLink);
  cell(tr,dateLabel(a.setup_token_expires_at));
  var action=cell(tr,"");var reissue=document.createElement("button");reissue.className="secondary";reissue.type="button";reissue.textContent="Новый токен";
  reissue.addEventListener("click",async function(){reissue.disabled=true;try{var tokenData=await post("/api/v1/admin/import/wdtt/setup-token/reissue",{source_namespace:latestPreview.source_namespace,source_fingerprint:a.source_fingerprint});el("sourceNamespace").value=latestPreview.source_namespace;el("sourceFingerprint").value=a.source_fingerprint;el("reissueResult").textContent="Логин: "+tokenData.username+" · Новый токен: "+tokenData.setup_token+" · Действует до: "+dateLabel(tokenData.setup_token_expires_at);el("reissueResult").hidden=false;notice("Выдан новый одноразовый токен. Предыдущие неиспользованные токены отозваны.","success")}catch(err){notice(err.message,"error")}finally{reissue.disabled=false}});
  action.appendChild(reissue);body.appendChild(tr);
 });
 el("resultPanel").scrollIntoView({behavior:"smooth",block:"start"});
};
var updateSourceFields=function(){
 var qwdtt=el("sourceProvider").value==="qwdtt";
 el("wdttUsernameField").hidden=qwdtt;
 el("wdttUsername").required=!qwdtt;
 el("wdttUsername").disabled=qwdtt;
 el("sourceCredentialField").hidden=qwdtt;
 el("wdttPassword").required=!qwdtt;
 el("wdttPassword").disabled=qwdtt;
 el("qwdttBackupField").hidden=!qwdtt;
 el("qwdttBackupFile").required=qwdtt;
 el("sourceUrlLabel").textContent=qwdtt?"Адрес исходного qWDTT-сервера (только идентификатор)":"URL панели WDTT";
 el("wdttPassword").autocomplete="off";
};
var readQWDTTBackupPayload=async function(){
 var file=el("qwdttBackupFile").files&&el("qwdttBackupFile").files[0];
 if(!file)throw new Error("Выберите файл passwords.json из qWDTT.");
 if(file.size>32*1024*1024)throw new Error("Файл qWDTT слишком большой (максимум 32 МБ).");
 var root;
 try{root=JSON.parse(await file.text())}catch(e){throw new Error("Файл qWDTT не является корректным JSON.")}
 if(!root||!root.passwords||typeof root.passwords!=="object"||Array.isArray(root.passwords))throw new Error("В файле отсутствует объект passwords.");
 var passwords=Object.create(null);
 Object.keys(root.passwords).forEach(function(key){
  var entry=root.passwords[key];
  if(!entry||typeof entry!=="object"||Array.isArray(entry)){passwords[key]=entry;return}
  var clean={};
  ["label","device_id","device_ids","max_devices","expires_at","down_bytes","up_bytes","vk_hash","ports","is_deactivated"].forEach(function(field){
   if(Object.prototype.hasOwnProperty.call(entry,field))clean[field]=entry[field];
  });
  passwords[key]=clean;
 });
 if(!Object.keys(passwords).length)throw new Error("В файле qWDTT нет клиентов для импорта.");
 var payload={source_url:el("panelURL").value,passwords:passwords};
 if(new Blob([JSON.stringify(payload)]).size>8*1024*1024)throw new Error("Раздел passwords превышает лимит 8 МБ.");
 return payload;
};
el("sourceProvider").addEventListener("change",function(){
 updateSourceFields();
 el("wdttPassword").value="";
 el("qwdttBackupFile").value="";
 latestPreview=null;
 el("previewPanel").hidden=true;
 el("resultPanel").hidden=true;
 updateCommitButton();
});
if(window.location.pathname.endsWith("/qwdtt"))el("sourceProvider").value="qwdtt";
updateSourceFields();
el("loginForm").addEventListener("submit",async function(e){
 e.preventDefault();notice("Проверяем учётную запись администратора…");
 try{var data=await post("/api/v1/admin/auth/login",{email:el("adminEmail").value,password:el("adminPassword").value});adminToken=data.access_token;el("loginPanel").hidden=true;el("importPanel").hidden=false;el("adminPassword").value="";await loadPlans();notice("Вход выполнен. Данные авторизации хранятся только в памяти этой страницы.","success")}
 catch(err){notice(err.message,"error")}
});
el("previewForm").addEventListener("submit",async function(e){
 e.preventDefault();notice("Подготавливаем данные источника и проверяем список клиентов…");
 el("previewPanel").hidden=true;el("resultPanel").hidden=true;
 try{
  var provider=el("sourceProvider").value;
  var credentials=provider==="qwdtt"
   ? await readQWDTTBackupPayload()
   : {panel_url:el("panelURL").value,username:el("wdttUsername").value,password:el("wdttPassword").value};
  var data=await post(provider==="qwdtt"?"/api/v1/admin/import/qwdtt/preview":"/api/v1/admin/import/wdtt/preview",credentials);
  renderPreview(data);notice("Предпросмотр готов. Ничего не импортировано и старая панель не изменена.","success")
 }
 catch(err){notice(err.message,"error")}
});
el("selectAll").addEventListener("change",function(){var count=0;document.querySelectorAll(".source-select:not(:disabled)").forEach(function(c){if(el("selectAll").checked&&count<20){c.checked=true;count++}else{c.checked=false}});if(el("selectAll").checked&&document.querySelectorAll(".source-select:not(:disabled)").length>20)notice("Выбраны первые 20 клиентов. Остальных можно импортировать следующим пакетом.","");updateCommitButton()});
el("planSelect").addEventListener("change",updateCommitButton);
el("commitButton").addEventListener("click",async function(){
 var keys=Array.prototype.map.call(document.querySelectorAll(".source-select:checked"),function(c){return c.value});
 if(!keys.length||!latestPreview)return;
 if(!window.confirm("Создать "+keys.length+" аккаунтов и подписок в AlexHost31? Операция необратима для выбранных source ID. Исходные клиенты не изменяются."))return;
 el("commitButton").disabled=true;notice("Выполняется транзакционный импорт…");
 try{
  var provider=el("sourceProvider").value;
  var idempotency=(window.crypto&&crypto.randomUUID)?crypto.randomUUID():(provider+"-"+Date.now()+"-"+Math.random().toString(36).slice(2,18));
  var credentials=provider==="qwdtt"
   ? await readQWDTTBackupPayload()
   : {panel_url:el("panelURL").value,username:el("wdttUsername").value,password:el("wdttPassword").value};
  credentials.plan_id=el("planSelect").value;credentials.idempotency_key=idempotency;credentials.selected_source_keys=keys;
  if(provider==="qwdtt")credentials.snapshot_token=latestPreview.snapshot_token;
  var result=await post(provider==="qwdtt"?"/api/v1/admin/import/qwdtt/commit":"/api/v1/admin/import/wdtt/commit",credentials);
  el("wdttPassword").value="";el("qwdttBackupFile").value="";showAccounts(result);notice("Импорт завершён. Сохраните и безопасно передайте токены установки пароля.","success");
 }catch(err){notice(err.message,"error");updateCommitButton()}
});
el("reissueForm").addEventListener("submit",async function(e){
 e.preventDefault();var resultBox=el("reissueResult");resultBox.hidden=true;
 try{
  var data=await post("/api/v1/admin/import/wdtt/setup-token/reissue",{source_namespace:el("sourceNamespace").value,source_fingerprint:el("sourceFingerprint").value});
  resultBox.textContent="Логин: "+data.username+" · Новый токен: "+data.setup_token+" · Действует до: "+dateLabel(data.setup_token_expires_at);
  var copy=document.createElement("button");copy.type="button";copy.className="copy";copy.textContent="Копировать токен";copy.addEventListener("click",async function(){try{await navigator.clipboard.writeText(data.setup_token);copy.textContent="Скопировано"}catch(e){copy.textContent="Не удалось скопировать"}});
  resultBox.appendChild(document.createElement("br"));resultBox.appendChild(copy);var setupLink=document.createElement("button");setupLink.type="button";setupLink.className="copy";setupLink.textContent="Копировать ссылку установки";setupLink.addEventListener("click",async function(){var link=window.location.origin+"/setup-password#token="+encodeURIComponent(data.setup_token);try{await navigator.clipboard.writeText(link);setupLink.textContent="Ссылка скопирована"}catch(e){setupLink.textContent="Не удалось скопировать"}});resultBox.appendChild(document.createElement("br"));resultBox.appendChild(setupLink);resultBox.hidden=false;
 }catch(err){notice(err.message,"error")}
});
})();
`

func(a *API)adminWDTTImportPage(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","text/html; charset=utf-8")
 w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
 w.Header().Set("Cache-Control","no-store")
 _,_=w.Write([]byte(wdttImportAdminHTML))
}
func(a *API)adminWDTTImportCSS(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","text/css; charset=utf-8")
 w.Header().Set("Cache-Control","no-store")
 _,_=w.Write([]byte(wdttImportAdminCSS))
}
func(a *API)adminWDTTImportJS(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","application/javascript; charset=utf-8")
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'")
 _,_=w.Write([]byte(wdttImportAdminJS))
}
