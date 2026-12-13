import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const source=readFileSync(new URL('../smarty_home/web/step-transition.js',import.meta.url),'utf8');
function fixture(reduced=false){
 let id=0,focused='',observed:any;
 const jobs=new Map<number,()=>void>();
 const schedule=(fn:()=>void)=>{jobs.set(++id,fn);return id;};
 const panel=(key:string,height:number)=>({hidden:key!=='choose',inert:false,offsetHeight:height,dataset:{phase:'idle'},querySelector:()=>({focus(){focused=key;}})});
 const container={hidden:false,style:{height:''},dataset:{direction:''}};
 const steps={choose:panel('choose',220),installer:panel('installer',350),owner:panel('owner',280)};
 const context=vm.createContext({window:{matchMedia:()=>({matches:reduced})},setTimeout:schedule,clearTimeout:(id:number)=>jobs.delete(id),requestAnimationFrame:schedule,cancelAnimationFrame:(id:number)=>jobs.delete(id),ResizeObserver:class{constructor(callback:()=>void){observed=callback;}observe(){}unobserve(){}disconnect(){}}});
 vm.runInContext(source,context);
 const controller=context.createStepTransition(container,steps,'choose');
 const tick=()=>{const next=jobs.entries().next().value;if(next){jobs.delete(next[0]);next[1]();}};
 const flush=()=>{let remaining=20;while(jobs.size&&remaining--)tick();assert.equal(jobs.size,0);};
 return {container,steps,controller,jobs,tick,flush,resize:()=>observed(),focused:()=>focused};
}

test('setup transitions preserve one accessible step, resize, and restore focus on Back',()=>{
 const f=fixture();
 assert.equal(f.jobs.size,0,'Initial load should not animate');
 f.controller.show('installer');
 assert.equal(f.steps.choose.inert,true);
 assert.equal(f.container.style.height,'220px');
 f.tick();
 assert.equal(f.steps.choose.hidden,true);
 assert.equal(f.steps.installer.hidden,false);
 assert.equal(f.steps.installer.inert,true);
 assert.equal(f.container.style.height,'350px');
 f.steps.installer.offsetHeight=370;f.resize();
 assert.equal(f.container.style.height,'370px');
 f.flush();
 assert.equal(f.steps.installer.inert,false);
 assert.equal(f.container.style.height,'');
 assert.equal(f.focused(),'installer');
 let returned=false;
 f.controller.show('choose',{back:true,focus:{focus(){returned=true;}}});f.flush();
 assert.equal(f.container.dataset.direction,'back');
 assert.equal(f.steps.choose.hidden,false);
 assert.equal(f.steps.installer.hidden,true);
 assert.equal(returned,true);
});

test('rapid navigation cancels stale work and never focuses a hidden setup',()=>{
 const f=fixture();
 f.controller.show('installer');f.controller.show('choose',{back:true});f.flush();
 assert.equal(f.steps.choose.hidden,false);
 assert.equal(f.steps.choose.inert,false);
 assert.equal(f.steps.installer.hidden,true);
 f.controller.show('installer');f.tick();f.controller.show('owner');f.container.hidden=true;f.flush();
 assert.equal(f.steps.owner.hidden,false);
 assert.equal(f.steps.installer.hidden,true);
 assert.equal(f.focused(),'choose','The hidden container must not steal focus');
});

test('reduced motion changes steps immediately without queued animations',()=>{
 const f=fixture(true);f.controller.show('owner');
 assert.equal(f.jobs.size,0);
 assert.equal(f.steps.choose.hidden,true);
 assert.equal(f.steps.owner.hidden,false);
 assert.equal(f.steps.owner.inert,false);
 assert.equal(f.focused(),'owner');
});
