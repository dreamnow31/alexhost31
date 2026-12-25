package accountapi

import (
	"net/http"
)

const adminTrafficBillingHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Оплата по трафику — AlexHost31</title>
<link rel="stylesheet" href="/admin/billing/traffic/style.css">
<script src="/admin/billing/traffic/app.js" defer></script></head>
<body>
<header><a class="brand" href="/admin/regions"><span>A</span><b>AlexHost31</b></a>
<nav><a href="/admin/regions">VPN-локации</a><a class="active" href="/admin/billing/traffic">Оплата по трафику</a></nav><small>Панель администратора</small></header>
<main>
<section class="intro"><p>БИЛЛИНГ</p><h1>Оплата по фактическому трафику</h1><div>Настройка стоимости передачи данных для аккаунтов без активной платной подписки.</div></section>
<div id="notice" role="status" hidden></div>
<section id="login" class="panel narrow"><h2>Вход администратора</h2><p>Используется отдельная учётная запись AlexHost31.</p>
<form id="loginForm"><label>Email<input id="email" type="email" autocomplete="username" required></label><label>Пароль<input id="password" type="password" autocomplete="current-password" required></label><button>Войти</button></form></section>
<section id="workspace" hidden>
<div class="panel warning"><b>Важно</b><p>Сейчас сохраняется только политика тарификации. Фактическое списание средств не выполняется, пока не включены сбор трафика и проверенный механизм начислений.</p></div>
<section class="panel"><h2>Правила тарификации</h2><p>Один гигабайт для расчёта равен ровно 1 000 000 000 байт.</p>
<form id="settingsForm">
<label class="toggle"><input id="enabled" type="checkbox"> Включить режим оплаты по трафику</label>
<label>Стоимость за 1 ГБ, ₽<input id="price" type="number" min="0" max="1000000" step="0.01" value="0" required></label>
<div class="hint">Начисление предусмотрено только при отсутствии активной платной подписки. Суммы хранятся в целых копейках.</div>
<button id="save" type="submit">Сохранить настройки</button>
<p class="version" id="version"></p>
</form></section>
</section>
<footer>AlexHost31 · Централизованный биллинг</footer></main></body></html>`

const adminTrafficBillingCSS = `
:root{color-scheme:dark;--bg:#0b1220;--panel:#121e31;--line:#2a3a53;--text:#eaf0f9;--muted:#9aabc2;--blue:#72adff;--green:#68ddb0;--amber:#f3c878;--red:#ff9eaa}
*{box-sizing:border-box}body{margin:0;background:radial-gradient(ellipse at 12% 0%,#1b3150 0,transparent 38%),var(--bg);color:var(--text);font:15px/1.5 Inter,Segoe UI,Arial,sans-serif}
header{height:68px;padding:0 max(20px,calc((100vw - 1000px)/2));display:flex;align-items:center;gap:32px;border-bottom:1px solid var(--line);background:#0d1728e8}header small{margin-left:auto;color:var(--muted)}.brand{display:flex;align-items:center;gap:10px;color:var(--text);text-decoration:none}.brand span{display:grid;place-items:center;width:34px;height:34px;border-radius:10px;background:linear-gradient(145deg,#4489e9,#2760b2);font-weight:800}.brand b{font-size:15px}nav{display:flex;gap:8px}nav a{padding:8px 11px;color:var(--muted);text-decoration:none;border-radius:8px;font-size:13px}nav a.active,nav a:hover{background:#1b3150;color:#dceaff}
main{max-width:1000px;margin:auto;padding:38px 22px}.intro{margin-bottom:24px}.intro p{font-size:11px;letter-spacing:.13em;color:var(--blue);font-weight:800;margin:0 0 7px}.intro h1{font-size:32px;line-height:1.2;margin:0 0 8px}.intro div,.panel>p,.hint,.version{color:var(--muted);font-size:13px}
.panel{background:linear-gradient(180deg,#142137,#111c2e);border:1px solid var(--line);border-radius:16px;padding:20px;margin:16px 0;box-shadow:0 14px 40px #0002}.narrow{max-width:440px}.panel h2{margin:0 0 5px;font-size:18px}.panel>p{margin:0 0 14px}
form{display:grid;gap:13px}label{display:flex;flex-direction:column;gap:6px;color:#cad6e7;font-size:13px}input{width:100%;background:#0b1525;border:1px solid #344760;border-radius:9px;padding:10px 11px;color:var(--text);font:inherit}input:focus{outline:2px solid #6ca8ff55;border-color:var(--blue)}.toggle{flex-direction:row;align-items:center;gap:10px}.toggle input{width:18px;height:18px}button{border:0;border-radius:9px;padding:10px 15px;background:linear-gradient(135deg,#4c96f4,#3374cb);color:white;font-weight:650;cursor:pointer}button:disabled{opacity:.5;cursor:not-allowed}.hint{margin:0}.version{margin:0}.warning{border-color:#765b31;background:linear-gradient(180deg,#332a1b,#211d18)}.warning b{color:var(--amber)}.warning p{margin:5px 0 0;color:#e5d7bb}
#notice{padding:12px 14px;margin:12px 0;border-radius:10px;background:#1a2e4a;border:1px solid #35557e}#notice.error{background:#351f27;border-color:#7c3d4d;color:#ffd9df}#notice.success{background:#102c2a;border-color:#246452;color:#c8f7e2}footer{text-align:center;color:#71849e;font-size:12px;padding:22px}
@media(max-width:720px){header{padding:0 12px;gap:10px}header small{display:none}nav{margin-left:auto}nav a{font-size:11px;padding:7px}.intro h1{font-size:26px}main{padding:24px 12px}}
`

const adminTrafficBillingJS = `
(function(){
"use strict";
var token="",version=0;
var el=function(id){return document.getElementById(id)};
var say=function(message,type){var n=el("notice");n.textContent=message;n.className=type||"";n.hidden=!message};
var api=async function(path,method,body){var headers={"Accept":"application/json"};if(token)headers.Authorization="Bearer "+token;if(body!==undefined)headers["Content-Type"]="application/json";var r=await fetch(path,{method:method||"GET",headers:headers,body:body===undefined?undefined:JSON.stringify(body)});var data={};try{data=await r.json()}catch(e){}if(!r.ok)throw new Error(data.error||data.message||("HTTP "+r.status));return data};
var load=async function(){var data=await api("/api/v1/admin/billing/traffic");version=data.version;el("enabled").checked=!!data.enabled;el("price").value=(Number(data.price_per_gb_kopecks||0)/100).toFixed(2);el("version").textContent="Версия настроек: "+version};
el("loginForm").addEventListener("submit",async function(e){e.preventDefault();try{var data=await api("/api/v1/admin/auth/login","POST",{email:el("email").value,password:el("password").value});token=data.access_token;el("password").value="";el("login").hidden=true;el("workspace").hidden=false;await load();say("Вход выполнен. Сессия хранится только в памяти страницы.","success")}catch(e){say(e.message,"error")}});
el("settingsForm").addEventListener("submit",async function(e){e.preventDefault();var rubles=Number(el("price").value);var kopecks=Math.round(rubles*100);if(!Number.isFinite(rubles)||rubles<0||rubles>1000000||!Number.isSafeInteger(kopecks)){say("Укажите корректную стоимость от 0 до 1 000 000 ₽ за ГБ.","error");return}if(el("enabled").checked&&kopecks===0){say("Для включения режима задайте стоимость больше нуля.","error");return}if(el("enabled").checked&&!confirm("Сохранить включённый режим оплаты по трафику? Фактическое списание пока не выполняется до запуска механизма начислений."))return;el("save").disabled=true;try{var result=await api("/api/v1/admin/billing/traffic","PUT",{expected_version:version,enabled:el("enabled").checked,price_per_gb_kopecks:kopecks});version=result.version;el("version").textContent="Версия настроек: "+version;say("Настройки сохранены. Фактическое списание пока не выполняется.","success")}catch(e){say(e.message,"error")}finally{el("save").disabled=false}});
})();
`

func (a *API) registerAdminTrafficBillingUIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/billing/traffic", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(adminTrafficBillingHTML))
	})
	mux.HandleFunc("GET /admin/billing/traffic/style.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write([]byte(adminTrafficBillingCSS))
	})
	mux.HandleFunc("GET /admin/billing/traffic/app.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write([]byte(adminTrafficBillingJS))
	})
}
