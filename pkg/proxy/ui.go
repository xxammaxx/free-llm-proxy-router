package proxy

import (
	"net/http"
)

// adminUIHTML is the self-contained admin dashboard. It contains no secrets:
// the operator enters the proxy auth token in the browser, and the page uses
// it as a Bearer token against /api/v1/*.
const adminUIHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Free LLM Router – Admin</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
body{font-family:system-ui,sans-serif;margin:0;background:#f6f7f9;color:#17202a}
header{background:#1f3a5f;color:#fff;padding:12px 20px;display:flex;gap:12px;align-items:center;flex-wrap:wrap}
header h1{font-size:18px;margin:0;flex:1}
input,button,select{font:inherit;padding:6px 10px;border-radius:6px;border:1px solid #cfd6dd}
button{background:#2f7a4b;color:#fff;border:0;cursor:pointer}
button:hover{background:#25633d}
nav{display:flex;gap:6px;padding:10px 20px;flex-wrap:wrap;background:#fff;border-bottom:1px solid #dde3e8}
nav button{background:#eef2f6;color:#17202a}
nav button.active{background:#1f3a5f;color:#fff}
main{padding:16px 20px;max-width:1400px;margin:0 auto}
.card{background:#fff;border:1px solid #dde3e8;border-radius:8px;padding:14px;margin-bottom:14px}
table{border-collapse:collapse;width:100%;font-size:13px}
th,td{padding:6px 8px;border-bottom:1px solid #eef2f6;text-align:left;vertical-align:top}
th{background:#f6f8fa;position:sticky;top:0}
.tag{padding:2px 6px;border-radius:4px;font-size:11px;font-weight:600;white-space:nowrap}
.ok{background:#dff3e4;color:#155724}.bad{background:#fbe0e0;color:#7a1c1c}.warn{background:#fff3cd;color:#665400}.muted{color:#667}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:10px}
.stat{background:#fff;border:1px solid #dde3e8;border-radius:8px;padding:10px}
.stat b{display:block;font-size:22px}
.scroll{max-height:65vh;overflow:auto}
.filter{margin-bottom:8px;display:flex;gap:8px;flex-wrap:wrap;align-items:center}
</style></head><body>
<header><h1>Free LLM Router – Admin</h1>
<input id="token" type="password" placeholder="Proxy token" size="28">
<button onclick="saveToken()">Connect</button><span id="conn"></span></header>
<nav id="tabs"></nav>
<main id="main"><div class="card">Enter the proxy token and press Connect. API keys are never shown.</div></main>
<script>
const TABS=[["status","Overview"],["providers","Providers"],["models","Models"],["approvals","Approvals"],["benchmarks","Benchmarks"],["quotas","Quotas"],["agents","Agents"],["provenance","Provenance"],["errors","Errors"],["actions","Open actions"]];
let token=sessionStorage.getItem("flr_token")||"";
let cur="status";
function saveToken(){token=document.getElementById("token").value.trim();sessionStorage.setItem("flr_token",token);refresh();}
function esc(v){return String(v==null?"":v).replace(/[&<>"']/g,function(c){return {"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c];});}
function tag(s){var v=String(s||"");var cls=(v==="QUALIFIED"||v==="ok"||v==="true")?"ok":((v.indexOf("QUOTA")>=0||v.indexOf("UNTIL")>=0)?"warn":(v===""?"muted":"bad"));return '<span class="tag '+cls+'">'+esc(v)+'</span>';}
async function api(path){const r=await fetch(path,{headers:{Authorization:"Bearer "+token}});if(!r.ok){throw new Error(r.status+" "+r.statusText)}return r.json();}
function table(cols,rows){if(!rows.length)return '<p class="muted">No data.</p>';var h='<div class="scroll"><table><thead><tr>';for(const c of cols){h+='<th>'+esc(c)+'</th>';}h+='</tr></thead><tbody>';for(const row of rows){h+='<tr>';for(const c of cols){h+='<td>'+String(row[c]==null?"":row[c])+'</td>';}h+='</tr>';}return h+'</tbody></table></div>';}
function renderTabs(){document.getElementById("tabs").innerHTML=TABS.map(function(t){return '<button class="'+(t[0]===cur?'active':'')+'" onclick="go(\''+t[0]+'\')">'+t[1]+'</button>';}).join('');}
function go(k){cur=k;renderTabs();refresh();}
async function refresh(){renderTabs();if(!token){return}const main=document.getElementById("main");document.getElementById("conn").textContent="…";try{
 if(cur==="status"){const d=await api("/api/v1/status");document.getElementById("conn").textContent="connected";var s='<div class="grid">'+
 '<div class="stat"><b>'+d.models.approved+'</b>approved models</div>'+
 '<div class="stat"><b>'+d.models.free_catalog+'</b>free catalog models</div>'+
 '<div class="stat"><b>'+d.providers.ready+'</b>providers ready</div>'+
 '<div class="stat"><b>'+d.providers.missing_key+'</b>providers missing key</div>'+
 '<div class="stat"><b>'+d.approvals.records+'</b>approval records</div>'+
 '<div class="stat"><b>'+d.benchmarks.results+'</b>benchmark files</div></div>'+
 '<div class="card"><h3>Policy</h3><pre>'+esc(JSON.stringify(d.policy,null,2))+'</pre></div>'+
 '<div class="card"><h3>Models by approval status</h3><pre>'+esc(JSON.stringify(d.models.by_status,null,2))+'</pre></div>'+
 '<div class="card"><h3>Open actions ('+d.open_actions.length+')</h3>'+table(["id","title","status","required_for"],d.open_actions.map(function(a){return {id:esc(a.id),title:esc(a.title),status:tag(a.status||"open"),required_for:esc(a.required_for||"")};}))+'</div>';
 main.innerHTML=s;
 } else if(cur==="providers"){const d=await api("/api/v1/providers");main.innerHTML=table(["id","enabled","has_key","policy_status","billing_mode","zero_cost_verified","tos_automated_use","trains_on_inputs","api_key_env","catalog_models"],d.providers.map(function(p){return {id:esc(p.id),enabled:p.enabled?"yes":"no",has_key:p.has_key?"yes":"no",policy_status:tag(p.policy_allowed?"QUALIFIED":p.policy_status),billing_mode:esc(p.billing_mode||"—"),zero_cost_verified:p.zero_cost_verified?"yes":"no",tos_automated_use:esc(p.tos_automated_use||"—"),trains_on_inputs:esc(p.trains_on_inputs||"—"),api_key_env:esc(p.api_key_env||"—"),catalog_models:p.catalog_models||0};}));
 } else if(cur==="models"){const d=await api("/api/v1/models");main.innerHTML=table(["provider_id","model_id","context_window","approval_status","approval_reason","benchmark_run_id","model_version"],d.models.map(function(m){return {provider_id:esc(m.provider_id),model_id:esc(m.model_id),context_window:m.context_window||"",approval_status:tag(m.approval_status),approval_reason:esc(m.approval_reason||""),benchmark_run_id:esc(m.benchmark_run_id||""),model_version:esc(m.model_version||"")};}));
 } else if(cur==="approvals"){const d=await api("/api/v1/approvals");const h=await api("/api/v1/approvals/history?limit=50");main.innerHTML='<div class="card"><h3>Approval records ('+d.count+')</h3>'+table(["provider_id","model_id","status","reason","benchmark_run_id","reference_model","updated_at"],d.records.map(function(r){return {provider_id:esc(r.provider_id),model_id:esc(r.model_id),status:tag(r.status),reason:esc(r.reason||""),benchmark_run_id:esc(r.benchmark_run_id||""),reference_model:esc(r.reference_model||""),updated_at:esc(r.updated_at||"")};}))+'</div><div class="card"><h3>Recent status changes</h3>'+table(["time","provider_id","model_id","from","to","reason","actor"],h.history.slice().reverse().map(function(e){return {time:esc(e.time),provider_id:esc(e.provider_id),model_id:esc(e.model_id),from:esc(e.from||""),to:tag(e.to),reason:esc(e.reason||""),actor:esc(e.actor||"")};}))+'</div>';
 } else if(cur==="benchmarks"){const d=await api("/api/v1/benchmarks");main.innerHTML=d.benchmarks.length?d.benchmarks.map(function(b){return '<div class="card"><h3>'+esc(b.file)+' <span class="muted">'+esc(b.modified_at)+'</span></h3><pre style="max-height:400px;overflow:auto">'+esc(JSON.stringify(b.parse_error?{parse_error:b.parse_error}:b.result,null,2))+'</pre></div>';}).join(""):'<div class="card">No benchmark results yet.</div>';
 } else if(cur==="quotas"){const d=await api("/api/v1/quotas");main.innerHTML='<div class="card"><h3>Remaining free quota</h3>'+table(["provider_id","model_id","scope","requests_used","requests_limit","requests_remaining","tokens_used","tokens_limit","tokens_remaining","reset_at","exhausted"],d.remaining.map(function(q){return {provider_id:esc(q.provider_id),model_id:esc(q.model_id||""),scope:esc(q.scope),requests_used:q.requests_used,requests_limit:q.requests_limit,requests_remaining:q.requests_remaining,tokens_used:q.tokens_used,tokens_limit:q.tokens_limit,tokens_remaining:q.tokens_remaining,reset_at:esc(q.reset_at),exhausted:q.exhausted?"YES":"no"};}))+'</div>';
 } else if(cur==="agents"){const d=await api("/api/v1/agents");main.innerHTML=table(["agent_id","active","last_seen","requests","models","sessions","repositories"],d.agents.map(function(a){return {agent_id:esc(a.agent_id),active:a.active?"yes":"no",last_seen:esc(a.last_seen),requests:a.requests,models:esc((a.models||[]).join(", ")),sessions:esc((a.sessions||[]).join(", ")),repositories:esc((a.repositories||[]).join(", "))};}));
 } else if(cur==="provenance"){const d=await api("/api/v1/provenance?limit=200");main.innerHTML=table(["time","type","agent_id","provider","model_id","used_model","approval_status","outcome","status_code","switches"],d.records.map(function(r){return {time:esc(r.time),type:esc(r.type),agent_id:esc(r.agent_id||""),provider:esc(r.provider||""),model_id:esc(r.model_id||""),used_model:esc(r.used_model||""),approval_status:tag(r.approval_status||""),outcome:esc(r.outcome||""),status_code:r.status_code||"",switches:(r.model_switches||[]).map(function(s){return esc(s.from_model+"→"+s.to_model+" ("+s.reason+")");}).join("<br>")};}));
 } else if(cur==="errors"){const d=await api("/api/v1/errors?limit=200");main.innerHTML=table(["time","provider","model","status","reason","message"],d.errors.map(function(e){return {time:esc(e.time),provider:esc(e.provider),model:esc(e.model),status:e.status||"",reason:esc(e.reason),message:esc(e.message||"")};}));
 } else if(cur==="actions"){const d=await api("/api/v1/open-actions");main.innerHTML=table(["id","title","status","required_for","details"],d.actions.map(function(a){return {id:esc(a.id),title:esc(a.title),status:tag(a.status||"open"),required_for:esc(a.required_for||""),details:esc(a.details||a.description||"")};}));
 }}catch(e){document.getElementById("conn").textContent="error";main.innerHTML='<div class="card"><b>Request failed:</b> '+esc(e.message)+'</div>';}}
document.getElementById("token").value=token;if(token)refresh();renderTabs();setInterval(function(){if(token&&cur==="status")refresh();},30000);
</script></body></html>`

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
	_, _ = w.Write([]byte(adminUIHTML))
}
