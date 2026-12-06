const $=id=>document.getElementById(id);let csrf='',busy=false,mode='choose',pending=false,ownerIntent='signup',setupKind='owner';
const roleSteps=createStepTransition($('setup'),{choose:$('choose-role'),installer:$('installer-setup'),owner:$('owner-setup')},'choose');
const connectionCard=createConnectionCard($);
const connectedHome=createConnectedHome($);
let lastConnection=null;
function authUrl(link){const destination=new URL(link);const next=destination.pathname+destination.search;destination.pathname='/sign-in';destination.search=new URLSearchParams({mode:setupKind==='installer'?'signin':ownerIntent,next}).toString();return destination.href;}
function role(value){const previous=mode;mode=value;roleSteps.show(value,{back:value==='choose',focus:value==='choose'&&previous!=='choose'?$(`choose-${previous}`):undefined});$('error').textContent='';}
async function refresh(){try{
 const r=await fetch('status',{cache:'no-store'}),data=await r.json();
 if(!r.ok){lastConnection=null;$('setup').hidden=true;$('owner-pending').hidden=true;$('pending-actions').hidden=true;$('connection-card').hidden=true;$('connected').hidden=true;$('home-name').hidden=true;$('connected-home').hidden=true;$('authorize').hidden=true;connectedHome.render({});if(r.status===403){$('authorize').hidden=false;$('user-id').textContent=data.userId||'Sign in to Home Assistant again.';}throw Error(data.error)}
 lastConnection=data;
 csrf=data.csrf;pending=data.pending;setupKind=data.setupKind||setupKind;
 $('status').hidden=!data.paused;$('authorize').hidden=true;$('setup').hidden=data.paired||pending||data.paused;$('owner-pending').hidden=!pending;$('pending-actions').hidden=!pending;$('connected').hidden=!data.paired||data.paused;
 $('status').textContent=data.paused?'Disconnected locally. Waiting to notify the platform.':data.online?'Connected securely':'Unable to reach the platform';
 connectionCard.render(data,data.setupUrl?authUrl(data.setupUrl):'');
 if(pending){$('pending-description').textContent=setupKind==='installer'?'Choose your company, customer and home in the portal, or scan to continue on your phone.':'Continue in the portal, or scan to sign in and authorize your home on your phone.';$('retry-owner').hidden=!!data.setupUrl||data.paused;}
 connectedHome.render(data);
 const support=data.support||{},claimed=data.home?.claimed,active=support.activeSessions>0;
 $('support-state').textContent=active?'In progress':support.enabled?(support.online?'Ready':'Reconnecting'):'Off';
 $('support-state').dataset.state=active||support.online?'online':'pending';
 $('support-description').textContent=support.removalPending?'Support is off locally. Waiting to confirm removal in the portal.':!claimed?'Claim your home before enabling remote support.':active?'An approved support session is open. Turn off remote support to close access now.':support.enabled?'Each session needs your approval in Smarty Homes. Access closes automatically when the session ends.':'Enable support here, then approve each technician’s access in Smarty Homes.';
 $('support-setup').hidden=!claimed||!support.available||support.enabled||support.removalPending;
 $('support-disable').hidden=!support.enabled;
}catch(e){$('status').hidden=true;$('error').textContent=e.message;if(lastConnection)connectionCard.render({...lastConnection,online:false},lastConnection.setupUrl?authUrl(lastConnection.setupUrl):'');connectedHome.offline();}}
async function send(path,body){if(busy)return;busy=true;document.querySelectorAll('button').forEach(b=>b.disabled=true);$('error').textContent='';try{const r=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},body:JSON.stringify(body)}),data=await r.json();await refresh();if(!r.ok)throw Error(data.error);$('status').textContent=data.message||'Saved.';if(path==='disconnect'){role('choose');}return data;}catch(e){$('error').textContent=e.message;}finally{busy=false;document.querySelectorAll('button').forEach(b=>b.disabled=false);}}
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
refresh();setInterval(()=>{if(!busy)refresh();},5000);

$('support-setup').addEventListener('submit',async e=>{e.preventDefault();const result=await send('support-enable',{setupCode:$('support-code').value.trim()});if(result)$('support-code').value='';});
$('support-disable').onclick=()=>send('support-disable',{});
