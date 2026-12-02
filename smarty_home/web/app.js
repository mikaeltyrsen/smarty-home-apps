const $=id=>document.getElementById(id);let csrf='',busy=false,mode='choose',pending=false,ownerIntent='signup',setupKind='owner';
const roleSteps=createStepTransition($('setup'),{choose:$('choose-role'),installer:$('installer-setup'),owner:$('owner-setup')},'choose');
const connectionCard=createConnectionCard($);
function authUrl(link){const destination=new URL(link);const next=destination.pathname+destination.search;destination.pathname='/sign-in';destination.search=new URLSearchParams({mode:setupKind==='installer'?'signin':ownerIntent,next}).toString();return destination.href;}
function role(value){const previous=mode;mode=value;roleSteps.show(value,{back:value==='choose',focus:value==='choose'&&previous!=='choose'?$(`choose-${previous}`):undefined});$('error').textContent='';}
async function refresh(){try{
 const r=await fetch('status',{cache:'no-store'}),data=await r.json();
 if(!r.ok){$('setup').hidden=true;$('owner-pending').hidden=true;$('pending-actions').hidden=true;$('connection-card').hidden=true;$('connected').hidden=true;$('home-name').hidden=true;$('connected-home').hidden=true;$('authorize').hidden=true;if(r.status===403){$('authorize').hidden=false;$('user-id').textContent=data.userId||'Sign in to Home Assistant again.';}throw Error(data.error)}
 csrf=data.csrf;pending=data.pending;setupKind=data.setupKind||setupKind;
 $('status').hidden=!data.paused;$('authorize').hidden=true;$('setup').hidden=data.paired||pending||data.paused;$('owner-pending').hidden=!pending;$('pending-actions').hidden=!pending;$('connected').hidden=!data.paired||data.paused;
 $('status').textContent=data.paused?'Disconnected locally. Waiting to notify the platform.':data.online?'Connected securely':'Unable to reach the platform';
 connectionCard.render(data,data.setupUrl?authUrl(data.setupUrl):'');
 if(pending){$('pending-description').textContent=setupKind==='installer'?'Choose your company, customer and home in the portal, or scan to continue on your phone.':'Continue in the portal, or scan to sign in and authorize your home on your phone.';$('retry-owner').hidden=!!data.setupUrl||data.paused;}
 const home=data.home;
 $('home-name').hidden=$('connected-home').hidden=!(data.paired&&home?.homeName&&!data.paused);
 if(data.paired&&home?.homeName){$('home-name').textContent=home.homeName;$('company').textContent=home.companyName?'Installer: '+home.companyName:'No installer is linked.';$('invite').hidden=home.claimed||home.installerStatus!=='pending';if(document.activeElement!==$('email'))$('email').value=home.email||'';}else{$('invite').hidden=true;}
 if(data.paused)$('invite').hidden=true;
}catch(e){$('status').hidden=true;$('error').textContent=e.message;$('connection-card').dataset.state='offline';}}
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
$('invite').addEventListener('submit',async e=>{e.preventDefault();$('invitation-status').hidden=true;const result=await send('invitation',{email:$('email').value.trim()});if(result){$('invitation-status').textContent=result.message||'Invitation sent.';$('invitation-status').hidden=false;}});
$('disconnect').addEventListener('click',()=>{if(confirm('Disconnect Smarty Home from this installation? Your home record and local Home Assistant will keep working.'))send('disconnect',{});});
refresh();setInterval(()=>{if(!busy)refresh();},5000);
