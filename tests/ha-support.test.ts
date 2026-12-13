import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import { randomUUID } from 'node:crypto';

test('support panel distinguishes approval from live access, counts down and removes expired actions',async()=>{
  const nodes=new Map<string,any>(),sent:unknown[]=[];
  const get=(id:string)=>{
    if(!nodes.has(id))nodes.set(id,{dataset:{website:'https://portal.test'},removeAttribute(key:string){delete this[key as keyof typeof this];}});
    return nodes.get(id);
  };
  let now=Date.now(),tick:()=>void=()=>{};
  const ctx=vm.createContext({$:get,Date:class extends Date{static now(){return now;}},busy:false,supportTick:undefined,
    setInterval(fn:()=>void){tick=fn;return 1;},clearInterval(){},send:(path:string,body:unknown)=>sent.push([path,JSON.stringify(body)])});
  const app=readFileSync(new URL('../smarty_home/web/app.js',import.meta.url),'utf8');
  vm.runInContext(app.slice(app.indexOf('function renderSupport(')),ctx);
  const home={claimed:true,homeId:randomUUID(),companyName:'Bright'};
  const request={id:randomUUID(),minutes:30,companyName:'Bright',technicianName:'Riley',reason:'Repair',status:'pending',expiresAt:new Date(now+1800000).toISOString(),canExtend:true,connected:false};
  const render=(delegated=true)=>ctx.renderSupport({home,portalUrl:'https://portal.test/open-home?home='+home.homeId,support:{enabled:true,online:true,delegated,request}});
  render(false);
  assert.equal(get('support-accept').hidden,true);
  assert.equal(get('support-review').href,'https://portal.test/home-access?home='+home.homeId+'&request='+request.id);
  render();
  assert.match(get('support-description').textContent,/Riley from Bright.*30 minutes/);
  assert.equal(get('support-decline').hidden,false);
  await get('support-accept').onclick();
  assert.deepEqual(sent,[['support/decision',JSON.stringify({requestId:request.id,action:'approve',expiresAt:request.expiresAt})]]);
  request.status='approved';render();
  assert.match(get('support-description').textContent,/Waiting/);
  assert.equal(get('support-timer').textContent,'30:00 left');
  request.connected=true;render();now+=1000;tick();
  assert.equal(get('support-heading').textContent,'Connected to Bright');
  assert.equal(get('support-timer').textContent,'29:59 left');
  assert.equal(get('support-extend').hidden,false);
  request.canExtend=false;render();
  assert.equal(get('support-extend').hidden,true);assert.equal(get('support-close').hidden,false);
  now+=1800000;tick();
  assert.equal(get('support-close').hidden,true);assert.equal(get('support-heading').textContent,'Access ended');
});
