import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

function fixture(fetch:Function){
 const nodes:Record<string,any>={};
 const get=(id:string)=>nodes[id]??={dataset:{},removeAttribute(key:string){delete this[key]}};
 const ctx=vm.createContext({fetch});
 vm.runInContext(readFileSync(new URL('../smarty_home/web/apps.js',import.meta.url),'utf8'),ctx);
 return {get,update:ctx.createSmartyApps(get)};
}

test('shows local links, updates and fallback guides without changing apps',async()=>{
 let calls=0;
 const {get,update}=fixture(async(path:string)=>{
  assert.equal(path,'apps');
  calls++;
  return {ok:true,json:async()=>({scenes:{status:'ready'},dash:{status:'ready',slug:'local_home_pad',version:'0.3.93',update:true}})};
 });
 await update(false);
 assert.equal(calls,0);
 await update(true);
 await update(true);
 assert.equal(calls,1);
 assert.equal(get('scenes-open').href,'/smarty-scene-designer');
 assert.equal(get('dash-open').href,'/config/app/local_home_pad/info');
 assert.match(get('dash-status').textContent,/0.3.93 · Update available/);
 assert.equal(get('dash-guide').hidden,false);
 await update(false);
 assert.equal(get('dash-open').href,undefined);
});

test('discovery failures and unsafe slugs never create launch links',async()=>{
 const {get,update}=fixture(async()=>({ok:true,json:async()=>({dash:{status:'ready',slug:'../invalid'}})}));
 await update(true);
 assert.equal(get('dash-open').hidden,true);
 assert.equal(get('scenes-status').textContent,'Status unavailable');
 assert.equal(get('scenes-guide').hidden,false);
});

test('late response cannot restore links after disconnect',async()=>{
 let finish:any;
 const {get,update}=fixture(()=>new Promise(resolve=>{finish=resolve}));
 const pending=update(true);
 update(false);
 finish({ok:true,json:async()=>({scenes:{status:'ready'}})});
 await pending;
 assert.equal(get('scenes-open').hidden,true);
});
