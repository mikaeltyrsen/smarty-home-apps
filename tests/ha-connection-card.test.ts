import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
test('waiting card stops for expiry/cancellation/connection and removes the setup link',async()=>{
 const nodes=new Map<string,any>();const qrLinks:string[]=[];
 const get=(id:string)=>{if(!nodes.has(id))nodes.set(id,{hidden:false,dataset:{},textContent:'',href:'',removeAttribute(name:string){delete this[name];},getContext:()=>({clearRect(){}})});return nodes.get(id);};
 const c=vm.createContext({Date,setInterval:()=>1,clearInterval(){},SmartyQRCode:{render:async(_canvas:unknown,link:string)=>{qrLinks.push(link);}}});
 vm.runInContext(readFileSync(new URL('../smarty_home/web/connection-card.js',import.meta.url),'utf8'),c);
 const card=c.createConnectionCard(get);const data={pending:true,online:true,setupCode:'ABCD1234',setupUrl:'https://example.test/connect',setupExpiresAt:new Date(Date.now()+60000).toISOString()};
 card.render(data,data.setupUrl);assert.equal(get('connection-card').dataset.state,'waiting');assert.equal(get('match-code').textContent,'ABCD–1234');assert.equal(qrLinks[0],get('continue-owner').href);
 card.render({...data,online:false},data.setupUrl);assert.equal(get('connection-card').dataset.state,'offline');
 for(const [change,state] of [[{setupExpiresAt:new Date(0).toISOString()},'expired'],[{paused:true},'cancelled'],[{pending:false,paired:true},'connected']] as const){
  card.render({...data,...change},data.setupUrl);assert.equal(get('connection-card').dataset.state,state);assert.equal(get('connection-details').hidden,true);assert.equal(get('continue-owner').href,undefined);
 }
});

test('countdown ticks each second, expires locally, and stops after connecting',()=>{
 let now=Date.parse('2026-12-01T12:00:00Z'),tick:(()=>void)|undefined;
 class Clock extends Date { static now(){return now;} }
 const nodes=new Map<string,any>();
 const get=(id:string)=>{if(!nodes.has(id))nodes.set(id,{hidden:false,dataset:{},textContent:'',href:'',removeAttribute(name:string){delete this[name];},getContext:()=>({clearRect(){}})});return nodes.get(id);};
 const c=vm.createContext({Date:Clock,setInterval(fn:()=>void,delay:number){assert.equal(delay,1000);tick=fn;return 1;},clearInterval(){tick=undefined;},SmartyQRCode:{render:async()=>{}}});
 vm.runInContext(readFileSync(new URL('../smarty_home/web/connection-card.js',import.meta.url),'utf8'),c);
 const card=c.createConnectionCard(get),data={pending:true,online:true,setupUrl:'https://example.test/connect',setupExpiresAt:new Date(now+61000).toISOString()};
 card.render(data,data.setupUrl);assert.equal(get('connection-expiry').textContent,'Link expires in 1:01');
 now+=1000;tick!();assert.equal(get('connection-expiry').textContent,'Link expires in 1:00');
 now+=1000;tick!();assert.equal(get('connection-expiry').textContent,'Link expires in 0:59');
 now+=59000;tick!();assert.equal(get('connection-card').dataset.state,'expired');assert.equal(tick,undefined);assert.equal(get('continue-owner').href,undefined);
 card.render({...data,setupExpiresAt:new Date(now+60000).toISOString()},data.setupUrl);assert.ok(tick);
 card.render({...data,pending:false,paired:true},data.setupUrl);assert.equal(tick,undefined);assert.equal(get('connection-expiry').hidden,true);
 card.render({...data,pending:false,paired:true,online:false},data.setupUrl);assert.equal(tick,undefined);assert.equal(get('connection-card').dataset.state,'offline');
 assert.equal(get('connection-details').hidden,true);assert.equal(get('continue-owner').href,undefined,'Connected homes must never redisplay their consumed setup link');
 card.render({paired:true,online:true,home:{claimed:false}},'');assert.equal(get('connection-card').hidden,false);assert.match(get('pending-status').textContent,/Claim your home/);
 const lastSeenAt=new Date(now).toISOString();
 card.render({paired:true,online:true,home:{claimed:true,lastSeenAt}},'');
 assert.equal(get('pending-status').hidden,true);assert.equal(get('last-connection').hidden,false);
 const stamp=get('last-contact').textContent;assert.ok(stamp);
 now+=120000;card.render({paired:true,online:true,home:{claimed:true,lastSeenAt}},'');
 assert.equal(get('connection-card').dataset.state,'offline');assert.equal(get('last-contact').textContent,stamp);
 card.render(data,data.setupUrl);assert.equal(get('last-connection').hidden,true);
});
