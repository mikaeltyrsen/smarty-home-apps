const $=id=>document.getElementById(id);let csrf='',busy=false,mode='choose',pending=false,ownerIntent='signin';
const roleSteps=createStepTransition($('setup'),{choose:$('choose-role'),installer:$('installer-setup'),owner:$('owner-setup')},'choose');
function authUrl(link){const destination=new URL(link);const next=destination.pathname+destination.search;destination.pathname='/sign-in';destination.search=new URLSearchParams({mode:ownerIntent,next}).toString();return destination.href;}
function role(value){const previous=mode;mode=value;roleSteps.show(value,{back:value==='choose',focus:value==='choose'&&previous!=='choose'?$(`choose-${previous}`):undefined});$('error').textContent='';}
async function refresh(){try{
 const r=await fetch('status',{cache:'no-store'}),data=await r.json();
 if(!r.ok){$('setup').hidden=true;$('owner-pending').hidden=true;$('connected').hidden=true;$('authorize').hidden=true;if(r.status===403){$('authorize').hidden=false;$('user-id').textContent=data.userId||'Sign in to Home Assistant again.';}throw Error(data.error)}
 csrf=data.csrf;pending=data.pending;$('status').hidden=!data.paused&&!pending&&!data.paired;$('authorize').hidden=true;$('setup').hidden=data.paired||pending||data.paused;$('owner-pending').hidden=!pending;$('connected').hidden=!data.paired;
 $('status').textContent=data.paused?'Disconnected locally. Waiting to notify the platform.':pending?'Let’s link your account.':data.paired?data.online?'Connected securely':'Unable to reach the platform':'Let’s get your home connected.';
 if(pending){const state=data.home?.state;const expired=state==='expired'||state==='cancelled';$('continue-owner').hidden=!data.setupUrl||expired||data.paused;if(data.setupUrl)$('continue-owner').href=authUrl(data.setupUrl);$('retry-owner').hidden=!!data.setupUrl||data.paused;$('pending-status').textContent=expired?'This setup has ended. Cancel and start again for a fresh link.':'Waiting for you to connect in Smarty Home…';}
 const home=data.home;
 if(data.paired&&home?.homeName){$('home-name').textContent=home.homeName;$('company').textContent=home.companyName?'Installer: '+home.companyName:'Your home is connected. No installer is linked.';$('claim').textContent=home.claimed?'Owned by you or the homeowner':'Awaiting customer claim';$('invite').hidden=home.claimed||home.installerStatus!=='pending';if(document.activeElement!==$('email'))$('email').value=home.email||'';}else{$('invite').hidden=true;}
 if(data.paused)$('invite').hidden=true;
}catch(e){$('status').hidden=true;$('error').textContent=e.message;}}
async function send(path,body){if(busy)return;busy=true;document.querySelectorAll('button').forEach(b=>b.disabled=true);$('error').textContent='';try{const r=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},body:JSON.stringify(body)}),data=await r.json();await refresh();if(!r.ok)throw Error(data.error);$('status').textContent=data.message||'Saved.';if(path==='disconnect'){role('choose');$('code').value='';}return data;}catch(e){$('error').textContent=e.message;}finally{busy=false;document.querySelectorAll('button').forEach(b=>b.disabled=false);}}
$('choose-installer').onclick=()=>role('installer');$('choose-owner').onclick=()=>role('owner');$('installer-back').onclick=$('owner-back').onclick=()=>role('choose');
async function startOwner(intent){
 if(busy)return;ownerIntent=intent;
 // Open synchronously so browsers permit the tab, then navigate after the secure activation exists.
 const tab=window.open('about:blank','_blank');if(tab)tab.opener=null;
 const result=await send('owner-setup',{});
 if(result?.url){if(tab)tab.location.replace(authUrl(result.url));else $('status').textContent='Use Continue to sign in and authorize your home.';}
 else if(tab)tab.close();
}
$('owner-sign-in').onclick=()=>startOwner('signin');$('owner-sign-up').onclick=()=>startOwner('signup');$('retry-owner').onclick=()=>startOwner(ownerIntent);
$('cancel-owner').onclick=()=>send('disconnect',{});
$('pair').addEventListener('submit',e=>{e.preventDefault();send('pair',{setupCode:$('code').value.trim()});});$('invite').addEventListener('submit',e=>{e.preventDefault();send('invitation',{email:$('email').value.trim()});});$('disconnect').addEventListener('click',()=>{if(confirm('Disconnect Smarty Home from this installation? Your home record and local Home Assistant will keep working.'))send('disconnect',{});});refresh();setInterval(()=>{if(!busy)refresh();},5000);
