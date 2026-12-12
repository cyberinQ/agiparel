// Author: Sunil Jain, CyberinQ LLC — Source-locked, auto-downselecting PO->TechPack/OB buyer review with colleague conflict reconciliation.
(()=>{'use strict';
const $=id=>document.getElementById(id),elt=(tag,cls,txt,parent)=>{const node=document.createElement(tag);if(cls)node.className=cls;if(txt!==undefined)node.textContent=String(txt);if(parent)parent.append(node);return node};
const api=async(url,opts={})=>{
 const r=await fetch(url,{credentials:'same-origin',...opts});
 if(!r.ok){
  const text=await r.text();
  let parsed=null;
  try{parsed=JSON.parse(text)}catch{}
  if(parsed&&parsed.code==='COLLEAGUE_DRAFT_CONFLICT'){
   const err=Error(parsed.message||'Colleague draft conflict');
   err.conflict=parsed;
   throw err;
  }
  throw Error(text.trim().slice(0,350)||`HTTP ${r.status}`);
 }
 return r.json();
};
let sources=[],preview=null,poOptions=[],materials=[],techHints=[],reconciliationFlags=[],preOBHints=[],drawings=[],existingDrafts=[],supplierBySKU={},sharedWorkDrafts={},techpackInquiryDraft=null,carriedOverFromTPNote='';
let analyzedSources=null, analysisEpoch=0, selectedOption=-1, confirmedSupersedeDigest='', activeMod02Step='1', anomalyResolutions={}, canViewCosts=true, activeBomColor='', lastSavedStep='', lastSavedColor='';
const LAST_SEL_KEY='agiparel:buyer-review:last-selection:v1';
let preferredPONumber='';
function readLastSelection(){
 if(typeof window==='undefined'||!window.localStorage)return null;
 try{return JSON.parse(window.localStorage.getItem(LAST_SEL_KEY)||'null');}catch{return null;}
}
function saveLastSelection(data){
 if(typeof window==='undefined'||!window.localStorage)return;
 try{window.localStorage.setItem(LAST_SEL_KEY,JSON.stringify({...data,saved_at:Date.now()}));}catch{}
}
function workDraftKey(poDoc,bomDoc,poNum){
 return `agiparel:buyer-review:workdraft:v3:${poDoc||''}:${bomDoc||''}:${String(poNum||'').trim()}`;
}
function readWorkDraft(poDoc,bomDoc,poNum){
 if(typeof window==='undefined'||!window.localStorage)return null;
 try{return JSON.parse(window.localStorage.getItem(workDraftKey(poDoc,bomDoc,poNum))||'null');}catch{return null;}
}
function saveWorkDraft(){
 if(typeof window==='undefined'||!window.localStorage||!analyzedSources)return;
 const poNum=$('po-number').value.trim();
 if(!poNum)return;
 try{
  const packMode=$('multiple-po')?.querySelector('.po-pivot-card')?.dataset?.packMode||'';
  const draftObj={
   po_number:poNum,
   style_code:$('style-code').value.trim(),
   packing_mode:packMode,
   last_step:activeMod02Step,
   last_bom_color:activeBomColor,
   skus:readRows('sku-rows'),
   materials:readRows('bom-rows'),
   draft_ob:preOBHints,
   resolutions:anomalyResolutions,
   review_note:$('review-note').value,
   acknowledged:$('acknowledged').checked,
   saved_at:Date.now()
  };
  window.localStorage.setItem(workDraftKey(analyzedSources.po,analyzedSources.bom,poNum),JSON.stringify(draftObj));
  syncWorkDraftToServer(analyzedSources.po,analyzedSources.bom,poNum,draftObj);
 }catch{}
}
function syncDownstreamLinks(intakeId){
 const mp=document.querySelector?.('#result a[href^="/material-planning"]');
 if(mp && intakeId)mp.href=`/material-planning?intake=${encodeURIComponent(intakeId)}`;
 const cs=document.querySelector?.('#result a[href^="/costing"]');
 if(cs){
  if(intakeId)cs.href=`/costing?intake=${encodeURIComponent(intakeId)}`;
  cs.hidden=!canViewCosts;
  cs.style.display=canViewCosts?'':'none';
 }
 const ob=document.querySelector?.('#res-ob-link');
 if(ob){
  const st=($('style-code')?.value||'').trim().toUpperCase();
  const po=($('po-number')?.value||'').trim();
  if(st)ob.href=`/operation-bulletin?style=${encodeURIComponent(st)}${po?'&po='+encodeURIComponent(po):''}`;
 }
}
function applyCostVisibility(){
 if(typeof document.querySelectorAll!=='function')return;
 document.querySelectorAll('a[href^="/costing"], a[href="/ceo"], a[href="/static/costing.html"]').forEach(a=>{
  a.hidden=!canViewCosts;
  a.style.display=canViewCosts?'':'none';
  if(a.previousElementSibling && a.previousElementSibling.textContent?.trim()==='→'){
   a.previousElementSibling.style.display=canViewCosts?'':'none';
  }
 });
}
let workDraftTimer=null, wipToastTimer=null, lastPendingDraftArgs=null;
function buildCurrentWorkDraftPayload(){
 if(!analyzedSources)return null;
 let poNum=$('po-number').value.trim();
 if(!poNum){
  const stCode=$('style-code').value.trim().toUpperCase()||'DRAFT';
  poNum=(analyzedSources.po===analyzedSources.bom?'INQ-':'PO-')+stCode;
 }
 const packMode=$('multiple-po')?.querySelector('.po-pivot-card')?.dataset?.packMode||'';
 return {
  poDoc:analyzedSources.po,
  bomDoc:analyzedSources.bom,
  poNum,
  payload:{
   po_number:poNum,
   style_code:$('style-code').value.trim(),
   packing_mode:packMode,
   last_step:activeMod02Step,
   last_bom_color:activeBomColor,
   skus:readRows('sku-rows'),
   materials:readRows('bom-rows'),
   draft_ob:preOBHints,
   resolutions:anomalyResolutions,
   review_note:$('review-note').value,
   acknowledged:$('acknowledged').checked,
   saved_at:Date.now()
  }
 };
}
async function flushWorkDraftBeforeSwitch(){
 if(!analyzedSources || $('review')?.hidden)return;
 const snap=buildCurrentWorkDraftPayload();
 if(!snap)return;
 if(workDraftTimer){clearTimeout(workDraftTimer);workDraftTimer=null;}
 lastPendingDraftArgs=null;
 try{window.localStorage?.setItem(workDraftKey(snap.poDoc,snap.bomDoc,snap.poNum),JSON.stringify(snap.payload));}catch{}
 await syncWorkDraftToServer(snap.poDoc,snap.bomDoc,snap.poNum,snap.payload,true);
}
function showWipToast(msg, isError=false){
 if(typeof document==='undefined'||!document.body)return;
 let toast=document.querySelector?.('.mod02-save-toast');
 if(!toast){
  toast=elt('div','mod02-save-toast',undefined,document.body);
  toast.setAttribute('role','status');
  toast.style.cssText='position:fixed;right:20px;bottom:22px;z-index:9999;max-width:460px;padding:12px 16px;border-radius:10px;font-size:13px;font-weight:700;box-shadow:0 10px 28px rgba(15,23,42,0.28);transition:opacity .2s ease;';
 }
 toast.style.background=isError?'#991b1b':'#065f46';
 toast.style.color='#ffffff';
 toast.style.borderLeft=isError?'5px solid #f87171':'5px solid #34d399';
 toast.textContent=msg;
 toast.style.opacity='1';
 toast.hidden=false;
 if(wipToastTimer)clearTimeout(wipToastTimer);
 wipToastTimer=setTimeout(()=>{toast.style.opacity='0';setTimeout(()=>{toast.hidden=true;},220);},3800);
}
function setFloatingWipState(text, mode='saved'){
 const dock=optEl('floating-wip-bar');
 const stateEl=optEl('floating-wip-state');
 if(dock)dock.hidden=!analyzedSources || Boolean($('review')?.hidden);
 if(stateEl){
  stateEl.textContent=text;
  stateEl.className='mod02-floating-state '+(mode==='dirty'?'is-dirty':mode==='saved'?'is-saved':'');
 }
}
function syncWorkDraftToServer(poDoc,bomDoc,poNum,payload,immediate=false){
 if(typeof fetch!=='function'||!poDoc||!bomDoc||!poNum)return Promise.resolve(null);
 if(workDraftTimer){clearTimeout(workDraftTimer);workDraftTimer=null;}
 lastPendingDraftArgs={poDoc,bomDoc,poNum,payload};
 const run=(keepalive=false)=>{
  lastPendingDraftArgs=null;
  return fetch('/api/v1/buyer-review/work-draft',{
   method:'PUT',credentials:'same-origin',keepalive,
   headers:{'Content-Type':'application/json'},
   body:JSON.stringify({po_document_id:poDoc,bom_document_id:bomDoc,po_number:poNum,payload})
  }).then(async r=>{
   if(!r.ok)return null;
   const out=await r.json().catch(()=>null);
   if(out?.saved){
    const nowISO=new Date().toISOString();
    const savedRecord={po_document_id:poDoc,bom_document_id:bomDoc,po_number:poNum,payload,updated_by:out.updated_by||preview?.current_actor||'user',updated_at:nowISO};
    sharedWorkDrafts[poNum]=savedRecord;
    if(poDoc===bomDoc)techpackInquiryDraft=savedRecord;
    const tStr=new Date().toLocaleTimeString();
    const st=document.getElementById?.('wip-save-status');
    if(st){
     st.textContent=`✓ Saved by ${savedRecord.updated_by} (${tStr})`;
     st.style.color='#15803d';st.style.fontWeight='700';
    }
    setFloatingWipState(`✓ Saved (${savedRecord.updated_by} · ${tStr})`,'saved');
   }
   return out;
  }).catch(()=>null);
 };
 if(immediate)return run(false);
 setFloatingWipState('● Saving edits…','dirty');
 workDraftTimer=setTimeout(()=>{workDraftTimer=null;void run(false);},600);
 return Promise.resolve(null);
}
if(typeof window!=='undefined'&&typeof window.addEventListener==='function'){
 window.addEventListener('pagehide',()=>{
  if(!lastPendingDraftArgs)return;
  const {poDoc,bomDoc,poNum,payload}=lastPendingDraftArgs;
  lastPendingDraftArgs=null;
  if(workDraftTimer){clearTimeout(workDraftTimer);workDraftTimer=null;}
  try{
   fetch('/api/v1/buyer-review/work-draft',{
    method:'PUT',credentials:'same-origin',keepalive:true,
    headers:{'Content-Type':'application/json'},
    body:JSON.stringify({po_document_id:poDoc,bom_document_id:bomDoc,po_number:poNum,payload})
   });
  }catch{}
 });
}
async function loadServerWorkDraft(poDoc,bomDoc,poNum){
 if(typeof fetch!=='function'||!poDoc||!bomDoc||!poNum)return null;
 try{
  const q=`po_document_id=${encodeURIComponent(poDoc)}&bom_document_id=${encodeURIComponent(bomDoc)}&po_number=${encodeURIComponent(poNum)}`;
  const r=await fetch('/api/v1/buyer-review/work-draft?'+q,{credentials:'same-origin',cache:'no-store'});
  if(!r.ok)return null;
  const d=await r.json();
  return d?.draft||null;
 }catch{return null;}
}
function evaluateAnomalyResponse(anomaly, action, buyerRef, note){
 const cleanRef=String(buyerRef||'').trim();
 const cleanNote=String(note||'').trim();
 const sev=String(anomaly.severity||'WARN').toUpperCase();
 const strictPrepack=reconciliationFlags.some(f=>f.code==='ZERO_BROKEN_PREPACK_POLICY');
 if(anomaly.kind==='PACKING'){
  if(action==='WAIVE_WITH_BUYER_REF'){
   if(cleanRef.length<3)return {ok:false,reason:'Re-arguing: a packing/carton inconsistency cannot be waived without a Buyer Email/Amendment Ref (min 3 chars).'};
   if(cleanNote.length<15)return {ok:false,reason:'Re-arguing: explain the exact buyer-approved carton adjustment or partial-carton agreement (min 15 chars).'};
   if(strictPrepack && !/(WAIV|APPROV|AMEND|SHIFT|ALLOW|ACCEPT)/i.test(cleanNote)){
    return {ok:false,reason:'Re-arguing: PO enforces NO BROKEN PREPACKS. State explicit buyer approval/waiver or fix the SKU quantities in Step 2.'};
   }
   return {ok:true,status:'ACCEPTED',summary:`Buyer waiver (${cleanRef}) accepted`};
  }
  if(action==='FIX_APPLIED'){
   return {ok:false,reason:'Re-arguing: this packing inconsistency is still active in the matrix. Edit the quantity or packing formula above until the math reconciles.'};
  }
 }
 if(sev==='BLOCKER'){
  if(action==='BUYER_APPROVED_REF' && cleanRef.length<3)return {ok:false,reason:'Re-arguing: a BLOCKER requires a Buyer Approval Reference # (or choose Hold Before Cutting).'};
  if(cleanNote.length<12)return {ok:false,reason:'Re-arguing: provide a clear justification or pre-cut hold owner/date (min 12 chars).'};
  return {ok:true,status:'ACCEPTED',summary:action==='HOLD_PRE_CUT'?`Pre-cut hold logged`:`Approved ref ${cleanRef}`};
 }
 if(cleanNote.length<10)return {ok:false,reason:'Re-arguing: enter at least 10 characters explaining how this item was checked or resolved.'};
 return {ok:true,status:'ACCEPTED',summary:cleanRef?`Resolved (${cleanRef})`:'Resolved & logged'};
}
function mountAnomalyResponder(parent, anomaly){
 const key=anomaly.key;
 const existing=anomalyResolutions[key]||null;
 const wrap=elt('div','anomaly-resolve-box',undefined,parent);
 wrap.style.cssText='margin-top:6px;padding:7px 10px;background:#fff;border:1px solid #cbd5e1;border-radius:7px;font-size:12px;';
 const top=elt('div','',undefined,wrap);
 top.style.cssText='display:flex;flex-wrap:wrap;gap:8px;align-items:center;justify-content:space-between;';
 const statusEl=elt('span','',existing&&existing.status==='ACCEPTED'?`✓ ${existing.summary} — "${existing.note}"`:'Open — click Respond to justify or log buyer waiver',top);
 statusEl.style.color=existing&&existing.status==='ACCEPTED'?'#166534':'#475569';
 statusEl.style.fontWeight=existing&&existing.status==='ACCEPTED'?'700':'500';
 const toggleBtn=elt('button','secondary',existing&&existing.status==='ACCEPTED'?'Edit response':'Respond / Justify',top);
 toggleBtn.type='button';toggleBtn.style.cssText='padding:3px 9px;min-height:28px;font-size:11px;';
 const form=elt('div','',undefined,wrap);
 form.hidden=true;
 form.style.cssText='margin-top:8px;display:grid;gap:6px;';
 const actSel=elt('select','',undefined,form);
 actSel.style.cssText='min-height:30px;padding:4px 6px;font-size:12px;';
 const opts=anomaly.kind==='PACKING'
  ?[['WAIVE_WITH_BUYER_REF','Log Buyer Waiver / Partial Carton Approval'],['FIX_APPLIED','I fixed the matrix math']]
  :[['BUYER_APPROVED_REF','Buyer Approved / Confirmed (enter ref)'],['HOLD_PRE_CUT','Keep as Pre-Cut Hold (log owner/target)'],['EXCLUDED_ALIGNED','Excluded / Aligned with PO']];
 for(const [v,l] of opts)opt(actSel,v,l);
 if(existing?.action)actSel.value=existing.action;
 const refInp=input(existing?.buyer_ref||'','','Buyer Email / Amendment Ref (optional for holds, required for waivers)');
 refInp.style.cssText='min-height:30px;padding:4px 8px;font-size:12px;';
 form.append(refInp);
 const noteInp=elt('textarea','',undefined,form);
 noteInp.rows=2;noteInp.maxLength=400;noteInp.value=existing?.note||'';
 noteInp.placeholder='Explain fix, buyer confirmation, or pre-cut hold plan…';
 noteInp.style.cssText='padding:6px 8px;font-size:12px;width:100%;';
 form.append(noteInp);
 const fb=elt('div','',undefined,form);
 fb.style.cssText='font-size:12px;font-weight:600;';
 const submitRow=elt('div','',undefined,form);
 submitRow.style.cssText='display:flex;gap:8px;';
 const saveBtn=elt('button','primary','Submit Response',submitRow);
 saveBtn.type='button';saveBtn.style.cssText='padding:4px 10px;min-height:30px;font-size:12px;';
 saveBtn.addEventListener('click',()=>{
  const check=evaluateAnomalyResponse(anomaly,actSel.value,refInp.value,noteInp.value);
  if(!check.ok){
   fb.textContent=check.reason;fb.style.color='#b91c1c';
   return;
  }
  anomalyResolutions[key]={code:anomaly.code,action:actSel.value,buyer_ref:refInp.value.trim(),note:noteInp.value.trim(),status:'ACCEPTED',summary:check.summary,resolved_at:new Date().toISOString()};
  fb.textContent='Accepted and saved to WIP.';fb.style.color='#166534';
  statusEl.textContent=`✓ ${check.summary} — "${noteInp.value.trim()}"`;
  statusEl.style.color='#166534';statusEl.style.fontWeight='700';
  toggleBtn.textContent='Edit response';
  form.hidden=true;
  saveWorkDraft();
 });
 toggleBtn.addEventListener('click',()=>{form.hidden=!form.hidden;if(!form.hidden)noteInp.focus();});
}
function applyMod02Step(step){
 const rfq=isRFQMode();
 const prevStep=activeMod02Step;
 activeMod02Step=step||'1';
 if(rfq && ['3','4','all'].includes(activeMod02Step))activeMod02Step='1';
 const bar=$('mod02-step-bar');
 if(bar){
  bar.querySelectorAll('.mod02-step-btn').forEach(b=>{
   const hideInRfq=rfq && ['3','4','all'].includes(b.dataset.mod02Step);
   b.hidden=hideInRfq;
   b.style.display=hideInRfq?'none':'';
   const on=b.dataset.mod02Step===activeMod02Step;
   b.classList.toggle('active',on);
   b.setAttribute('aria-selected',String(on));
   b.style.background=on?'#1e293b':'';
   b.style.color=on?'#fff':'';
  });
 }
 const showAll=!rfq && activeMod02Step==='all';
 const setVis=(node,vis)=>{if(node)node.style.display=vis?'':'none';};
 const host=$('multiple-po');
 if(host){
  setVis(host.querySelector('.po-reconcile-card'),showAll||activeMod02Step==='1');
  setVis(host.querySelector('.po-details-card'),showAll||activeMod02Step==='1');
  // Auto-collapse Tech Pack drawings whenever switching steps so active work stays in focus
  const drawCard=host.querySelector('.po-drawings-card');
  if(drawCard){
   setVis(drawCard,true);
   if(prevStep!==activeMod02Step)drawCard.open=false;
  }
  setVis(host.querySelector('.po-pivot-card'),!rfq && (showAll||activeMod02Step==='3'));
  setVis(host.querySelector('.po-preob-card'),!rfq && (showAll||activeMod02Step==='4'));
 }
 const skuTbl=$('sku-rows')?.closest('.scroll');
 setVis(skuTbl?.previousElementSibling,!rfq && (showAll||activeMod02Step==='3'));
 setVis(skuTbl,!rfq && (showAll||activeMod02Step==='3'));
 const bomTbl=$('bom-rows')?.closest('.scroll');
 const bomColorBar=document.getElementById?.('bom-color-bar');
 if(bomColorBar && !bomColorBar.hidden)setVis(bomColorBar,showAll||activeMod02Step==='2');
 setVis(bomTbl,showAll||activeMod02Step==='2');
 setVis($('techpack-workbench'),showAll||activeMod02Step==='2');
 if(typeof document.querySelectorAll==='function'){
  document.querySelectorAll('[data-mod02-step-only]').forEach(el=>{
   const targetStep=el.dataset.mod02StepOnly;
   const allow=!rfq || (targetStep!=='3' && targetStep!=='4');
   setVis(el,allow && (showAll||activeMod02Step===targetStep));
  });
 }
 const noteEl=$('review-note')?.closest('label');
 const ackEl=$('acknowledged')?.closest('label');
 const stageRow=$('stage')?.parentElement;
 const showCommit=!rfq && (showAll||activeMod02Step==='4');
 setVis(noteEl,showCommit);
 setVis(ackEl,showCommit);
 setVis(stageRow,showCommit);
 setVis($('stage-message'),showCommit);
}
function clearWorkDraft(poDoc,bomDoc,poNum){
 if(typeof window==='undefined'||!window.localStorage)return;
 try{window.localStorage.removeItem(workDraftKey(poDoc,bomDoc,poNum));}catch{}
}
const optionEdits=new Map();
const report=(id,msg,fail=false)=>{const n=$(id);n.textContent=msg;n.style.color=fail?'#a22b31':'#647a94'};
function opt(select,value,label){const x=elt('option','',label,select);x.value=value}

function extractFileStyleAndRole(name=''){
 const u=String(name).toUpperCase();
 const norm=u.replace(/[_\s().-]+/g,' ');
 let role='OTHER';
 if(/\b(01 MACHINE|MACHINE ROSTER|02 WORKFORCE|SKILLS MATRIX|03 OPERATION BULLETIN RATES|04 RAW MATERIAL|SYNTHETIC FACTORY|FACTORY SETUP|ONBOARDING)\b/.test(norm))role='PLANT_MASTER';
 else if(/\b(PO SHEET|PURCHASE ORDER|BUYER PO|SALES ORDER|PO|SO)\b/.test(norm)||/^PO[0-9_-]/.test(u))role='ANCHOR_PO';
 else if(` ${norm} `.includes(' OB ')||norm.includes('OPERATION BULLETIN')||norm.includes('BULLETIN')||(u.endsWith('.XLSX')&&(norm.includes('45PW')||norm.includes('PRINT')||norm.includes('SOLID'))))role='OPERATION_BULLETIN';
 else if(norm.includes('TECH PACK')||norm.includes('TECHPACK')||norm.includes('TECKPACK')||norm.includes('SAMPLE ENGLISH')||norm.includes('SPEC')||norm.includes('BOM'))role='TECH_PACK';
 const m=/(?:^|\s)([A-Z]{2}[0-9]{2}[A-Z][0-9]{3}|[0-9]{2}[A-Z]{2}[0-9]{3}|[A-Z]{2,5}[0-9]{3,6}|[0-9]{6})(?=\s|$)/.exec(norm);
 return {styleKey:m?m[1]:'', role};
}
async function fetchAllDocuments(){
 const items=[];
 let cursor='';
 for(let page=0; page<20; page++){
  const q=cursor?`?limit=100&cursor=${encodeURIComponent(cursor)}`:'?limit=100';
  const out=await api('/api/v1/documents'+q);
  items.push(...(out.items||[]));
  if(!out.has_more||!out.next_cursor)break;
  cursor=out.next_cursor;
 }
 return items;
}
// Down-select #bom-source automatically whenever a PO file is chosen in #po-source
// so the user only sees Tech Packs and Bulletins belonging to that PO's style.
function syncScopedBOMOptions(selectedPOId, showAll=false){
 const bomSel=$('bom-source');
 const prevBOM=bomSel.value;
 bomSel.replaceChildren();
 opt(bomSel,'','Choose Tech Pack…');
 const nonPOFiles=sources.filter(x=>extractFileStyleAndRole(x.filename).role!=='ANCHOR_PO');
 const bomPool=nonPOFiles.length?nonPOFiles:sources;
 const poItem=sources.find(x=>x.id===selectedPOId);
 const poInfo=poItem?extractFileStyleAndRole(poItem.filename):{styleKey:''};
 if(!poInfo.styleKey || showAll){
  for(const item of bomPool){
   const info=extractFileStyleAndRole(item.filename);
   const tag=info.role==='TECH_PACK'?' [Tech Pack]':info.role==='OPERATION_BULLETIN'?' [Operation Bulletin]':'';
   opt(bomSel,item.id,(info.styleKey?`[${info.styleKey}] `:'')+item.filename+tag);
  }
  if(bomPool.some(x=>x.id===prevBOM))bomSel.value=prevBOM;
  return;
 }
 const matching=bomPool.filter(x=>extractFileStyleAndRole(x.filename).styleKey===poInfo.styleKey);
 const candidates=matching.length?matching:bomPool;
 for(const item of candidates){
  const info=extractFileStyleAndRole(item.filename);
  const tag=info.role==='TECH_PACK'?' [Tech Pack]':info.role==='OPERATION_BULLETIN'?' [Operation Bulletin]':'';
  opt(bomSel,item.id,item.filename+tag);
 }
 const preferredTP=matching.find(x=>extractFileStyleAndRole(x.filename).role==='TECH_PACK')||matching[0];
 if(matching.some(x=>x.id===prevBOM))bomSel.value=prevBOM;
 else if(preferredTP)bomSel.value=preferredTP.id;
}

async function loadSources(){
 try{
  const allItems=await fetchAllDocuments();
  const allReady=allItems.filter(x=>x.current_version!==false && ['EXTRACTED','PARTIAL'].includes(x.status));
  // Exclude Module 01 factory setup / master CSVs from Module 02 buyer order dropdowns
  sources=allReady.filter(x=>extractFileStyleAndRole(x.filename).role!=='PLANT_MASTER');

  const poSel=$('po-source');
  poSel.replaceChildren();
  opt(poSel,'','Choose Purchase Order…');

  const anchorPOs=sources.filter(x=>extractFileStyleAndRole(x.filename).role==='ANCHOR_PO');
  const otherFiles=sources.filter(x=>extractFileStyleAndRole(x.filename).role!=='ANCHOR_PO');

  const appendGroup=(label, list)=>{
   if(!list.length)return;
   const grp=elt('optgroup','',undefined,poSel);
   grp.label=label;
   for(const item of list){
    const info=extractFileStyleAndRole(item.filename);
    const prefix=info.styleKey?`[${info.styleKey}] `:'';
    const tag=info.role==='TECH_PACK'?' [Tech Pack]':info.role==='OPERATION_BULLETIN'?' [OB]':'';
    opt(grp,item.id,prefix+item.filename+tag);
   }
  };
  appendGroup(`Detected Purchase Orders (${anchorPOs.length})`, anchorPOs);
  appendGroup(`All Other Uploaded Files (${otherFiles.length})`, otherFiles);

  syncScopedBOMOptions('', true);
  if(!sources.length){
   report('load-message','No Tech Pack or Buyer PO uploaded yet. Click "Upload New Files ↗" to add one.');
   return;
  }

  // Honor explicit URL mode & return-from-OB query params (?mode=po&po_doc=...&bom_doc=...&po=...&step=4)
  const urlSearch=typeof window!=='undefined'&&window.location?window.location.search:'';
  const getQP=(name)=>{
   const m=new RegExp(`[?&]${name}=([^&]*)`,'i').exec(urlSearch);
   return m?decodeURIComponent(m[1].replace(/\+/g,' ')).trim():'';
  };
  const qpMode=getQP('mode');
  const qpPoDoc=getQP('po_doc');
  const qpBomDoc=getQP('bom_doc');
  const qpPo=getQP('po');
  const qpStep=getQP('step');
  const lastSel=readLastSelection();
  const wantsPOMode=qpMode.toLowerCase()==='po'||Boolean(qpPoDoc)||(!qpMode&&!qpBomDoc&&lastSel?.mode==='po'&&Boolean(lastSel?.po_document_id)&&sources.some(x=>x.id===lastSel.po_document_id));
  if(wantsPOMode && optEl('mode-po')){optEl('mode-po').checked=true;}
  if(qpStep && ['1','2','3','4','all'].includes(qpStep)){activeMod02Step=qpStep;}
  syncIntakeModeUI();

  // Stage 1 (DEFAULT): Tech Pack Inquiry (Pre-PO) — restore last-edited Tech Pack on refresh, or pick first Tech Pack
  if(isRFQMode()){
   const techPacks=sources.filter(x=>extractFileStyleAndRole(x.filename).role==='TECH_PACK');
   const lastBomId=readLastSelection()?.bom_document_id||'';
   const preferredTP=(qpBomDoc && sources.find(x=>x.id===qpBomDoc))||(lastBomId && techPacks.find(x=>x.id===lastBomId))||techPacks[0]||otherFiles[0]||sources[0];
   if(preferredTP){
    $('bom-source').value=preferredTP.id;
    report('load-message',`Loading ${preferredTP.filename}…`);
    void analyze();
   } else {
    report('load-message','No Tech Pack uploaded yet. Click "Upload New Files ↗" to add one.');
   }
   return;
  }

  if(sources.length===1){poSel.value=sources[0].id;$('bom-source').value=sources[0].id;}
  
  // Stage 2 (Buyer PO Arrived): prioritize explicit return params, then saved PO context
  let restored=null;
  if(qpPoDoc && sources.some(x=>x.id===qpPoDoc)){
   restored={po_document_id:qpPoDoc,bom_document_id:qpBomDoc,po_number:qpPo};
  }
  if(!restored && typeof window!=='undefined'&&window.sessionStorage){
   try{
    const ctx=JSON.parse(window.sessionStorage.getItem('agiparel:active-po-context:v51')||'null');
    if(ctx&&ctx.po_document_id&&sources.some(x=>x.id===ctx.po_document_id))restored=ctx;
   }catch{}
  }
  if(!restored){
   const last=readLastSelection();
   if(last&&last.po_document_id&&sources.some(x=>x.id===last.po_document_id))restored=last;
  }
  if(restored){
   poSel.value=restored.po_document_id;
   syncScopedBOMOptions(restored.po_document_id,false);
   if(restored.bom_document_id&&sources.some(x=>x.id===restored.bom_document_id))$('bom-source').value=restored.bom_document_id;
   preferredPONumber=restored.po_number||qpPo||'';
   if($('po-source').value&&$('bom-source').value){void analyze();}
   return;
  }

  const primaryPO=anchorPOs[0]||sources[0];
  if(primaryPO){
   poSel.value=primaryPO.id;
   syncScopedBOMOptions(primaryPO.id,false);
   if(optEl('choose-dropdown') && poSel.value && $('bom-source').value){
    void analyze();
    return;
   }
  }
  report('load-message','');
 }catch(err){report('load-message',err.message,true)}
}

const input=(value,cls,placeholder='')=>{const n=elt('input',cls);n.value=value??'';n.placeholder=placeholder;return n};
function cell(row,node,label){const td=elt('td','',undefined,row);if(label)td.dataset.label=label;td.append(node);return td}

function describeOrigin(type, ordinal, sourceRole=''){
 const n=Number(ordinal)||0;
 const isPO=(type==='sku'||sourceRole==='PO');
 const role=isPO?'PO File':'Tech Pack';
 const srcObj=isPO?preview?.po_source:preview?.bom_source;
 const fname=srcObj?.filename||role;
 if(!n)return {label:'Manual Entry',title:'Entered or modified manually by reviewer',href:`/documents?document=${encodeURIComponent(isPO?$('po-source').value:$('bom-source').value)}`};
 const seg=(srcObj?.segments||[]).find(s=>Number(s.ordinal)===n);
 let locText=`Section #${n}`;
 if(seg?.locator){
  const loc=typeof seg.locator==='string'?(()=>{try{return JSON.parse(seg.locator)}catch{return {}}})():seg.locator;
  if(loc.page)locText=`Page ${loc.page}`;
  else if(loc.sheet&&loc.row)locText=`${loc.sheet} · Row ${loc.row}`;
  else if(loc.row)locText=`Row ${loc.row}`;
  else if(loc.line)locText=`Line ${loc.line}`;
 }
 const docId=isPO?$('po-source').value:$('bom-source').value;
 return {
  label:`${role} · ${locText} ↗`,
  title:`Extracted from ${fname} (${locText}, segment #${n})`,
  href:`/documents?document=${encodeURIComponent(docId)}&segment=${n}`
 };
}

function buildAutoUPC(r){
 const style=(r.dataset.buyerStyleNo||$('style-code').value||'STYLE').trim().replace(/[^A-Za-z0-9_-]/g,'');
 const color=(r.querySelector('[data-field="color"]')?.value||'CLR').trim().replace(/[^A-Za-z0-9_-]/g,'_');
 const size=(r.querySelector('[data-field="size"]')?.value||'SZ').trim().replace(/[^A-Za-z0-9_-]/g,'');
 return `${style}-${color}-${size}`.slice(0,64);
}

function makeRow(type,item={}){const target=$(type==='sku'?'sku-rows':'bom-rows'),r=elt('tr','',undefined,target);r.dataset.kind=type;
 function field(key,value,placeholder){const n=input(value,'',placeholder);n.dataset.field=key;cell(r,n,({color:'Color',size:'Size',quantity:'Pieces',upc:'UPC / Item Barcode',material_sku:'Material code',per_garment:'Per garment',uom:'Unit'})[key]);return n}
 if(type==='sku'){
  r.dataset.materialNumber=item.material_number||'';
  r.dataset.buyerStyleNo=item.buyer_style_no||'';
  r.dataset.packRatio=item.pack_ratio||'';
  r.dataset.blisterRatio=item.blister_ratio||'';
  r.dataset.unitCost=item.unit_cost||'';
  field('color',item.color,'Color');
  field('size',item.size,'Size');
  field('quantity',item.quantity??'','Pieces');
  const upcWrap=elt('div','upc-cell-wrap');
  const upcInput=input(item.upc??'','','Not in PO — enter or auto-assign');
  upcInput.dataset.field='upc';
  upcWrap.append(upcInput);
  const assignBtn=elt('button','secondary upc-assign-btn','Auto-assign',upcWrap);
  assignBtn.type='button';
  assignBtn.title='Assign deterministic Style-Color-Size barcode identifier when UPC is not printed in PO';
  const syncUpcBtn=()=>{assignBtn.hidden=Boolean(upcInput.value.trim())};
  upcInput.addEventListener('input',syncUpcBtn);
  assignBtn.addEventListener('click',()=>{upcInput.value=buildAutoUPC(r);syncUpcBtn();renderOrderSummary(true)});
  syncUpcBtn();
  cell(r,upcWrap,'UPC / Item Barcode');
 }
 else{
  r.dataset.styleCode=item.style_code||'';
  r.dataset.sourceRole=item.source_role||'';
  r.dataset.colorCode=item.color_code||'';
  r.dataset.docUnitCost=item.doc_unit_cost||'';
  r.dataset.docCostNote=item.doc_cost_note||'';
  r.dataset.costSource=item.cost_source||'';
  field('material_sku',item.material_sku,'Code');
  const sel=elt('select');sel.dataset.field='category';for(const cat of ['FABRIC','TRIM'])opt(sel,cat,cat);sel.value=item.category||'FABRIC';cell(r,sel,'Type');
  const descEl=elt('textarea','bom-desc-textarea');
  descEl.dataset.field='description';
  descEl.rows=2;
  descEl.placeholder='Brief material description (e.g. 189 GSM twill, 4-hole button)';
  descEl.value=item.description||'';
  const fitDesc=()=>{if(descEl.scrollHeight>44){descEl.style.height='auto';descEl.style.height=Math.min(140,Math.max(44,descEl.scrollHeight))+'px';}};
  descEl.addEventListener('input',fitDesc);
  if(typeof requestAnimationFrame==='function')requestAnimationFrame(fitDesc);
  cell(r,descEl,'Description');
  const supp=field('supplier_name',item.supplier_name||'','Supplier');supp.setAttribute('list','ag-supplier-list');
  const pgInp=field('per_garment',item.per_garment,'1.50');pgInp.className=(pgInp.className?pgInp.className+' ':'')+'bom-num-inp';
  const uomInp=field('uom',item.uom,'m/pcs');uomInp.setAttribute('list','ag-uom-list');
  const allowVal=input(item.allowance_value??(item.category==='TRIM'?'0':'2'),'bom-num-inp','2');
  allowVal.type='number';allowVal.step='any';allowVal.min='0';allowVal.dataset.field='allowance_value';
  cell(r,allowVal,'Wastage %');
  const uCostInp=input(item.unit_cost??'','bom-num-inp','0.00');
  uCostInp.type='number';uCostInp.step='any';uCostInp.min='0';uCostInp.dataset.field='unit_cost';
  const syncCostVisual=()=>{
   const src=r.dataset.costSource||'';
   const docVal=r.dataset.docUnitCost||'';
   const docNote=r.dataset.docCostNote||'';
   if(src==='PO_DOC'||src==='TECHPACK_DOC'){
    uCostInp.style.background='#eff6ff';
    uCostInp.style.borderColor='#60a5fa';
    uCostInp.title=docNote||`Cost from ${src==='PO_DOC'?'PO':'Tech Pack'} ($${docVal}) — type to override`;
   }else if(src==='USER_OVERRIDE' && docVal){
    uCostInp.style.background='#fffbeb';
    uCostInp.style.borderColor='#f59e0b';
    uCostInp.title=`Manual cost override (Document listed $${docVal})`;
   }else{
    uCostInp.style.background='';
    uCostInp.style.borderColor='';
    uCostInp.title=docNote||'Enter unit cost ($)';
   }
  };
  uCostInp.addEventListener('input',()=>{
   const v=uCostInp.value.trim();
   if(v!==''){
    r.dataset.costSource=(r.dataset.docUnitCost && Number(v)===Number(r.dataset.docUnitCost))?(r.dataset.sourceRole==='PO'?'PO_DOC':'TECHPACK_DOC'):'USER_OVERRIDE';
   }else{
    r.dataset.costSource='';
   }
   syncCostVisual();
  });
  syncCostVisual();
  cell(r,uCostInp,'Unit Cost ($)');
  const gCostSpan=elt('span','bom-garment-cost','—');
  cell(r,gCostSpan,'Cost / pc ($)');
  const netSpan=elt('span','bom-net-req','—');
  cell(r,netSpan,'Color Net Req & Cost');
 }
 const provenance=elt('div','origin-cell');
 const ord=input(item.source_ordinal??0,'ord','0');ord.type='number';ord.min='0';ord.max='5000';ord.dataset.field='source_ordinal';ord.hidden=true;
 provenance.append(ord);
 const src=elt('a','origin-badge','Open evidence ↗',provenance);src.target='_blank';src.rel='noopener';src.href='#';
 const toggleManual=elt('button','origin-toggle','',provenance);toggleManual.type='button';
 const initialOrd=Number(item.source_ordinal)||0;
 function setEvidenceLink(){
  const n=Number(ord.value)||0;
  const info=describeOrigin(type,n,r.dataset.sourceRole||'');
  src.href=info.href;
  src.textContent=info.label;
  src.title=info.title;
  src.className=n?'origin-badge is-doc':'origin-badge is-manual';
  if(initialOrd>0){
   toggleManual.hidden=false;
   toggleManual.textContent=n?'Mark manual':'Restore doc link';
   toggleManual.title=n?'Mark this row as manually overridden':'Restore link to original document page';
  }else{
   toggleManual.hidden=true;
  }
 }
 ord.addEventListener('input',()=>setEvidenceLink());
 toggleManual.addEventListener('click',()=>{ord.value=Number(ord.value)>0?'0':String(initialOrd);setEvidenceLink();renderOrderSummary(true)});
 setEvidenceLink();
 cell(r,provenance,'Document Origin');
 const remove=elt('button','remove','×');remove.type='button';remove.title='Remove this line';remove.setAttribute('aria-label',`Remove ${type==='sku'?'size':'material'} row`);remove.addEventListener('click',()=>{r.remove();renderOrderSummary(true)});cell(r,remove,'Remove');if(type==='material'){const code=r.querySelector('[data-field="material_sku"]');if(code.value.trim()&&!validMaterialSKU(code.value.trim()))offerMaterialCode(r,code)}return r;
}
function assignMissingUPCs(){
 let assigned=0;
 for(const tr of $('sku-rows').querySelectorAll('tr')){
  const upcField=tr.querySelector('[data-field="upc"]');
  if(upcField && !upcField.value.trim()){
   upcField.value=buildAutoUPC(tr);
   const btn=tr.querySelector('.upc-assign-btn');
   if(btn)btn.hidden=true;
   assigned++;
  }
 }
 renderOrderSummary();
 report('stage-message',assigned?`Assigned ${assigned} SKU barcode identifier(s) from Style-Color-Size. Replace with GS1 12-digit UPCs if provided on buyer ticket sheets.`:'All size rows already have a UPC / barcode identifier.');
}
function captureOption(){
 if(selectedOption<0)return;
 optionEdits.set(selectedOption,{
  po_number:$('po-number').value,style_code:$('style-code').value,
  skus:readRows('sku-rows'),materials:readRows('bom-rows'),
  review_note:$('review-note').value,acknowledged:$('acknowledged').checked,
  supersede_digest:confirmedSupersedeDigest
 });
}
function setOptions(){
 const sel=$('po-choice');sel.replaceChildren();optionEdits.clear();selectedOption=-1;confirmedSupersedeDigest='';
 for(let i=0;i<poOptions.length;i++){
  const so=poOptions[i].details?.sales_order_no?` (SO# ${poOptions[i].details.sales_order_no})`:'';
  opt(sel,String(i),`${poOptions[i].po_number}${so} · ${poOptions[i].style_code} (${poOptions[i].skus.length} lines)`);
 }
 $('multiple-po').hidden=poOptions.length<2 && !poOptions[0]?.details && !drawings.length && !existingDrafts.length;
 const poChoiceLabel=$('po-choice')?.parentElement;
 if(poChoiceLabel){
  poChoiceLabel.hidden=poOptions.length<2;
  poChoiceLabel.style.display=poOptions.length<2?'none':'';
 }
 if(poOptions.length){
  let startIdx=0;
  if(preferredPONumber){
   const idx=poOptions.findIndex(o=>o.po_number===preferredPONumber);
   if(idx>=0)startIdx=idx;
  }
  sel.value=String(startIdx);
  applyOption(startIdx);
 }else if(existingDrafts.length){
  const d=existingDrafts[0];
  $('po-number').value=d.po_number||'';$('style-code').value=d.style_code||'';
  $('sku-rows').replaceChildren();
  for(const row of (d.skus||[]))makeRow('sku',row);
  if(!$('sku-rows').children.length)makeRow('sku');
  $('bom-rows').replaceChildren();
  for(const m of (d.materials||[]))makeRow('material',m);
  if(!$('bom-rows').children.length)makeRow('material');
  $('review-note').value=d.review_note||'';$('acknowledged').checked=false;
  report('stage-message',`Restored saved draft ${d.intake_id} from database. Edit and save only to create a new revision.`);
 }else{
  $('po-number').value='';$('style-code').value='';$('sku-rows').replaceChildren();makeRow('sku');
  $('bom-rows').replaceChildren();for(const m of materials.filter(m=>!m.style_code))makeRow('material',m);
  if(!$('bom-rows').children.length)makeRow('material');
  $('review-note').value='';$('acknowledged').checked=false;
 }
 renderOrderSummary();
}
function mergeSavedSKUs(dbSKUs, pdfSKUs){
 const meta=new Map((pdfSKUs||[]).map(x=>[`${x.color}\u0000${x.size}`,x]));
 return (dbSKUs||[]).map(s=>{
  const m=meta.get(`${s.color}\u0000${s.size}`)||{};
  const merged={...m,...s};
  if(m.pack_ratio && (!s.pack_ratio || (m.blister_ratio && !s.blister_ratio))){
   merged.pack_ratio=m.pack_ratio;
   merged.blister_ratio=m.blister_ratio;
  }
  return merged;
 });
}
function applyOption(i, forceFresh=false){
 if(!Number.isInteger(i)||i<0||i>=poOptions.length)return;
 const item=poOptions[i], saved=forceFresh?null:optionEdits.get(i);
 // PostgreSQL (sharedWorkDrafts) is ALWAYS the single authoritative source of truth across all users
 // (dev, dev1, etc.). Never let a stale browser localStorage copy shadow a colleague's saved server work!
 const srvRec=(!saved&&!forceFresh)?(sharedWorkDrafts[item.po_number]||null):null;
 const srvPayload=srvRec&&srvRec.payload?{...srvRec.payload,saved_at:srvRec.updated_at?Date.parse(srvRec.updated_at)||Date.now():(srvRec.payload.saved_at||0),_updated_by:srvRec.updated_by||''}:null;
 const rawLocal=(!saved&&!forceFresh&&analyzedSources)?readWorkDraft(analyzedSources.po,analyzedSources.bom,item.po_number):null;
 const freshQty=(item.skus||[]).reduce((a,s)=>a+(Number(s.quantity)||0),0);
 const isLegacy5k=(d)=>{
  if(!d||!String(item.po_number||'').startsWith('INQ-'))return false;
  const q=Array.isArray(d.skus)?d.skus.reduce((a,s)=>a+(Number(s.quantity)||0),0):0;
  return q===5000 && freshQty<=12;
 };
 const activeServerDraft=(srvPayload && !isLegacy5k(srvPayload))?srvPayload:null;
 const activeLocalFallback=(!activeServerDraft && rawLocal && !isLegacy5k(rawLocal))?rawLocal:null;
 const activeWipDraft=activeServerDraft||activeLocalFallback;
 if(activeServerDraft && analyzedSources){
  try{window.localStorage?.setItem(workDraftKey(analyzedSources.po,analyzedSources.bom,item.po_number),JSON.stringify(activeServerDraft));}catch{}
 }
 const dbDraft=(!saved&&!activeWipDraft&&!forceFresh)?existingDrafts.find(d=>d.po_number===item.po_number):null;
 selectedOption=i;
 confirmedSupersedeDigest=saved?.supersede_digest??'';
 anomalyResolutions={...(activeWipDraft?.resolutions||{})};
 if(Array.isArray(activeWipDraft?.draft_ob)&&activeWipDraft.draft_ob.length){preOBHints=activeWipDraft.draft_ob;}
 lastSavedStep=activeWipDraft?.last_step||'';
 lastSavedColor=activeWipDraft?.last_bom_color||'';
 if(activeWipDraft?.packing_mode && item.details){item.details.packing_mode=activeWipDraft.packing_mode;}
 $('po-number').value=saved?.po_number??activeWipDraft?.po_number??dbDraft?.po_number??item.po_number;
 $('style-code').value=saved?.style_code??activeWipDraft?.style_code??dbDraft?.style_code??item.style_code;
 $('sku-rows').replaceChildren();
 const skuList=saved?.skus??(activeWipDraft?.skus?.length?activeWipDraft.skus:null)??(dbDraft?.skus?.length?mergeSavedSKUs(dbDraft.skus,item.skus):item.skus);
 for(const row of skuList)makeRow('sku',row);
 $('bom-rows').replaceChildren();
 let bomList=saved?.materials??(activeWipDraft?.materials?.length?activeWipDraft.materials.map(m=>({...m})):null)??(dbDraft?.materials?.length?dbDraft.materials.map(m=>({...m})):materials.filter(m=>!m.style_code||m.style_code===item.style_code).map(m=>({...m})));
 const loadedFromSavedWip=Boolean(activeWipDraft?.materials?.length || dbDraft?.materials?.length);
 if(!bomList.length){
  const noHangerOverride=reconciliationFlags.some(f=>f.code==='PO_OVERRIDE_NO_HANGER');
  const poHints=(item.po_materials||[]).map(h=>({...h,_role:'PO'}));
  const tpHints=(techHints||[]).map(h=>({...h,_role:'TECH_PACK'}));
  const hints=[...poHints,...tpHints];
  const byMaterial=new Map();
  const poCodeTokens=new Set(poHints.map(h=>(h.suggested_code||'').toUpperCase().replace(/[^A-Z0-9]/g,'')).filter(t=>t.length>=5 && /\d/.test(t)));
  bomList=[];
  for(const h of hints){
   const code=(h.suggested_code||suggestMaterialCode(h.component)||'').trim();
   if(!code)continue;
   const upperMeta=`${h.component||''} ${h.material_label||''} ${code}`.toUpperCase();
   if(h._role==='TECH_PACK' && noHangerOverride && /(HANGER|SIZER\s*CLIP|SIZER_|PINCH\s+GRIP)/.test(upperMeta)){
    continue;
   }
   if(h._role==='TECH_PACK'){
    const compactText=upperMeta.replace(/[^A-Z0-9]/g,'');
    let dupOfPO=false;
    for(const tok of poCodeTokens){
     if(compactText.includes(tok)){dupOfPO=true;break;}
    }
    if(dupOfPO)continue;
   }
   const normComp=String(h.component||'').toUpperCase().replace(/[^A-Z0-9]+/g,' ').trim();
   const key=`${h.category}|${code}`.toUpperCase();
   const altKey=normComp?`${h.category}|COMP:${normComp}`:'';
   const existing=byMaterial.get(key)||(altKey?byMaterial.get(altKey):null);
   const suppHint=(h.reference_no||supplierBySKU[code.toUpperCase()]||'').trim();
   if(existing){
    if(suppHint && !existing.supplier_name.includes(suppHint)){
     existing.supplier_name=existing.supplier_name?`${existing.supplier_name} / ${suppHint}`:suppHint;
    }
    if(h.unit_cost && (!existing.doc_unit_cost || h._role==='PO')){
     existing.doc_unit_cost=h.unit_cost;
     existing.doc_cost_note=h.unit_cost_note||'';
     existing.unit_cost=h.unit_cost;
     existing.cost_source=h._role==='PO'?'PO_DOC':'TECHPACK_DOC';
    }
    continue;
   }
   const rowObj={
    material_sku:code,
    category:h.category==='TRIM'?'TRIM':'FABRIC',
    description:h.material_label||h.component||'',
    supplier_name:suppHint,
    per_garment:'',
    uom:'',
    unit_cost:h.unit_cost||'',
    doc_unit_cost:h.unit_cost||'',
    doc_cost_note:h.unit_cost_note||'',
    cost_source:h.unit_cost?(h._role==='PO'?'PO_DOC':'TECHPACK_DOC'):'',
    source_ordinal:h.source_ordinal||0,
    source_role:h._role
   };
   byMaterial.set(key,rowObj);
   if(altKey)byMaterial.set(altKey,rowObj);
   bomList.push(rowObj);
  }
 }
 // Build authoritative PO / Tech Pack printed cost lookup (PO cost overrides Tech Pack cost).
 const docCostLookup=buildDocCostLookup(item);
 // Carry over saved Tech Pack Inquiry (Option 1) BOM work (rates, wastage %, unit costs, suppliers,
 // renamed codes, custom items) into Option 2 (Buyer PO Arrived) — even when an older/blank PO WIP draft exists!
 carriedOverFromTPNote='';
 const tpSourceObj=getTechPackInquiryBOMSource(item.style_code||$('style-code').value||'');
 const syncTPBtn=optEl('sync-tp-bom-btn');
 if(syncTPBtn)syncTPBtn.hidden=isRFQMode()||!tpSourceObj;
 let didCarryOverFromTP=false;
 if(!isRFQMode() && tpSourceObj && !saved && !forceFresh){
  const poFilledRates=bomList.filter(b=>Number(b.per_garment)>0).length;
  const poFilledCosts=bomList.filter(b=>b.unit_cost!==undefined&&b.unit_cost!==''&&Number(b.unit_cost)>0 && b.cost_source==='USER_OVERRIDE').length;
  const tpTime=tpSourceObj.updatedMs||0;
  const poTime=Number(activeWipDraft?.saved_at||0);
  const tpIsNewer=tpTime>0 && (poTime===0 || tpTime>poTime);
  const poHasBlankBOM=(poFilledRates===0 && poFilledCosts===0);
  if(poHasBlankBOM || tpIsNewer || !activeWipDraft){
   const merged=mergeTechPackInquiryIntoPOBOM(bomList, tpSourceObj, {preferTechPack: poHasBlankBOM || tpIsNewer});
   bomList=merged.rows;
   carriedOverFromTPNote=merged.note;
   didCarryOverFromTP=true;
  }
 }
 // Preserve ALL user-saved WIP entries (filled costs, intentionally blank rows, auto-populated costs, and manual overrides)
 // verbatim when restoring a saved WIP draft! Only auto-apply document printed costs on fresh/unsaved rows,
 // OR when a PO document explicitly prints a PO-level item cost that overrides an un-overridden Tech Pack value.
 applyDocumentCostPrecedence(bomList, docCostLookup, {preserveSavedDraft: loadedFromSavedWip && !didCarryOverFromTP, onlyPOOverrides: didCarryOverFromTP});
 for(const row of bomList)makeRow('material',row);
 if(!bomList.length)makeRow('material');
 $('review-note').value=saved?.review_note??activeWipDraft?.review_note??dbDraft?.review_note??'';
 $('acknowledged').checked=saved?.acknowledged??activeWipDraft?.acknowledged??false;
 const wipSt=$('wip-save-status');
 if(activeServerDraft){
  const who=activeServerDraft._updated_by||'team';
  const when=activeServerDraft.saved_at?new Date(activeServerDraft.saved_at).toLocaleTimeString():'';
  const lbl=`✓ Shared WIP (${who}${when?' · '+when:''})`;
  if(wipSt){wipSt.textContent=lbl;wipSt.style.color='#15803d';wipSt.style.fontWeight='700';}
  setFloatingWipState(lbl,'saved');
 }else if(carriedOverFromTPNote){
  setFloatingWipState('Synced from Tech Pack — click Save WIP','dirty');
 }else{
  if(wipSt){wipSt.textContent='';}
  setFloatingWipState('Ready — edits save to server','');
 }
 const localDraft=activeWipDraft;
 $('result').querySelector?.('.reset-fresh-pdf-btn')?.remove();
 $('result').querySelector?.('.rfq-next-po-wrap')?.remove();
 const resLabel=$('result').querySelector?.('.chapter-label');
 const resActions=$('result').querySelector?.('.actions');
 if(isRFQMode()){
  $('result').hidden=false;
  if(resLabel)resLabel.textContent='NEXT STEP';
  if(resActions){resActions.hidden=true;resActions.style.display='none';}
  $('result-title').textContent='Next, upload the PO';
  $('result-message').textContent='Tech Pack specs and Cloth & Trims (BOM) are ready for review. Next, upload the PO once the buyer confirms the order.';
  const rfqWrap=elt('div','actions rfq-next-po-wrap',undefined,$('result'));
  const upLink=elt('a','primary linkbtn','Upload Buyer PO ↗',rfqWrap);
  upLink.href='/documents';
  const swBtn=elt('button','secondary','PO Already Uploaded? Match PO + Tech Pack →',rfqWrap);
  swBtn.type='button';
  swBtn.addEventListener('click',()=>{
   const poRad=optEl('mode-po');
   if(poRad){
    poRad.checked=true;
    syncIntakeModeUI({resetForPick:true});
    setChooseDropdownOpen(true);
    $('choose')?.scrollIntoView({behavior:'smooth',block:'start'});
   }
  });
  if(canViewCosts){
   const styleCode=($('style-code').value.trim()||item.style_code||'').toUpperCase();
   const costLink=elt('a','secondary linkbtn','Costing & Quote Price →',rfqWrap);
   costLink.href='/costing'+(styleCode?`?style=${encodeURIComponent(styleCode)}`:'');
   costLink.addEventListener('click',()=>{saveWorkDraft();});
  }
  if(localDraft){
   const resetLocalBtn=elt('button','secondary reset-fresh-pdf-btn','Reload fresh from PDF',rfqWrap);
   resetLocalBtn.type='button';
   resetLocalBtn.addEventListener('click',()=>{
    if(analyzedSources)clearWorkDraft(analyzedSources.po,analyzedSources.bom,item.po_number);
    optionEdits.delete(i);
    applyOption(i,true);
   });
  }
  report('stage-message','');
 }else if(localDraft){
  $('result').hidden=false;
  if(resLabel)resLabel.textContent='UNSAVED LOCAL DRAFT';
  if(resActions){resActions.hidden=true;resActions.style.display='none';}
  $('result-title').textContent=`${item.po_number} · Unsaved Browser Draft Restored`;
  $('result-message').textContent=`Restored unsaved browser edits for PO ${item.po_number}. Go to Step 4 and click "Save draft order →" to commit, or reload fresh from the PDF below.`;
  const resetLocalBtn=elt('button','secondary reset-fresh-pdf-btn',`Discard browser edits & reload fresh from PDF (${item.skus.length} lines)`,$('result'));
  resetLocalBtn.type='button';
  resetLocalBtn.style.marginTop='10px';
  resetLocalBtn.addEventListener('click',()=>{
   if(analyzedSources)clearWorkDraft(analyzedSources.po,analyzedSources.bom,item.po_number);
   optionEdits.delete(i);
   applyOption(i,true);
   report('stage-message',`Reloaded ${item.skus.length} fresh SKU line(s) from PDF.`);
  });
  report('stage-message',`Restored unsaved local edits for PO ${item.po_number} from this browser. Click "Save draft order →" when ready to commit to PostgreSQL.`);
 }
 if(!isRFQMode() && dbDraft){
  const qty=(dbDraft.skus||[]).reduce((n,x)=>n+(Number(x.quantity)||0),0);
  const when=dbDraft.captured_at?new Date(dbDraft.captured_at).toLocaleString():'previously';
  $('result').hidden=false;
  if(resLabel)resLabel.textContent='DRAFT SAVED';
  if(resActions){resActions.hidden=false;resActions.style.display='';}
  syncDownstreamLinks(dbDraft.intake_id);
  applyCostVisibility();
  $('result-title').textContent=`${dbDraft.po_number} · ${qty.toLocaleString()} pieces (Saved Draft)`;
  $('result-message').textContent=`Restored saved draft ${dbDraft.intake_id} (${dbDraft.reviewed_by||'manager'}, ${when}) from database. Proceed to Material Planning or reload fresh from PDF to replace with updated extraction.`;
  const resetBtn=elt('button','secondary reset-fresh-pdf-btn',`Reload fresh from PDF (${item.skus.length} lines)`,$('result'));
  resetBtn.type='button';
  resetBtn.style.marginTop='10px';
  resetBtn.addEventListener('click',()=>{
   optionEdits.delete(i);
   applyOption(i,true);
   confirmedSupersedeDigest=dbDraft.source_digest||'';
   report('stage-message',`Reloaded ${item.skus.length} fresh SKU line(s) from PDF. Add/verify materials and save to supersede ${dbDraft.intake_id}.`);
  });
  report('stage-message',`Loaded saved draft ${dbDraft.intake_id} from database. No need to re-enter unless making changes.`);
 }else if(!isRFQMode() && !localDraft){
  $('result').hidden=true;
  if(resActions){resActions.hidden=false;resActions.style.display='';}
  report('stage-message','No stock, purchasing, or production records will change.');
 }
 clearConflictBanner();
 renderOrderSummary(Boolean(carriedOverFromTPNote));
}
function invalidateReview(){
 analysisEpoch++;preview=null;analyzedSources=null;poOptions=[];materials=[];techHints=[];reconciliationFlags=[];preOBHints=[];drawings=[];existingDrafts=[];sharedWorkDrafts={};techpackInquiryDraft=null;carriedOverFromTPNote='';
 selectedOption=-1;confirmedSupersedeDigest='';optionEdits.clear();$('review').hidden=true;$('result').hidden=true;
 const dock=optEl('floating-wip-bar');if(dock)dock.hidden=true;
 $('analyze').disabled=false;
 clearConflictBanner();
 report('load-message','Sources changed. Read order details again before reviewing or saving.');
}
function effectivePODocID(){return isRFQMode()?($('bom-source').value||''):$('po-source').value;}
function reviewSourcesCurrent(){
 return Boolean(preview&&analyzedSources&&
  effectivePODocID()===analyzedSources.po&&$('bom-source').value===analyzedSources.bom);
}

function diffAgainstColleagueDraft(colleague, currentReq){
 const diffs=[];
 if(colleague.style_code && currentReq.style_code && colleague.style_code!==currentReq.style_code){
  diffs.push({scope:'Order Header',key:'Style Code',colleague_value:colleague.style_code,your_value:currentReq.style_code});
 }
 const savedSKUs=new Map(), currSKUs=new Map(), skuKeys=[];
 for(const s of (colleague.skus||[])){const k=`${s.color} · Size ${s.size}`;savedSKUs.set(k,s);if(!skuKeys.includes(k))skuKeys.push(k);}
 for(const s of (currentReq.skus||[])){const k=`${s.color} · Size ${s.size}`;currSKUs.set(k,s);if(!skuKeys.includes(k))skuKeys.push(k);}
 for(const k of skuKeys){
  const a=savedSKUs.get(k), b=currSKUs.get(k);
  if(a&&!b)diffs.push({scope:'SKU Line',key:k,colleague_value:`${a.quantity} pcs (UPC: ${a.upc||'none'})`,your_value:'Removed / Missing'});
  else if(!a&&b)diffs.push({scope:'SKU Line',key:k,colleague_value:'Not present',your_value:`${b.quantity} pcs (UPC: ${b.upc||'none'})`});
  else if(a&&b&&(Number(a.quantity)!==Number(b.quantity)||(a.upc||'')!==(b.upc||''))){
   diffs.push({scope:'SKU Line',key:k,colleague_value:`${a.quantity} pcs · UPC ${a.upc||'none'}`,your_value:`${b.quantity} pcs · UPC ${b.upc||'none'}`});
  }
 }
 const savedBOM=new Map(), currBOM=new Map(), bomKeys=[];
 for(const m of (colleague.materials||[])){const k=`${m.category} · ${m.material_sku}`;savedBOM.set(k,m);if(!bomKeys.includes(k))bomKeys.push(k);}
 for(const m of (currentReq.materials||[])){const k=`${m.category} · ${m.material_sku}`;currBOM.set(k,m);if(!bomKeys.includes(k))bomKeys.push(k);}
 for(const k of bomKeys){
  const a=savedBOM.get(k), b=currBOM.get(k);
  if(a&&!b)diffs.push({scope:'BOM Material',key:k,colleague_value:`${a.per_garment} ${a.uom}`,your_value:'Removed / Missing'});
  else if(!a&&b)diffs.push({scope:'BOM Material',key:k,colleague_value:'Not present',your_value:`${b.per_garment} ${b.uom}`});
  else if(a&&b&&(String(a.per_garment)!==String(b.per_garment)||String(a.uom||'').toUpperCase()!==String(b.uom||'').toUpperCase())){
   diffs.push({scope:'BOM Material',key:k,colleague_value:`${a.per_garment} ${a.uom}`,your_value:`${b.per_garment} ${b.uom}`});
  }
 }
 return diffs;
}

function clearConflictBanner(){
 $('review')?.querySelector('.colleague-conflict-card')?.remove();
}

function renderConflictBanner(colleague, diffs, fromServer=false){
 const host=$('review');
 if(!host||!colleague)return;
 let card=host.querySelector('.colleague-conflict-card');
 if(!diffs.length && !fromServer){if(card)card.remove();return;}
 if(!card){
  card=elt('section','colleague-conflict-card',undefined);
  const stageBtn=$('stage')?.parentElement;
  if(stageBtn && stageBtn.parentElement===host)host.insertBefore(card,stageBtn);
  else host.append(card);
 }
 card.replaceChildren();
 const timeStr=colleague.captured_at?new Date(colleague.captured_at).toLocaleString():'recently';
 const head=elt('div','conflict-head',undefined,card);
 elt('strong','',`⚠️ Colleague Draft Conflict on PO ${colleague.po_number}`,head);
 elt('span','conflict-badge',`Saved by ${colleague.reviewed_by||'colleague'} · ${timeStr}`,head);
 elt('p','conflict-desc',`Colleague "${colleague.reviewed_by||'dev'}" already saved a draft for PO ${colleague.po_number} (Intake ${colleague.intake_id}) with note: "${colleague.review_note||'—'}". Coordinate by phone/in-person to reconcile the ${diffs.length} difference(s) below so Material Planning and Cutting do not receive conflicting orders.`,card);
 if(diffs.length){
  const wrap=elt('div','scroll',undefined,card);
  const tbl=elt('table','conflict-diff-table',undefined,wrap);
  const thead=elt('thead','',undefined,tbl), hr=elt('tr','',undefined,thead);
  elt('th','','Section',hr);elt('th','','Item / Size / Material',hr);
  elt('th','',`${colleague.reviewed_by||'Colleague'}'s Saved Value`,hr);
  elt('th','','Your Current Screen Value',hr);
  elt('th','','Merge Action',hr);
  const tbody=elt('tbody','',undefined,tbl);
  for(const d of diffs){
   const tr=elt('tr','',undefined,tbody);
   elt('td','',d.scope,tr);elt('td','',d.key,tr);
   elt('td','diff-colleague',d.colleague_value,tr);
   elt('td','diff-yours',d.your_value,tr);
   const mtd=elt('td','',undefined,tr);
   const mbtn=elt('button','secondary','Use colleague value',mtd);
   mbtn.type='button';mbtn.style.cssText='padding:4px 8px;min-height:30px;font-size:11px;';
   mbtn.addEventListener('click',()=>{
    if(d.scope==='Order Header' && d.key==='Style Code')$('style-code').value=colleague.style_code||'';
    else if(d.scope==='SKU Line'){
     const match=(colleague.skus||[]).find(s=>`${s.color} · Size ${s.size}`===d.key);
     const rows=Array.from($('sku-rows').querySelectorAll('tr'));
     const target=rows.find(r=>`${r.querySelector('[data-field="color"]')?.value.trim()} · Size ${r.querySelector('[data-field="size"]')?.value.trim()}`===d.key);
     if(match && target){target.querySelector('[data-field="quantity"]').value=match.quantity;if(match.upc)target.querySelector('[data-field="upc"]').value=match.upc;}
     else if(match && !target)makeRow('sku',match);
     else if(!match && target)target.remove();
    }else if(d.scope==='BOM Material'){
     const match=(colleague.materials||[]).find(m=>`${m.category} · ${m.material_sku}`===d.key);
     const rows=Array.from($('bom-rows').querySelectorAll('tr'));
     const target=rows.find(r=>`${r.querySelector('[data-field="category"]')?.value.trim()} · ${r.querySelector('[data-field="material_sku"]')?.value.trim()}`===d.key);
     if(match && target){target.querySelector('[data-field="per_garment"]').value=match.per_garment;target.querySelector('[data-field="uom"]').value=match.uom;}
     else if(match && !target)makeRow('material',match);
     else if(!match && target)target.remove();
    }
    renderOrderSummary();
   });
  }
 }
 const actions=elt('div','actions conflict-actions',undefined,card);
 const adoptBtn=elt('button','secondary',`Load ${colleague.reviewed_by||'colleague'}'s saved values into my screen`,actions);
 adoptBtn.type='button';
 adoptBtn.addEventListener('click',()=>{
  $('po-number').value=colleague.po_number||$('po-number').value;
  $('style-code').value=colleague.style_code||$('style-code').value;
  if((colleague.skus||[]).length){
   $('sku-rows').replaceChildren();
   for(const s of colleague.skus)makeRow('sku',s);
  }
  if((colleague.materials||[]).length){
   $('bom-rows').replaceChildren();
   for(const m of colleague.materials)makeRow('material',m);
  }
  confirmedSupersedeDigest='';
  clearConflictBanner();
  renderOrderSummary();
  report('stage-message',`Loaded ${colleague.reviewed_by}'s saved draft for PO ${colleague.po_number}. Your screen now matches their saved record.`);
 });
 const overrideBtn=elt('button','primary',`I spoke with ${colleague.reviewed_by||'colleague'} — authorize override`,actions);
 overrideBtn.type='button';
 overrideBtn.addEventListener('click',()=>{
  confirmedSupersedeDigest=colleague.source_digest;
  const note=$('review-note');
  const prefix=`[Reconciled with ${colleague.reviewed_by}: `;
  if(!note.value.includes(prefix)){
   note.value=`${prefix}agreed to supersede ${colleague.intake_id}] ${note.value}`.trim();
  }
  clearConflictBanner();
  report('stage-message',`Override authorized for ${colleague.reviewed_by}'s draft (${colleague.intake_id}). Click "Save draft order →" to commit your reconciled revision.`);
  note.focus();
 });
}

function checkLiveColleagueConflict(){
 const poNum=$('po-number').value.trim();
 if(!poNum||!existingDrafts||!existingDrafts.length)return;
 const match=existingDrafts.find(d=>d.po_number===poNum);
 if(!match){clearConflictBanner();return;}
 if(confirmedSupersedeDigest===match.source_digest)return;
 const currentReq={
  po_number:poNum,
  style_code:$('style-code').value.trim(),
  skus:readRows('sku-rows'),
  materials:readRows('bom-rows')
 };
 const diffs=diffAgainstColleagueDraft(match,currentReq);
 if(diffs.length>0){
  renderConflictBanner(match,diffs,false);
 }else{
  clearConflictBanner();
 }
}

function renderOrderSummary(dirty=false){
 const skus=readRows('sku-rows'),bom=readRows('bom-rows');
 let total=0n, valid=true;
 for(const row of skus){
  const value=String(row.quantity);
  if(!Number.isSafeInteger(row.quantity)||row.quantity<=0||row.quantity>100000000){valid=false;break}
  total+=BigInt(value);
 }
 if(total>100000000n)valid=false;
 const manual=skus.filter(r=>r.source_ordinal==null||r.source_ordinal===0).length+bom.filter(r=>r.source_ordinal==null||r.source_ordinal===0).length;
 const missingUpc=skus.filter(r=>!r.upc).length;
 const needsRate=bom.filter(r=>!/^(?:0|[1-9]\d*)(?:\.\d{1,3})?$/.test(String(r.per_garment))||Number(r.per_garment)<=0||Number(r.per_garment)>1000000||!r.uom).length;
 const styleMismatches=bom.filter(r=>r.style_code&&r.style_code!==$('style-code').value).length;
 const summary=$('order-summary');
 const details=selectedOption>=0?poOptions[selectedOption]?.details:null;
 const poVal=$('po-number').value.trim();
 const styleVal=$('style-code').value.trim();
 const metaParts=[];
 if(poVal)metaParts.push(`PO ${poVal}`);
 if(styleVal)metaParts.push(`Style ${styleVal}`);
 metaParts.push(`${valid?total.toLocaleString('en-US'):'Check piece quantities'} pieces (${skus.length} SKUs${details?.total_cases?`, ${details.total_cases} cases`:''})`);
 metaParts.push(`${bom.length} BOM line(s)`);
 if(manual>0)metaParts.push(`${manual} manual`);
 if(details){
  if(details.sales_order_no)metaParts.push(`SO# ${details.sales_order_no}`);
  if(canViewCosts&&details.unit_cost)metaParts.push(`${details.unit_cost}/unit`);
  if(canViewCosts&&details.total_order_value)metaParts.push(`Total ${details.total_order_value}`);
 }
 summary.textContent=metaParts.join(' · ');
 renderReconciliationCard();
 renderPreOBCard();
 renderDrawingsCard();
 renderOrderDetailsCard(details);
 renderSizePivotMatrix(skus, details);
 renderBomColorBar(skus);
 renderWipProgressBar(skus);
 applyMod02Step(activeMod02Step);
 checkLiveColleagueConflict();
 const flags=[];
 const rfq=isRFQMode();
 if(!rfq && missingUpc)flags.push(`${missingUpc} size line(s) missing UPC`);
 if(!rfq && needsRate)flags.push(`${needsRate} BOM rate/unit value(s) to verify`);
 if(styleMismatches)flags.push(`${styleMismatches} BOM line(s) from another style`);
 if(!bom.some(m=>m.category==='FABRIC'))flags.push('No fabric requirement entered');
 $('order-checks').hidden=!flags.length;
 $('order-checks').textContent=flags.length?`Action needed before saving: ${flags.join(' · ')}.`:'';
 if(dirty)saveWorkDraft();
}
function getColorQtyMap(skus){
 const m=new Map();
 for(const s of (skus||[])){
  const c=String(s.color||'').trim();
  const q=Number(s.quantity)||0;
  if(!c||q<=0)continue;
  m.set(c,(m.get(c)||0)+q);
 }
 return m;
}
function normColorKey(c){
 return String(c||'').trim().toUpperCase().replace(/[_\s]+/g,' ');
}
function buildDocCostLookup(poOpt){
 const bySku=new Map();
 for(const h of (techHints||[])){
  if(!h.unit_cost)continue;
  const sku=String(h.suggested_code||suggestMaterialCode(h.component)||'').trim().toUpperCase();
  if(!sku)continue;
  bySku.set(sku,{unit_cost:String(h.unit_cost),note:h.unit_cost_note||'',source:'TECHPACK_DOC'});
 }
 // PO printed item costs override Tech Pack printed costs
 for(const h of (poOpt?.po_materials||[])){
  if(!h.unit_cost)continue;
  const sku=String(h.suggested_code||suggestMaterialCode(h.component)||'').trim().toUpperCase();
  if(!sku)continue;
  bySku.set(sku,{unit_cost:String(h.unit_cost),note:h.unit_cost_note||'',source:'PO_DOC'});
 }
 return bySku;
}
function applyDocumentCostPrecedence(rows, docCostLookup, opts={}){
 if(!docCostLookup||!docCostLookup.size)return;
 const preserveSaved=Boolean(opts.preserveSavedDraft);
 const onlyPO=Boolean(opts.onlyPOOverrides);
 for(const r of (rows||[])){
  const sku=String(r.material_sku||'').trim().toUpperCase();
  if(!sku)continue;
  const doc=docCostLookup.get(sku);
  if(!doc)continue;
  r.doc_unit_cost=doc.unit_cost;
  r.doc_cost_note=doc.note;
  // If restoring an already-saved WIP draft, preserve the user's exact saved values verbatim
  // (their manual fills, intentional blanks, kept auto-populated costs, and manual overrides).
  if(preserveSaved){
   if(r.unit_cost!==undefined && r.unit_cost!=='' && !r.cost_source){
    r.cost_source=(Number(r.unit_cost)===Number(doc.unit_cost))?doc.source:'USER_OVERRIDE';
   }
   continue;
  }
  // When carrying over from Tech Pack Inquiry to PO + Tech Pack, preserve all Tech Pack Inquiry
  // entries (including intentional blanks & manual overrides), and ONLY let an explicit PO-level
  // printed cost (PO_DOC) override non-manual items.
  if(onlyPO && doc.source!=='PO_DOC'){
   if(r.unit_cost!==undefined && r.unit_cost!=='' && !r.cost_source){
    r.cost_source=(Number(r.unit_cost)===Number(doc.unit_cost))?doc.source:'USER_OVERRIDE';
   }
   continue;
  }
  if(r.cost_source!=='USER_OVERRIDE'){
   r.unit_cost=doc.unit_cost;
   r.cost_source=doc.source;
  }
 }
}
function getTechPackInquiryBOMSource(styleCode){
 const stKey=String(styleCode||'').trim().toUpperCase();
 // Always prefer server PostgreSQL Tech Pack Inquiry draft so all colleagues (dev, dev1) stay in sync
 const srvMats=Array.isArray(techpackInquiryDraft?.payload?.materials)?techpackInquiryDraft.payload.materials:null;
 const srvMs=techpackInquiryDraft?.updated_at?Date.parse(techpackInquiryDraft.updated_at)||0:0;
 if(srvMats && srvMats.length){
  return {materials:srvMats, poNumber:techpackInquiryDraft.po_number||('INQ-'+stKey), updatedMs:srvMs, updatedBy:techpackInquiryDraft.updated_by||'team'};
 }
 if(analyzedSources?.bom && stKey){
  const locDraft=readWorkDraft(analyzedSources.bom,analyzedSources.bom,'INQ-'+stKey);
  if(Array.isArray(locDraft?.materials)&&locDraft.materials.length){
   return {materials:locDraft.materials, poNumber:locDraft.po_number||('INQ-'+stKey), updatedMs:Number(locDraft.saved_at||0), updatedBy:'browser'};
  }
 }
 return null;
}
function mergeTechPackInquiryIntoPOBOM(poRows, tpSrc, opts={}){
 const preferTP=Boolean(opts.preferTechPack);
 const tpMats=tpSrc?.materials||[];
 if(!tpMats.length)return {rows:poRows,note:''};
 // Deduplicate Tech Pack Inquiry rows into clean per-color + base templates
 const baseTemplate=[];
 const seenBase=new Set();
 const tpByColorSku=new Map();
 const tpBySku=new Map();
 for(const tm of tpMats){
  const sku=String(tm.material_sku||'').trim().toUpperCase();
  if(!sku)continue;
  const col=normColorKey(tm.color_code);
  const cleanItem={
   material_sku:tm.material_sku,
   category:tm.category||'TRIM',
   description:tm.description||'',
   supplier_name:tm.supplier_name||'',
   per_garment:tm.per_garment||'',
   uom:tm.uom||'',
   allowance_value:tm.allowance_value??(tm.category==='TRIM'?'0':'2'),
   allowance_mode:'PCT',
   unit_cost:tm.unit_cost??'',
   cost_source:tm.cost_source||'',
   doc_unit_cost:tm.doc_unit_cost||'',
   doc_cost_note:tm.doc_cost_note||'',
   source_ordinal:tm.source_ordinal||0,
   source_role:'TECH_PACK'
  };
  if(col)tpByColorSku.set(`${col}|${sku}`,cleanItem);
  if(!tpBySku.has(sku) || (cleanItem.per_garment && !tpBySku.get(sku).per_garment) || (cleanItem.unit_cost!=='' && tpBySku.get(sku).unit_cost==='')){
   tpBySku.set(sku,cleanItem);
  }
  if(!seenBase.has(sku)){
   seenBase.add(sku);
   baseTemplate.push({...cleanItem,color_code:''});
  }
 }
 // When preferTP is true (PO draft had blank BOM or Tech Pack Inquiry is newer),
 // use the user's curated Tech Pack BOM template (preserving renamed codes, descriptions, rates, wastage%, unit costs)
 // and retain any PO-specific extra items (e.g. PO-only accessories) not already present.
 if(preferTP){
  const out=baseTemplate.map(x=>({...x}));
  const poExtrasSeen=new Set(seenBase);
  for(const b of (poRows||[])){
   const sku=String(b.material_sku||'').trim().toUpperCase();
   if(!sku||poExtrasSeen.has(sku))continue;
   if(String(b.source_role||'').toUpperCase()==='PO'){
    poExtrasSeen.add(sku);
    out.push({...b,color_code:''});
   }
  }
  return {
   rows:out,
   note:`✓ Carried over ${baseTemplate.length} BOM item(s) (codes, rates, wastage %, unit costs & suppliers) from Tech Pack Inquiry (${tpSrc.poNumber}) — multiplied by each PO color’s pieces.`
  };
 }
 // Otherwise, backfill only blank fields on existing PO rows
 let filled=0;
 for(const b of (poRows||[])){
  const sku=String(b.material_sku||'').trim().toUpperCase();
  const col=normColorKey(b.color_code);
  const src=(col&&tpByColorSku.get(`${col}|${sku}`))||tpBySku.get(sku);
  if(!src)continue;
  let changed=false;
  if(!b.per_garment && src.per_garment){b.per_garment=src.per_garment;changed=true;}
  if(!b.uom && src.uom){b.uom=src.uom;changed=true;}
  if((b.unit_cost===undefined||b.unit_cost==='') && src.unit_cost!==''){b.unit_cost=src.unit_cost;changed=true;}
  if(!b.supplier_name && src.supplier_name){b.supplier_name=src.supplier_name;changed=true;}
  if(changed)filled++;
 }
 return {
  rows:poRows,
  note:filled?`✓ Backfilled ${filled} blank BOM row(s) from Tech Pack Inquiry (${tpSrc.poNumber}).`:''
 };
}
function ensurePerColorBomRows(colors){
 if(!colors.length)return;
 const rows=Array.from($('bom-rows').querySelectorAll('tr'));
 if(!rows.length)return;
 // Normalize any existing color_code strings so "010 BLACK" aligns cleanly with PO color "010_BLACK"
 const canonByNorm=new Map(colors.map(c=>[normColorKey(c),c]));
 for(const r of rows){
  const nk=normColorKey(r.dataset.colorCode);
  if(nk && canonByNorm.has(nk))r.dataset.colorCode=canonByNorm.get(nk);
 }
 const hasAnyColor=rows.some(r=>Boolean(r.dataset.colorCode));
 if(!hasAnyColor && colors.length>1){
  const template=readRows('bom-rows');
  $('bom-rows').replaceChildren();
  for(const col of colors){
   for(const item of template){
    makeRow('material',{...item,color_code:col});
   }
  }
  return;
 }
 if(!hasAnyColor && colors.length===1){
  rows.forEach(r=>{r.dataset.colorCode=colors[0];});
  return;
 }
 // If some PO colors don't have rows yet (e.g. carried over from single-color Tech Pack Inquiry),
 // clone the primary color's curated BOM rows for each missing PO color automatically.
 const allData=readRows('bom-rows');
 const presentColors=new Set(allData.map(x=>x.color_code).filter(Boolean));
 const seedColor=colors.find(c=>presentColors.has(c))||allData.find(x=>x.color_code)?.color_code||'';
 const seedRows=seedColor?allData.filter(x=>x.color_code===seedColor):allData;
 for(const col of colors){
  if(presentColors.has(col))continue;
  for(const item of seedRows){
   makeRow('material',{...item,color_code:col});
  }
 }
}
function copyActiveColorRatesToOthers(colors){
 if(!activeBomColor||activeBomColor==='__ALL__'||colors.length<2)return;
 const allRows=Array.from($('bom-rows').querySelectorAll('tr'));
 const srcBySku=new Map();
 for(const r of allRows){
  if(r.dataset.colorCode!==activeBomColor)continue;
  const sku=(r.querySelector('[data-field="material_sku"]')?.value||'').trim().toUpperCase();
  if(!sku)continue;
  srcBySku.set(sku,{
   per_garment:r.querySelector('[data-field="per_garment"]')?.value||'',
   uom:r.querySelector('[data-field="uom"]')?.value||'',
   allowance_value:r.querySelector('[data-field="allowance_value"]')?.value||'0',
   unit_cost:r.querySelector('[data-field="unit_cost"]')?.value||'',
   supplier_name:r.querySelector('[data-field="supplier_name"]')?.value||''
  });
 }
 let updated=0;
 for(const r of allRows){
  if(r.dataset.colorCode===activeBomColor)continue;
  const sku=(r.querySelector('[data-field="material_sku"]')?.value||'').trim().toUpperCase();
  const src=srcBySku.get(sku);
  if(!src)continue;
  const pg=r.querySelector('[data-field="per_garment"]');
  const uom=r.querySelector('[data-field="uom"]');
  const av=r.querySelector('[data-field="allowance_value"]');
  const uc=r.querySelector('[data-field="unit_cost"]');
  const sp=r.querySelector('[data-field="supplier_name"]');
  if(pg&&src.per_garment)pg.value=src.per_garment;
  if(uom&&src.uom)uom.value=src.uom;
  if(av)av.value=src.allowance_value;
  if(uc&&src.unit_cost!=='')uc.value=src.unit_cost;
  if(sp&&src.supplier_name&&!sp.value.trim())sp.value=src.supplier_name;
  updated++;
 }
 renderOrderSummary(true);
 report('stage-message',`Copied verified consumption rates, wastage % & unit costs from ${activeBomColor.replaceAll('_',' ')} to ${updated} row(s) across the other ${colors.length-1} color(s).`);
}
function renderBomColorBar(skus){
 const bar=document.getElementById?.('bom-color-bar');
 const colorQty=getColorQtyMap(skus);
 const colors=Array.from(colorQty.keys());
 ensurePerColorBomRows(colors);
 if(!activeBomColor || (activeBomColor!=='__ALL__' && !colorQty.has(activeBomColor))){
  activeBomColor=colors[0]||'__ALL__';
 }
 const allRows=Array.from($('bom-rows').querySelectorAll('tr'));
 const totalOrderQty=Array.from(colorQty.values()).reduce((a,b)=>a+b,0);
 let activeGarmentCostSum=0, activeColorTotalCost=0, hasAnyUnitCost=false;
 for(const r of allRows){
  const rc=r.dataset.colorCode||'';
  const vis=(activeBomColor==='__ALL__'||!colors.length||rc===activeBomColor||!rc);
  r.style.display=vis?'':'none';
  const rate=Number(r.querySelector('[data-field="per_garment"]')?.value||0);
  const uom=(r.querySelector('[data-field="uom"]')?.value||'').trim();
  const aVal=Number(r.querySelector('[data-field="allowance_value"]')?.value||0);
  const uCostRaw=r.querySelector('[data-field="unit_cost"]')?.value;
  const uCost=uCostRaw!==undefined&&uCostRaw!==''?Number(uCostRaw):NaN;
  const q=rc&&colorQty.has(rc)?colorQty.get(rc):totalOrderQty;
  const grossPerPc=rate>0?(rate*(1+aVal/100)):0;
  const costPerPc=(grossPerPc>0 && Number.isFinite(uCost) && uCost>=0)?(grossPerPc*uCost):NaN;
  const gCostCell=r.querySelector('.bom-garment-cost');
  if(gCostCell){
   if(Number.isFinite(costPerPc)){
    const maxDec=(costPerPc>0 && costPerPc<0.1)?4:3;
    const minDec=(costPerPc>0 && costPerPc<0.1)?4:2;
    gCostCell.textContent=`$${costPerPc.toLocaleString('en-US',{minimumFractionDigits:minDec,maximumFractionDigits:maxDec})}`;
   }else{
    gCostCell.textContent='—';
   }
  }
  const netCell=r.querySelector('.bom-net-req');
  if(netCell){
   netCell.replaceChildren();
   if(grossPerPc>0 && q>0){
    const grossQty=grossPerPc*q;
    elt('span','',`${grossQty.toLocaleString('en-US',{maximumFractionDigits:2})} ${uom}`.trim(),netCell);
    if(Number.isFinite(costPerPc)){
     const colorCost=costPerPc*q;
     const sub=elt('span','bom-net-cost-sub',`$${colorCost.toLocaleString('en-US',{minimumFractionDigits:2,maximumFractionDigits:2})}`,netCell);
     sub.title=`${q.toLocaleString('en-US')} pcs × $${costPerPc.toFixed(3)}/pc`;
    }
   }else{
    netCell.textContent='—';
   }
  }
  if(vis && Number.isFinite(costPerPc)){
   hasAnyUnitCost=true;
   if(activeBomColor!=='__ALL__')activeGarmentCostSum+=costPerPc;
   if(q>0)activeColorTotalCost+=costPerPc*q;
  }
 }
 if(!bar)return;
 if(!colors.length){bar.hidden=true;return;}
 bar.hidden=false;
 bar.replaceChildren();
 const activeQty=activeBomColor==='__ALL__'?totalOrderQty:(colorQty.get(activeBomColor)||0);
 const fmtQty=q=>(isRFQMode()&&q===1)?'Per-piece (1 pc)':`${q.toLocaleString('en-US')} pcs`;
 const hdr=elt('strong','',activeBomColor==='__ALL__'
  ?`All Colors (${fmtQty(totalOrderQty)}):`
  :`Active Color: ${activeBomColor.replaceAll('_',' ')} · ${fmtQty(activeQty)}`,bar);
 hdr.style.cssText='font-size:13px;color:#1e3a8a;margin-right:6px;';
 for(const col of colors){
  const cRows=allRows.filter(r=>r.dataset.colorCode===col);
  const done=cRows.filter(r=>{
   const pg=Number(r.querySelector('[data-field="per_garment"]')?.value||0);
   const u=(r.querySelector('[data-field="uom"]')?.value||'').trim();
   return pg>0 && u.length>0;
  }).length;
  const btn=elt('button','secondary',`${col.replaceAll('_',' ')} · ${fmtQty(colorQty.get(col))} [${done}/${cRows.length}${done===cRows.length&&cRows.length>0?' ✓':''}]`,bar);
  btn.type='button';
  btn.style.cssText=`padding:5px 10px;min-height:32px;font-size:12px;${activeBomColor===col?'background:#1e3a8a;color:#fff;border-color:#1e3a8a;':''}`;
  btn.addEventListener('click',()=>{activeBomColor=col;renderBomColorBar(readRows('sku-rows'));});
 }
 if(colors.length>1){
  const allBtn=elt('button','secondary','All Colors',bar);
  allBtn.type='button';
  allBtn.style.cssText=`padding:5px 10px;min-height:32px;font-size:12px;${activeBomColor==='__ALL__'?'background:#1e3a8a;color:#fff;':''}`;
  allBtn.addEventListener('click',()=>{activeBomColor='__ALL__';renderBomColorBar(readRows('sku-rows'));});
  if(activeBomColor!=='__ALL__'){
   const copyBtn=elt('button','primary','Copy Rates & Costs to Other Colors →',bar);
   copyBtn.type='button';
   copyBtn.style.cssText='padding:5px 10px;min-height:32px;font-size:12px;';
   copyBtn.addEventListener('click',()=>copyActiveColorRatesToOthers(colors));
  }
 }
 if(hasAnyUnitCost){
  let costText='';
  if(isRFQMode() || totalOrderQty<=1){
   const perPcVal=activeBomColor==='__ALL__'?(activeColorTotalCost/Math.max(1,totalOrderQty)):activeGarmentCostSum;
   costText=`Cost Per Pc: $${perPcVal.toLocaleString('en-US',{minimumFractionDigits:2,maximumFractionDigits:3})}`;
  }else if(activeBomColor==='__ALL__'){
   costText=`Total BOM Material Cost (${totalOrderQty.toLocaleString('en-US')} pcs): $${activeColorTotalCost.toLocaleString('en-US',{minimumFractionDigits:2,maximumFractionDigits:2})}`;
  }else{
   costText=`Cost Per Pc: $${activeGarmentCostSum.toLocaleString('en-US',{minimumFractionDigits:2,maximumFractionDigits:3})} · Color Total (${activeQty.toLocaleString('en-US')} pcs): $${activeColorTotalCost.toLocaleString('en-US',{minimumFractionDigits:2,maximumFractionDigits:2})}`;
  }
  elt('span','bom-cost-summary-pill',costText,bar);
 }
 if(carriedOverFromTPNote){
  elt('div','bom-carryover-note',carriedOverFromTPNote,bar);
 }
}
function renderReconciliationCard(){
 const host=$('multiple-po');
 if(!host)return;
 let box=host.querySelector('.po-reconcile-card');
 if(!reconciliationFlags||!reconciliationFlags.length){if(box)box.remove();return;}
 host.hidden=false;
 if(!box){box=elt('details','techpack-panel po-reconcile-card',undefined,host);box.open=true;}
 box.replaceChildren();
 const blockers=reconciliationFlags.filter(f=>f.severity==='BLOCKER').length;
 const warns=reconciliationFlags.filter(f=>f.severity==='WARN').length;
 const cardTitle=isRFQMode()
  ?`Spec Alerts & Compliance Traps (${reconciliationFlags.length})`
  :`PO vs. Tech Pack Reconciliation Alerts (${reconciliationFlags.length}: ${blockers} blocker, ${warns} warning)`;
 elt('summary','',cardTitle,box);
 const ul=elt('ul','',undefined,box);
 ul.style.cssText='margin:8px 0 0;padding-left:18px;font-size:13px;line-height:1.6;';
 for(const f of reconciliationFlags){
  const li=elt('li','',undefined,ul);
  li.style.marginBottom='8px';
  const badge=f.severity==='BLOCKER'?'STOP BLOCKER':f.severity==='WARN'?'MISSING / CHECK':'NOTE';
  elt('strong','',`[${badge} · ${f.category}] ${f.title}: `,li);
  elt('span','',f.detail,li);
  mountAnomalyResponder(li,{key:`RECON:${f.code}`,code:f.code,severity:f.severity,kind:'RECONCILIATION'});
 }
}
function renderOrderAdjustmentCard(intakeId, poNum, baseQty){
 const resSec=$('result');
 if(!resSec||!intakeId)return;
 let box=resSec.querySelector('.po-adjust-card');
 if(!box){
  box=elt('details','techpack-panel po-adjust-card',undefined,resSec);
  box.open=true;
 }
 box.replaceChildren();
 elt('summary','',`Adjust Quantity (Excess BOM / Partial Cancel) or Create Supplemental PO for ${poNum}`,box);
 const body=elt('div','',undefined,box);
 body.style.cssText='display:grid;gap:10px;padding-top:10px;font-size:13px;';
 const info=elt('p','support',`Baseline saved: ${Number(baseQty||0).toLocaleString('en-US')} pcs (${intakeId}). Increases align to whole cartons; cancellations are blocked below cut/sewn pieces.`,body);
 info.style.margin='0';
 const row1=elt('div','select-grid',undefined,body);
 const modeSel=elt('select','',undefined);
 for(const [v,l] of [['DELTA_INCREASE','Increase Qty (Excess BOM / Buyer Add)'],['DELTA_CANCEL','Partial Cancellation (Cut/Sew Floor Guarded)'],['SUPPLEMENTAL_PO','Create Linked Supplemental PO']])opt(modeSel,v,l);
 const mLbl=elt('label','',undefined,row1);mLbl.textContent='Adjustment Type';mLbl.append(modeSel);

 const qtyInp=input('240','','Pieces (or auto-calc from Excess BOM)');qtyInp.type='number';
 const qLbl=elt('label','',undefined,row1);qLbl.textContent='Qty / Pieces';qLbl.append(qtyInp);

 const ctnInp=input(String(selectedOption>=0&&poOptions[selectedOption]?.details?.pcs_per_carton||24),'','24');ctnInp.type='number';
 const cLbl=elt('label','',undefined,row1);cLbl.textContent='Pcs / Carton (alignment)';cLbl.append(ctnInp);

 const row2=elt('div','select-grid',undefined,body);
 const bomSel=elt('select','',undefined);opt(bomSel,'','None (direct piece qty)');
 for(const m of readRows('bom-rows'))if(m.material_sku)opt(bomSel,m.material_sku,`${m.material_sku} (${m.per_garment||'—'} ${m.uom||''})`);
 const bLbl=elt('label','',undefined,row2);bLbl.textContent='Excess BOM Item (optional)';bLbl.append(bomSel);

 const bomQtyInp=input('','','e.g. 320 (excess fabric/trim qty)');bomQtyInp.type='number';bomQtyInp.step='0.001';
 const bqLbl=elt('label','',undefined,row2);bqLbl.textContent='Excess BOM Qty';bqLbl.append(bomQtyInp);

 const supPOInp=input(`${poNum}-SUP1`,'','Supplemental PO #');
 const sLbl=elt('label','',undefined,row2);sLbl.textContent='Supplemental PO # (if SUP)';sLbl.append(supPOInp);

 const row3=elt('div','select-grid',undefined,body);
 const refInp=input('','','Buyer Email / Amendment Ref (min 3 chars)');
 const rLbl=elt('label','',undefined,row3);rLbl.textContent='Buyer Reference *';rLbl.append(refInp);

 const rsnInp=input('','','Justification / market or BOM reason (min 12 chars)');
 const nLbl=elt('label','',undefined,row3);nLbl.textContent='Reason *';nLbl.append(rsnInp);

 const subBtn=elt('button','primary','Apply Order Adjustment →',body);subBtn.type='button';
 const fb=elt('p','message',undefined,body);
 subBtn.addEventListener('click',async()=>{
  subBtn.disabled=true;
  try{
   const resp=await fetch('/api/v1/order-adjustments',{
    method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({
     intake_id:intakeId,
     mode:modeSel.value,
     delta_qty:Number(qtyInp.value)||0,
     excess_bom_item:bomSel.value,
     excess_bom_qty:Number(bomQtyInp.value)||0,
     pcs_per_carton:Number(ctnInp.value)||24,
     supplemental_po:supPOInp.value.trim(),
     buyer_ref:refInp.value.trim(),
     reason:rsnInp.value.trim()
    })
   });
   const txt=await resp.text();
   if(!resp.ok)throw Error(txt.trim()||`HTTP ${resp.status}`);
   const parsed=JSON.parse(txt);
   fb.textContent=parsed.supplemental_intake
    ?`Created Supplemental PO ${parsed.supplemental_intake.po_number} (${parsed.supplemental_intake.id}) for ${Number(parsed.supplemental_intake.ordered_qty).toLocaleString('en-US')} pcs (dropped ${parsed.dropped_remainder_pcs} rem pcs).`
    :`Recorded ${parsed.kind}: Effective Qty is now ${Number(parsed.effective_qty).toLocaleString('en-US')} pcs (cut/sew floor: ${Number(parsed.floor_protected_qty).toLocaleString('en-US')} pcs).`;
   fb.style.color='#166534';
  }catch(e){
   fb.textContent=e.message;fb.style.color='#b91c1c';
  }finally{subBtn.disabled=false;}
 });
}
function renderWipProgressBar(skus){
 const fill=document.getElementById?.('wip-progress-fill');
 const text=document.getElementById?.('wip-progress-text');
 const resumeBtn=document.getElementById?.('wip-resume-btn');
 if(!fill||!text)return;
 const totalAlerts=reconciliationFlags.length;
 const resolvedAlerts=reconciliationFlags.filter(f=>anomalyResolutions[`RECON:${f.code}`]?.status==='ACCEPTED').length;
 const step1Pct=totalAlerts?Math.round((resolvedAlerts/totalAlerts)*100):100;
 const validSkus=(skus||[]).filter(s=>Number(s.quantity)>0).length;
 const colorQty=getColorQtyMap(skus);
 const colors=Array.from(colorQty.keys());
 const bomRows=Array.from($('bom-rows').querySelectorAll('tr'));
 let colorsDone=0;
 for(const c of colors){
  const cr=bomRows.filter(r=>r.dataset.colorCode===c);
  if(cr.length>0 && cr.every(r=>Number(r.querySelector('[data-field="per_garment"]')?.value||0)>0 && (r.querySelector('[data-field="uom"]')?.value||'').trim().length>0)){
   colorsDone++;
  }
 }
 const step2Pct=colors.length?Math.round((colorsDone/colors.length)*100):0;
 const step3Pct=validSkus>0?100:0;
 const validOB=(preOBHints||[]).filter(o=>String(o.operation_code||'').trim() && Number(o.default_sam)>0).length;
 const step4Pct=validOB>0?100:0;
 const overall=Math.round((step1Pct+step2Pct+step3Pct+step4Pct)/4);
 fill.style.width=`${overall}%`;
 fill.style.background=overall===100?'#16a34a':overall>=50?'#2563eb':'#d97706';
 text.textContent=`WIP Progress: ${overall}% · Step 1 Alerts ${resolvedAlerts}/${totalAlerts} · Step 2 BOM ${colorsDone}/${colors.length} colors · Step 3 Matrix ${validSkus} SKUs · Step 4 Draft OB ${validOB} ops`;
 if(resumeBtn){
  const hasResume=Boolean(lastSavedStep && (lastSavedStep!==activeMod02Step || (lastSavedStep==='2'&&lastSavedColor&&lastSavedColor!==activeBomColor)));
  resumeBtn.hidden=!hasResume;
  if(hasResume){
   const colNote=lastSavedStep==='2'&&lastSavedColor?` (${lastSavedColor.replaceAll('_',' ')})`:'';
   resumeBtn.textContent=`Resume Step ${lastSavedStep}${colNote} →`;
  }
 }
}
function persistDraftOBCache(){
 const activeStyle=($('style-code').value.trim()||poOptions[0]?.style_code||'').toUpperCase();
 if(activeStyle&&typeof window!=='undefined'&&window.localStorage){
  try{window.localStorage.setItem(`agiparel:buyer-review:preob:v1:${activeStyle}`,JSON.stringify(preOBHints));}catch{}
 }
}
function renderPreOBCard(){
 const host=$('multiple-po');
 if(!host)return;
 let box=host.querySelector('.po-preob-card');
 host.hidden=false;
 if(!box){box=elt('details','techpack-panel po-preob-card',undefined,host);box.open=true;}
 box.replaceChildren();
 const isMan=(m)=>/^(HELPER|I-TABLE|CHECKER|GRAVITY_STEAM_PRESS|MANUAL_HELPER|QC_CHECKER)$/i.test(String(m||'').trim());
 let estSAM=0, mcSAM=0, manSAM=0;
 for(const o of (preOBHints||[])){
  const v=Number(o.default_sam)||0;
  estSAM+=v;
  if(isMan(o.machine_type||o.machine_class))manSAM+=v; else mcSAM+=v;
 }
 elt('summary','',`Operations Bulletin (OB) — ${preOBHints.length} ops · ${estSAM.toFixed(2)} Total SAM (Mc ${mcSAM.toFixed(2)} · Man ${manSAM.toFixed(2)})`,box);
 const prof=preview?.ob_spec_profile||null;
 if(prof&&prof.garment_family){
  const parts=[`Family: ${prof.garment_family}`,`Fabric Factor: ${Number(prof.fabric_handling_factor||1).toFixed(2)}× (${prof.fabric_handling_reason||'standard'})`];
  if(prof.bom_component_counts&&prof.bom_component_counts.buttons>0)parts.push(`Buttons: ${prof.bom_component_counts.buttons}`);
  if(prof.belt_loop_count>0)parts.push(`Belt Loops: ${prof.belt_loop_count}${prof.max_numeric_size?` (max sz ${prof.max_numeric_size})`:''}`);
  if(Array.isArray(prof.ctq_quality_points)&&prof.ctq_quality_points.length)parts.push(`CTQ Gates: ${prof.ctq_quality_points.length}`);
  if(Array.isArray(prof.unmapped_features)&&prof.unmapped_features.length)parts.push(`⚠ Unmapped: ${prof.unmapped_features.join(', ')}`);
  const profDiv=elt('div','message',parts.join(' · '),box);
  profDiv.style.cssText='margin:6px 0 8px;padding:7px 10px;background:#f5f3ff;border:1px solid #ddd6fe;border-radius:6px;color:#4c1d95;font-weight:600;font-size:12px;';
 }
 const bar=elt('div','actions',undefined,box);
 bar.style.cssText='margin:8px 0;justify-content:space-between;flex-wrap:wrap;gap:10px;align-items:center;';
 elt('span','message','Edit operations, operator efficiencies (%), hourly/daily targets, machine balancing, RFID stations, and CEO approval in the unified Operations Bulletin.',bar);
 const btnWrap=elt('div','actions',undefined,bar);
 btnWrap.style.cssText='margin:0;gap:8px;';
 const openBtn=elt('button','primary','Open Operation Bulletin ↗',btnWrap);
 openBtn.type='button';
 const obActionMsg=elt('span','message','',bar);
 obActionMsg.style.width='100%';
 openBtn.addEventListener('click',async()=>{
  const activeOpt=selectedOption>=0?poOptions[selectedOption]:poOptions[0];
  const det=activeOpt?.details||{};
  const style=($('style-code').value.trim()||activeOpt?.style_code||'').toUpperCase();
  const po=$('po-number').value.trim()||activeOpt?.po_number||'';
  persistDraftOBCache();
  const sizes=Array.from(new Set((activeOpt?.skus||[]).map(s=>String(s.size||'').trim()).filter(Boolean)));
  const sizeRange=sizes.length>=2?`${sizes[0]}-${sizes[sizes.length-1]}`:(sizes[0]||'');
  const buyer=det.customer||det.buyer||'';
  const refNo=(det.accessories&&(det.accessories.LABEL||det.accessories.BODY_NO))||det.program_no||'';
  const gsmRaw=String(det.fabric_weight_gsm||'').trim();
  const gsmLbl=gsmRaw?(/\b(?:GSM|OZ|G\/M2)\b/i.test(gsmRaw)?gsmRaw:`${gsmRaw} GSM`):'';
  const fabric=[det.fabric_content,gsmLbl].filter(Boolean).join(' · ');
  const desc=det.item_desc||'';
  const totalOrderQty=(activeOpt?.skus||[]).reduce((a,s)=>a+(Number(s.quantity)||0),0);
  const fobPrice=Number(String(det.unit_cost||'').replace(/[^0-9.]/g,''))||0;
  const shipDate=String(det.ex_factory_date||'').trim();
  // Open target tab synchronously inside click gesture so browsers never block it after await fetch()
  let popup=null;
  if(typeof window!=='undefined'&&typeof window.open==='function'){
   popup=window.open('about:blank','_blank');
   if(popup&&popup.document){
    try{popup.document.title='Opening Operation Bulletin…';popup.document.body.innerHTML='<p style="font-family:sans-serif;padding:24px;color:#0f172a;">Saving draft and opening Operation Breakdown Bulletin…</p>';}catch{}
   }
  }
  openBtn.disabled=true;
  openBtn.textContent='Saving & Opening…';
  obActionMsg.textContent='Saving draft to Operation Breakdown Bulletin…';
  let savedID='';
  let saveErr='';
  if(style&&preOBHints.length&&typeof fetch==='function'){
   const bomMatLines=(readRows('bom-rows')||[]).map(m=>{
    const sku=String(m.material_sku||'').trim().toUpperCase();
    const cons=Number(m.per_garment)||0;
    const waste=Number(m.allowance_value);
    const planned=cons>0&&totalOrderQty>0?Math.round(cons*totalOrderQty*100)/100:0;
    if(!sku||planned<=0)return null;
    return {sku_code:sku,label:String(m.description||sku).trim(),uom:String(m.uom||'pcs').trim(),planned_qty:planned,wastage_pct:Number.isFinite(waste)&&waste>=0?waste:3,sample_qty:Math.max(0,Number(m.sample_qty)||0)};
   }).filter(Boolean);
   try{
    const res=await fetch('/api/v1/operation-bulletin',{
     method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},
     body:JSON.stringify({
      action:'save_draft',style_code:style,po_number:po,buyer,ref_no:refNo,size_range:sizeRange,description:desc,fabric,
      shift_minutes:480,target_efficiency_pct:70,
      material_lines:bomMatLines,
      operations:preOBHints.map((o,i)=>({
       section:o.section||'Assembly',
       operation_id:o.operation_code||`OP-${i+1}`,
       description:o.operation_name||o.operation_code||'Operation',
       frequency:Number(o.frequency)||1,
       reader_id:o.reader_id||'',
       machine_type:o.machine_type||o.machine_class||'SNLS',
       skill_grade:o.skill_grade||'B',
       sam:Number(o.default_sam)||0,
       no_of_ws:Number(o.no_of_ws)>0?Number(o.no_of_ws):1,
       track_bundle_alone:typeof o.track_bundle_alone==='boolean'?o.track_bundle_alone:(o.section||'Assembly')!=='Assembly',
       track_bundle_with_bundle:!!o.track_bundle_with_bundle,
       track_single_pc:typeof o.track_single_pc==='boolean'?o.track_single_pc:(o.section||'Assembly')==='Assembly',
       track_validate:typeof o.track_validate==='boolean'?o.track_validate:/^CHECKER$/i.test(String(o.machine_type||'')),
       notes:o.ctq_note||o.source_note||''
      }))
     })
    });
    if(res&&res.ok){
     const data=await res.json().catch(()=>null);
     if(data&&data.bulletin&&data.bulletin.id)savedID=String(data.bulletin.id);
    }else if(res){
     saveErr=`HTTP ${res.status}`;
    }
   }catch(e){saveErr=e?.message||'network error';}
  }
  const qs=new URLSearchParams();
  if(savedID){
   qs.set('id',savedID);
  }else{
   if(style)qs.set('style',style);
   if(po)qs.set('po',po);
   if(buyer)qs.set('buyer',buyer);
   if(refNo)qs.set('ref',refNo);
   if(fabric)qs.set('fabric',fabric);
   if(desc)qs.set('desc',desc);
   if(sizeRange)qs.set('size_range',sizeRange);
  }
  if(totalOrderQty>0)qs.set('order_qty',String(totalOrderQty));
  if(fobPrice>0)qs.set('fob',fobPrice.toFixed(2));
  if(shipDate)qs.set('ship_date',shipDate);
  if(analyzedSources?.po)qs.set('po_doc',analyzedSources.po);
  if(analyzedSources?.bom)qs.set('bom_doc',analyzedSources.bom);
  if(po)qs.set('return_po',po);
  qs.set('return_step','4');
  const url='/operation-bulletin'+(qs.toString()?'?'+qs.toString():'');
  openBtn.disabled=false;
  openBtn.textContent='Open Operation Bulletin ↗';
  if(popup&&!popup.closed){
   try{popup.opener=null;}catch{}
   popup.location.replace(url);
   obActionMsg.textContent=saveErr?`Opened Operation Bulletin (${saveErr}; loaded from local draft).`:'Saved & opened Operation Breakdown Bulletin in a new tab.';
  }else{
   obActionMsg.replaceChildren();
   obActionMsg.appendChild(document.createTextNode('Popup blocked by browser — '));
   const a=elt('a','', 'Open Operation Breakdown Bulletin ↗',obActionMsg);
   a.href=url;a.target='_blank';a.rel='noopener';a.style.fontWeight='700';
   if(typeof window!=='undefined'&&window.location&&typeof window.location.assign==='function'){
    window.location.assign(url);
   }
  }
 });
 // Compact read-only preview (collapsed by default — no duplicate inconsistent Freq/Skill editor)
 const prevDet=elt('details','',undefined,box);
 prevDet.style.cssText='margin-top:8px;padding:8px 10px;background:#fff;border:1px solid #e2e8f0;border-radius:8px;';
 prevDet.open=false;
 elt('summary','',`Preview ${preOBHints.length} extracted operations (read-only — edit in Operations Bulletin ↗)`,prevDet);
 const wrap=elt('div','scroll',undefined,prevDet);
 const tbl=elt('table','po-pivot-table',undefined,wrap);
 const th=elt('thead','',undefined,tbl), hr=elt('tr','',undefined,th);
 for(const h of ['Section','Op ID','Operation','Machine Type','SAM (min)'])elt('th','',h,hr);
 const tb=elt('tbody','',undefined,tbl);
 preOBHints.forEach((o)=>{
  const tr=elt('tr','',undefined,tb);
  elt('td','',o.section||'Assembly',tr);
  elt('td','',o.operation_code||'—',tr);
  elt('td','',o.operation_name||'—',tr);
  elt('td','',o.machine_type||o.machine_class||'SNLS',tr);
  elt('td','',Number(o.default_sam||0).toFixed(2),tr);
 });
}
function renderDrawingsCard(){
 const host=$('multiple-po');
 if(!host)return;
 let box=host.querySelector('.po-drawings-card');
 if(!drawings||!drawings.length){if(box)box.remove();return;}
 host.hidden=false;
 if(!box){
  box=elt('details','techpack-panel po-drawings-card',undefined,host);
  // Start collapsed so images stay out of the way until the user clicks to inspect them
  box.open=false;
 }
 box.replaceChildren();
 elt('summary','',`Tech Pack & product drawings / sketches (${drawings.length}) — click to view / zoom`,box);
 const grid=elt('div','po-drawings-grid',undefined,box);
 drawings.forEach((d,idx)=>{
  const card=elt('figure','po-drawing-item',undefined,grid);
  const img=elt('img','po-drawing-img',undefined,card);
  img.src=d.data_url;img.alt=d.title;img.loading='lazy';
  const cap=elt('figcaption','po-drawing-cap',undefined,card);
  elt('strong','',d.title,cap);
  elt('span','',`${d.source} · Page ${d.page||'?'} · ${d.width}×${d.height}px · Click to enlarge`,cap);
  card.addEventListener('click',()=>openDrawingLightbox(d,idx));
 });
}
function openDrawingLightbox(d,idx=0){
 if(typeof window!=='undefined' && window.AgiparelDrawingsPanel && typeof window.AgiparelDrawingsPanel.openLightbox==='function'){
  window.AgiparelDrawingsPanel.openLightbox(drawings,idx);
  return;
 }
 let modal=document.querySelector?.('.po-drawing-modal');
 if(modal)modal.remove();
 modal=elt('div','po-drawing-modal',undefined,document.body);
 const inner=elt('div','po-drawing-modal-inner',undefined,modal);
 const head=elt('div','po-drawing-modal-head',undefined,inner);
 elt('strong','',`${d.title} (${d.source})`,head);
 const close=elt('button','secondary','Close ×',head);close.type='button';
 close.addEventListener('click',()=>modal.remove());
 const img=elt('img','po-drawing-modal-img',undefined,inner);
 img.src=d.data_url;img.alt=d.title;
 modal.addEventListener('click',e=>{if(e.target===modal)modal.remove()});
}
function renderOrderDetailsCard(details){
 const host=$('multiple-po');
 if(!host)return;
 let box=host.querySelector('.po-details-card');
 if(!details){if(box)box.remove();return;}
 host.hidden=false;
 if(!box){box=elt('details','techpack-panel po-details-card',undefined,host);box.open=true;}
 box.replaceChildren();
 elt('summary','','Commercial, logistics, fabric & packing details from PO',box);
 const grid=elt('div','select-grid',undefined,box);
 const uniqJoin=(...vals)=>{
  const seen=new Set(), out=[];
  for(const raw of vals){
   const s=String(raw||'').trim();
   if(!s)continue;
   const k=s.toUpperCase();
   if(seen.has(k))continue;
   seen.add(k);out.push(s);
  }
  return out.join(' · ');
 };
 const pairs=[
  ['PO / SO #',uniqJoin(details.customer_po_no,details.sales_order_no?`SO# ${details.sales_order_no}`:'')],
  ['Style / Project',uniqJoin(details.buyer_style_no,details.project_no)],
  ['Material / PLM / Program',uniqJoin(details.material_no,details.plm_no,details.program_no)],
  ['Supplier #',details.supplier_no],
  ['Customer / Buyer',uniqJoin(details.customer,details.buyer)],
  ['Vendor / Supplier',uniqJoin(details.vendor_code,details.goods_supplier)],
  ['Origin / Factory',uniqJoin(details.country_of_origin,details.factory_id)],
  ['Season / Dept',uniqJoin(details.dept,details.fineline,details.season,details.season_code)],
  ...(canViewCosts?[['Unit Cost / Retail / Total',uniqJoin(details.unit_cost,details.retail_price,details.total_order_value)]]:[]),
  ['Cases / Destination',uniqJoin(details.total_cases?`${details.total_cases} cases`:'',details.warehouse,details.ship_to)],
  ['Key Dates',uniqJoin(details.ex_factory_date?`Ex-Factory ${details.ex_factory_date}`:'',details.ex_port_date?`Ex-Port ${details.ex_port_date}`:'',details.eta_to_port?`ETA ${details.eta_to_port}`:'',details.in_whse_date?`In-Whse ${details.in_whse_date}`:'',details.mabd?`MABD ${details.mabd}`:'',details.cancel_date?`Cancel ${details.cancel_date}`:'')],
  ['Incoterms / Logistics',uniqJoin(details.incoterms,details.ship_mode,details.port_of_exit,details.port_of_entry)],
  ['Fabric / GSM / HTS',uniqJoin(details.fabric_spec,details.fabric_content,details.fabric_weight_gsm,details.hts_code)]
 ];
 for(const [label,val] of pairs){
  if(!val)continue;
  const wrap=elt('div','',undefined,grid);
  elt('strong','',`${label}: `,wrap);
  elt('span','',val,wrap);
 }
 const acc=details.accessories||{};
 const accList=Object.entries(acc).map(([k,v])=>`${k}: ${v}`);
 const pack=details.packing_rules||[];
 const rulesText=[accList.length?`Accessories: ${accList.join(' | ')}`:'',pack.length?`Packing: ${pack.join(' · ')}`:''].filter(Boolean).join(' — ');
 if(rulesText)elt('p','message',rulesText,box);
}
const SIZE_RANK={XXXS:1,XXS:2,XS:3,S:4,M:5,L:6,XL:7,XXL:8,'2XL':8,XXXL:9,'3XL':9,'4XL':10,'5XL':11,'6XL':12,OS:99};
function sizeSortTuple(raw){
 const u=String(raw||'').trim().toUpperCase();
 if(SIZE_RANK[u])return [0,SIZE_RANK[u],0,u];
 const parts=u.split(/[\/X\-\s]+/).filter(Boolean);
 if(parts.length){
  const n0=Number(parts[0].replace(/[WLRT]+$/,''));
  if(Number.isFinite(n0)&&parts[0].replace(/[WLRT]+$/,'')!==''){
   const p1=parts[1]?parts[1].replace(/[WLRT]+$/,''):'';
   const n1=p1!==''&&Number.isFinite(Number(p1))?Number(p1):0;
   return [1,n0,n1,u];
  }
 }
 return [2,0,0,u];
}
function compareApparelSize(a,b){
 const ta=sizeSortTuple(a), tb=sizeSortTuple(b);
 for(let i=0;i<3;i++)if(ta[i]!==tb[i])return ta[i]-tb[i];
 return ta[3].localeCompare(tb[3]);
}
function parsePackSpec(raw){
 const m=/^\s*(\d{1,4})(?:\s*\/\s*(\d{1,3}))?\s*$/.exec(String(raw||''));
 if(!m)return {pcsPerCtn:0,pcsPerBlister:0};
 return {pcsPerCtn:Number(m[1])||0,pcsPerBlister:Number(m[2])||0};
}
function computeCrossPOBalanceAdvisories(activePO){
 if(!Array.isArray(poOptions)||poOptions.length<2)return [];
 const buckets=new Map();
 for(let idx=0;idx<poOptions.length;idx++){
  const opt=poOptions[idx];
  const edited=idx===selectedOption?{po_number:$('po-number').value.trim(),style_code:$('style-code').value.trim(),skus:readRows('sku-rows')}:(optionEdits.get(idx)||opt);
  const poNum=edited.po_number||opt.po_number;
  const style=edited.style_code||opt.style_code||'';
  const mode=String(opt.details?.packing_mode||'').toUpperCase();
  const defCap=opt.details?.pcs_per_carton||0;
  for(const s of (edited.skus||[])){
   const q=Number(s.quantity)||0;
   if(q<=0)continue;
   const spec=parsePackSpec(s.pack_ratio);
   const cap=spec.pcsPerCtn||defCap;
   if(cap<=0)continue;
   const rem=q%cap;
   if(rem===0)continue;
   const key=`${style.toUpperCase()}|${String(s.color||'').toUpperCase()}|${String(s.size||'').toUpperCase()}|${cap}`;
   if(!buckets.has(key))buckets.set(key,{style,color:s.color,size:s.size,cap,mode,entries:[]});
   buckets.get(key).entries.push({po:poNum,qty:q,rem,need:cap-rem});
  }
 }
 const notes=[];
 for(const b of buckets.values()){
  if(b.entries.length<2)continue;
  const totalQty=b.entries.reduce((s,e)=>s+e.qty,0);
  if(totalQty%b.cap!==0)continue;
  if(activePO&&!b.entries.some(e=>e.po===activePO))continue;
  const totalCtns=totalQty/b.cap;
  const desc=b.entries.map(e=>`PO ${e.po}: ${e.qty.toLocaleString('en-US')} pcs (rem ${e.rem})`).join(' + ');
  let moveHint='';
  if(b.entries.length===2){
   const [a,c]=b.entries;
   const donor=a.rem<=c.rem?a:c;
   const recv=donor===a?c:a;
   if(donor.rem===recv.need){
    moveHint=` Request buyer approval to shift ${donor.rem} pcs from PO ${donor.po} (${(donor.qty-donor.rem).toLocaleString('en-US')} pcs = ${(donor.qty-donor.rem)/b.cap} ctns) → PO ${recv.po} (${(recv.qty+donor.rem).toLocaleString('en-US')} pcs = ${(recv.qty+donor.rem)/b.cap} ctns).`;
   }
  }
  notes.push(`Cross-PO carton balance (${b.style} · ${String(b.color).replaceAll('_',' ')} · Size ${b.size} @ ${b.cap} pcs/ctn): ${desc} = ${totalQty.toLocaleString('en-US')} pcs (${totalCtns.toLocaleString('en-US')} exact cartons combined).${moveHint}`);
 }
 return notes;
}
function formatPackSpec(pcsPerCtn, pcsPerBlister){
 const c=Number(pcsPerCtn)||0, b=Number(pcsPerBlister)||0;
 if(c<=0)return '';
 return b>0?`${c}/${b}`:String(c);
}
function renderSizePivotMatrix(skus, details){
 const host=$('multiple-po');
 if(!host)return;
 let box=host.querySelector('.po-pivot-card');
 if(!skus||!skus.length||!skus.some(s=>s.color&&s.size)){if(box)box.remove();return;}
 host.hidden=false;
 if(!box){box=elt('details','techpack-panel po-pivot-card',undefined,host);box.open=true;}
 const wasEditOpen=Boolean(box.dataset.editFormula==='1');
 const currPO=$('po-number').value.trim();
 if(box.dataset.packModePo!==currPO){delete box.dataset.packMode;box.dataset.packModePo=currPO;}
 const activePackMode=box.dataset.packMode||(details?.packing_mode||'ASSORTED_SIZE').toUpperCase();
 box.replaceChildren();
 elt('summary','','Order size matrix by colorway (matches PO layout — edit quantities & packing formula directly)',box);
 const bar=elt('div','actions',undefined,box);
 bar.style.cssText='margin:6px 0 10px;justify-content:space-between;align-items:center;';
 const modeWrap=elt('label','',undefined,bar);
 modeWrap.style.cssText='display:inline-flex;align-items:center;gap:8px;font-size:12px;font-weight:700;';
 elt('span','','Packing Mode:',modeWrap);
 const modeSel=elt('select','',undefined,modeWrap);
 modeSel.style.cssText='min-height:32px;padding:4px 8px;font-size:12px;';
 for(const [v,lbl] of [['SOLID','Solid Color / Solid Size Cartons'],['ASSORTED_SIZE','Solid Color / Assorted Size Cartons · Solid Polybags'],['ASSORTED_PREPACK','Solid Color / Assorted Prepack Blisters']])opt(modeSel,v,lbl);
 modeSel.value=['SOLID','ASSORTED_SIZE','ASSORTED_PREPACK'].includes(activePackMode)?activePackMode:'ASSORTED_SIZE';
 modeSel.addEventListener('change',()=>{
  box.dataset.packMode=modeSel.value;
  if(details){
   details.packing_mode=modeSel.value;
   details.blister_mode=modeSel.value==='ASSORTED_PREPACK'?'ASSORTED_PREPACK':'SOLID_SIZE';
  }
  renderOrderSummary();
 });
 const toggleEdit=elt('button','secondary',wasEditOpen?'Hide packing formula editor':'Edit packing formula',bar);
 toggleEdit.type='button';
 toggleEdit.addEventListener('click',()=>{
  box.dataset.editFormula=box.dataset.editFormula==='1'?'0':'1';
  renderOrderSummary();
 });

 const sizes=[];
 const byColor=new Map();
 skus.forEach((row,idx)=>{
  if(!row.color||!row.size)return;
  if(!sizes.includes(row.size))sizes.push(row.size);
  const key=row.color;
  if(!byColor.has(key)){
   byColor.set(key,{
    color:row.color,
    material_number:row.material_number||details?.material_no||'',
    buyer_style_no:row.buyer_style_no||details?.buyer_style_no||'',
    unit_cost:row.unit_cost||details?.unit_cost||'',
    cells:new Map()
   });
  }
  byColor.get(key).cells.set(row.size,{row,idx});
 });
 const wrap=elt('div','scroll',undefined,box);
 const tbl=elt('table','po-pivot-table',undefined,wrap);
 const thead=elt('thead','',undefined,tbl), hr=elt('tr','',undefined,thead);
 elt('th','','Material #',hr);
 elt('th','','Colorway',hr);
 elt('th','','Buyer Style #',hr);
 const gcd=(a,b)=>{a=Math.abs(a);b=Math.abs(b);while(b){const t=b;b=a%b;a=t;}return a;};
 for(const sz of sizes){
  elt('th','',`Size ${sz}`,hr);
 }
 elt('th','','Total Units',hr);
 elt('th','','Cartons & Pack Groups',hr);
 if(canViewCosts){
  elt('th','','Unit Cost',hr);
  elt('th','','Line Total',hr);
 }
 const tbody=elt('tbody','',undefined,tbl);
 let boxCursor=1, grandCartons=0;
 const inconsistencies=[];
 const recipeLines=[];
 const editorRows=[];

 for(const g of byColor.values()){
  const tr=elt('tr','',undefined,tbody);
  elt('td','',g.material_number||'—',tr);
  const colorLabel=g.color.replaceAll('_',' ');
  elt('td','',colorLabel,tr);
  elt('td','',g.buyer_style_no||$('style-code').value||'—',tr);

  // Partition sizes within this colorway by their pack_ratio (e.g. "24/2" vs "48/2")
  const packGroups=new Map();
  let rowUnits=0;
  for(const sz of sizes){
   const entry=g.cells.get(sz);
   if(!entry)continue;
   const q=Number(entry.row.quantity)||0;
   if(q>0)rowUnits+=q;
   const rawSpec=(entry.row.pack_ratio||'').trim();
   const gKey=rawSpec||'DEFAULT';
   if(!packGroups.has(gKey))packGroups.set(gKey,{key:gKey,spec:parsePackSpec(rawSpec),entries:[]});
   packGroups.get(gKey).entries.push({sz,entry,q});
  }

  const cellMeta=new Map();
  const groupSummaries=[];
  let rowCartons=0;
  if(modeSel.value==='SOLID'){
   const solidEntries=Array.from(g.cells.entries())
    .map(([sz,entry])=>({sz,entry,q:Number(entry.row.quantity)||0,spec:parsePackSpec(entry.row.pack_ratio)}))
    .filter(x=>x.q>0)
    .sort((a,b)=>compareApparelSize(a.sz,b.sz));
   for(const x of solidEntries){
    const cap=x.spec.pcsPerCtn>0?x.spec.pcsPerCtn:(details?.pcs_per_carton||0);
    const blister=x.spec.pcsPerBlister>0?x.spec.pcsPerBlister:(details?.pcs_per_blister||0);
    if(cap<=0)continue;
    if(blister>0 && cap%blister!==0){
     inconsistencies.push(`${colorLabel} Size ${x.sz}: ${cap} pcs/ctn is not divisible by ${blister} pcs/polybag.`);
    }
    const blistersPerCtn=blister>0&&cap%blister===0?(cap/blister):0;
    const full=Math.floor(x.q/cap), rem=x.q%cap;
    const ctns=full+(rem>0?1:0);
    const startB=boxCursor, endB=boxCursor+ctns-1;
    boxCursor=endB+1;
    rowCartons+=ctns;
    const bagsTotal=blister>0?(x.q/blister):0;
    if(rem>0){
     inconsistencies.push(`${colorLabel} Size ${x.sz} (Solid Carton): ${x.q.toLocaleString()} pcs = ${full} full ctns of ${cap} + ${rem} leftover pcs (partial carton or buyer qty adjustment required).`);
    }
    if(blister>0 && x.q%blister!==0){
     inconsistencies.push(`${colorLabel} Size ${x.sz}: ${x.q} pcs is not divisible by ${blister} pcs/polybag.`);
    }
    const sub=rem>0?`${full} full + ${rem}/${cap} rem!`:`${full} solid ctns (${blistersPerCtn?`${blistersPerCtn}×${blister}p`:`${cap}p`})`;
    cellMeta.set(x.sz,{sub,err:rem>0||(blister>0&&x.q%blister!==0)});
    groupSummaries.push(`Size ${x.sz}: ${ctns.toLocaleString()} ctns @ ${cap}/ctn (${startB}–${endB})`);
    recipeLines.push(`${colorLabel} Size ${x.sz} · Boxes ${startB.toLocaleString('en-US')}–${endB.toLocaleString('en-US')} (${ctns.toLocaleString('en-US')} solid ctns @ ${cap} pcs/ctn${rem>0?`, incl. 1 partial ctn of ${rem} pcs`:''}${blister>0?` · ${Math.ceil(bagsTotal).toLocaleString('en-US')} polybags of ${blister} pcs`:''})`);
    editorRows.push({
     colorLabel, sz:x.sz, qty:x.q, idx:x.entry.idx,
     pcsPerCtn:cap, pcsPerBlister:blister,
     bagsDisplay:blister>0?`${blistersPerCtn} polybags × ${blister} pcs/ctn`:'—',
     pcsDisplay:rem>0?`${full}×${cap} + ${rem} rem`:`${cap} / ${cap} pcs (solid)`,
     err:rem>0
    });
   }
  }else for(const pg of packGroups.values()){
   const pos=pg.entries.filter(x=>x.q>0);
   if(!pos.length)continue;
   const groupUnits=pos.reduce((s,x)=>s+x.q,0);
   const gVal=pos.reduce((acc,x)=>gcd(acc,x.q),0);
   const baseSum=gVal>0?Math.round(groupUnits/gVal):0;
   const cap=pg.spec.pcsPerCtn>0?pg.spec.pcsPerCtn:(details?.pcs_per_carton||baseSum);
   const blister=pg.spec.pcsPerBlister>0?pg.spec.pcsPerBlister:(details?.pcs_per_blister||0);

   if(blister>0 && cap>0 && cap%blister!==0){
    inconsistencies.push(`${colorLabel} (${cap} pcs/ctn, ${blister} pcs/polybag/blister): ${cap} pcs/ctn is not divisible by ${blister} pcs per polybag/blister.`);
   }

   const scalesExact=cap>0 && baseSum>0 && (cap%baseSum===0) && (groupUnits%cap===0) &&
    pos.every(x=>gVal>0 && x.q%gVal===0 && ((x.q/gVal)*(cap/baseSum))%1===0);

   if(scalesExact){
    const mult=cap/baseSum;
    const ctns=groupUnits/cap;
    rowCartons+=ctns;
    const startB=boxCursor, endB=boxCursor+ctns-1;
    boxCursor=endB+1;
    const isAssortedBlister=modeSel.value==='ASSORTED_PREPACK';
    let effBlister=blister;
    if(isAssortedBlister && baseSum>0 && cap>0 && cap%baseSum===0){
     if(effBlister<=0 || (effBlister<baseSum && effBlister*baseSum===cap)){
      effBlister=baseSum;
     }
    }
    const blistersPerCtn=effBlister>0&&cap%effBlister===0?(cap/effBlister):0;
    groupSummaries.push(`${ctns.toLocaleString('en-US')} ctns @ ${cap} pcs/ctn (${startB.toLocaleString('en-US')}–${endB.toLocaleString('en-US')})`);
    const terms=[];
    for(const x of pos){
     const pcsInCtn=(x.q/gVal)*mult;
     let bagErr=false, sub='', bagsDisplay='—';
     if(isAssortedBlister && effBlister>0 && blistersPerCtn>0){
      bagErr=pcsInCtn%blistersPerCtn!==0;
      const perBlister=pcsInCtn/blistersPerCtn;
      if(bagErr){
       inconsistencies.push(`${colorLabel} Size ${x.sz}: ${pcsInCtn} pcs/ctn cannot split evenly across ${blistersPerCtn} assorted prepack blisters.`);
      }
      sub=bagErr?`${pcsInCtn}/${cap} pcs (uneven blister!)`:`${perBlister}/blister (${pcsInCtn}/${cap} ctn)`;
      bagsDisplay=bagErr?'Uneven prepack':`${perBlister} pc × ${blistersPerCtn} prepacks`;
      terms.push(`${perBlister}/blister (Size ${x.sz})`);
     }else{
      bagErr=effBlister>0 && pcsInCtn%effBlister!==0;
      const bagsCount=(effBlister>0 && !bagErr)?(pcsInCtn/effBlister):0;
      if(bagErr){
       inconsistencies.push(`${colorLabel} Size ${x.sz}: ${pcsInCtn} pcs/ctn is not divisible by ${effBlister} pcs per polybag/blister.`);
      }
      sub=effBlister>0
       ?(bagErr?`${pcsInCtn}/${cap} pcs (≠${effBlister}p bag!)`:`${bagsCount}×${effBlister} pcs (${pcsInCtn}/${cap})`)
       :`${pcsInCtn}/${cap} pcs/ctn`;
      bagsDisplay=effBlister>0?(bagErr?'Invalid':`${bagsCount} polybags × ${effBlister} pcs`):'—';
      terms.push(effBlister>0&&!bagErr?`${bagsCount}×${effBlister} pcs (Size ${x.sz})`:`${pcsInCtn} pcs (Size ${x.sz})`);
     }
     cellMeta.set(x.sz,{sub,err:bagErr});
     editorRows.push({
      colorLabel, sz:x.sz, qty:x.q, idx:x.entry.idx,
      pcsPerCtn:cap, pcsPerBlister:effBlister,
      bagsDisplay,
      pcsDisplay:`${pcsInCtn} / ${cap} pcs`,
      err:bagErr
     });
    }
    const totalBags=effBlister>0&&blistersPerCtn>0?(ctns*blistersPerCtn):0;
    const bagNote=blistersPerCtn>0
     ?(isAssortedBlister?` · ${blistersPerCtn} assorted prepack blisters × ${effBlister} pcs (${totalBags.toLocaleString('en-US')} total blisters)`:` · ${blistersPerCtn} polybags × ${effBlister} pcs (${totalBags.toLocaleString('en-US')} total polybags/RFID stickers)`)
     :'';
    recipeLines.push(`${colorLabel} · Boxes ${startB.toLocaleString('en-US')}–${endB.toLocaleString('en-US')} (${ctns.toLocaleString('en-US')} ctns): ${terms.join(' + ')} = ${cap} pcs/ctn${bagNote}`);
   }else if(cap>0){
    inconsistencies.push(`${colorLabel} (${cap} pcs/ctn): ${groupUnits.toLocaleString()} pcs across ${pos.length} size(s) (ratio sum ${baseSum}) cannot form exact ${cap} pcs/ctn cartons.`);
    let solidSum=0;
    for(const x of pos){
     const sc=Math.ceil(x.q/cap);
     solidSum+=sc;
     if(x.q%cap!==0)inconsistencies.push(`${colorLabel} Size ${x.sz}: ${x.q} pcs leaves remainder ${x.q%cap} pcs at ${cap} pcs/ctn.`);
     cellMeta.set(x.sz,{sub:`${sc.toLocaleString()} ctns (${cap}/ctn)`,err:true});
     editorRows.push({
      colorLabel, sz:x.sz, qty:x.q, idx:x.entry.idx,
      pcsPerCtn:cap, pcsPerBlister:blister,
      bagsDisplay:'Uneven ratio', pcsDisplay:`${sc} solid ctns`, err:true
     });
    }
    rowCartons+=solidSum;
    const startB=boxCursor, endB=boxCursor+solidSum-1;
    boxCursor=endB+1;
    groupSummaries.push(`${solidSum.toLocaleString('en-US')} ctns (uneven) [${startB.toLocaleString('en-US')}–${endB.toLocaleString('en-US')}]`);
   }
  }
  grandCartons+=rowCartons;

  for(const sz of sizes){
   const td=elt('td','',undefined,tr);
   const entry=g.cells.get(sz);
   if(!entry){td.textContent='—';continue;}
   const inp=elt('input','pivot-qty-input',undefined,td);
   inp.type='number';inp.min='1';inp.max='100000000';inp.value=String(entry.row.quantity??'');
   inp.addEventListener('change',()=>{
    const targetRow=$('sku-rows').querySelectorAll('tr')[entry.idx];
    const qField=targetRow?.querySelector('[data-field="quantity"]');
    if(qField){qField.value=inp.value.trim();renderOrderSummary(true);}
   });
   const meta=cellMeta.get(sz);
   if(meta){
    const sm=elt('small','pivot-sub',meta.sub,td);
    if(meta.err){sm.style.color='#b91c1c';sm.style.fontWeight='700';}
   }
  }
  elt('td','pivot-total',rowUnits.toLocaleString('en-US'),tr);
  const ctnTd=elt('td','',undefined,tr);
  if(rowCartons>0){
   elt('div','pivot-total',`${rowCartons.toLocaleString('en-US')} ctns`,ctnTd);
   for(const line of groupSummaries)elt('small','pivot-sub',line,ctnTd);
  }else{
   ctnTd.textContent=details?.total_cases||'—';
  }
  if(canViewCosts){
   elt('td','',g.unit_cost||'—',tr);
   const numericCost=Number(String(g.unit_cost||'').replace(/[^0-9.]/g,''));
   elt('td','pivot-total',numericCost>0?`$${(rowUnits*numericCost).toLocaleString('en-US',{minimumFractionDigits:2,maximumFractionDigits:2})}`:(details?.total_order_value||'—'),tr);
  }
 }

 // Plain-English Carton Recipe Breakdown (matches factory packing spec)
 if(recipeLines.length){
  const recBox=elt('div','',undefined,box);
  recBox.style.cssText='margin-top:12px;padding:10px 14px;background:#f8fafc;border:1px solid #cbd5e1;border-radius:8px;font-size:12px;line-height:1.65;color:#1e293b;';
  elt('strong','',`Carton Packing Breakdown (${grandCartons.toLocaleString('en-US')} total cartons):`,recBox);
  const ul=elt('ul','',undefined,recBox);
  ul.style.cssText='margin:6px 0 0;padding-left:18px;';
  for(const rl of recipeLines)elt('li','',rl,ul);
 }

 // Clear, labeled Packing Formula Editor (shown when "Edit packing formula" is toggled)
 if(wasEditOpen && editorRows.length){
  const edWrap=elt('div','scroll',undefined,box);
  edWrap.style.cssText='margin-top:12px;padding:12px;background:#fff;border:1px solid #93c5fd;border-radius:8px;';
  elt('strong','','Packing Formula Editor (edit Pcs / Carton or Pcs / Polybag/Blister for any size — sizes with identical values share a carton)',edWrap);
  const edTbl=elt('table','po-pivot-table',undefined,edWrap);
  edTbl.style.marginTop='8px';
  const edHead=elt('thead','',undefined,edTbl), ehr=elt('tr','',undefined,edHead);
  for(const h of ['Colorway','Size','Order Qty','Pcs / Carton','Pcs / Polybag/Blister','Polybag/Blisters per Ctn','Pcs per Ctn']){
   elt('th','',h,ehr);
  }
  const edBody=elt('tbody','',undefined,edTbl);
  for(const er of editorRows){
   const etr=elt('tr','',undefined,edBody);
   elt('td','',er.colorLabel,etr);
   elt('td','',er.sz,etr);
   elt('td','',er.qty.toLocaleString('en-US'),etr);

   const cTd=elt('td','',undefined,etr);
   const cInp=elt('input','pivot-qty-input',undefined,cTd);
   cInp.type='number';cInp.min='1';cInp.max='10000';cInp.value=er.pcsPerCtn?String(er.pcsPerCtn):'';
   cInp.placeholder='e.g. 24';

   const bTd=elt('td','',undefined,etr);
   const bInp=elt('input','pivot-qty-input',undefined,bTd);
   bInp.type='number';bInp.min='0';bInp.max='1000';bInp.value=er.pcsPerBlister?String(er.pcsPerBlister):'';
   bInp.placeholder='e.g. 1 or 2';

   const onFormulaChange=()=>{
    const targetRow=$('sku-rows').querySelectorAll('tr')[er.idx];
    if(targetRow){
     targetRow.dataset.packRatio=formatPackSpec(cInp.value, bInp.value);
     renderOrderSummary(true);
    }
   };
   cInp.addEventListener('change',onFormulaChange);
   bInp.addEventListener('change',onFormulaChange);

   const bagsTd=elt('td','',er.bagsDisplay,etr);
   const pcsTd=elt('td','',er.pcsDisplay,etr);
   if(er.err){bagsTd.style.color='#b91c1c';bagsTd.style.fontWeight='700';pcsTd.style.color='#b91c1c';}
  }
 }

 const declaredCases=Number(String(details?.total_cases||'').replace(/[^0-9]/g,''))||0;
 if(declaredCases>0 && grandCartons>0 && grandCartons!==declaredCases){
  inconsistencies.push(`PO printed Total Cases is ${declaredCases.toLocaleString()}, but current packing formula computes ${grandCartons.toLocaleString()} cartons (delta ${grandCartons>declaredCases?'+':''}${grandCartons-declaredCases}).`);
 }
 const crossPOAdvisories=computeCrossPOBalanceAdvisories($('po-number').value.trim());
 if(crossPOAdvisories.length){
  const adv=elt('div','',undefined,box);
  adv.style.cssText='margin-top:12px;border:1px solid #0284c7;background:#f0f9ff;color:#0c4a6e;padding:11px 14px;border-radius:9px;font-size:12px;line-height:1.6;';
  elt('strong','',`Cross-PO Remainder Rebalance Opportunity (${crossPOAdvisories.length}):`,adv);
  const ul=elt('ul','',undefined,adv);
  ul.style.cssText='margin:6px 0 0;padding-left:18px;';
  for(const msg of crossPOAdvisories)elt('li','',msg,ul);
 }
 if(inconsistencies.length){
  const flag=elt('div','issues',undefined,box);
  flag.setAttribute('role','alert');
  flag.style.cssText='margin-top:12px;border:2px solid #dc2626;background:#fef2f2;color:#991b1b;padding:12px 14px;border-radius:9px;';
  elt('strong','',`🚩 Packing Formula Inconsistency (${inconsistencies.length} issue${inconsistencies.length===1?'':'s'}):`,flag);
  const ul=elt('ul','',undefined,flag);
  ul.style.cssText='margin:6px 0 0;padding-left:18px;';
  inconsistencies.forEach((msg,idx)=>{
   const li=elt('li','',msg,ul);
   li.style.marginBottom='6px';
   mountAnomalyResponder(li,{key:`PACK:${idx}:${msg.slice(0,48)}`,code:'PACKING_INCONSISTENCY',severity:'BLOCKER',kind:'PACKING'});
  });
 }
}
function renderTechPackHints(){
 const box=$('techpack-workbench'), list=$('techpack-candidates');list.replaceChildren();
 const coverage=preview?.techpack_bom_coverage||{};
 const poHints=(selectedOption>=0&&poOptions[selectedOption]?.po_materials)||[];
 const allHints=[...poHints,...techHints];
 box.hidden=!allHints.length && !coverage.bom_pages;
 if(box.hidden)return;
 // Always stay collapsed by default to eliminate visual clutter; user expands via button-styled header
 box.open=false;
 const total=Number(coverage.material_rows||techHints.length)+poHints.length;
 const cntEl=optEl('tp-workbench-count');
 if(cntEl)cntEl.textContent=`(${total} items)`;
 const pillEl=optEl('tp-workbench-pill');
 if(pillEl)pillEl.textContent='▸ Show Details';
 $('techpack-summary').textContent=`Recognized ${total} candidate component(s) (${poHints.length} from PO, ${techHints.length} from Tech Pack across ${coverage.bom_pages||0} BOM page(s)). 0 verified per-garment rates were imported from these PDF suggestions. Every candidate requires human review.`;
 for(const hint of allHints){
  const item=elt('article','tech-candidate',undefined,list);
  const heading=elt('div','tech-candidate-heading',undefined,item);
  elt('strong','',hint.component,heading);
  elt('span','tech-state',hint.quantity_state==='ZERO_UNVERIFIED'?'Zero is not usage':'Rate unverified',heading);
  const parts=elt('div','tech-parts',undefined,item);
  const roleLabel=hint.section?.startsWith('PO ')?'PO File':'Tech Pack';
  elt('span','',`${hint.category} · ${hint.section} · ${roleLabel} Page ${hint.page||'?'}`,parts);
  elt('p','tech-material',hint.material_label,item);
  const refMeta=[hint.reference_no?`Ref: ${hint.reference_no}`:'',hint.colorways?`Colorways: ${hint.colorways}`:''].filter(Boolean).join(' · ');
  if(refMeta)elt('p','tech-raw',refMeta,item);
  elt('p','tech-raw',`Document Quantity: ${hint.raw_quantity||'not shown'} · Suggested code: ${hint.suggested_code||'needs identification'}`,item);
  elt('p','tech-explain',hint.hint,item);
  const controls=elt('div','tech-actions',undefined,item);
  const link=elt('a','quiet',`Open ${roleLabel} Page ${hint.page||hint.source_ordinal} ↗`,controls);
  const docId=hint.section?.startsWith('PO ')?$('po-source').value:$('bom-source').value;
  link.href=`/documents?document=${encodeURIComponent(docId)}&segment=${hint.source_ordinal}`;
  link.target='_blank';link.rel='noopener';
  const use=elt('button','secondary','Review as BOM line +',controls);use.type='button';
  use.addEventListener('click',()=>{
    const tr=makeRow('material',{material_sku:hint.suggested_code,category:hint.category,description:hint.material_label||hint.component||'',supplier_name:'',per_garment:'',uom:'',source_ordinal:hint.source_ordinal});
    use.disabled=true;use.textContent='Added for review';renderOrderSummary();
    tr.querySelector('[data-field="per_garment"]').focus();
    tr.scrollIntoView({behavior:'smooth',block:'center'});
    report('stage-message','BOM suggestion added for REVIEW. Enter a verified per-garment usage rate and unit; remove inapplicable materials. Nothing is approved.');
  });
 }
}
function sourceExcerpts(src,target,title){$(target).replaceChildren();$(title).textContent=src.filename;const segments=src.segments||[];for(const s of segments.slice(0,35)){const row=elt('div','source-row',undefined,$(target)),lnk=elt('a','',`Page/Row #${s.ordinal}`,row);lnk.href=`/documents?document=${encodeURIComponent(src.id)}&segment=${s.ordinal}`;lnk.target='_blank';lnk.rel='noopener';elt('span','',` · ${s.kind} · `,row);const pre=elt('pre','',s.content.slice(0,360)+(s.content.length>360?'…':''),row)}if(segments.length>35)elt('p','',`Showing 35 of ${segments.length} snippets. Open the document to search the rest.`,$(target))}
function optEl(id){return typeof document.querySelector==='function'?document.querySelector('#'+id):null;}
function isRFQMode(){return Boolean(optEl('mode-rfq')?.checked);}
function setChooseDropdownOpen(open){
 const dd=optEl('choose-dropdown'),btn=optEl('choose-files-btn'),caret=optEl('choose-caret');
 if(dd)dd.hidden=!open;
 if(btn)btn.setAttribute('aria-expanded',String(Boolean(open)));
 if(caret)caret.textContent=open?'▴':'▾';
 if(!open && analyzedSources && !$('review')?.hidden){
  const loadedIsRFQ=analyzedSources.po===analyzedSources.bom;
  if(loadedIsRFQ && optEl('mode-rfq'))optEl('mode-rfq').checked=true;
  if(!loadedIsRFQ && optEl('mode-po'))optEl('mode-po').checked=true;
  if(!loadedIsRFQ)$('po-source').value=analyzedSources.po;
  syncScopedBOMOptions(loadedIsRFQ?'':analyzedSources.po,loadedIsRFQ);
  $('bom-source').value=analyzedSources.bom;
  const poWrap=optEl('po-source-wrap');if(poWrap)poWrap.hidden=loadedIsRFQ;
  const rfqOpt=optEl('mode-rfq-opt'),poOpt=optEl('mode-po-opt');
  if(rfqOpt)rfqOpt.className='mod02-mode-opt'+(loadedIsRFQ?' is-selected':'');
  if(poOpt)poOpt.className='mod02-mode-opt'+(!loadedIsRFQ?' is-selected':'');
  const wf1=optEl('wf-pill-1'),wf3=optEl('wf-pill-3');
  if(wf1)wf1.className='wf-pill'+(loadedIsRFQ?' is-active':'');
  if(wf3)wf3.className='wf-pill'+(!loadedIsRFQ?' is-active':'');
 }
}
function syncIntakeModeUI(opts={}){
 const rfq=isRFQMode();
 const poWrap=optEl('po-source-wrap');
 if(poWrap)poWrap.hidden=rfq;
 const rfqOpt=optEl('mode-rfq-opt'),poOpt=optEl('mode-po-opt');
 if(rfqOpt)rfqOpt.className='mod02-mode-opt'+(rfq?' is-selected':'');
 if(poOpt)poOpt.className='mod02-mode-opt'+(!rfq?' is-selected':'');
 const wf1=optEl('wf-pill-1'),wf3=optEl('wf-pill-3');
 if(wf1)wf1.className='wf-pill'+(rfq?' is-active':'');
 if(wf3)wf3.className='wf-pill'+(!rfq?' is-active':'');
 if(rfq && sources.length){
  syncScopedBOMOptions('', true);
  if(opts.resetForPick){
   $('bom-source').value='';
  } else {
   const tp=sources.find(x=>extractFileStyleAndRole(x.filename).role==='TECH_PACK')||sources[0];
   if(tp && !$('bom-source').value)$('bom-source').value=tp.id;
  }
 } else if(!rfq && sources.length){
  if(opts.resetForPick){
   $('po-source').value='';
   syncScopedBOMOptions('', true);
   $('bom-source').value='';
  } else {
   const anchorPOs=sources.filter(x=>extractFileStyleAndRole(x.filename).role==='ANCHOR_PO');
   if(!$('po-source').value && anchorPOs[0])$('po-source').value=anchorPOs[0].id;
   syncScopedBOMOptions($('po-source').value, false);
  }
 }
 if(!opts.resetForPick)applyMod02Step(activeMod02Step);
}
if(optEl('choose-files-btn')){
 optEl('choose-files-btn').addEventListener('click',e=>{
  e.stopPropagation();
  const dd=optEl('choose-dropdown');
  setChooseDropdownOpen(Boolean(dd?.hidden));
 });
}
if(optEl('choose-dropdown')){
 optEl('choose-dropdown').addEventListener('click',e=>e.stopPropagation());
}
if(typeof document.addEventListener==='function'){
 document.addEventListener('click',()=>{
  const dd=optEl('choose-dropdown');
  if(dd && !dd.hidden)setChooseDropdownOpen(false);
 });
 document.addEventListener('keydown',e=>{
  if(e.key==='Escape'){
   const dd=optEl('choose-dropdown');
   if(dd && !dd.hidden)setChooseDropdownOpen(false);
  }
 });
}
const bindWfPill=(id,radioId)=>{
 const pill=optEl(id);
 if(!pill)return;
 const activate=e=>{
  if(e && typeof e.stopPropagation==='function')e.stopPropagation();
  const r=optEl(radioId);
  const switching=Boolean(r && !r.checked);
  if(r)r.checked=true;
  syncIntakeModeUI({resetForPick:switching});
  setChooseDropdownOpen(true);
 };
 pill.addEventListener('click',activate);
 pill.addEventListener('keydown',e=>{if(e.key==='Enter'||e.key===' '){e.preventDefault();activate(e);}});
};
bindWfPill('wf-pill-1','mode-rfq');
bindWfPill('wf-pill-3','mode-po');
for(const navId of ['wf-link-costing','wf-link-ob']){
 const el=optEl(navId);
 if(el)el.addEventListener('click',()=>{
  const st=($('style-code')?.value||'').trim().toUpperCase();
  const po=($('po-number')?.value||'').trim();
  if(navId==='wf-link-costing' && st)el.href=`/costing?style=${encodeURIComponent(st)}`;
  if(navId==='wf-link-ob' && st)el.href=`/operation-bulletin?style=${encodeURIComponent(st)}${po?'&po='+encodeURIComponent(po):''}`;
  void flushWorkDraftBeforeSwitch();
 });
}
if(optEl('mode-po'))optEl('mode-po').addEventListener('change',()=>{
 syncIntakeModeUI({resetForPick:true});
 setChooseDropdownOpen(true);
});
if(optEl('mode-rfq'))optEl('mode-rfq').addEventListener('change',()=>{
 syncIntakeModeUI({resetForPick:true});
 setChooseDropdownOpen(true);
});
syncIntakeModeUI();
async function analyze(){
 const rfq=isRFQMode();
 const po=rfq?($('bom-source').value||''):$('po-source').value,bom=$('bom-source').value;
 if(rfq&&!bom){report('load-message','Choose the buyer Tech Pack to assess.',true);return}
 if(!rfq&&(!po||!bom)){report('load-message','Choose both files. If one file contains both, select it twice.',true);return}
 const epoch=++analysisEpoch;
 preview=null;analyzedSources=null;$('review').hidden=true;$('result').hidden=true;
 report('load-message',rfq?'Reading Tech Pack details…':'Reading source evidence…');$('analyze').disabled=true;
 try{
  let reviewUrl=`/api/v1/buyer-review?po_document_id=${encodeURIComponent(po)}&bom_document_id=${encodeURIComponent(bom)}`;
  if(rfq)reviewUrl+='&mode=rfq';
  const out=await api(reviewUrl);
  if(epoch!==analysisEpoch||(!rfq&&$('po-source').value!==po)||$('bom-source').value!==bom)return;
  preview=out;analyzedSources={po,bom};canViewCosts=true;poOptions=out.po_options||[];
  materials=out.materials||[];techHints=out.techpack_material_hints||[];reconciliationFlags=out.reconciliation_flags||[];preOBHints=out.pre_ob_hints||[];drawings=out.drawings||[];existingDrafts=out.existing_drafts||[];supplierBySKU=out.supplier_by_sku||{};sharedWorkDrafts=out.shared_work_drafts||{};techpackInquiryDraft=out.techpack_inquiry_draft||null;
  if($('stage'))$('stage').textContent='Save Draft & Send to Costing →';
  applyCostVisibility();
  if(Array.isArray(out.suppliers)&&typeof document.createElement==='function'){
   let dl=document.querySelector?.('#ag-supplier-list');
   if(!dl&&$('review')){dl=elt('datalist','',undefined,$('review'));dl.id='ag-supplier-list';}
   if(dl){dl.replaceChildren();for(const sp of out.suppliers)opt(dl,sp,sp);}
  }
  setOptions();renderTechPackHints();
  sourceExcerpts(out.po_source,'po-evidence','po-evidence-title');
  sourceExcerpts(out.bom_source,'bom-evidence','bom-evidence-title');
  $('review').hidden=false;
  const dockEl=optEl('floating-wip-bar');if(dockEl)dockEl.hidden=false;
  const covParts=[];
  if(existingDrafts.length)covParts.push(`${existingDrafts.length} saved colleague draft(s) on file`);
  if(techHints.length)covParts.push(`${techHints.length} material item(s) in Step 2 · Cloth & Trims`);
  $('coverage').hidden=!covParts.length;
  $('coverage').textContent=covParts.join(' · ');
  const actionableIssues=(out.issues||[]).filter(msg=>!/^Structured Prepack PO\b/i.test(msg)&&!/^Tech Pack Inquiry\b/i.test(msg)&&!/tech-pack BOM row\(s\) were recognized as evidence only/i.test(msg));
  $('issues').hidden=!actionableIssues.length;
  if(actionableIssues.length)$('issues').textContent=actionableIssues.join(' · ');
  const activeStyle=($('style-code').value.trim()||poOptions[0]?.style_code||'').toUpperCase();
  if(activeStyle&&preOBHints.length&&typeof window!=='undefined'&&window.localStorage){
   try{window.localStorage.setItem(`agiparel:buyer-review:preob:v1:${activeStyle}`,JSON.stringify(preOBHints));}catch{}
  }
  saveLastSelection({mode:rfq?'rfq':'po',po_document_id:po,bom_document_id:bom,po_number:$('po-number').value.trim()||poOptions[0]?.po_number||''});
  report('load-message','');
  // Update active file pill & close dropdown so the review workspace stays in focus
  const chooseMeta=optEl('choose-summary-meta');
  if(chooseMeta){
   const poName=out.po_source?.filename||'';
   const bomName=out.bom_source?.filename||'';
   const fileLabel=poName&&bomName&&poName!==bomName?`${poName} + ${bomName}`:(bomName||poName);
   chooseMeta.textContent=fileLabel?`${isRFQMode()?'Tech Pack Only':'Tech Pack + PO'} · ${fileLabel}`:'';
   chooseMeta.hidden=!fileLabel;
  }
  setChooseDropdownOpen(false);
 }catch(err){if(epoch===analysisEpoch)report('load-message',err.message,true)}
 finally{if(epoch===analysisEpoch)$('analyze').disabled=false}
}
function readRows(id){return Array.from($(id).querySelectorAll('tr')).map(tr=>{const d={};for(const node of tr.querySelectorAll('[data-field]')){let value=node.value;if(typeof value==='string')value=value.trim();if(node.dataset.field==='quantity'||node.dataset.field==='source_ordinal')value=value===''?null:Number(value);d[node.dataset.field]=value}if(tr.dataset.kind==='sku'){if(tr.dataset.materialNumber)d.material_number=tr.dataset.materialNumber;if(tr.dataset.buyerStyleNo)d.buyer_style_no=tr.dataset.buyerStyleNo;if(tr.dataset.packRatio)d.pack_ratio=tr.dataset.packRatio;if(tr.dataset.blisterRatio)d.blister_ratio=Number(tr.dataset.blisterRatio)||0;if(tr.dataset.unitCost)d.unit_cost=tr.dataset.unitCost;}if(tr.dataset.kind==='material'){if(tr.dataset.styleCode)d.style_code=tr.dataset.styleCode;if(tr.dataset.colorCode)d.color_code=tr.dataset.colorCode;if(tr.dataset.costSource)d.cost_source=tr.dataset.costSource;if(tr.dataset.docUnitCost)d.doc_unit_cost=tr.dataset.docUnitCost;if(tr.dataset.docCostNote)d.doc_cost_note=tr.dataset.docCostNote;d.allowance_mode='PCT';}return d})}
const validMaterialSKU=value=>typeof value==='string' && value.length>=1 && value.length<=128 && /^[A-Za-z0-9][A-Za-z0-9_./-]*$/.test(value);
function suggestMaterialCode(raw){
 const simplified=String(raw||'').normalize('NFKD').replace(/[\u0300-\u036f]/g,'').replace(/&/g,' AND ').replace(/\+/g,' PLUS ');
 const proposed=simplified.toUpperCase().replace(/[^A-Z0-9_./-]+/g,'-').replace(/^[^A-Z0-9]+/,'').replace(/[-./_]+$/,'').slice(0,128).replace(/[-./_]+$/,'');
 return validMaterialSKU(proposed)?proposed:'';
}
function clearMaterialHint(tr){tr.querySelector('.material-code-help')?.remove()}
function offerMaterialCode(tr,field){
 clearMaterialHint(tr);
 const raw=field.value.trim(),proposed=suggestMaterialCode(raw);
 if(!raw)return;
 const help=elt('div','material-code-help',undefined,field.parentElement);
 elt('span','','This is a material name. Confirm a short code for the draft.',help);
 if(proposed && proposed!==raw){
  const confirm=elt('button','secondary material-code-confirm',`Use ${proposed}`,help);
  confirm.type='button';
  confirm.addEventListener('click',()=>{field.value=proposed;field.removeAttribute('aria-invalid');clearMaterialHint(tr);report('stage-message','Material code confirmed. You can save the draft.');field.focus();renderOrderSummary()});
 }
}
function showMaterialError(index){
 const rows=$('bom-rows').querySelectorAll('tr');
 const tr=rows[index], field=tr?.querySelector('[data-field="material_sku"]');
 if(!field){report('stage-message',`Material ${index+1} needs a code.`,true);return false}
 const msg=`Material ${index+1}: ${field.value.trim()?'Confirm a short material code before saving.':'Enter the material name or code.'}`;
 report('stage-message',msg,true);
 offerMaterialCode(tr,field);
 field.setAttribute('aria-invalid','true');field.focus();field.scrollIntoView({block:'nearest'});
 return false;
}
function confirmAllSuggestedCodes(){
 let count=0;
 for(const tr of $('bom-rows').querySelectorAll('tr')){
  const field=tr.querySelector('[data-field="material_sku"]');
  if(!field)continue;
  const raw=field.value.trim();
  if(raw && !validMaterialSKU(raw)){
   const proposed=suggestMaterialCode(raw);
   if(proposed){
    field.value=proposed;
    field.removeAttribute('aria-invalid');
    clearMaterialHint(tr);
    count++;
   }
  }
 }
 renderOrderSummary();
 report('stage-message',count?`Confirmed ${count} suggested material code(s). Review per-garment usage and units before saving.`:'All material rows already use valid material codes.');
}
function checkMaterialRows(){
 const rows=$('bom-rows').querySelectorAll('tr');
 for(let i=0;i<rows.length;i++){
  const field=rows[i].querySelector('[data-field="material_sku"]');
  if(field && !validMaterialSKU(field.value.trim()))return showMaterialError(i);
 }
 return true;
}
$('bom-rows').addEventListener('input',e=>{
 if(e.target?.dataset?.field==='material_sku'){e.target.removeAttribute('aria-invalid');clearMaterialHint(e.target.closest('tr'));}
});
$('bom-rows').addEventListener('change',e=>{
 if(e.target?.dataset?.field==='material_sku' && e.target.value.trim() && !validMaterialSKU(e.target.value.trim()))offerMaterialCode(e.target.closest('tr'),e.target);
});
function conservativeBOMEstimate(row){
 const cat=String(row.category||'FABRIC').toUpperCase();
 const desc=`${row.material_sku||''} ${row.description||''}`.toUpperCase();
 if(cat==='FABRIC'){
  if(/POCKET|FUSIBLE|INTERLIN|LINING|WAISTBAND/.test(desc))return {rate:'0.300',uom:'m'};
  return {rate:'1.500',uom:'m'};
 }
 if(/THREAD/.test(desc))return {rate:'1.000',uom:'cone'};
 if(/BUTTON/.test(desc))return {rate:'4.000',uom:'pcs'};
 return {rate:'1.000',uom:'pcs'};
}
function fillConservativeBOMEstimates(){
 let filled=0;
 for(const tr of $('bom-rows').querySelectorAll('tr')){
  const pg=tr.querySelector('[data-field="per_garment"]');
  const uom=tr.querySelector('[data-field="uom"]');
  if(!pg||!uom)continue;
  const curRate=pg.value.trim(), curUom=uom.value.trim();
  if(curRate && curUom)continue;
  const est=conservativeBOMEstimate({
   category:tr.querySelector('[data-field="category"]')?.value||'FABRIC',
   material_sku:tr.querySelector('[data-field="material_sku"]')?.value||'',
   description:tr.querySelector('[data-field="description"]')?.value||''
  });
  if(!curRate)pg.value=est.rate;
  if(!curUom)uom.value=est.uom;
  filled++;
 }
 renderOrderSummary(true);
 report('stage-message',filled?`Filled conservative per-garment estimates on ${filled} blank BOM row(s). Adjust any rate/unit as needed.`:'All BOM rows already have per-garment usage and unit filled.');
 return filled;
}
function checkReviewedQuantities(req){
 const seenSizes=new Set(), seenMaterials=new Set();
 let total=0n;
 for(let i=0;i<req.skus.length;i++){
  const row=req.skus[i];
  if(!Number.isSafeInteger(row.quantity)||row.quantity<=0||row.quantity>100000000){
   report('stage-message',`Size line ${i+1}: pieces must be a whole number between 1 and 100,000,000.`,true);return false;
  }
  total+=BigInt(row.quantity);
  const key=`${row.color}\u0000${row.size}`;
  if(seenSizes.has(key)){report('stage-message',`Size line ${i+1}: duplicate color/size. Correct or remove the repeated line.`,true);return false}
  seenSizes.add(key);
 }
 if(total>100000000n){report('stage-message','Total order quantity exceeds 100,000,000 pieces.',true);return false}
 const bomTrs=Array.from($('bom-rows').querySelectorAll('tr'));
 let autoFilled=0;
 for(let i=0;i<req.materials.length;i++){
  const row=req.materials[i];
  if(row.style_code&&row.style_code!==req.style_code){
   report('stage-message',`Material ${i+1} comes from a different style. Recheck the source before saving.`,true);return false;
  }
  let rate=String(row.per_garment||'').trim();
  let uom=String(row.uom||'').trim();
  // Normalize leading decimal like ".85" -> "0.85" and split inline unit like "1.85 m"
  const inlineMatch=/^(\d*(?:\.\d+)?)\s+([A-Za-z]+)$/.exec(rate);
  if(inlineMatch){
   rate=inlineMatch[1];
   if(!uom)uom=inlineMatch[2];
  }
  if(rate.startsWith('.'))rate='0'+rate;
  // If user left a Tech Pack BOM row completely blank (unverified in PDF), apply a conservative
  // estimate automatically so "Save Draft & Send to Costing" is never dead-ended on Step 4.
  if(!rate){
   const est=conservativeBOMEstimate(row);
   rate=est.rate;
   if(!uom)uom=est.uom;
   autoFilled++;
  }else if(!uom){
   uom=conservativeBOMEstimate(row).uom;
   autoFilled++;
  }
  row.per_garment=rate;
  row.uom=uom;
  if(bomTrs[i]){
   const pgEl=bomTrs[i].querySelector('[data-field="per_garment"]');
   const uomEl=bomTrs[i].querySelector('[data-field="uom"]');
   if(pgEl&&pgEl.value.trim()!==rate)pgEl.value=rate;
   if(uomEl&&uomEl.value.trim()!==uom)uomEl.value=uom;
  }
  if(!/^(?:0|[1-9]\d*)(?:\.\d{1,3})?$/.test(rate)||Number(rate)<0.001||Number(rate)>1000000||!uom){
   const lbl=[row.color_code?row.color_code.replaceAll('_',' '):'',row.material_sku||`Material ${i+1}`].filter(Boolean).join(' · ');
   if(row.color_code)activeBomColor=row.color_code;
   applyMod02Step('2');
   renderBomColorBar(readRows('sku-rows'));
   bomTrs[i]?.querySelector('[data-field="per_garment"]')?.focus();
   report('stage-message',`${lbl}: enter a positive per-garment usage (max 3 decimals) and unit (e.g. m or pcs).`,true);return false;
  }
  const key=`${(row.color_code||'').toUpperCase()}\u0000${row.material_sku}\u0000${row.category}\u0000${uom.toUpperCase()}`;
  if(seenMaterials.has(key)){report('stage-message',`Material ${i+1}: duplicate color/material/type/unit. Review the BOM.`,true);return false}
  seenMaterials.add(key);
 }
 if(autoFilled>0){
  if(!req.review_note||req.review_note.length<8){
   const autoNote=`Checked PO & Tech Pack; conservative BOM usage estimates applied on ${autoFilled} row(s) for Costing review.`;
   req.review_note=autoNote;
   if($('review-note'))$('review-note').value=autoNote;
  }
  renderOrderSummary(true);
 }
 return true;
}
async function stage(){
 if(!reviewSourcesCurrent()){report('stage-message','Source files changed. Read the order details again before saving.',true);return}
 const req={
  po_document_id:effectivePODocID(),bom_document_id:$('bom-source').value,
  po_number:$('po-number').value.trim(),style_code:$('style-code').value.trim(),
  skus:readRows('sku-rows'),materials:readRows('bom-rows'),
  order_details:selectedOption>=0?poOptions[selectedOption]?.details:undefined,
  review_note:$('review-note').value.trim(),acknowledged:$('acknowledged').checked,
  supersede_digest:confirmedSupersedeDigest||undefined
 };
 if(!req.acknowledged){report('stage-message','Please check the confirmation box before saving.',true);return}
 if(!checkMaterialRows()||!checkReviewedQuantities(req))return;
 if(req.review_note.length<8){report('stage-message','Add a short note on what you checked (at least 8 characters).',true);$('review-note').focus();return}
 $('stage').disabled=true;report('stage-message','Checking for colleague conflicts and saving your draft…');
 try{
  const out=await api('/api/v1/buyer-review',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(req)});
  if(!reviewSourcesCurrent()||$('po-number').value.trim()!==req.po_number||$('style-code').value.trim()!==req.style_code){
   $('result').hidden=true;
   report('load-message',`Draft for ${out.intake.po_number} was saved, but the current review changed. Recheck the current order before saving.`,true);
   return;
  }
  clearConflictBanner();
  $('result').hidden=false;
  const resLabel=$('result').querySelector?.('.chapter-label');
  const resActions=$('result').querySelector?.('.actions');
  if(resLabel)resLabel.textContent='DRAFT SAVED';
  if(resActions){resActions.hidden=false;resActions.style.display='';}
  syncDownstreamLinks(out.intake.id);
  applyCostVisibility();
  $('result-title').textContent=`${out.intake.po_number} · ${out.intake.ordered_qty.toLocaleString()} pieces`;
  $('result-message').textContent=isRFQMode()
   ? `Tech Pack inquiry ${out.reused?'already saved':'saved'} (${out.intake.po_number}). Next step: open Costing & Quote Price to simulate margin and negotiate with the buyer, or open the Draft Operation Bulletin.`
   : `Buyer PO draft ${out.reused?'already saved':'saved'} for ${out.intake.po_number}. Next step: open the Official Operation Bulletin and lock Fabric & Trims in Store.`;
  clearWorkDraft(req.po_document_id,req.bom_document_id,out.intake.po_number);
  saveLastSelection({po_document_id:req.po_document_id,bom_document_id:req.bom_document_id,po_number:out.intake.po_number,style_code:req.style_code,intake_id:out.intake.id});
  renderOrderAdjustmentCard(out.intake.id, out.intake.po_number, out.intake.ordered_qty);
  const savedEntry={intake_id:out.intake.id,po_number:out.intake.po_number,style_code:req.style_code,skus:req.skus,materials:req.materials,review_note:req.review_note,captured_at:new Date().toISOString()};
  const ei=existingDrafts.findIndex(d=>d.po_number===out.intake.po_number);
  if(ei>=0)existingDrafts[ei]={...existingDrafts[ei],...savedEntry};else existingDrafts.unshift(savedEntry);
  report('stage-message','Staged successfully. Review the result below.');
  $('result').scrollIntoView({behavior:'smooth',block:'start'});
 }catch(err){
  if(err.conflict && err.conflict.colleague){
   const c=err.conflict.colleague;
   const idx=existingDrafts.findIndex(d=>d.po_number===c.po_number);
   if(idx>=0)existingDrafts[idx]=c;else existingDrafts.unshift(c);
   renderConflictBanner(c,err.conflict.discrepancies||[],true);
   report('stage-message',err.conflict.message||'Colleague conflict detected. Resolve discrepancies above before saving.',true);
   return;
  }
  const match=/^BOM row (\d+): material SKU:/.exec(err.message);
  if(match)showMaterialError(Number(match[1])-2);
  else report('stage-message',err.message,true);
 }finally{$('stage').disabled=false}
}
$('analyze').addEventListener('click',()=>void analyze());
$('po-source').addEventListener('change',async ()=>{
 if(optEl('choose-dropdown')){
  const poId=$('po-source').value;
  if(!poId)return;
  await flushWorkDraftBeforeSwitch();
  invalidateReview();
  syncScopedBOMOptions(poId,false);
  if($('bom-source').value){
   setChooseDropdownOpen(false);
   void analyze();
  }else{
   report('load-message','Now pick the matching Tech Pack below.');
   $('bom-source').focus();
  }
  return;
 }
 invalidateReview();
 syncScopedBOMOptions($('po-source').value,false);
});
$('bom-source').addEventListener('change',async ()=>{
 if(optEl('choose-dropdown')){
  const bomId=$('bom-source').value;
  if(!bomId)return;
  if(isRFQMode()){
   await flushWorkDraftBeforeSwitch();
   invalidateReview();
   setChooseDropdownOpen(false);
   void analyze();
   return;
  }
  if(!$('po-source').value){
   const bomItem=sources.find(x=>x.id===bomId);
   const sk=bomItem?extractFileStyleAndRole(bomItem.filename).styleKey:'';
   const matchPO=sk?sources.find(x=>extractFileStyleAndRole(x.filename).role==='ANCHOR_PO'&&extractFileStyleAndRole(x.filename).styleKey===sk):null;
   if(matchPO)$('po-source').value=matchPO.id;
  }
  if($('po-source').value){
   await flushWorkDraftBeforeSwitch();
   invalidateReview();
   setChooseDropdownOpen(false);
   void analyze();
  }else{
   report('load-message','Now pick the matching Purchase Order (PO) above.');
   $('po-source').focus();
  }
  return;
 }
 invalidateReview();
 if(isRFQMode() && $('bom-source').value){
  void analyze();
 }
});
$('po-choice').addEventListener('change',e=>{captureOption();applyOption(Number(e.target.value));renderTechPackHints()});
$('style-code').addEventListener('change',()=>{renderOrderSummary();renderTechPackHints()});
$('acknowledged').addEventListener('change',()=>{if($('acknowledged').checked)checkLiveColleagueConflict();saveWorkDraft();});
$('review-note').addEventListener('input',saveWorkDraft);
$('po-number').addEventListener('input',saveWorkDraft);
$('add-sku').addEventListener('click',()=>{makeRow('sku');renderOrderSummary(true)});
$('review').addEventListener('click',e=>{if(e.target?.id==='assign-upcs')assignMissingUPCs()});
$('add-material').addEventListener('click',()=>{makeRow('material',{color_code:activeBomColor&&activeBomColor!=='__ALL__'?activeBomColor:''});renderOrderSummary(true)});
$('confirm-all-codes')?.addEventListener('click',confirmAllSuggestedCodes);
optEl('fill-bom-defaults')?.addEventListener('click',fillConservativeBOMEstimates);
optEl('sync-tp-bom-btn')?.addEventListener('click',()=>{
 const activeOpt=selectedOption>=0?poOptions[selectedOption]:poOptions[0];
 const tpSrc=getTechPackInquiryBOMSource($('style-code').value.trim()||activeOpt?.style_code||'');
 if(!tpSrc){report('stage-message','No saved Tech Pack Inquiry BOM found for this style yet.',true);return;}
 const merged=mergeTechPackInquiryIntoPOBOM(readRows('bom-rows'),tpSrc,{preferTechPack:true});
 applyDocumentCostPrecedence(merged.rows, buildDocCostLookup(activeOpt));
 $('bom-rows').replaceChildren();
 for(const row of merged.rows)makeRow('material',row);
 carriedOverFromTPNote=merged.note;
 renderOrderSummary(true);
 report('stage-message',merged.note);
});
$('review').addEventListener('input',e=>{if(e.target?.dataset?.field)renderOrderSummary(true)});
$('review').addEventListener('change',e=>{if(e.target?.dataset?.field)renderOrderSummary(true)});
if(typeof document.addEventListener==='function'){
 document.addEventListener('agiparel:po-context-changed',e=>{
  const d=e.detail;
  if(d&&d.po_document_id&&sources.some(x=>x.id===d.po_document_id)){
   $('po-source').value=d.po_document_id;
   syncScopedBOMOptions(d.po_document_id,false);
  }
 });
}
document.getElementById?.('mod02-step-bar')?.addEventListener?.('click',e=>{
 const btn=e.target?.closest?.('.mod02-step-btn');
 if(btn?.dataset?.mod02Step)applyMod02Step(btn.dataset.mod02Step);
});
async function handleSaveWipClick(triggerBtn){
 if(!analyzedSources){
  const m='Assess a Tech Pack or PO first before saving.';
  report('stage-message',m,true);showWipToast(m,true);return;
 }
 let poNum=$('po-number').value.trim();
 if(!poNum){
  const stCode=$('style-code').value.trim().toUpperCase()||'DRAFT';
  poNum=(isRFQMode()?'INQ-':'PO-')+stCode;
  $('po-number').value=poNum;
 }
 const origLabel=triggerBtn?.textContent||'Save Progress (WIP)';
 if(triggerBtn){triggerBtn.disabled=true;triggerBtn.textContent='Saving…';}
 const packMode=$('multiple-po')?.querySelector('.po-pivot-card')?.dataset?.packMode||'';
 const matRows=readRows('bom-rows');
 const draftObj={
  po_number:poNum,
  style_code:$('style-code').value.trim(),
  packing_mode:packMode,
  last_step:activeMod02Step,
  last_bom_color:activeBomColor,
  skus:readRows('sku-rows'),
  materials:matRows,
  draft_ob:preOBHints,
  resolutions:anomalyResolutions,
  review_note:$('review-note').value,
  acknowledged:$('acknowledged').checked,
  saved_at:Date.now()
 };
 lastSavedStep=activeMod02Step;
 lastSavedColor=activeBomColor;
 try{window.localStorage?.setItem(workDraftKey(analyzedSources.po,analyzedSources.bom,poNum),JSON.stringify(draftObj));}catch{}
 const res=await syncWorkDraftToServer(analyzedSources.po,analyzedSources.bom,poNum,draftObj,true);
 const nowStr=new Date().toLocaleTimeString();
 const ok=Boolean(res&&res.saved);
 const filledCosts=matRows.filter(m=>m.unit_cost!==undefined&&m.unit_cost!=='').length;
 const msg=ok
  ?`✓ Saved ${poNum} (${matRows.length} BOM rows, ${filledCosts} with costs) to server at ${nowStr}`
  :`Saved locally in browser at ${nowStr} (server sync unavailable)`;
 const st=$('wip-save-status');
 if(st){st.textContent=msg;st.style.color=ok?'#15803d':'#b45309';st.style.fontWeight='700';}
 report('stage-message',msg,!ok);
 showWipToast(msg,!ok);
 if(triggerBtn){
  triggerBtn.disabled=false;
  triggerBtn.textContent=ok?'✓ Saved!':'Saved locally';
  setTimeout(()=>{triggerBtn.textContent=origLabel;},2200);
 }
}
document.getElementById?.('save-wip-btn')?.addEventListener?.('click',()=>void handleSaveWipClick($('save-wip-btn')));
optEl('save-bom-wip-btn')?.addEventListener?.('click',()=>void handleSaveWipClick(optEl('save-bom-wip-btn')));
optEl('floating-save-wip-btn')?.addEventListener?.('click',()=>void handleSaveWipClick(optEl('floating-save-wip-btn')));
optEl('techpack-workbench')?.addEventListener?.('toggle',()=>{
 const wb=optEl('techpack-workbench'), pill=optEl('tp-workbench-pill');
 if(wb&&pill)pill.textContent=wb.open?'▾ Hide':'▸ Show Details';
});
document.getElementById?.('wip-resume-btn')?.addEventListener?.('click',()=>{
 if(lastSavedColor)activeBomColor=lastSavedColor;
 if(lastSavedStep)applyMod02Step(lastSavedStep);
 renderOrderSummary();
});
$('stage').addEventListener('click',()=>void stage());void loadSources();
})();