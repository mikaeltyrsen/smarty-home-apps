const $=id=>document.getElementById(id);let csrf='',busy=false,mode='choose',pending=false,ownerIntent='signup',setupKind='owner';
const roleSteps=createStepTransition($('setup'),{choose:$('choose-role'),installer:$('installer-setup'),owner:$('owner-setup')},'choose');
const connectionCard=createConnectionCard($);
const connectedHome=createConnectedHome($);
const updateApps=createSmartyApps($);
let lastConnection=null,logSettingsSignature="";
function authUrl(link){const destination=new URL(link);const next=destination.pathname+destination.search;destination.pathname='/sign-in';destination.search=new URLSearchParams({mode:setupKind==='installer'?'signin':ownerIntent,next}).toString();return destination.href;}
function role(value){const previous=mode;mode=value;roleSteps.show(value,{back:value==='choose',focus:value==='choose'&&previous!=='choose'?$(`choose-${previous}`):undefined});$('error').textContent='';}
async function refresh(){try{
 const r=await fetch('status',{cache:'no-store'}),data=await r.json();
 if(!r.ok){updateApps(false);lastConnection=null;$('setup').hidden=true;$('owner-pending').hidden=true;$('pending-actions').hidden=true;$('connection-card').hidden=true;$('connected').hidden=true;$('home-name').hidden=true;$('connected-home').hidden=true;$('authorize').hidden=true;connectedHome.render({});if(r.status===403){$('authorize').hidden=false;$('user-id').textContent=data.userId||'Sign in to Home Assistant again.';}throw Error(data.error)}
 lastConnection=data;
 csrf=data.csrf;pending=data.pending;setupKind=data.setupKind||setupKind;
 $('status').hidden=!data.paused;$('authorize').hidden=true;$('setup').hidden=data.paired||pending||data.paused;$('owner-pending').hidden=!pending;$('pending-actions').hidden=!pending;$('connected').hidden=!data.paired||data.paused;
 $('status').textContent=data.paused?'Disconnected locally. Waiting to notify the platform.':data.online?'Connected securely':'Unable to reach the platform';
 connectionCard.render(data,data.setupUrl?authUrl(data.setupUrl):'');
 if(pending){$('pending-description').textContent=setupKind==='installer'?'Choose your company, customer and home in the portal, or scan to continue on your phone.':'Continue in the portal, or scan to sign in and authorize your home on your phone.';$('retry-owner').hidden=!!data.setupUrl||data.paused;}
 connectedHome.render(data);
 if($('dash-ownership')&&$('dash-handoff')){
   const linked=!!data.home?.claimed;
   $('dash-ownership').textContent=linked?'Home linked. Confirm the first dashboard opens.':'Waiting for the homeowner to link this home.';
   $('dash-handoff').textContent=linked?'Use My dashboards and devices to review access or connect another phone.':
    'Check the recipient before sending the invitation. Have the homeowner sign in on their own device and confirm access.';
 }
 updateApps(!$("connected").hidden);
 const logs=data.logs||{},logContainer=$('log-settings');
 const settings=Array.isArray(logs.settings)?logs.settings:[];
 const signature=JSON.stringify([settings,logs.canManage,logs.available]);
 if(signature!==logSettingsSignature){
 const focusedCompany=document.activeElement?.dataset?.logCompany;
 logSettingsSignature=signature;logContainer.replaceChildren();
 for(const item of settings){
  const label=document.createElement('label');label.className='log-sharing-choice';
  const checkbox=document.createElement('input');checkbox.dataset.logCompany=item.companyId;checkbox.type='checkbox';checkbox.checked=item.enabled===true;checkbox.disabled=busy||!logs.canManage||!logs.available;
  const text=document.createElement('span');text.textContent='Allow '+item.companyName+' to view diagnostic logs';
  checkbox.onchange=async()=>{const enabled=checkbox.checked;checkbox.checked=item.enabled===true;await send('logs/permission',{companyId:item.companyId,enabled});};
  label.append(checkbox,text);logContainer.append(label);
  if(focusedCompany===item.companyId)checkbox.focus();
 }
 }
 $('log-settings-status').textContent=!logs.available?'Log settings unavailable. Check your connection.':!settings.length?'Claim your home and connect an installer to enable sharing.':!logs.canManage?'Sign in as the Home Assistant owner to change this checkbox, or use the homeowner portal.':'';
 $('manage-logs').hidden=!data.home?.claimed||!data.portalUrl;
 if(data.portalUrl)$('manage-logs').href=data.portalUrl;else $('manage-logs').removeAttribute('href');
 renderSupport(data);
}catch(e){renderSupport({...lastConnection,support:{...lastConnection?.support,unavailable:true,request:null}});$('status').hidden=true;$('error').textContent=e.message;if(lastConnection)connectionCard.render({...lastConnection,online:false},lastConnection.setupUrl?authUrl(lastConnection.setupUrl):'');$('log-settings').replaceChildren();logSettingsSignature='';$('log-settings-status').textContent='Log settings unavailable. Check your connection.';}}
async function send(path,body){if(busy)return;busy=true;document.querySelectorAll('button, .log-sharing-choice input').forEach(b=>b.disabled=true);$('error').textContent='';try{const r=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},body:JSON.stringify(body)}),data=await r.json();await refresh();if(!r.ok)throw Error(data.error);$('status').textContent=data.message||'Saved.';if(path==='disconnect'){role('choose');}return data;}catch(e){$(path==='support/decision'?'support-error':'error').textContent=e.message;}finally{busy=false;document.querySelectorAll('button').forEach(b=>b.disabled=false);document.querySelectorAll('.log-sharing-choice input').forEach(input=>input.disabled=!lastConnection?.logs?.canManage||!lastConnection?.logs?.available);}}
async function startSetup(kind,intent,openTab=true){
 if(busy)return;ownerIntent=intent;setupKind=kind;
 // Open during the click so browsers permit the handoff; QR-only setup stays in this tab.
 const tab=openTab?window.open('about:blank','_blank'):null;if(tab)tab.opener=null;
 const result=await send(kind+'-setup',{});
 if(result?.url){if(tab)tab.location.replace(authUrl(result.url));}
 else if(tab)tab.close();
}
$('choose-installer').onclick=()=>{role('installer');void startSetup('installer','signin',false);};
$('choose-owner').onclick=()=>role('owner');$('installer-back').onclick=$('owner-back').onclick=()=>role('choose');
$('installer-continue').onclick=()=>startSetup('installer','signin');$('installer-show-qr').onclick=()=>startSetup('installer','signin',false);
$('owner-sign-in').onclick=()=>startSetup('owner','signin');$('owner-sign-up').onclick=()=>startSetup('owner','signup');
$('retry-owner').onclick=()=>startSetup(setupKind,ownerIntent,false);
$('cancel-owner').onclick=()=>send('disconnect',{});
$('claim-home').onclick=async()=>{
 if(busy)return;
 const tab=window.open('about:blank','_blank');if(tab)tab.opener=null;
 const result=await send('claim-link',{});
 if(result?.url){
  const destination=new URL(result.url),next=destination.pathname+destination.search;
  destination.pathname='/sign-in';destination.search=new URLSearchParams({mode:'signup',next}).toString();
  connectedHome.claimReady(destination.href,result.expiresAt);
  if(tab)tab.location.replace(destination.href);
 }else if(tab)tab.close();
};
$('invite').addEventListener('submit',async e=>{e.preventDefault();$('invitation-status').hidden=true;const result=await send('invitation',{email:$('email').value.trim()});if(result){connectedHome.invited();await refresh();$('invitation-status').textContent=result.message||'Invitation sent.';$('invitation-status').hidden=false;}});
$('disconnect').addEventListener('click',()=>{if(confirm('Disconnect Smarty Homes from this installation? Your home record and local Home Assistant will keep working.'))send('disconnect',{});});
let supportTick,refreshing=false;
async function poll(){
 if(busy||refreshing)return;
 refreshing=true;
 try{await refresh();}finally{refreshing=false;}
}
poll();setInterval(poll,5000);
window.addEventListener?.('focus',poll);

$('support-setup').addEventListener('submit',async e=>{e.preventDefault();const result=await send('support-enable',{setupCode:$('support-code').value.trim()});if(result)$('support-code').value='';});
$('support-disable').onclick=()=>send('support-disable',{});

function renderSupport(data){
 if(supportTick!==undefined){clearInterval(supportTick);supportTick=undefined;}
 const support=data.support||{},home=data.home||{},request=support.request;
 const portal=home.claimed&&data.portalUrl?data.portalUrl+'&page=access':'';
 const panel=$('support-panel');
 const show=(id,visible)=>{$(id).hidden=!visible;};
 const write=(id,text)=>{if($(id).textContent!==text)$(id).textContent=text;show(id,!!text);};
 const link=(id,href)=>{show(id,!!href);if(href)$(id).href=href;else $(id).removeAttribute('href');};
 show('support-settings',home.claimed);
 show('support-setup',home.claimed&&support.available&&!support.enabled&&!support.removalPending);
 show('support-disable',support.enabled);
 link('support-portal',portal);
 write('support-settings-note',support.removalPending?'Removal pending. Support is off locally.':
  !support.enabled?'To allow temporary access, create a setup code in the portal’s Access tab.':
  !support.online?'Reconnecting to the support service.':support.delegated?'You can respond to requests here.':'To respond here, allow decisions in Home Assistant from the portal’s Access tab.');
 const actions=['support-accept','support-decline','support-close','support-extend','support-timer','support-review'];
 if(panel.dataset.request!==(request?.id||'')){
  $('support-error').textContent='';
  panel.dataset.request=request?.id||'';
  for(const id of actions)show(id,false);
 }
 const contacts=!!($('support-email').href||$('support-text').href);
 show('support-email',!request&&!!$('support-email').href);
 show('support-text',!request&&!!$('support-text').href);
 if(!request){
  panel.dataset.state='idle';
  write('support-note','');write('support-reason','');
  for(const id of actions)show(id,false);
  write('support-heading','Request support');
  write('support-description',support.unavailable?'Support status unavailable. Check your connection.':
   support.activeSessions?'Support is active. Sign in as the Home Assistant owner to manage access.':
   contacts?'':!home.companyName?'Connect an installer to request support.':'Your installer hasn’t added a support email or texting number.');
  link('support-review',(support.activeSessions||support.unavailable)&&portal);
  return;
 }
 const pending=request.status==='pending',name=request.technicianName+' from '+request.companyName;
 const deadline=Date.parse(request.expiresAt);
 const manage=support.enabled&&support.delegated;
 const review=portal?$('open-home').dataset.website+'/home-access?home='+encodeURIComponent(home.homeId)+'&request='+encodeURIComponent(request.id):'';
 panel.dataset.state=pending?'pending':request.connected?'connected':'approved';
 write('support-heading',pending?'Access request':request.connected?'Connected to '+request.companyName:'Access approved');
 write('support-description',pending?name+' is requesting '+request.minutes+' minutes of access.':
  request.connected?request.technicianName+' is connected.':!support.online?'Waiting for the support connection.':'Waiting for '+name+' to connect.');
 write('support-reason',pending?request.reason:'');
 write('support-note',pending&&manage&&support.online?'Accepting lets the technician change your Home Assistant settings. Changes can last beyond this session.':
  pending&&!support.enabled?'Set up remote support in Support settings before connecting.':
  pending&&!manage?'Review in the portal or allow in-app decisions in the portal’s Access tab.':
  pending&&!support.online?'Waiting for support to reconnect.':request.aiConsent?'This approval includes AI-assisted support.':'');
 show('support-accept',pending&&manage&&support.online);
 show('support-decline',pending&&manage);
 show('support-close',!pending&&support.enabled);
 show('support-extend',!pending&&manage&&support.online&&request.canExtend);
 link('support-review',(!manage||(pending&&!support.online))&&review);
 show('support-timer',!pending);
 function tick(){
  const remaining=Math.ceil((deadline-Date.now())/1000);
  if(!Number.isFinite(remaining)||remaining<=0){
   clearInterval(supportTick);supportTick=undefined;
   for(const id of actions)show(id,false);
   write('support-heading',pending?'Request expired':'Access ended');
   write('support-description','');write('support-note','');write('support-reason','');
   return;
  }
  if(!pending)write('support-timer',Math.floor(remaining/60)+':'+String(remaining%60).padStart(2,'0')+' left');
 }
 supportTick=setInterval(tick,1000);tick();
 for(const [id,action] of [['accept','approve'],['decline','decline'],['extend','extend'],['close','revoke']]){
  $('support-'+id).onclick=async()=>{
   if(busy||panel.dataset.request!==request.id||!Number.isFinite(deadline)||Date.now()>=deadline)return;
   $('support-error').textContent='';
   await send('support/decision',{requestId:request.id,action,expiresAt:request.expiresAt});
  };
 }
}
