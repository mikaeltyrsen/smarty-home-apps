import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
function fixture(){
 const nodes=new Map<string,any>();
 const get=(id:string)=>{if(!nodes.has(id))nodes.set(id,{hidden:false,textContent:'',value:'',href:'',dataset:{website:'https://smarty.example'},handlers:{},addEventListener(event:string,fn:any){this.handlers[event]=fn;},removeAttribute(name:string){delete this[name];}});return nodes.get(id);};
 const ctx=vm.createContext({});vm.runInContext(readFileSync(new URL('../smarty_home/web/connected-home.js',import.meta.url),'utf8'),ctx);
 return {get,view:ctx.createConnectedHome(get)};
}
const home={homeId:'550e8400-e29b-41d4-a716-446655440000',homeName:'Maple House',claimed:false,canInvite:true,email:'owner@example.test',companyName:'Bright Home',installerStatus:'pending',lastSeenAt:new Date().toISOString(),lastReportAt:new Date().toISOString(),invitation:{state:'sent',sentAt:new Date().toISOString(),expiresAt:new Date(Date.now()+86400000).toISOString()}};
test('HA subscriptions offer signup, show unpaid errors, and clear after removal or disconnect',()=>{
 const {view,get}=fixture();
 const subscription={id:'550e8400-e29b-41d4-a716-446655440001',title:'Home care',amountCents:2000,currency:'USD',interval:'month',status:'pending',currentPeriodEnd:null};
 const render=(s:unknown)=>view.render({paired:true,online:true,home:{...home,serviceSubscription:s}});
 render(null);assert.equal(get('service-subscription').hidden,true);
 render(subscription);assert.equal(get('service-subscription').hidden,false);assert.equal(get('service-subscription-link').textContent,'Subscribe ↗');assert.match(get('service-subscription-price').textContent,/20\.00 \/ month/);
 assert.equal(get('service-subscription-link').href,'https://smarty.example/service-subscriptions/'+subscription.id);
 render({...subscription,status:'active',currentPeriodEnd:new Date(Date.now()+86400000).toISOString()});assert.equal(get('service-subscription-warning').hidden,true);assert.equal(get('service-subscription-status').textContent,'Active');
 render({...subscription,status:'past_due'});assert.equal(get('service-subscription-warning').hidden,false);assert.equal(get('service-subscription-status').textContent,'Payment overdue');assert.equal(get('service-subscription-link').textContent,'Resolve payment ↗');
 render({...subscription,status:'active',currentPeriodEnd:'2020-01-01'});assert.equal(get('service-subscription-warning').hidden,false);
 render(null);assert.equal(get('service-subscription').hidden,true);assert.equal(get('service-subscription-link').href,undefined);
 render(subscription);view.render({});assert.equal(get('service-subscription').hidden,true);assert.equal(get('service-subscription-link').href,undefined);
});
test('claimed home replaces invitation form with homeowner; revoked company disappears',()=>{
 const {view,get}=fixture();view.render({paired:true,online:true,home});assert.equal(get('invite').hidden,false);assert.match(get('invitation-state').textContent,/emailed/);
 view.render({paired:true,online:true,home:{...home,claimed:true,canInvite:false,email:null,ownerName:'Example Owner',companyName:null,installerStatus:null,invitation:{state:'claimed'}}});
 assert.equal(get('invite').hidden,true);assert.equal(get('email').value,'');assert.equal(get('homeowner-name').textContent,'Example Owner');assert.equal(get('company').textContent,'No installer linked');assert.equal(get('invitation-state').hidden,true);
 view.render({});assert.equal(get('connected-home').hidden,true);assert.equal(get('homeowner-name').textContent,'');assert.equal(get('open-home').href,undefined);
});
test('polling preserves edited email, expired/failed invitations can be resent',()=>{
 const {view,get}=fixture();view.render({paired:true,online:true,home});get('email').value='corrected@example.test';get('email').handlers.input();
 for(const state of ['expired','failed','prepared']){view.render({paired:true,online:false,home:{...home,invitation:{state}}});assert.equal(get('email').value,'corrected@example.test');assert.equal(get('invite').hidden,false);assert.notEqual(get('invitation-state').textContent,'Invitation sent · awaiting claim');}
});
test('dashboard keeps the last connection in the header and leaves reports to the portal',()=>{
 const html=readFileSync(new URL('../smarty_home/web/index.html',import.meta.url),'utf8');
 assert.match(html,/id="connection-title".*Last connection .*id="last-contact"/);
 assert.doesNotMatch(html,/claim-state|last-report|report-state|connection-health|Last health report/);
});
test('account and installer actions follow the selected home and available contacts',()=>{
 const {get,view}=fixture();
 const portalUrl='https://smarty.example/open-home?home='+home.homeId;
 const render=(fields:object)=>view.render({paired:true,online:true,portalUrl,home:{...home,claimed:true,installerStatus:'active',...fields}});
 const contacts={installerAddress:'12 Main St\nAustin, TX 78701\nUS',installerEmail:'help+home@example.test',installerSms:'+12125550124'};
 const checkCleared=()=>{
  for(const id of ['installer-address','installer-email','installer-text'])assert.equal(get(id).textContent,'');
  for(const id of ['support-email','support-text'])assert.equal(get(id).href,undefined);
 };
 const html=readFileSync(new URL('../smarty_home/web/index.html',import.meta.url),'utf8');
 assert.match(html,/id="installer-settings"[^>]*>Change installer ↗/);
 assert.doesNotMatch(html,/<a id="installer-(email|text)"/);
 render(contacts);
 assert.equal(get('open-home').href,portalUrl+'&page=account');
 assert.equal(get('installer-settings').href,portalUrl+'&page=access');
 assert.equal(get('installer-address').textContent,contacts.installerAddress);
 assert.equal(get('installer-email').textContent,contacts.installerEmail);
 assert.equal(get('installer-text').textContent,'Text +1 (212) 555-0124');
 assert.equal(get('support-email').href,'mailto:help+home@example.test?subject=Home%20Assistant%20support%20request');
 assert.equal(get('support-text').href,'sms:+12125550124');
 render({installerEmail:'help@example.test'});
 assert.equal(get('installer-address').textContent,'');
 assert.equal(get('installer-text').textContent,'');assert.equal(get('support-text').href,undefined);
 render({installerSms:'+442079460123'});
 assert.equal(get('installer-text').textContent,'Text +442079460123');
 assert.equal(get('installer-email').textContent,'');assert.equal(get('support-email').href,undefined);
 render({installerEmail:'help@example.test?bcc=elsewhere@example.test',installerSms:'+12125550124?body=oops'});
 checkCleared();
 render({...contacts,companyName:null});
 checkCleared();
 render({claimed:false});
 assert.equal(get('installer-settings').href,undefined);assert.equal(get('open-home').href,undefined);
 render(contacts);
 view.render({});
 checkCleared();
 for(const id of ['installer-settings','open-home'])assert.equal(get(id).href,undefined);
});
test('unclaimed home offers direct claiming; claiming hides handoff and stale links are cleared',()=>{
 const {view,get}=fixture();view.render({paired:true,online:true,home});
 assert.equal(get('claim-home-actions').hidden,false);assert.equal(get('open-home').hidden,true);
 assert.match(get('claim-account-hint').textContent,/owner@example.test/);
 view.claimReady('https://smarty.example/sign-in?next=fixture',new Date(Date.now()+900000).toISOString());
 view.render({paired:true,online:true,home});assert.equal(get('continue-claim').hidden,false);assert.equal(get('claim-home').hidden,true);
 view.render({paired:true,online:true,home:{...home,email:'changed@example.test'}});assert.equal(get('continue-claim').hidden,true);assert.equal(get('continue-claim').href,undefined);
 view.claimReady('https://smarty.example/sign-in?next=fixture',new Date(Date.now()-1000).toISOString());
 view.render({paired:true,online:true,home});assert.equal(get('continue-claim').hidden,true);
 view.render({paired:true,online:true,portalUrl:'https://smarty.example/open-home?home='+home.homeId,home:{...home,claimed:true,canInvite:false}});assert.equal(get('claim-home-actions').hidden,true);assert.equal(get('email-handoff').hidden,true);assert.equal(get('open-home').hidden,false);
});
