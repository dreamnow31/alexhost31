package accountapi

import "net/http"

const adminTrafficBillingHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Оплата трафика — AlexHost31</title><link rel="stylesheet" href="/admin/billing/traffic/style.css"><script src="/admin/billing/traffic/app.js" defer></script></head>
<body><header><a class="brand" href="/admin/regions"><span>A</span><b>AlexHost31</b></a><nav>
<a href="/admin/import/wdtt">Импорт WDTT</a><a href="/admin/regions">VPN-локации</a><a class="active" href="/admin/billing/traffic">Оплата трафика</a><a href="/admin/announcement">Объявление</a><a href="/admin/support">Поддержка</a>
</nav><small>Панель администратора</small></header>
<main><section class="intro"><p>БИЛЛИНГ</p><h1>Оплата трафика по факту использования</h1><div>Настройка цены за гигабайт и режима оплаты для аккаунтов без действующей подписки.</div></section>
<div id="notice" role="status" hidden></div>
<section id="login" class="panel narrow"><h2>Вход администратора</h2><p>Используется отдельная учётная запись AlexHost31.</p><form id="loginForm"><label>Email<input id="email" type="email" autocomplete="username" required></label><label>Пароль<input id="password" type="password" autocomplete="current-password" required></label><button>Войти</button></form></section>
<section id="workspace" hidden>
<section class="panel"><div class="panel-head"><div><h2>Параметры оплаты</h2><p>Цена задаётся в рублях за 1 GB (1 000 000 000 байт).</p></div><span id="state" class="pill">Выключено</span></div>
<form id="policyForm"><label class="toggle"><input id="enabled" type="checkbox"><span><b>Включить оплату по факту трафика</b><small>Применяется только к использованию, которое сервер отнесёт к аккаунту без действующей подписки.</small></span></label>
<label>Стоимость за 1 GB, ₽<input id="price" type="text" inputmode="decimal" autocomplete="off" placeholder="Например, 5.00" maxlength="12" required></label>
<div class="meta">Версия настроек: <b id="version">—</b></div><div class="actions"><button id="save" type="submit">Сохранить настройки</button><button id="reload" class="secondary" type="button">Обновить</button></div></form></section>
<section class="panel note"><h2>Важно</h2><p>По умолчанию режим выключен. Эта страница управляет только настройкой цены и переключателем. Списание средств не выполняется самим сохранением параметров; расчёт, идемпотентность начислений и поведение при недостатке баланса проверяются отдельным этапом.</p><p>Все цены хранятся в целых копейках. 1 GB = 1 000 000 000 байт. Изменения версии защищены от одновременного перезаписывания.</p></section>
</section><footer>AlexHost31 · Централизованные настройки биллинга</footer></main></body></html>`

const adminTrafficBillingCSS = `
:root{color-scheme:dark;--bg:#0b1220;--panel:#142238;--line:#2a3d56;--text:#eaf1fa;--muted:#91a5bf;--blue:#77b2ff;--green:#63d7a9;--amber:#f2c878}
*{box-sizing:border-box}body{margin:0;background:radial-gradient(ellipse at 12% 0%,#1b3454 0,transparent 42%),var(--bg);color:var(--text);font:15px/1.5 Inter,Segoe UI,Arial,sans-serif}
header{min-height:66px;padding:12px max(18px,calc((100vw - 1100px)/2));display:flex;align-items:center;gap:22px;border-bottom:1px solid var(--line);background:#0b1727}header .brand{display:flex;align-items:center;gap:10px;color:var(--text);text-decoration:none;white-space:nowrap}header .brand span{display:grid;place-items:center;width:34px;height:34px;border-radius:11px;background:linear-gradient(145deg,#448fee,#285ca8);font-weight:850}nav{display:flex;gap:7px;flex-wrap:wrap}nav a{color:var(--muted);text-decoration:none;padding:7px 9px;border-radius:8px;font-size:12px}nav a.active,nav a:hover{background:#234a77;color:#fff}header small{margin-left:auto;color:var(--muted)}
main{max-width:900px;margin:auto;padding:34px 20px}.intro{margin-bottom:20px}.intro p{font-size:10px;letter-spacing:.16em;color:var(--blue);font-weight:800;margin:0 0 7px}.intro h1{font-size:29px;line-height:1.2;margin:0 0 7px}.intro div,.panel>p{font-size:13px;color:var(--muted)}
.panel{background:linear-gradient(180deg,#142238,#111c2c);border:1px solid var(--line);border-radius:16px;padding:20px;margin:14px 0;box-shadow:0 14px 40px #0002}.narrow{max-width:430px}.narrow h2{margin:0 0 5px}.narrow p{margin:0 0 14px}.narrow form{display:grid;gap:13px}
.panel h2{font-size:18px;margin:0 0 6px}.panel-head{display:flex;align-items:center;justify-content:space-between;gap:14px}.panel-head p{margin:0;color:var(--muted);font-size:13px}
form{display:grid;gap:15px}label{display:flex;flex-direction:column;gap:6px;color:#cad6e7;font-size:13px}input{width:100%;background:#0b1626;border:1px solid #344962;border-radius:10px;padding:11px 12px;color:var(--text);font:inherit}input:focus{outline:2px solid #73aeff44;border-color:var(--blue)}
.toggle{display:flex;flex-direction:row;align-items:flex-start;gap:12px;padding:14px;border:1px solid #314963;border-radius:12px;background:#0e1b2d}.toggle input{width:19px;height:19px;margin-top:3px;accent-color:#4c98f4}.toggle b,.toggle small{display:block}.toggle small{color:var(--muted);margin-top:3px;font-size:12px}
.actions{display:flex;gap:9px;align-items:center}button{border:0;border-radius:10px;padding:10px 15px;background:linear-gradient(135deg,#4c98f4,#3473c6);color:#fff;font-weight:700;cursor:pointer}button:disabled{opacity:.5;cursor:wait}.secondary{background:#22364f;border:1px solid #3b5471;color:#dceaff}
.meta{color:var(--muted);font-size:12px}.meta b{color:#dceaff}.pill{font-size:11px;border-radius:20px;padding:5px 11px;background:#3a2e20;color:var(--amber);white-space:nowrap}.pill.on{background:#163c34;color:var(--green)}
.note{border-color:#314a67}.note p{margin:8px 0;color:#aabbd0;font-size:13px}
#notice{padding:11px 14px;margin:12px 0;border-radius:10px;background:#1a304b;border:1px solid #365a83}#notice.error{background:#351f29;border-color:#784050;color:#ffdce3}#notice.success{background:#102e2a;border-color:#286b56;color:#c8f6e2}
footer{text-align:center;color:#71849e;font-size:11px;padding:24px}@media(max-width:720px){header{align-items:flex-start;flex-wrap:wrap}header small{display:none}nav{width:100%}main{padding:24px 12px}.intro h1{font-size:25px}.panel-head{align-items:flex-start;flex-direction:column}}
`

const adminTrafficBillingJS = `
(function(){
"use strict";
var token="",version=0;
var el=function(id){return document.getElementById(id)};
var say=function(message,type){var n=el("notice");n.textContent=message;n.className=type||"";n.hidden=!message};
var api=async function(path,method,body){var headers={"Accept":"application/json"};if(token)headers.Authorization="Bearer "+token;if(body!==undefined)headers["Content-Type"]="application/json";var response=await fetch(path,{method:method||"GET",headers:headers,body:body===undefined?undefined:JSON.stringify(body),cache:"no-store"});var data={};try{data=await response.json()}catch(e){}if(!response.ok)throw new Error(data.message||("HTTP "+response.status));return data};
var parseKopecks=function(value){var text=String(value||"").trim().replace(",",".");if(!/^(?:0|[1-9][0-9]{0,7})(?:\.[0-9]{1,2})?$/.test(text))return null;var parts=text.split(".");return Number(parts[0])*100+Number((parts[1]||"").padEnd(2,"0"))};
var renderState=function(){var enabled=el("enabled").checked;el("state").textContent=enabled?"Включено":"Выключено";el("state").classList.toggle("on",enabled)};
var load=async function(){var data=await api("/api/v1/admin/billing/traffic-policy");version=data.version||0;el("enabled").checked=!!data.enabled;el("price").value=((data.price_kopecks_per_gb||0)/100).toFixed(2);el("version").textContent=String(version);renderState()};
el("loginForm").addEventListener("submit",async function(e){e.preventDefault();try{var data=await api("/api/v1/admin/auth/login","POST",{email:el("email").value,password:el("password").value});token=data.access_token||"";el("password").value="";await load();el("login").hidden=true;el("workspace").hidden=false;say("Вход выполнен. Настройки загружены.","success")}catch(err){say(err.message,"error")}});
el("enabled").addEventListener("change",renderState);
el("policyForm").addEventListener("submit",async function(e){e.preventDefault();var price=parseKopecks(el("price").value);if(price===null){say("Введите цену с точностью до копейки, например 5,00.","error");return}if(el("enabled").checked&&price===0){say("Для включения режима нужна положительная цена.","error");return}el("save").disabled=true;try{var data=await api("/api/v1/admin/billing/traffic-policy","PUT",{expected_version:version,policy:{enabled:el("enabled").checked,price_kopecks_per_gb:price}});version=data.version;el("version").textContent=String(version);say("Настройки сохранены. Списание этим действием не выполняется.","success")}catch(err){say(err.message,"error")}finally{el("save").disabled=false}});
el("reload").addEventListener("click",async function(){try{await load();say("Настройки обновлены.","success")}catch(err){say(err.message,"error")}});
})();
`

func (a *API) registerAdminTrafficBillingUIRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /admin/billing/traffic", func(w http.ResponseWriter, _ *http.Request) {
		serveCustomerCabinetAsset(w, "text/html; charset=utf-8", adminTrafficBillingHTML)
	})
	m.HandleFunc("GET /admin/billing/traffic/style.css", func(w http.ResponseWriter, _ *http.Request) {
		serveCustomerCabinetAsset(w, "text/css; charset=utf-8", adminTrafficBillingCSS)
	})
	m.HandleFunc("GET /admin/billing/traffic/app.js", func(w http.ResponseWriter, _ *http.Request) {
		serveCustomerCabinetAsset(w, "application/javascript; charset=utf-8", adminTrafficBillingJS)
	})
}
