'use strict';
const crypto=require('node:crypto'),http=require('node:http');
const categories=['turn','held_input','background_task','loop','remote_client','violin_bow','lanyard'];
const versionedContracts=Object.freeze({"4.23118.1":{
  "darwin": {
    "main": "fd7afc91b7082d653f58f590ba984583989078191c4b29599747de332416cf47",
    "code": "1908b99b85e960b381aaf1d828ad29bc7ab12a195dcfbd62faab0a838fb1019f",
    "cowork": "ebe8305f396e1f8e9fb8d8f22c749ae8b4eddedb75c5e684d1c2f621e21e1c35",
    "quit": "JJ",
    "coworkExport": "n",
    "scheduler": {
      "name": "Jpo",
      "once": "Npo",
      "run": "Kpo",
      "key": "u7",
      "logger": "P",
      "applied": "n9r",
      "debounce": "Pfo"
    },
    "coworkHistoryBuffer": true
  },
  "windows": {
    "main": "2108dc826ba99743ec1c86224d3ffa3dd441c9309461f03db00731c856de1f9f",
    "code": "9a52c898fb32bd85e9b84864bdc23a00a05b0db98501fb449973d89d6fdd707b",
    "cowork": "7be4b819124bbb4ea882841d0e983db2b18b27f85b221958d88e1d027cc23c48",
    "quit": "oY",
    "coworkExport": "n",
    "scheduler": {
      "name": "lgo",
      "once": "Xho",
      "run": "sgo",
      "key": "r7",
      "logger": "P",
      "applied": "qti",
      "debounce": "mho"
    },
    "coworkHistoryBuffer": true
  }
},"18.35363.2":{
  "darwin": {
    "main": "f7a73072ab9c369beb4a77610ab875bb6e3dd465bdc373cd4582ab2fd67356cf",
    "code": "18c1a6fa20ba2216e5910a5b7bcb7f1e79d0cbb7034b6fe579831ee3aeaea673",
    "cowork": "51799cbb07883b387d94f1707bd8a7e1610f91a3da42c8136b8f8fdf92e5c884",
    "quit": "WVt",
    "coworkExport": "n",
    "scheduler": {
      "name": "JLo",
      "once": "PLo",
      "run": "KLo",
      "key": "eX",
      "logger": "U",
      "applied": "NUi",
      "debounce": "LFo",
      "busyCall": "JI()"
    },
    "coworkHistoryBuffer": true
  },
  "windows": {
    "main": "803711a42835972fadf89c1189a3f679812d03a27aa64e3c26f607c62158440c",
    "code": "991fa0775bd0055f4578ceec3ea4e14618771f4e2aac2daebff1bd7ba5e8d3d2",
    "cowork": "b321073f04faa94da8302e8f76f9c92f030a185b8d61395ff53fda945b1d8e94",
    "quit": "_Vt",
    "coworkExport": "n",
    "scheduler": {
      "name": "WVo",
      "once": "PVo",
      "run": "HVo",
      "key": "BY",
      "logger": "U",
      "applied": "nKi",
      "debounce": "oBo",
      "busyCall": "wL()"
    },
    "coworkHistoryBuffer": true
  }
}});
const coded=code=>Object.assign(new Error(code),{code});
function size(v){if(v===undefined||v===null)return 0;if(Array.isArray(v))return v.length;if(Number.isSafeInteger(v.size)&&v.size>=0)return v.size;throw coded('activity_collection_unknown');}
function count(v){if(!Number.isSafeInteger(v)||v<0)throw coded('activity_count_unknown');return v;}
function coworkSessionShapeKnown(session){return !!session&&(session.sessionType===undefined||typeof session.sessionType==='string')&&typeof session.lifecycleState==='string';}
class DesktopLifecycle {
 constructor({owner,platform,flush,now=()=>Date.now()}){Object.assign(this,{owner,platform,flush,now,managers:{},attested:new Set(),fenced:false,ownerChannelFenced:false,pending:0,writers:new Map(),writerDrains:new Map(),nextWriter:0,unknown:new Set(),quit:null,checkpoint:null,quitInFlight:null});}
 attest(source,kind){
  let found;
  for(const [version,platforms] of Object.entries(versionedContracts)){
   const contract=platforms[this.platform];if(!contract)continue;const original=source;
   if(crypto.createHash('sha256').update(original).digest('hex')===contract[kind]){found={version,contract,original};break;}
  }
  if(!found || this.version&&this.version!==found.version)throw coded('lifecycle_source_hash_mismatch');
  this.version=found.version;this.contract=found.contract;this.attested.add(kind);
  if(!this.asyncMethods)this.asyncMethods={};this.asyncMethods[kind]=new Set([...found.original.matchAll(/\basync ([A-Za-z_$][\w$]*)\(/g)].map(m=>m[1]));return found.original;
 }
 register(exports,kind){if(!this.attested.has(kind)){this.unknown.add('unattested_'+kind);return exports;}if(kind==='main'){this.quit=()=>{const quit=exports[this.contract.quit];if(typeof quit!=='function')throw coded('native_quit_unknown');return quit(false,[]);};return exports;}
  const manager=kind==='code'?exports.claudeCodeSessionManager:exports[this.contract.coworkExport];if(!manager?.sessions||typeof manager.sessions.values!=='function')throw coded('native_manager_unknown');this.managers[kind]=manager;
  if(manager.__codeSandboxLifecycleWrapped)return exports;
  for(const name of ['startSession','sendMessage','resumeSession','restartSession','startOrResumeSession','replayUnstartedFirstStart','deliverColdHolds','sendHeldInput','wakeSession','resumeLoop','startLoop']){if(typeof manager[name]!=='function')continue;const original=manager[name],self=this;const wrapped=function(...args){if((self.fenced||self.containmentFenced||self.ownerChannelFenced)&&self.asyncMethods?.[kind]?.has(name))return Promise.reject(coded('desktop_admission_fenced'));return self.admit(()=>original.apply(this,args));};Object.defineProperty(manager,name,{value:wrapped,writable:true,configurable:true});if(manager[name]!==wrapped)throw coded('native_admission_hook_unknown');}
  if(typeof manager.startSession!=='function'||typeof manager.sendMessage!=='function')throw coded('native_admission_shape_unknown');Object.defineProperty(manager,'__codeSandboxLifecycleWrapped',{value:true});return exports;
 }
 admit(fn){if(this.fenced||this.containmentFenced||this.ownerChannelFenced)throw coded('desktop_admission_fenced');this.pending++;let r;try{r=fn();}catch(e){this.pending--;throw e;}if(r&&typeof r.then==='function'){try{r.then(()=>{this.pending--;},()=>{this.pending--;});}catch{this.unknown.add('pending_control_handle_unknown');}}else this.pending--;return r;}
 spawn(fn,role='sdk',attestExit=null,requestExit=null){return this.admit(()=>{if(this.writerRetirementEnabled&&this.writers.size>=2048)throw coded('desktop_writer_capacity');if(!Number.isSafeInteger(this.nextWriter+1))throw coded('desktop_writer_identity_exhausted');const id='sdk-'+(++this.nextWriter),receipt={id,role,state:'pending'};this.writers.set(id,receipt);this.publishWriters();let r;try{r=fn();}catch(e){receipt.state='unknown';this.publishWriters();throw e;}
  const accept=handle=>{
   if(!handle||typeof handle.once!=='function'){receipt.state='unknown';this.publishWriters();return;}
   attestExit?.observeFrames?.(handle);
   if(requestExit)this.writerDrains.set(id,()=>requestExit(handle));
   let settled=false;
   const finish=code=>{if(settled)return;settled=true;receipt.state=Number.isInteger(code)&&(!attestExit||attestExit(handle,code)===true)?'exited':'unknown';this.publishWriters();};
   // Both pinned native RemoteProcess versions expose a cached exitCode getter.
   // A late asynchronous factory must reconcile it, not wait for a lost event.
   if(Number.isInteger(handle.exitCode)){finish(handle.exitCode);return;}
   receipt.state='running';handle.once('exit',code=>finish(code));this.publishWriters();
   if(Number.isInteger(handle.exitCode))finish(handle.exitCode);
  };
  if(r&&typeof r.then==='function'){try{r.then(accept,()=>{receipt.state='unknown';this.publishWriters();});}catch{receipt.state='unknown';this.publishWriters();}}else accept(r);return r;});}
 // Page maintenance (the one-time cache-bypassing reload) must never interrupt
 // live work, but a startup owner-pipe signal says nothing about tasks. Treat
 // it as idle when it is the only uncertainty and no task is counted.
 idleForMaintenance(){const a=this.observe();if(a.state==='idle')return true;return a.unknown.length>0&&a.unknown.every(x=>x==='owner_pipe_lost')&&!Object.values(a.code).some(v=>v>0)&&!Object.values(a.cowork).some(v=>v>0);}
 observe(){const code={},cowork={},unknown=[...this.unknown];if(this.receipts().some(w=>w.state==='unknown'))unknown.push('sdk_writer_unknown');try{const m=this.managers.code;if(!m||typeof m.countRunningSessionsByActivity!=='function'||typeof m.heldSessions!=='function')throw coded('code_manager_unknown');const native=m.countRunningSessionsByActivity({includeSshSurvivors:true});for(const key of categories)code[key]=count(native[key]);Object.assign(code,{pending_control:this.pending+(this.pendingPersistence||0),pending_spawn:this.receipts().filter(w=>w.state==='pending').length,pending_start:0,pending_cwd:0,pending_send:0,deferred_send:0,held_steer:0,cron:0,loop_wakeup:0,stopping:0});
  for(const s of new Set([...m.sessions.values(),...m.heldSessions()])){if(!s?.backend||!['ssh','local'].includes(s.backend.kind))throw coded('code_backend_unknown');code.pending_start+=(s.startResumeInFlight!==undefined||s.startLock!==undefined)?1:0;code.pending_cwd+=s.pendingCwdMove!==undefined?1:0;if(s.sendMutex?.pending!==undefined)code.pending_send+=count(s.sendMutex.pending);code.deferred_send+=size(s.deferredSends);code.held_steer+=size(s.heldSteers?.entries);code.cron+=size(s.activeCronJobs);code.loop_wakeup+=s.pendingLoopWakeup!==undefined?1:0;code.stopping+=s.isStopping===true?1:0;if(s.lanyard?.state!==undefined){if(!['idle','stopped','completed','running','active','connected'].includes(s.lanyard.state))throw coded('code_lanyard_unknown');if(['running','active','connected'].includes(s.lanyard.state))code.lanyard++;}}
  for(const key of ['movesInFlight','pendingStarts','startResumeInFlight'])if(m[key]!==undefined)code.pending_control+=size(m[key]);
 }catch(e){unknown.push(e.code||'code_activity_unknown');}
 try{const m=this.managers.cowork;if(!m||typeof m.countRunningSessions!=='function'||typeof m.hasAnyActiveSession!=='function')throw coded('cowork_manager_unknown');cowork.running=count(m.countRunningSessions());const active=m.hasAnyActiveSession();if(typeof active!=='boolean')throw coded('cowork_activity_unknown');Object.assign(cowork,{active:active?1:0,background:0,initializing:0,pending_start:0,pending_message:0,workflow:0});for(const s of m.sessions.values()){if(!coworkSessionShapeKnown(s))throw coded('cowork_session_shape_unknown');if(!['idle','running','initializing','starting','stopping','stopped','complete','completed','error','archived'].includes(s.lifecycleState))throw coded('cowork_lifecycle_unknown');if(['running','initializing','starting','stopping'].includes(s.lifecycleState))cowork.initializing++;cowork.background+=size(s.activeBackgroundTasks);if(s._workflowResultsPending!==undefined&&typeof s._workflowResultsPending!=='boolean')throw coded('cowork_workflow_unknown');cowork.workflow+=s._workflowResultsPending===true?1:0;cowork.pending_start+=size(s.pendingStartMessages);const bufferedMessages=size(s.messageBuffer);cowork.pending_message+=(this.contract?.coworkHistoryBuffer?0:bufferedMessages)+(s.pendingUserMessageUuid?1:0);}
 }catch(e){unknown.push(e.code||'cowork_activity_unknown');}
 return {state:unknown.length?'unknown':Object.values(code).some(v=>v>0)||Object.values(cowork).some(v=>v>0)?'active':'idle',code,cowork,unknown,observed_at:new Date(this.now()).toISOString()};}
 publishWriters(){if(this.writerPublisher)this.writerPublisher(this.receipts());}
 receipts(){return [...this.writers.values()].map(({id,role,state})=>({id,role,state}));}
 fenceIdle(){this.fenced=true;const activity=this.observe();if(activity.state!=='idle'){this.fenced=false;throw coded('desktop_activity_'+activity.state);}return activity;}
 async normalExit(requireIdle){if(this.quitInFlight)return this.quitInFlight;if(requireIdle){if(!this.fenced)throw coded('desktop_idle_fence_required');const current=this.observe();if(current.state!=='idle')throw coded('desktop_activity_'+current.state);}else this.fenced=true;if(!this.quit||!this.attested.has('main'))throw coded('native_quit_unknown');
  this.quitInFlight=(async()=>{await this.requestWriterExit();await this.joinWriters(8000);const code=this.managers.code,cowork=this.managers.cowork;if(!code||!cowork||typeof code.stopSession!=='function'||typeof cowork.stopAllSessionsAndAwaitCliExit!=='function')throw coded('native_cleanup_unknown');await Promise.all([...new Set([...code.sessions.values(),...code.heldSessions()])].map(s=>code.stopSession(s.sessionId,'app_quit')));await cowork.stopAllSessionsAndAwaitCliExit();await this.joinWriters(8000);if(!this.checkpoint)this.checkpoint=Promise.resolve().then(()=>this.flush());await this.checkpoint;this.readyToQuit=true;return {checkpointed:true,quit_requested:true};})();const attempt=this.quitInFlight;attempt.catch(()=>{if(this.quitInFlight===attempt){this.quitInFlight=null;this.checkpoint=null;this.readyToQuit=false;}});return attempt;}
 async requestWriterExit(){
  let timer,cancelled=false;
  const drain=(async()=>{
   while(!cancelled&&this.receipts().some(w=>w.state==='pending'))await new Promise(r=>setTimeout(r,20));
   if(cancelled)throw coded('desktop_sdk_exit_timeout');
   if(this.receipts().some(w=>w.state==='unknown'))throw coded('desktop_sdk_ownership_unknown');
   await Promise.all(this.receipts().filter(w=>w.state==='running'&&this.writerDrains.has(w.id)).map(w=>this.writerDrains.get(w.id)()));
  })();
  try{await Promise.race([drain,new Promise((_,reject)=>{timer=setTimeout(()=>reject(coded('desktop_sdk_exit_timeout')),10000);})]);}
  finally{cancelled=true;clearTimeout(timer);}
 }
 async joinWriters(timeout){const deadline=this.now()+timeout;while((this.pendingPersistence||0)>0||this.receipts().some(w=>['pending','running'].includes(w.state))){if(this.now()>=deadline)throw coded('desktop_sdk_exit_timeout');await new Promise(r=>setTimeout(r,20));}if(this.receipts().some(w=>w.state!=='exited')||this.unknown.size)throw coded('desktop_sdk_ownership_unknown');}
 async command(command){let error,extra={};try{switch(command.command){case 'observe':break;case 'fence_containment':this.containmentFenced=true;this.unknown.add('desktop_containment_unknown');break;case 'unfence_containment':this.containmentFenced=false;this.unknown.delete('desktop_containment_unknown');break;case 'fence_idle':this.fenceIdle();break;case 'unfence':if(this.quitInFlight)throw coded('desktop_exit_in_progress');this.fenced=false;break;case 'normal_exit':extra=await this.normalExit(false);break;case 'idle_exit':extra=await this.normalExit(true);break;default:throw coded('desktop_command_unknown');}}catch(e){error=e.code||'desktop_lifecycle_failed';}return {owner:this.owner,sequence:command.sequence,command:command.command,activity:this.observe(),writers:this.receipts(),...(this.retiredWriterThrough?{retired_writer_through:this.retiredWriterThrough}:{}),fenced:!!(this.fenced||this.containmentFenced||this.ownerChannelFenced),checkpointed:!!extra.checkpointed,quit_requested:!!extra.quit_requested,...(error?{error}:{})};}
}
function request(config,route,body,timeoutMs=25000){return new Promise((resolve,reject)=>{const req=http.request(new URL(route,config.endpoint),{method:'POST',headers:{Authorization:'Bearer '+config.token,'Content-Type':'application/json'},timeout:timeoutMs},res=>{let data='';res.on('data',chunk=>{data+=chunk;if(data.length>262144)req.destroy(coded('lifecycle_reply_limit'));});res.on('end',()=>{if(res.statusCode===204)return resolve(null);if(res.statusCode!==200)return reject(Object.assign(coded('lifecycle_host_rejected'),{statusCode:res.statusCode}));try{resolve(JSON.parse(data));}catch(e){reject(e);}});});req.on('error',reject);req.on('timeout',()=>req.destroy(coded('lifecycle_channel_timeout')));req.end(JSON.stringify(body));});}
async function publishWriterReceipt(config,receipt,send=request,delay=ms=>new Promise(r=>setTimeout(r,ms))) {
 for(let attempt=0;attempt<4;attempt++){
  try{return await send(config,'/receipt',receipt,2500);}
  catch(e){
   const transient=e.statusCode===503 || e.statusCode===undefined&&['ECONNRESET','ECONNREFUSED','EPIPE','lifecycle_channel_timeout'].includes(e.code);
   if(!transient||attempt===3)throw e;
   await delay(25*(2**attempt));
  }
 }
}
function startWriterPublication(lifecycle,config,send=publishWriterReceipt){
 let revision=0,persistence=Promise.resolve();
 if(config.writer_retirement!==true){lifecycle.writerPublisher=writers=>{
  const sequence=++revision;lifecycle.pendingPersistence=(lifecycle.pendingPersistence||0)+1;
  const receipt={owner:config.owner,sequence,command:'writer_update',activity:lifecycle.observe(),writers,fenced:!!(lifecycle.fenced||lifecycle.containmentFenced||lifecycle.ownerChannelFenced),checkpointed:false,quit_requested:false};
  persistence=persistence.then(()=>send(config,receipt)).then(()=>{
   // A complete same-owner snapshot supersedes a lost earlier publication;
   // writer exit/identity remains independently validated by the receiver.
   lifecycle.unknown.delete('writer_receipt_persistence_failed');lifecycle.lastWriterPublication={sequence,state:'committed'};
  }).catch(e=>{lifecycle.unknown.add('writer_receipt_persistence_failed');lifecycle.lastWriterPublication={sequence,state:'failed',code:e.code||'unavailable',status:e.statusCode};}).finally(()=>{lifecycle.pendingPersistence--;});
 };return;}
 lifecycle.writerRetirementEnabled=true;
 let dirty=false,running=false;
 lifecycle.writerPublisher=()=>{
  dirty=true;if(running)return;
  running=true;lifecycle.pendingPersistence=1;
  lifecycle.writerPersistence=Promise.resolve().then(async()=>{
   while(dirty){
    dirty=false;
    const sequence=++revision,receipt={owner:config.owner,sequence,command:'writer_update',activity:lifecycle.observe(),writers:lifecycle.receipts(),...(lifecycle.retiredWriterThrough?{retired_writer_through:lifecycle.retiredWriterThrough}:{}),fenced:!!(lifecycle.fenced||lifecycle.containmentFenced||lifecycle.ownerChannelFenced),checkpointed:false,quit_requested:false};
    try{
     await send(config,receipt);
     lifecycle.unknown.delete('writer_receipt_persistence_failed');lifecycle.lastWriterPublication={sequence,state:'committed'};
     // Only terminal identities in this exact acknowledged snapshot are eligible.
     // Unacknowledged, running and unknown writers remain explicit. Serial IDs
     // never repeat; the host durably retains the retirement watermark.
     const exited=receipt.writers.filter(w=>w.state==='exited'&&lifecycle.writers.get(w.id)?.state==='exited');
     if(exited.length>=128){
      for(const writer of exited){
       const serial=Number(writer.id.slice(4));
       lifecycle.retiredWriterThrough=Math.max(lifecycle.retiredWriterThrough||0,serial);
       lifecycle.writers.delete(writer.id);lifecycle.writerDrains.delete(writer.id);
      }
      dirty=true; // Commit the summarized proof before publication becomes idle.
     }
    }catch(e){lifecycle.unknown.add('writer_receipt_persistence_failed');lifecycle.lastWriterPublication={sequence,state:'failed',code:e.code||'unavailable',status:e.statusCode};}
   }
  }).finally(()=>{running=false;lifecycle.pendingPersistence=0;if(dirty)lifecycle.writerPublisher();});
 };
}
function startChannel(lifecycle,config){
 let stopped=false;
 startWriterPublication(lifecycle,config);
 const loop=async()=>{while(!stopped){try{
  const command=await request(config,'/poll',config.owner);
  if(command&&JSON.stringify(command.owner)!==JSON.stringify(config.owner))throw coded('lifecycle_owner_changed');
  // The host answers /poll only for the bearer token and the exact launch owner
  // (409 otherwise), so a successful poll whose command (if any) names this
  // owner proves the owner is alive. Lift the stdin owner-pipe fence here:
  // hosts send observe only on rare transitions.
  if(!lifecycle.unknown.has('lifecycle_owner_unproven')){lifecycle.ownerChannelFenced=false;lifecycle.unknown.delete('owner_pipe_lost');}
  if(!command)continue;
  const receipt=await lifecycle.command(command);await request(config,'/receipt',receipt);
  if(command.command==='observe' && !receipt.error && !(lifecycle.pendingPersistence>0) && lifecycle.lastWriterPublication?.state!=='failed') {
   lifecycle.unknown.delete('lifecycle_channel_lost');
   // A stdin owner-pipe loss fences admission, but an authenticated same-owner
   // observe round trip proves the owner is alive again; lift only that fence.
   // Host containment fences (fence_containment) are cleared by the host alone.
   if(!lifecycle.unknown.has('lifecycle_owner_unproven'))lifecycle.ownerChannelFenced=false;
  }
  if(receipt.quit_requested&&lifecycle.readyToQuit){lifecycle.readyToQuit=false;lifecycle.quitCommitted=true;lifecycle.quit();}
 }catch(error){
  // Owner/authentication changes and invalid protocol replies are not transient
  // transport observations and cannot be cleared by a later successful poll.
  if(error.code==='lifecycle_owner_changed' || error.statusCode===401 || error.statusCode===403 || error.statusCode===409 || error instanceof SyntaxError)lifecycle.unknown.add('lifecycle_owner_unproven');
  lifecycle.unknown.add('lifecycle_channel_lost');await new Promise(r=>setTimeout(r,200));
 }}};loop();return()=>{stopped=true;};
}
async function publishNativeExit(lifecycle,config){const receipt=await lifecycle.command({sequence:0,command:'normal_exit'});receipt.command='native_exit';if(receipt.error)throw coded(receipt.error);await request(config,'/receipt',receipt);lifecycle.quitCommitted=true;lifecycle.quit();}
module.exports={DesktopLifecycle,versionedContracts,categories,startChannel,publishNativeExit,publishWriterReceipt,startWriterPublication};

function guardNativeQuitSource(lifecycle,source){
 lifecycle.attest(source,'main');
 const pattern=/([A-Za-z_$][\w$]*)\.app\.on\("before-quit",([A-Za-z_$][\w$]*)\("beforeQuit"\)\),\1\.app\.on\("will-quit",\2\("willQuit"\)\)/g;
 const matches=[...source.matchAll(pattern)];if(matches.length!==1)throw coded('native_quit_registration_unknown');
 const guarded=source.replace(pattern,(_m,app,factory)=>app+'.app.on("before-quit",codeSandboxGuardNativeQuit('+factory+'("beforeQuit"))),'+app+'.app.on("will-quit",codeSandboxGuardNativeQuit('+factory+'("willQuit")))');
 return guarded+'\nfunction codeSandboxGuardNativeQuit(handler){return function(event,...args){if(globalThis.__codeSandboxBeforeNativeQuit(event))return;return handler.call(this,event,...args);};}\n';
}
function createNativeQuitGate(lifecycle,config,{publishExit=publishNativeExit,onFailure=()=>{},onBegin=()=>{},onInterrupted=()=>{},resumeQuit=()=>lifecycle.quit(),forceQuit=null,timeoutMs=10000,forceQuitTimeoutMs=2000}={}){
 let inFlight=false;
 return event=>{
  if(lifecycle.quitCommitted||lifecycle.nativeQuitReleased)return false;
  event.preventDefault();
  if(!inFlight){
   inFlight=true;lifecycle.fenced=true;try{onBegin();}catch{}
   // Even upstream native teardown can hang after a successful receipt.
   // Exit this process after the total user-quit budget; the host still proves
   // child/guest exits independently before releasing their resources.
   if(forceQuit){const timer=setTimeout(()=>forceQuit(),timeoutMs+1000+forceQuitTimeoutMs);timer.unref?.();}
   let deadline;
   const timeout=new Promise((_,reject)=>{deadline=setTimeout(()=>reject(coded('desktop_user_quit_timeout')),timeoutMs);});
   Promise.race([Promise.resolve().then(()=>publishExit(lifecycle,config)),timeout]).catch(async error=>{
    try{onFailure(error);}catch{}
    // This releases only the native UI. It is deliberately not quitCommitted,
    // checkpointed or a writer exit proof. Go retains and drains the owner.
    lifecycle.nativeQuitReleased=true;
    let flushDeadline;
    try{await Promise.race([Promise.resolve().then(()=>onInterrupted(error)),new Promise(resolve=>{flushDeadline=setTimeout(resolve,1000);})]);}catch{}finally{clearTimeout(flushDeadline);}
    try{resumeQuit();}catch{forceQuit?.();}
   }).finally(()=>{clearTimeout(deadline);inFlight=false;});
  }
  return true;
 };
}
module.exports.guardNativeQuitSource=guardNativeQuitSource;
module.exports.createNativeQuitGate=createNativeQuitGate;


// Optional OS integrations must not turn a session-event stream into repeated
// synchronous native publication failures. One timer retains only latest state.
function createOSEntryRetry(run, applied, failed, {now=()=>performance.now(),setTimer=setTimeout,clearTimer=clearTimeout}={}) {
 let running=false,pending=false,timer=null,failures=0,nextAttempt=0;
 function request() {
  pending=true;
  if(running)return;
  const delay=nextAttempt-now();
  if(delay>0){
   if(timer===null){timer=setTimer(()=>{timer=null;request();},delay);timer.unref?.();}
   return;
  }
  if(timer!==null){clearTimer(timer);timer=null;}
  pending=false;running=true;
  Promise.resolve().then(run).then(()=>{
   failures=0;nextAttempt=0;applied();
  },error=>{
   failures=Math.min(failures+1,7);
   nextAttempt=now()+Math.min(5000*2**(failures-1),300000);
   pending=true;failed(error);
  }).finally(()=>{running=false;if(pending)request();});
 }
 return request;
}
function guardNativeOSEntrySource(lifecycle,source,{guardQuit=false}={}) {
 lifecycle.attest(source,'main');
 let output=guardQuit?guardNativeQuitSource(lifecycle,source):source;
 // Only an attested scheduler contract is patched. Never apply a guessed
 // patch to an unattested upstream implementation.
 if(!lifecycle.contract?.scheduler)return output;
 const c=lifecycle.contract.scheduler;
 const head=`function ${c.name}(e,t){if(${c.once})return;${c.once}=!0;`;
 const failure=`${c.key}=void 0,${c.logger}.warn("osEntryPoints: rebuild failed",{error:e})`;
 // 18.35363.2 also wakes deep-link waiters (busyCall) when a trigger arrives
 // during a rebuild. The retry keeps that read-and-wake on every trigger; it
 // is idempotent and the rebuild itself calls it first.
 const busy=c.busyCall?c.busyCall+',':'';
 const before=head+`let n=!1,r=!1,i=()=>{if(n){${busy}r=!0;return}n=!0,${c.run}(e,t).catch((e=>{${failure}})).then((()=>${c.applied}("entries_applied"))).finally((()=>{n=!1,r&&(r=!1,i())}))},a=${c.debounce}`;
 const retry=`codeSandboxOSEntryRetry(()=>${c.run}(e,t),()=>${c.applied}("entries_applied"),e=>{${failure}})`;
 const after=head+(c.busyCall?`let i=(q=>()=>{${c.busyCall};q()})(${retry}),a=${c.debounce}`:`let i=${retry},a=${c.debounce}`);
 if(output.split(before).length!==2)throw coded('os_entry_scheduler_shape_unknown');
 return output.replace(before,after)+'\n'+createOSEntryRetry.toString().replace('function createOSEntryRetry(', 'function codeSandboxOSEntryRetry(')+'\n';
}
module.exports.createOSEntryRetry=createOSEntryRetry;
module.exports.guardNativeOSEntrySource=guardNativeOSEntrySource;
