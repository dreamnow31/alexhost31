package accountapi

import "net/http"

const importedAccountSetupHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Установка пароля — AlexHost31</title><link rel="stylesheet" href="/setup-password/style.css"><script src="/setup-password/app.js" defer></script></head>
<body><main class="card"><div class="mark">A</div><p class="eyebrow">ALEXHOST31</p><h1>Завершение регистрации</h1><p class="lead">Создайте пароль для входа в AlexHost31. После успешного завершения браузер автоматически сохранит файл с вашим логином и паролем. Старый пароль WDTT не используется.</p>
<div id="message" class="message" hidden></div><form id="setupForm">
<label>Одноразовый токен<input id="token" type="text" autocomplete="one-time-code" required></label>
<label>Новый пароль<input id="password" type="password" minlength="12" maxlength="72" autocomplete="new-password" required></label>
<label>Повторите пароль<input id="confirm" type="password" minlength="12" maxlength="72" autocomplete="new-password" required></label>
<button id="submit" type="submit">Установить пароль</button></form><a id="downloadCredentials" class="download" hidden>Скачать файл с логином и паролем</a><p class="hint">После установки пароля войдите в приложение AlexHost31. Для подключения потребуется заново зарегистрировать устройства.</p></main></body></html>`

const importedAccountSetupCSS = `
:root{color-scheme:dark;--bg:#0b1220;--panel:#142137;--line:#2a3d59;--text:#eaf1fb;--muted:#9aabc2;--blue:#6ca8ff;--green:#67dfae;--red:#ff9eaa}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px;background:radial-gradient(ellipse at 50% 0%,#1b3457 0,transparent 45%),var(--bg);color:var(--text);font:15px/1.5 Inter,Segoe UI,Arial,sans-serif}
.card{width:min(100%,500px);padding:32px;border:1px solid var(--line);border-radius:20px;background:linear-gradient(180deg,#17263e,#111c2e);box-shadow:0 20px 60px #0005}.mark{width:44px;height:44px;border-radius:14px;display:grid;place-items:center;background:linear-gradient(145deg,#4489e9,#2760b2);font-weight:800;font-size:23px}.eyebrow{font-size:11px;letter-spacing:.15em;color:var(--blue);font-weight:700;margin:18px 0 6px}h1{font-size:27px;line-height:1.2;margin:0 0 10px}.lead,.hint{color:var(--muted);font-size:13px}.hint{border-top:1px solid var(--line);padding-top:16px;margin:20px 0 0}
form{display:grid;gap:14px;margin-top:22px}label{display:grid;gap:7px;font-size:13px;color:#cad7e9;font-weight:600}input{width:100%;padding:12px;border:1px solid #3a506e;border-radius:9px;background:#0a1525;color:var(--text);font:inherit;outline:none}input:focus{border-color:var(--blue);box-shadow:0 0 0 3px #6ca8ff20}button{border:0;border-radius:9px;padding:13px;background:linear-gradient(135deg,#4c96f4,#3374cb);color:#fff;font:600 14px inherit;cursor:pointer}button:disabled{opacity:.5;cursor:wait}.download{display:block;margin-top:14px;padding:13px;border:1px solid #6ca8ff;border-radius:9px;color:#dcecff;text-align:center;text-decoration:none;font-weight:700;background:#17345a}.download[hidden]{display:none}.message{margin-top:16px;padding:12px;border:1px solid #7c3d4d;border-radius:9px;background:#351f27;color:#ffd9df}.message.success{border-color:#286b56;background:#102c2a;color:#c8f7e2}
`

const importedAccountSetupJS = `
(function(){
"use strict";
var el=function(id){return document.getElementById(id)};
var message=function(text,ok){var m=el("message");m.textContent=text;m.className="message"+(ok?" success":"");m.hidden=false};
var params=new URLSearchParams(window.location.hash.slice(1));
var tokenFromHash=params.get("token");
if(tokenFromHash){el("token").value=tokenFromHash;window.history.replaceState({},document.title,window.location.pathname);}
el("setupForm").addEventListener("submit",async function(e){
 e.preventDefault();
 if(el("password").value!==el("confirm").value){message("Пароли не совпадают.");return}
 if(new TextEncoder().encode(el("password").value).length<12||new TextEncoder().encode(el("password").value).length>72){message("Пароль должен содержать от 12 до 72 байт в UTF-8.");return}
 el("submit").disabled=true;
 try{
  var response=await fetch("/api/v1/auth/password-setup",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({token:el("token").value,password:el("password").value})});
  var data={};try{data=await response.json()}catch(err){}
  if(!response.ok)throw new Error(data.error||data.message||"Не удалось установить пароль");
  el("token").value="";el("confirm").value="";
  var credentials="AlexHost31 — данные для входа\\nЛогин: "+(data.username||"") + "\\nПароль: "+el("password").value+"\\n\\nХраните этот файл в безопасном месте. Не отправляйте его посторонним.";
  var blob=new Blob([credentials],{type:"text/plain;charset=utf-8"});
  var url=URL.createObjectURL(blob);
  var link=el("downloadCredentials");link.href=url;link.download="AlexHost31-login.txt";link.hidden=false;
  link.addEventListener("click",function(){setTimeout(function(){URL.revokeObjectURL(url)},600000)},{once:true});
  link.click();el("password").value="";
  setTimeout(function(){URL.revokeObjectURL(url)},600000);
  message("Регистрация завершена. Загрузка файла начата. Если браузер не скачал файл автоматически, нажмите ссылку «Скачать файл с логином и паролем» ниже. Храните файл в безопасном месте.","success");
 }catch(err){message(err.message)}
 finally{el("submit").disabled=false}
});
})();
`

func(a *API)importedAccountSetupPage(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","text/html; charset=utf-8")
 w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
 w.Header().Set("Cache-Control","no-store")
 _,_=w.Write([]byte(importedAccountSetupHTML))
}
func(a *API)serveImportedAccountSetupCSS(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","text/css; charset=utf-8");w.Header().Set("Cache-Control","no-store")
 _,_=w.Write([]byte(importedAccountSetupCSS))
}
func(a *API)serveImportedAccountSetupJS(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","application/javascript; charset=utf-8");w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'")
 _,_=w.Write([]byte(importedAccountSetupJS))
}
