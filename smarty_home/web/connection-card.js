/* One waiting surface for both installer and homeowner handoffs. */
function connectionState(data, now=Date.now()) {
  if(data.paused)return 'cancelled';
  if(data.paired){const lastSeen=Date.parse(data.home?.lastSeenAt||'');return data.online&&(!Number.isFinite(lastSeen)||now-lastSeen<90000)?'connected':'offline';}
  if(data.home?.state==='cancelled')return 'cancelled';
  const expires=Date.parse(data.setupExpiresAt||data.home?.expiresAt||'');
  if(data.home?.state==='expired'||(Number.isFinite(expires)&&expires<=now))return 'expired';
  if(!data.setupUrl)return 'preparing';
  if(data.online===false)return 'offline';
  return 'waiting';
}
function createConnectionCard(get) {
  let lastQR='',revision=0,expiryTimer;
  function render(data,link){
    if(expiryTimer!==undefined){clearInterval(expiryTimer);expiryTimer=undefined;}
    const state=connectionState(data),terminal=data.paired||['connected','expired','cancelled'].includes(state);
    get('connection-card').hidden=!(data.pending||data.paired);
    get('connection-card').dataset.state=state;
    get('connection-details').hidden=terminal||!data.setupUrl;
    get('continue-owner').hidden=terminal||!data.setupUrl;
    const title={waiting:'Waiting for connection',connected:'You’re connected.',expired:'This setup link expired',cancelled:'Setup cancelled',offline:'Checking your connection',preparing:'Getting setup ready'};
    const description={waiting:'Finish setup in Smarty Homes.',connected:data.home?.claimed===false?'Claim your home to manage it in Smarty Homes.':'',expired:'Cancel this setup and start again for a fresh link.',cancelled:'This setup is no longer available.',offline:'We’ll check again automatically.',preparing:'Retry if your connection was interrupted.'};
    get('connection-title').textContent=title[state];get('pending-status').textContent=description[state];
    get('pending-status').hidden=!description[state];
    const lastSeen=new Date(data.home?.lastSeenAt||'');
    const showTime=data.paired&&!data.paused&&Number.isFinite(lastSeen.getTime());
    get('last-connection').hidden=!showTime;
    get('last-contact').textContent=showTime?lastSeen.toLocaleString(undefined,{month:'short',day:'numeric',hour:'numeric',minute:'2-digit'}):'';
    const code=data.setupCode||'';
    get('match-code').textContent=code.length===8?code.slice(0,4)+'–'+code.slice(4):code;
    const expires=Date.parse(data.setupExpiresAt||data.home?.expiresAt||'');
    get('connection-expiry').hidden=terminal||!data.pending||!Number.isFinite(expires);
    function updateCountdown(){
      const seconds=Math.max(0,Math.ceil((expires-Date.now())/1000));
      get('connection-expiry').textContent='Link expires in '+Math.floor(seconds/60)+':'+String(seconds%60).padStart(2,'0');
      if(seconds===0&&!terminal)render(data,link);
    }
    if(!terminal&&data.pending&&Number.isFinite(expires)){
      updateCountdown();
      expiryTimer=setInterval(updateCountdown,1000);
    }else get('connection-expiry').textContent='';
    if(terminal||!link){
      revision++;lastQR='';get('continue-owner').removeAttribute('href');
      get('connection-qr').getContext('2d')?.clearRect(0,0,192,192);return;
    }
    get('continue-owner').href=link;
    if(link!==lastQR){
      lastQR=link;const current=++revision;
      get('connection-qr').hidden=false;get('qr-fallback').hidden=true;
      SmartyQRCode.render(get('connection-qr'),link).catch(()=>{
        if(current!==revision)return;
        get('connection-qr').hidden=true;get('qr-fallback').hidden=false;
      });
    }
  }
  return {render};
}
