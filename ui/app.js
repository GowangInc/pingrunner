(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const icon = (name, cls = '') => `<svg aria-hidden="true" class="icon ${cls}"><use href="#i-${name}"/></svg>`;
  const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'}[c]));
  const btn = (act, text, value = '', cls = 'raised', label = '') => `<button type="button" class="${cls}" data-act="${act}" data-val="${esc(value)}"${label ? ` aria-label="${esc(label)}"` : ''}>${text}</button>`;
  const mini = (type, title) => `<span class="caption">${icon(type,'cyan')}${title}</span>`;
  const regions = {US:'United States',HK:'Hong Kong',JP:'Japan',SG:'Singapore',GB:'United Kingdom',TW:'Taiwan',KR:'South Korea'};
  const flag = code => `<span aria-label="${regions[code]}" role="img" class="flag ${code}">${['US','HK','SG','GB','JP'].includes(code)?'':code}</span>`;
  const dots = online => `<span aria-hidden="true" class="taildots ${online?'':'lost'}">${'<i></i>'.repeat(9)}</span>`;
  const signal = ms => `<span aria-hidden="true" class="signal">${[0,1,2,3].map(i=>`<i class="${i>(ms>170?1:ms>100?2:3)?'weak':''}"></i>`).join('')}</span>`;
  const appIcons = ['ChatGPT','YouTube','WeChat','Plex'];
  const appIcon = app => appIcons.includes(app) ? `<span aria-hidden="true" class="app-icon a${appIcons.indexOf(app)}"></span>` : `<span class="app-badge">${icon('routes')}</span>`;
  const phoneOnly = /Android|iPhone/i.test(navigator.userAgent);
  const compact = phoneOnly || innerWidth < 500;
  window.phoneLayout = compact || location.hash === '#phone';
  document.body.classList.toggle('phone',window.phoneLayout);
  const sections = ['Servers','Routes','Activity','Settings'];
  const modes = ['Selective','Smart','Global'];
  const coverage = {proxy:'System proxy',tun:'Device tunnel',android:'Device VPN'};
  const kinds = {app:'Application',domain:'Exact domain',suffix:'Domain and subdomains',cidr:'IP network (CIDR)'};
  const modeText = {Selective:'Other internet traffic goes direct.', Smart:'Other traffic follows provider rules.', Global:'Public overrides pause. Bypasses stay.'};
  const aboutText = 'An offline simulation with fictional servers, apps and measurements. It sends no traffic and changes no network settings. Changes only last until you reload.';
  const dialog = $('dialog');
  let page = phoneLayout ? 'Routes' : 'Servers';
  let state, rev = 0, all = false, phrase = '', filtering = false, order = 0;
  let selectedFlow, returnFocus, toastTimer, startTime = Date.now();
  let autoCheck = false, nextCheck = 0;
  const checkPeriod = 30;
  const server = (id, v=state) => v.servers.find(s=>s.id===id);
  const matches = (a,b) => a.via===b.via && a.server===b.server && a.blocked===b.blocked && a.reason===b.reason;
  const label = (via,v=state) => {
    const [kind,id] = via.split(':');
    if (kind==='region') return `${id} Favorites`;
    if (kind==='fav' || kind==='server') return server(id,v)?.name || 'Unavailable';
    return ({direct:'Direct',reject:'Block',gateway:'Private gateway',tailnet:'Tailnet',default:'Default server',uncovered:'Not covered'})[kind] || 'Unknown';
  };
  function target(via, v=state) {
    const [kind,id] = via.split(':');
    const prefix = kind==='region'?flag(id):kind==='server'||kind==='fav'?flag(server(id,v).region):via==='tailnet'?dots(v.tailnet):icon(via==='direct'?'global':via==='reject'?'lock':'routes');
    return `${prefix}<span class="clamp">${esc(label(via,v))}</span>`;
  }
  const outcome = (d,v=state) => d.blocked ? 'Blocked' : d.server ? server(d.server,v)?.name ?? 'Unavailable' : label(d.via,v);
  function toast(text) {
    clearTimeout(toastTimer);
    $('announce').textContent=text;
    toastTimer=setTimeout(() => { $('announce').textContent=''; },2600);
  }
  function send(op,fields={}) {
    const r=JSON.parse(planRequest(JSON.stringify({version:1,op,revision:rev,...fields})));
    if(r.version!==1) throw Error('Incompatible policy version.');
    if(r.state) { state=r.state;rev=r.revision; }
    if(r.error) throw Error(r.error);
    return r;
  }
  function modal(title,html) {
    if(!dialog.open) returnFocus=document.activeElement;
    $('title').textContent=title;
    $('body').innerHTML=html+'<p class="error" role="alert" id="error"></p>';
    if(!dialog.open) dialog.showModal();
    dialog.scrollTop=0;
    (dialog.querySelector('input:not([type=hidden])') || dialog.querySelector('#body button:not(:disabled)') || dialog.querySelector('button')).focus({preventScroll:true});
  }
  function finish() {
    dialog.close();
    if(returnFocus?.isConnected) returnFocus.focus({preventScroll:true});
    else document.querySelector('#nav [aria-current]')?.focus({preventScroll:true});
  }
  function close() { send('cancel'); finish(); }
  dialog.addEventListener('cancel',e=>{e.preventDefault();close();});
  function status() {
    const s=server(state.selection.split(':')[1]);
    const current=server(state.current.server);
    const on=state.enabled && !state.current.blocked;
    const problem=state.enabled && !on;
    const title=on?'CONNECTED':problem?'UNAVAILABLE':'PAUSED';
    const chosen=s||current;
    const chart = '<svg aria-hidden="true" viewBox="0 0 145 40" preserveAspectRatio="none"><polyline fill="none" stroke="#bc91fe" stroke-width="1.3" points="0,31 6,24 10,27 14,22 20,32 31,27 35,33 40,19 44,25 48,24 51,29 59,28 63,35 69,23 75,26 81,15 86,28 90,27 95,35 102,27 110,30 116,28 122,35 129,34 133,28 138,31 145,32"/><polyline fill="none" stroke="#93fc74" stroke-width="1.4" points="0,32 5,27 12,28 16,34 20,22 25,24 28,15 34,26 37,20 40,28 44,28 52,23 57,20 61,4 65,12 69,22 73,25 79,29 84,19 90,27 94,13 98,19 102,5 106,16 111,20 116,14 120,23 126,16 130,20 134,10 139,16 142,11 145,23"/></svg>';
    $('status').innerHTML = `<div class="top-status">
      ${btn('power',icon('power'),'','power '+(problem?'problem':on?'':'off'),state.enabled?'Pause subscription routing':'Resume subscription routing')}
      <div class="readout"><h1 class="${on?'good':problem?'warn':'dim'}">${title}</h1>
      <div class="choice">${btn('pick',`${chosen?flag(chosen.region):''}<span class="clamp">${esc(label(state.selection))}</span>${icon('down','small')}`,'','chosen','Default server: '+label(state.selection))}
      <span class="ping ${on?'good':'dim'}">${on?signal(current.delay)+current.delay+' ms':'—'}</span></div></div>
      <div class="scope" aria-label="Illustrative traffic sample">${on?chart:'<div class="dim mono">No sample</div>'}<div class="legend">${on?'<span>↓8.4 MB/s</span><span>↑1.2 MB/s</span>':problem?'Default blocked':'Routing paused'}</div></div></div>
      <div class="sub-status">${btn('coverage',icon(state.coverage==='proxy'?'monitor':'shield','cyan')+coverage[state.coverage]+icon('down','small'),'','')}
      ${btn('private',dots(state.tailnet)+(state.tailnet?'Tailnet online':'Tailnet offline')+icon('right','small'),'',state.tailnet?'':'warn')}
      <span class="clock mono">${icon('clock')}<span id="time"></span></span></div>`;
    updateTime();
    $('modes').innerHTML=modes.map(m=>`<button data-act="mode" data-val="${m}" aria-pressed="${m===state.mode}">${icon(m.toLowerCase())}${m}</button>`).join('');
  }
  function updateTime() {
    if(!$('time')) return;
    const length=Math.floor((Date.now()-startTime)/1000);
    $('time').textContent=state.enabled?`${String(Math.floor(length/3600)).padStart(2,'0')}:${String(Math.floor(length/60)%60).padStart(2,'0')}:${String(length%60).padStart(2,'0')}`:'—';
  }
  function checkFavorites() {
    const focused=document.activeElement?.closest('button[data-act]');
    send('latency');
    nextCheck=Date.now()+checkPeriod*1000;
    render(true);
    if(focused && !focused.isConnected) {
      const same=Array.from(document.querySelectorAll('#case button[data-act]')).find(b=>b.dataset.act===focused.dataset.act && b.dataset.val===focused.dataset.val);
      same?.focus({preventScroll:true});
    }
  }
  function servers() {
    const favorites=state.servers.filter(s=>s.favorite);
    const total=favorites.length, passed=favorites.filter(s=>s.online && s.verified && s.delay>0).length;
    const sample=state.round?`Sample ${state.round}`:'Sample';
    const sort=btn('sort','PING '+(order===1?'↑':order===-1?'↓':'↕'),'','','Sort by latency');
    const tests=`<div class="tests">
      <button data-act="latency" class="raised primary" aria-label="Test all ${total} favorites with sample latency" ${total?'':'disabled'}>${icon('activity')}Test all ${total}</button>
      <span role="status" class="sample mono ${passed<total?'warn':'dim'}">${sample}${passed<total?` · ${passed}/${total} online`:''}</span>
      <button data-act="auto" role="switch" aria-checked="${autoCheck}" aria-label="Automatically retest favorites every ${checkPeriod} seconds" ${total?'':'disabled'}><span aria-hidden="true" class="switch"></span>Auto ${checkPeriod}s</button>
      ${sort}</div>`;
    $('page').innerHTML=`<div class="tools">${btn('favorites',`<span class="yellow">${icon('star')}</span>Favorites`,'','raised '+(!all?'active':''))}
      ${btn('all','All Servers','','raised '+(all?'active':''))}<span class="groove"></span>${btn('regions','Regions '+icon('down','small'),'','raised region')}
      ${btn('search',icon(filtering?'close':'search'),'','raised search',filtering?'Clear search':'Search servers')}</div>
      ${filtering?`<div class="searchline"><input id="find" type="search" aria-label="Search servers" placeholder="Name, region or protocol" value="${esc(phrase)}" maxlength="64" autocomplete="off"></div>`:''}
      ${all?`<div class="head"><span>SERVER</span><span>RATE</span>${sort}</div>`:tests}
      <div class="list" id="list" tabindex="0" role="region" aria-label="${all?'All servers':'Favorite servers'}"></div>`;
    rows();
    if(filtering) $('find').addEventListener('input',e=>{phrase=e.target.value;rows();});
  }
  function rows() {
    const text=phrase.toLowerCase().trim();
    const list=state.servers.filter(s=>(all||s.favorite) && `${s.name} ${s.region} ${regions[s.region]} ${s.protocol}`.toLowerCase().includes(text));
    const leader=s=>!all && state.leaders[s.region]===s.id;
    if(!all || order) list.sort((a,b)=>{
      if(!order && leader(a)!==leader(b)) return leader(a)?-1:1;
      return Number(b.online)-Number(a.online) || (a.delay-b.delay)*(order||1);
    });
    $('list').innerHTML=list.map(s=>{
      const current=['fav:'+s.id,'server:'+s.id].includes(state.selection);
      const why=s.exclusion || (s.favorite?'Remove from Favorites':'Add to Favorites');
      return `<div class="row ${current?'chosen-row':''}"><button data-act="server" data-val="${s.id}" class="server" aria-pressed="${current}">
        <span class="name">${flag(s.region)}<span class="identity"><span class="clamp">${esc(s.name)}</span>${leader(s)?`<span class="fastest">${s.region} FASTEST</span>`:''}</span></span><span class="rate ${s.exclusion?'warn':''}">${s.rate}×</span>
        <span class="ping">${s.online?signal(s.delay)+s.delay+' ms':'Offline'}</span></button>
        <button data-act="star" data-val="${s.id}" class="star ${s.favorite?'starred':''}" title="${esc(why)}" aria-label="${esc(s.name+': '+why)}" ${s.exclusion?'disabled':''} aria-pressed="${s.favorite}">${icon(s.exclusion?'lock':'star')}</button></div>`;
    }).join('') || `<div class="empty">${phrase?'No servers match this search.':'No favorites yet. Choose a region or star an individual server.'}<br>${btn('all','View all servers')}</div>`;
  }
  function heading(title,action) { return `<div class="heading"><h2>${title}</h2><span class="groove"></span>${action}</div>`; }
  function routes() {
    const suspended=r=>state.mode==='Global' && !['direct','reject'].includes(r.via);
    $('page').innerHTML=heading('APP ROUTES',btn('add',icon('plus')+'Add route','','raised primary'))+
      `<div class="list apps" id="list">${state.rules.map((r,i)=>btn('edit',`${appIcon(r.kind==='app'?r.match:'')}<span class="app details"><span class="clamp">${esc(r.match)}</span>${r.kind==='app'?'':`<small class="clamp dim">${kinds[r.kind]} ${esc(r.app)}</small>`}</span>${icon('arrow','dim small')}<span class="target ${suspended(r)?'dim':''}">${suspended(r)?'Suspended':target(r.via)}</span>${icon('right','dim small')}`,i,'route',`Edit ${r.match} · ${label(r.via)}`)).join('')}
      ${btn('private',`${appIcon('Plex')}<span class="app clamp">Plex</span>${icon('arrow','dim small')}<span class="target">${dots(state.tailnet)}${state.tailnet?'Tailnet':'Blocked'}</span>${icon('lock','small dim')}`,'','route private-row','Plex · protected private destination')}</div>`;
  }
  function activity() {
    $('page').innerHTML=heading('PREDICTIONS',btn('test',icon('routes')+'Test route','','raised primary'))+
      `<div class="list" id="list">${state.examples.map((ex,i)=>btn('why',`${appIcon(ex.app)}<span class="details"><span class="clamp">${esc(ex.app)}</span><small class="dim clamp">${esc(ex.host)}</small></span>${icon('arrow','small dim')}<span class="clamp ${ex.blocked?'warn':'cyan'}">${esc(outcome(ex))}</span>${icon('right','small dim')}`,i,'route')).join('')}</div>`;
  }
  function settings() {
    const item=(act,title,note,ic,disabled=false)=>`<button class="route" data-act="${act}" ${disabled?'disabled':''}>${icon(ic,'cyan')}<span class="details">${esc(title)}<small class="dim">${esc(note)}</small></span>${icon('right','small dim')}</button>`;
    $('page').innerHTML=heading('SETTINGS',btn('about','About demo'))+`<div class="list" id="list">
      ${item('lab','Try a failure','Change a price or take a server offline','activity')}
      ${item('regions','Favorite regions',Object.keys(regions).filter(c=>state.regions[c]).join(' · ')||'None','star')}
      ${item('coverage','Coverage',coverage[state.coverage]+' · simulated','shield')}
      ${item('private','Private access',state.tailnet?'Tailnet online':'Tailnet unavailable','routes')}
      ${item('undo','Restore previous settings',state.undo?'Keeps the latest prices and health':'No changes to restore','clock',!state.undo)}
      ${item('reset','Reset this demo','Return to the original sample data','settings')}</div>`;
  }
  function render(keep=false) {
    const top=keep && $('list')?$('list').scrollTop:0;
    if(!state.servers.some(s=>s.favorite)) autoCheck=false;
    status();
    ({Servers:servers,Routes:routes,Activity:activity,Settings:settings})[page]();
    if(top && $('list')) $('list').scrollTop=top;
    if(!state.enabled) $('strip').innerHTML=`<span class="warn grow">Subscription paused · private rules stay active.</span>${btn('power','Resume')}`;
    else if(state.current.blocked) $('strip').innerHTML=`<span class="warn grow">${state.selection.startsWith('region:')?'No reachable favorites.':'Pinned server unavailable.'}</span>${btn('pick','Choose another')}`;
    else if(!state.tailnet) $('strip').innerHTML=`<span class="warn grow">Tailnet offline · private traffic blocked.</span>${btn('private','Details')}`;
    else if(page==='Servers') $('strip').innerHTML=mini('activity','PREDICTED')+`<span class="clamp">ChatGPT</span>${icon('arrow','small dim')}<b class="clamp grow">${esc(outcome(state.examples[0]))}</b>`+btn('why','Why? '+icon('right','small'),0);
    else $('strip').innerHTML=icon('routes','cyan')+`<span class="grow">${page==='Activity'?'Sample flows only · no live history.':page==='Settings'?'Offline demo · nothing leaves this device.':modeText[state.mode]}</span>`;
    $('nav').innerHTML=sections.map(item=>`<button data-act="page" data-val="${item}" ${page===item?'aria-current="page"':''}>${icon(item.toLowerCase())}${item}</button>`).join('');
  }
  function navigate(next) { page=next; render(); }
  function buttons(action,title,value='') { return `<div class="buttons">${btn('close','Cancel')}${btn(action,title,value,'raised primary')}</div>`; }
  function regionsDialog() {
    modal('Favorite regions',`<p>Include a region in Favorites. Individual stars override the region. Every 2× server stays out.</p>
      <div class="scroller">${Object.entries(regions).map(([code,name])=>btn('region',`${flag(code)}<span class="grow clamp">${name}</span><span class="${state.regions[code]?'good':'dim'}">${state.regions[code]?'Included':'Add'}</span>`,code,'route')).join('')}</div>${btn('close','Done')}`);
  }
  function picker() {
    const pools=Object.keys(regions).filter(code=>state.leaders[code]);
    modal('Default server',`<p>App and site rules can choose a different server. Select a region to use its fastest eligible favorite.</p><div class="scroller">${pools.map(code=>btn('pool',`${flag(code)}<span class="grow clamp">${code} Favorites</span><span class="cyan">Auto</span>` ,code,'route')).join('')}</div>${btn('browse','Pick a specific server','','raised primary')}`);
  }
  function preview(edit,title,note='') {
    const {proposed:p,id}=send('preview',{edit});
    const changed=state.examples.flatMap((ex,i)=>{
      const after=p.examples[i];
      if(matches(ex,after)) return [];
      const from=outcome(ex),to=outcome(after,p);
      const route=from===to?'':`<span class="dim">${esc(from)}</span> → `;
      const reason=ex.reason!==after.reason && (from===to || edit.kind==='rule' || edit.kind==='remove')
        ? `<br><small class="dim">${esc(ex.reason)} → ${esc(after.reason)}</small>`:'';
      return [`<div class="diff">${esc(ex.app)} · ${esc(ex.host)}<br>${route}<b class="${after.blocked?'warn':'cyan'}">${esc(to)}</b>${reason}</div>`];
    });
    if(p.mode==='Global' && state.mode!=='Global') {
      const paused=p.rules.filter(r=>!['direct','reject'].includes(r.via)).map(r=>r.match);
      note+=`<p>Suspended overrides: ${esc(paused.join(', ') || 'none')}. Explicit bypasses and private routes stay active.</p>`;
    }
    if(p.mode==='Global' && p.coverage==='proxy') note+='<p class="risk">Global · proxy traffic only. Apps that ignore the system proxy remain outside coverage.</p>';
    if(p.enabled && p.current.blocked) note+=`<p class="risk">${esc(p.current.reason)}</p>`;
    if(state.selection!==p.selection) note+=`<p>Default server: ${esc(label(state.selection))} → ${esc(label(p.selection,p))}.</p>`;
    modal('Preview change',`<b class="big">${esc(title)}</b>${note}<div class="summary">${changed.join('')||'No sample route changes. Only matching new connections are affected.'}</div><p class="info">Applies to this offline session only.</p>${buttons('apply','Apply',id)}`);
  }
  function serverDialog(id) {
    const s=server(id);
    const details=`<div class="summary"><div><span>${flag(s.region)} ${regions[s.region]}</span><b>${esc(s.protocol.toUpperCase())} · ${s.rate}×</b></div><div>Sample latency<b>${s.online?s.delay+' ms':'Unavailable'}</b></div></div>`;
    if(!s.verified||!s.online) return modal(s.name,`${details}<p class="warn">${s.verified?'This server is offline.':'Server identity is unchecked. Selection is disabled.'}</p>${btn('lab','View failure controls')}`);
    const why=s.exclusion?`<p class="warn">${esc(s.exclusion)} You can select it here at the higher rate.</p>`:!s.eligible?'<p>This entry is outside provider Auto. You can select it manually.</p>':'';
    preview({kind:'select',value:(all?'server:':'fav:')+id},'Pin '+s.name,details+why+(all?'<p>Explicit All Servers pin. It is independent of Favorites.</p>':'<p>This pin stops working if the server leaves Favorites.</p>'));
  }
  function coverageDialog() {
    if(state.coverage==='android') return modal('Device VPN',`<p>The phone preview assumes one Android VPN service. A direct internet rule still allows private access.</p><p class="info">This demo does not request VPN permission. It cannot replace Tailscale.</p>${btn('close','Close')}`);
    const proxy=state.coverage==='proxy';
    modal('Desktop coverage',`<p><b>System proxy</b> covers apps that use it. A device tunnel would also cover apps that ignore proxy settings.</p><p class="info">Changing coverage does not change your routing mode. The demo never asks for system access.</p>${buttons('cover',proxy?'Try device tunnel':'Try system proxy',proxy?'tun':'proxy')}`);
  }
  function privateDialog() {
    modal('Private network',`<div class="summary"><div>Tailnet <b class="${state.tailnet?'good':'warn'}">${state.tailnet?'Online':'Offline'}</b></div><div>Private gateway <b>${state.gateway&&state.tailnet?'Available':'Unavailable'}</b></div></div><p>Private names and addresses take priority over app rules. When the tailnet is down, those requests stop instead of going to a public proxy.</p><p class="info">This is a simulated status. The demo does not connect to any peers.</p>${btn('scenario',state.tailnet?'Simulate tailnet loss':'Restore simulated tailnet','tailnet','raised primary')}${btn('close','Close')}`);
  }
  function lab() {
    const disabled=state.servers.filter(s=>!s.online&&s.verified);
    const selected=server(state.selection.split(':')[1]) || server(state.current.server);
    const switches=[['billing',state.doubled?'Return Seattle 03 to 1×':'Change Seattle 03 to 2×'],['tailnet',state.tailnet?'Take tailnet offline':'Restore tailnet'],['gateway',state.gateway?'Take gateway offline':'Restore gateway']];
    if(selected?.online) switches.push(['offline:'+selected.id,`Take ${selected.name} offline`]);
    for(const s of disabled) switches.push(['offline:'+s.id,'Restore '+s.name]);
    modal('Failure controls',`<p>Try a price change or an outage. Check Activity to see which sample routes still work.</p><div>${switches.map(([v,t])=>btn('scenario',`<span class="grow clamp">${esc(t)}</span>${icon('right','small')}`,v,'route')).join('')}</div><p class="info">Restoring settings never rolls back current billing or availability.</p>${btn('close','Close')}`);
  }
  function routeEditor(index=null,seed=null) {
    const r=seed || state.rules[index] || {kind:'app',match:'',via:'region:US'};
    const options=(pairs,value)=>pairs.map(([id,name])=>`<option value="${esc(id)}" ${id===value?'selected':''}>${esc(name)}</option>`).join('');
    const targets=[['default','Default server'],['direct','Direct'],['reject','Block'],['gateway','Private gateway'],...Object.keys(regions).map(c=>['region:'+c,c+' Favorites']),...state.servers.filter(s=>s.verified&&s.favorite).map(s=>['fav:'+s.id,'Pin · '+s.name])];
    if(!targets.some(([k])=>k===r.via)) targets.push([r.via,'Unavailable · '+label(r.via)]);
    modal(index===null?'Add route':'Edit route',`<form id="rule-form" class="stack">
      <label>Match by<select id="kind">${options(Object.entries(kinds),r.kind)}</select></label>
      <label><span id="match-label"></span><input id="match" maxlength="253" value="${esc(r.match)}" autocomplete="off" required></label>
      <label id="binding">Only for this app (optional)<input id="binding-app" maxlength="96" value="${esc(r.app||'')}" placeholder="Any app" autocomplete="off"></label>
      <label>Route to<select id="via">${options(targets,r.via)}</select></label>
      <p class="info" id="hint"></p>
      <div class="buttons">${btn('close','Cancel')}<button type="submit" class="raised primary">Preview</button></div>
      ${index!==null?btn('remove','Remove route',index,'raised risk'):''}</form>`);
    function adjust() {
      const k=$('kind').value;
      $('match-label').textContent=kinds[k];
      $('match').placeholder=({app:'Browser',domain:'news.example',suffix:'example.org',cidr:'203.0.113.0/24'})[k];
      $('binding').hidden=k==='app';
      $('hint').textContent=state.mode==='Global'?'Global suspends public overrides except Direct and Block.':'Sites and networks take priority over app rules. Private destinations stay protected.';
    }
    $('kind').onchange=adjust;adjust();
    $('rule-form').onsubmit=e=>{ e.preventDefault(); attempt(()=>{
      const rule={kind:$('kind').value,match:$('match').value.trim(),via:$('via').value,app:$('binding').hidden?'':$('binding-app').value.trim()};
      preview({kind:'rule',rule,index},`${rule.match} → ${label(rule.via)}`,`<p>${esc(kinds[rule.kind])}${rule.app?' · '+esc(rule.app):''}. Private destinations take priority.</p>`);
    }); };
  }
  function explain(f) {
    selectedFlow=f;
    const a=send('explain',{flow:f}).answer;
    const isPrivate=a.via==='tailnet'||a.reason.startsWith('Tailnet')||a.reason.startsWith('Local network');
    modal('Why this route?',`<p class="info">PREDICTED · ${esc(state.mode)} · ${esc(coverage[state.coverage])}</p><div class="summary"><div>App<b>${esc(f.app||'Unknown')}</b></div><div>Destination<b>${esc(f.host)}</b></div><div>Route<b class="${a.blocked?'warn':'cyan'}">${esc(outcome(a))}</b></div></div><p>${esc(a.reason)}</p>
      ${isPrivate?btn('private','Private network'):a.via==='uncovered'?btn('coverage','Check coverage'):btn('site','Change this destination','','raised primary')}
      ${btn('test','Test a different route')}${btn('close','Close')}`);
  }
  function testDialog() {
    modal('Test a route',`<form id="test-form" class="stack"><label>Application<input id="app" maxlength="96" autocomplete="off" value="Browser" placeholder="Leave empty for unknown identity"></label><label>Domain or IP address<input id="host" maxlength="253" value="news.example" autocomplete="off" required></label><p class="info">This predicts a rule match. No lookup or connection is made.</p><div class="buttons">${btn('close','Cancel')}<button type="submit" class="raised primary">Explain</button></div></form>`);
    $('test-form').onsubmit=e=>{e.preventDefault();attempt(()=>explain({app:$('app').value.trim(),host:$('host').value.trim()}));};
  }
  function attempt(fn) { try { fn(); } catch(err) { if(dialog.open && $('error')) $('error').textContent=err.message; else toast(err.message); } }
  const actions={
    about:()=>modal('Pingrunner · demo v1',`<p>${aboutText}</p><p><b>Servers:</b> Test all updates sample latency for every favorite, even during a search. Auto repeats every ${checkPeriod} seconds while the demo is visible. Regional choices follow the fastest eligible server. Pins stay fixed.</p><p><b>Routes:</b> choose apps, domains or networks. Preview before applying.</p><p><b>Activity:</b> test where a connection would go. Try a failure from Settings.</p>${btn('close','Got it','','raised primary')}`),
    layout:()=>{location.hash=phoneLayout?'desktop':'phone';location.reload();},
    power:()=>preview({kind:'power'},state.enabled?'Pause subscription routing?':'Resume subscription routing?',`<p>${state.enabled?'Protected public routes will be blocked. Direct and private routes remain available.':'The saved routes will be used again.'}</p>`),
    pick:picker,private:privateDialog,coverage:coverageDialog,cover:v=>preview({kind:'coverage',value:v},coverage[v]),
    mode:v=>{if(v===state.mode) toast(modeText[v]); else preview({kind:'mode',value:v},'Switch to '+v,`<p>${modeText[v]}</p>`);},
    page:navigate,all:()=>{all=true;filtering=false;phrase='';order=0;servers();},favorites:()=>{all=false;filtering=false;phrase='';order=0;servers();},
    latency:checkFavorites,
    auto:()=>{
      autoCheck=!autoCheck;
      if(autoCheck) checkFavorites();
      else document.querySelector('[data-act=auto]').setAttribute('aria-checked','false');
    },
    browse:()=>{finish();navigate('Servers');},regions:regionsDialog,region:v=>preview({kind:'region',value:v},(state.regions[v]?'Remove ':'Include ')+regions[v]+(state.regions[v]?' from Favorites':' in Favorites')),
    pool:v=>preview({kind:'select',value:'region:'+v},v+' Favorites · Auto'),
    search:()=>{filtering=!filtering;phrase='';servers();$('find')?.focus();},sort:()=>{order=order===0?1:order===1?-1:0;servers();document.querySelector('[data-act=sort]').focus();},
    server:serverDialog,star:v=>preview({kind:'star',value:v},`${server(v).favorite?'Unstar':'Star'} ${server(v).name}`),
    add:()=>routeEditor(),edit:v=>routeEditor(Number(v)),remove:v=>preview({kind:'remove',index:Number(v)},'Remove '+state.rules[Number(v)].match+'?'),
    test:testDialog,why:v=>{const f=state.examples[Number(v)];explain({app:f.app,host:f.host,uncovered:f.uncovered});},
    site:()=>{ const host=selectedFlow.host.toLowerCase().replace(/\.$/,'');const isIP=host.includes(':')||/^[0-9.]+$/.test(host);const kind=isIP?'cidr':'domain';const match=isIP?host+(host.includes(':')?'/128':'/32'):host;
      const i=state.rules.findIndex(r=>r.kind===kind && r.match===match && !r.app);if(i>=0) routeEditor(i);else routeEditor(null,{kind,match,via:'region:US'}); },
    lab,scenario:value=>{send('scenario',{value});render(true);finish();toast('Simulation updated. Check Activity for new predictions.');},
    undo:()=>preview({kind:'undo'},'Restore previous settings?'),reset:()=>modal('Reset demo?',`<p>This restores the original fictional servers and rules for this session.</p>${buttons('restart','Reset demo')}`),
    restart:()=>{send('reset');startTime=Date.now();all=filtering=autoCheck=false;phrase='';order=0;navigate(phoneLayout?'Routes':'Servers');finish();},
    apply:v=>{const enabled=state.enabled;send('apply',{id:Number(v)});if(!enabled&&state.enabled) startTime=Date.now();render(true);finish();toast('Applied to the demo.');},close
  };
  document.addEventListener('click',e=>{
    const b=e.target.closest('button[data-act]');
    if(!b || b.disabled || !state) return;
    if(Object.hasOwn(actions,b.dataset.act)) attempt(()=>actions[b.dataset.act](b.dataset.val));
  });
  window.startPingrunner=()=>{
    send('state');
    if(!compact) {
      $('layout').innerHTML=icon(phoneLayout?'monitor':'phone');
      $('layout').title=phoneLayout?'Restart in desktop layout':'Restart in phone layout';
      $('layout').setAttribute('aria-label',$('layout').title);
    }
    render();
    $('loading').hidden=true;
    for(const el of ['status','modes','page','strip','nav']) $(el).hidden=false;
    setInterval(()=>{
      updateTime();
      // Never invalidate a change preview or interrupt text entry.
      if(autoCheck && Date.now()>=nextCheck && !document.hidden && !dialog.open && document.activeElement!==$('find')) {
        attempt(checkFavorites);
      }
    },1000);
  };
  async function boot() {
    const go=new Go();
    const raw=atob('PLANNER_DATA');
    const bytes=new Uint8Array(raw.length);
    for(let i=0;i<raw.length;i++) bytes[i]=raw.charCodeAt(i);
    const {instance}=await WebAssembly.instantiate(bytes,go.importObject);
    await go.run(instance);
  }
  boot().catch(()=>{ $('loading').hidden=false;$('loading').textContent='The offline planner could not start. Open the complete file in an up-to-date browser with WebAssembly enabled.'; });
})();
