import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

test('HA account buttons open sign-in/signup directly, with a popup-blocked fallback',async()=>{
 const source=readFileSync(new URL('../smarty_home/web/app.js',import.meta.url),'utf8');
 const card=readFileSync(new URL('../smarty_home/web/connection-card.js',import.meta.url),'utf8');
 const transitions=readFileSync(new URL('../smarty_home/web/step-transition.js',import.meta.url),'utf8');
 for(const [button,intent,blocked] of [['owner-sign-in','signin',false],['owner-sign-up','signup',false],['owner-sign-in','signin',true],['choose-installer','signin',true],['claim-home','signup',false],['claim-home','signup',true]] as const){
  const nodes=new Map<string,any>(),events:string[]=[],token='A'.repeat(43),setupUrl='https://smartyhome.example/'+(button==='claim-home'?'claim-home':'connect-home')+'?token='+token;
  const node=(id:string)=>{if(!nodes.has(id))nodes.set(id,{hidden:false,disabled:false,value:'',textContent:'',dataset:{},style:{},focus(){},replaceChildren(){},querySelector(){return null;},removeAttribute(){},getContext(){return{clearRect(){}};},addEventListener(){}});return nodes.get(id);};
  let pending=false,navigated='';
  const popup={opener:{},location:{replace:(url:string)=>{navigated=url;}},close(){}};
  const context=vm.createContext({URL,URLSearchParams,setInterval(){},clearInterval(){},confirm(){return false;},ResizeObserver:class{observe(){}unobserve(){}},setTimeout,clearTimeout,requestAnimationFrame:()=>1,cancelAnimationFrame(){},
   document:{getElementById:node,querySelectorAll:()=>[],activeElement:null},
   SmartyQRCode:{render:async()=>{}},
   window:{matchMedia:()=>({matches:true}),open:()=>{events.push('open');return blocked?null:popup;}},
   fetch:async(path:string)=>{
    if(path==='owner-setup'||path==='installer-setup'||path==='claim-link'){events.push('activate');pending=true;return{ok:true,json:async()=>({url:setupUrl,expiresAt:new Date(Date.now()+900000).toISOString()})};}
    return{ok:true,json:async()=>({csrf:'fixture',pending,paused:false,setupUrl,paired:button==='claim-home',home:button==='claim-home'?{homeId:'fixture',homeName:'Cedar House',claimed:false,canInvite:true,email:'owner@example.test'}:{state:'pending'}})};
   },
  });
  vm.runInContext(transitions,context);vm.runInContext(card,context);vm.runInContext(readFileSync(new URL('../smarty_home/web/connected-home.js',import.meta.url),'utf8'),context);vm.runInContext(readFileSync(new URL('../smarty_home/web/apps.js',import.meta.url),'utf8'),context);vm.runInContext(source,context);await new Promise(r=>setImmediate(r));
  await node(button).onclick();await new Promise(r=>setImmediate(r));
  assert.deepEqual(events,button==='choose-installer'?['activate']:['open','activate'],'The tab must open during the click, before async activation');
  const target=new URL(blocked?node(button==='claim-home'?'continue-claim':'continue-owner').href:navigated);
  assert.equal(target.pathname,'/sign-in');assert.equal(target.searchParams.get('mode'),intent);
  assert.equal(target.searchParams.get('next'),(button==='claim-home'?'/claim-home':'/connect-home')+'?token='+token);
  if(!blocked)assert.equal(popup.opener,null);else assert.equal(node(button==='claim-home'?'continue-claim':'continue-owner').hidden,false);
 }
});
