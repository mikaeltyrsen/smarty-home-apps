function createSmartyApps(get) {
 let active = false, nextCheck = 0, request = 0;
 function render(name, card = {}) {
  const ready = card.status === 'ready';
  const dash = name === 'dash';
  const installed = ready || card.status === 'installed';
  const status = get(name+'-status');
  const link = get(name+'-open');
  const guide = get(name+'-guide');
  const labels = {ready:'Running', installed:'Installed · Not running', inactive:dash?'Not installed':'Not active'};
  status.textContent = [labels[card.status] || 'Status unavailable', card.version, card.update && 'Update available'].filter(Boolean).join(' · ');
  status.dataset.ready = String(ready);
  link.hidden = true;
  link.removeAttribute('href');
  if (!dash && ready) {
   link.href = '/smarty-scene-designer';
   link.hidden = false;
  } else if (dash && installed && /^([a-z0-9]+_)?home_pad$/.test(card.slug)) {
   link.href = '/config/app/'+card.slug+'/info';
   link.textContent = ready ? 'App info ↗' : 'Manage ↗';
   link.hidden = false;
  }
  guide.hidden = ready && !card.update;
  if (guide.hidden) guide.open = false;
 }
 async function check(force = false) {
  if (!active || (!force && Date.now() < nextCheck)) return;
  nextCheck = Date.now()+60000;
  const id = ++request;
  get('apps-refresh').textContent = 'Checking…';
  let cards;
  try {
   const response = await fetch('apps',{cache:'no-store'});
   if (response.ok) cards = await response.json();
  } catch { /* Show independent setup guides when discovery fails. */ }
  if (id !== request) return;
  for (const name of ['scenes','dash']) render(name,cards?.[name]);
  get('apps-refresh').textContent = 'Refresh';
 }
 get('apps-refresh').onclick = () => check(true);
 return function update(connected) {
  if (!connected && active) {
   ++request;
   nextCheck = 0;
   for (const name of ['scenes','dash']) {
    render(name);
    get(name+'-guide').open = false;
   }
  }
  active = connected;
  if (active) return check();
 };
}
