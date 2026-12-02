/* The dashboard renders only the authenticated installation's allowlisted status. */
function createConnectedHome(get) {
  let emailHome='',emailDirty=false,claimIdentity='',claimExpires=0;
  function clearClaim(){claimExpires=0;get('continue-claim').hidden=true;get('continue-claim').removeAttribute('href');get('claim-home').hidden=false;}
  get('email').addEventListener('input',()=>{emailDirty=true;});
  const stamp=value=>{
    const date=new Date(value||'');
    return Number.isFinite(date.getTime())?date.toLocaleString(undefined,{month:'short',day:'numeric',hour:'numeric',minute:'2-digit'}):'Not yet';
  };
  function render(data) {
    const home=data.home,visible=!!(data.paired&&home?.homeName&&!data.paused);
    get('home-name').hidden=get('connected-home').hidden=!visible;
    if(!visible){
      get('invite').hidden=true;get('email').value='';get('homeowner-name').textContent='';
      get('open-home').removeAttribute('href');get('claim-home-actions').hidden=get('email-handoff').hidden=true;clearClaim();claimIdentity='';emailHome='';emailDirty=false;return;
    }
    const fresh=data.online&&Date.now()-Date.parse(home.lastSeenAt||'')<90000;
    get('home-name').textContent=home.homeName;
    get('claim-state').textContent=home.claimed?'Claimed':'Awaiting homeowner';
    get('claim-state').dataset.state=home.claimed?'claimed':'pending';
    get('homeowner').hidden=!home.claimed;
    get('homeowner-name').textContent=home.claimed?(home.ownerName||'Homeowner'):'';
    get('company').textContent=home.companyName||'No installer linked';
    get('installer-approval').hidden=!home.companyName||home.installerStatus!=='pending';
    get('connection-health').textContent=fresh?'Online':'Reconnecting';
    get('connection-health').dataset.state=fresh?'online':'offline';
    get('last-contact').textContent=stamp(home.lastSeenAt);
    get('last-report').textContent=stamp(home.lastReportAt);
    const reportFresh=Date.now()-Date.parse(home.lastReportAt||'')<180000;
    get('report-state').textContent=data.reportFailed?'Report pending · retrying':!home.lastReportAt?'Waiting for first report':reportFresh&&fresh?'Health reports up to date':'Waiting for a fresh report';
    get('cached-status').hidden=!!fresh;
    get('open-home').href=data.portalUrl||get('open-home').dataset.website;
    get('open-home').hidden=!home.claimed;
    const canClaim=!home.claimed&&home.canInvite;
    get('claim-home-actions').hidden=get('email-handoff').hidden=!canClaim;
    const identity=home.homeId+':'+home.email;
    if(!canClaim||identity!==claimIdentity||Date.now()>=claimExpires)clearClaim();
    claimIdentity=identity;
    get('claim-account-hint').textContent=home.email?'Sign in or create an account with '+home.email+' to claim this home.':'Sign in or create an account to claim this home.';
    get('invite').hidden=home.claimed||!home.canInvite;
    if(home.claimed){get('email').value='';emailDirty=false;}
    else if(emailHome!==home.homeId||!emailDirty){get('email').value=home.email||'';emailHome=home.homeId;emailDirty=false;}
    const invitation=home.invitation||{state:'none'};
    const state=invitation.state;
    const text={none:'Send the homeowner a link to sign in and claim their home.',prepared:'You can email the homeowner a claim link.',sent:'Claim link emailed · awaiting claim',expired:'Claim link expired · email a new one',failed:'Email couldn’t be sent · try again',revoked:'Email a new claim link to the homeowner.'};
    get('invitation-state').hidden=home.claimed;
    get('invitation-state').textContent=text[state]||text.none;
    get('invitation-state').dataset.state=state;
    get('invitation-date').hidden=home.claimed||state!=='sent';
    get('invitation-date').textContent=state==='sent'?'Sent '+stamp(invitation.sentAt)+' · expires '+stamp(invitation.expiresAt):'';
    get('send-invitation').textContent=state==='sent'?'Resend claim link':'Email claim link';
  }
  return {render,claimReady(link,expiresAt){claimExpires=Date.parse(expiresAt);get('continue-claim').href=link;get('continue-claim').hidden=false;get('claim-home').hidden=true;},invited(){emailDirty=false;clearClaim();},offline(){
    get('connection-health').textContent='Connection unavailable';get('connection-health').dataset.state='offline';
    get('cached-status').hidden=false;get('report-state').textContent='Waiting for a fresh report';
  }};
}
