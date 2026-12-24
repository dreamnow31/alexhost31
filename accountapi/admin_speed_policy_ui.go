package accountapi

import "net/http"

const adminSpeedPolicyHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Скорость аккаунта — AlexHost31</title><link rel="stylesheet" href="/admin/speed/style.css"><script src="/admin/speed/app.js" defer></script></head>
<body><header><a class="brand" href="/admin/regions"><span>A</span><b>AlexHost31</b></a><nav><a href="/admin/regions">VPN-локации</a><a class="active" href="/admin/speed">Скорость аккаунта</a><a href="/admin/support">Поддержка</a></nav><small>Панель администратора</small></header>
<main><section class="intro"><p>ПОЛИТИКА ДОСТУПА</p><h1>Ограничение скорости аккаунта</h1><div>Настройка применяется ко всем активным устройствам аккаунта в текущей VPN-локации.</div></section>
<div id="notice" role="status" hidden></div>
<section id="login" class="panel narrow"><h2>Вход администратора</h2><p>Для изменения скорости требуется право clients.speed.write.</p><form id="loginForm"><label>Email<input id="email" type="email" autocomplete="username" required></label><label>Пароль<input id="password" type="password" autocomplete="current-password" required></label><button>Войти</button></form></section>
<section id="workspace" hidden><section class="panel"><h2>Найти аккаунт и активное устройство</h2><p>Введите UUID аккаунта и UUID одного активного оплаченного устройства. UUID устройства используется только для проверки привязки; лимит применяется ко всему аккаунту.</p><form id="lookupForm"><label>UUID аккаунта<input id="accountID" inputmode="text" autocomplete="off" placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" required></label><label>UUID активного устройства<input id="deviceID" inputmode="text" autocomplete="off" placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" required></label><button type="submit" class="secondary">Загрузить текущую политику</button></form><div id="current" class="current" hidden></div></section>
<section class="panel"><h2>Изменить ограничение</h2><form id="speedForm"><label>Скорость, Мбит/с<input id="speed" type="number" min="0" max="10000" step="0.001" value="10" required></label><p class="hint">0 — без ограничения. Минимальное ограничение — 0,1 Мбит/с. Допускается до 3 знаков после запятой.</p><button id="apply" type="submit">Применить ко всему аккаунту</button></form><p class="warning">Изменение затрагивает все активные устройства аккаунта. При временной ошибке повторите запрос с теми же значениями — ключ идемпотентности будет сохранён до изменения параметров.</p></section></section>
<footer>AlexHost31 · Администраторское управление скоростью</footer></main></body></html>`

const adminSpeedPolicyCSS = `
:root{color-scheme:dark;--bg:#0b1220;--panel:#121e31;--line:#2a3a53;--text:#eaf0f9;--muted:#9aabc2;--blue:#72adff;--green:#68ddb0;--amber:#f3c878;--red:#ff9eaa}
*{box-sizing:border-box}body{margin:0;background:radial-gradient(ellipse at 12% 0%,#1b3150 0,transparent 38%),var(--bg);color:var(--text);font:15px/1.5 Inter,Segoe UI,Arial,sans-serif}
header{height:68px;padding:0 max(20px,calc((100vw - 1000px)/2));display:flex;align-items:center;gap:32px;border-bottom:1px solid var(--line);background:#0d1728e8}header small{margin-left:auto;color:var(--muted)}.brand{display:flex;align-items:center;gap:10px;color:var(--text);text-decoration:none}.brand span{display:grid;place-items:center;width:34px;height:34px;border-radius:10px;background:linear-gradient(145deg,#4489e9,#2760b2);font-weight:800}.brand b{font-size:15px}nav{display:flex;gap:8px}nav a{padding:8px 11px;color:var(--muted);text-decoration:none;border-radius:8px;font-size:13px}nav a.active,nav a:hover{background:#1b3150;color:#dceaff}
main{max-width:1000px;margin:auto;padding:38px 22px}.intro{margin-bottom:24px}.intro p{font-size:11px;letter-spacing:.13em;color:var(--blue);font-weight:800;margin:0 0 7px}.intro h1{font-size:32px;line-height:1.2;margin:0 0 8px}.intro div,.panel>p,.hint{color:var(--muted);font-size:13px}
.panel{background:linear-gradient(180deg,#142137,#111c2e);border:1px solid var(--line);border-radius:16px;padding:20px;margin:16px 0;box-shadow:0 14px 40px #0002}.narrow{max-width:440px}.panel h2{margin:0 0 5px;font-size:18px}.panel>p{margin:0 0 14px}
form{display:grid;gap:13px}label{display:flex;flex-direction:column;gap:6px;color:#cad6e7;font-size:13px}input{width:100%;background:#0b1525;border:1px solid #344760;border-radius:9px;padding:10px 11px;color:var(--text);font:inherit}input:focus{outline:2px solid #6ca8ff55;border-color:var(--blue)}
button{border:0;border-radius:9px;padding:10px 15px;background:linear-gradient(135deg,#4c96f4,#3374cb);color:white;font-weight:650;cursor:pointer}button:disabled{opacity:.5;cursor:not-allowed}.secondary{background:#243a58;border:1px solid #3c587d;color:#dceaff}
#notice{padding:12px 14px;margin:12px 0;border-radius:10px;background:#1a2e4a;border:1px solid #35557e}#notice.error{background:#351f27;border-color:#7c3d4d;color:#ffd9df}#notice.success{background:#102c2a;border-color:#246452;color:#c8f7e2}.current{margin-top:14px;padding:13px;border:1px solid var(--line);border-radius:10px;background:#0d192a}.current b{color:var(--green)}.hint{margin:0!important}.warning{margin-top:14px!important;color:var(--amber)!important}footer{text-align:center;color:#71849e;font-size:12px;padding:22px}
@media(max-width:720px){header{padding:0 12px;gap:10px}header small{display:none}nav{margin-left:auto}nav a{font-size:11px;padding:7px}.intro h1{font-size:26px}main{padding:24px 12px}}
`

const adminSpeedPolicyJS = `
(function(){
"use strict";
var token="",lastKey="",lastFingerprint="";
var el=function(id){return document.getElementById(id)};
var say=function(message,type){var n=el("notice");n.textContent=message;n.className=type||"";n.hidden=!message};
var api=async function(path,method,body){var headers={"Accept":"application/json"};if(token)headers.Authorization="Bearer "+token;if(body!==undefined)headers["Content-Type"]="application/json";var r=await fetch(path,{method:method||"GET",headers:headers,body:body===undefined?undefined:JSON.stringify(body)});var data={};try{data=await r.json()}catch(e){}if(!r.ok)throw new Error(data.message||data.error||("HTTP "+r.status));return data};
var uuid=function(){if(window.crypto&&crypto.randomUUID)return crypto.randomUUID();var a=new Uint8Array(16);crypto.getRandomValues(a);a[6]=(a[6]&15)|64;a[8]=(a[8]&63)|128;var h=Array.from(a,function(x){return x.toString(16).padStart(2,"0")}).join("");return h.slice(0,8)+"-"+h.slice(8,12)+"-"+h.slice(12,16)+"-"+h.slice(16,20)+"-"+h.slice(20)};
var validUUID=function(v){return /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v)};
var render=function(data){var box=el("current");box.hidden=false;box.textContent="";var strong=document.createElement("b");strong.textContent=data.state==="default"?"Политика ещё не задавалась":(data.state==="committed"?"Применено":"Ожидает подтверждения");box.appendChild(strong);var p=document.createElement("p");p.textContent="Текущая скорость: "+(data.speed_mbps===0?"без ограничения":data.speed_mbps+" Мбит/с")+" · регион: "+(data.region_id||"—")+" · операция: "+(data.operation_id||"—");box.appendChild(p)};
el("loginForm").addEventListener("submit",async function(e){e.preventDefault();try{var d=await api("/api/v1/admin/auth/login","POST",{email:el("email").value,password:el("password").value});token=d.access_token;el("password").value="";el("login").hidden=true;el("workspace").hidden=false;say("Вход выполнен. Сессия хранится только в памяти вкладки.","success")}catch(e){say(e.message,"error")}});
el("lookupForm").addEventListener("submit",async function(e){e.preventDefault();var a=el("accountID").value.trim(),d=el("deviceID").value.trim();if(!validUUID(a)||!validUUID(d)){say("Проверьте UUID аккаунта и устройства.","error");return}try{var data=await api("/api/v1/admin/accounts/"+encodeURIComponent(a)+"/speed-limit");render(data);say("Политика аккаунта загружена. Перед изменением проверьте UUID активного устройства.","success")}catch(e){say(e.message,"error")}});
el("speedForm").addEventListener("submit",async function(e){e.preventDefault();var a=el("accountID").value.trim(),d=el("deviceID").value.trim(),speed=Number(el("speed").value);if(!validUUID(a)||!validUUID(d)){say("Сначала укажите корректные UUID аккаунта и активного устройства.","error");return}if(!Number.isFinite(speed)||!(speed===0||(speed>=0.1&&speed<=10000))||Math.round(speed*1000)!==speed*1000){say("Скорость должна быть 0 или от 0,1 до 10000 Мбит/с с точностью до 0,001.","error");return}var fingerprint=[a.toLowerCase(),d.toLowerCase(),String(speed)].join("|");if(fingerprint!==lastFingerprint){lastKey=uuid();lastFingerprint=fingerprint}if(!confirm("Применить "+(speed===0?"снятие ограничения":speed+" Мбит/с")+" ко всем активным устройствам аккаунта?"))return;el("apply").disabled=true;try{var result=await api("/api/v1/admin/accounts/"+encodeURIComponent(a)+"/speed-limit","POST",{device_id:d,idempotency_key:lastKey,speed_mbps:speed});render(result);say(result.state==="pending"?"Операция ожидает подтверждения региона. Повторите отправку без изменения параметров.":"Ограничение скорости успешно применено ко всему аккаунту.","success")}catch(e){say(e.message+" Если региональная операция уже началась, повторите запрос с теми же значениями.","error")}finally{el("apply").disabled=false}});
})();
`

func (a *API) registerAdminSpeedPolicyUIRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /admin/speed", a.adminSpeedPolicyPage)
	m.HandleFunc("GET /admin/speed/style.css", a.adminSpeedPolicyCSS)
	m.HandleFunc("GET /admin/speed/app.js", a.adminSpeedPolicyJS)
}
func (a *API) adminSpeedPolicyPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(adminSpeedPolicyHTML))
}
func (a *API) adminSpeedPolicyCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(adminSpeedPolicyCSS))
}
func (a *API) adminSpeedPolicyJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'")
	_, _ = w.Write([]byte(adminSpeedPolicyJS))
}
