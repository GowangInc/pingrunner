(() => {
  'use strict';
  const desktop = window.webkit?.messageHandlers?.pingrunner;
  let host, waiting, state, revision = 0, page = 'Servers', order = 0;
  let all = false, search = false, phrase = '', returnFocus, toastTimer, pendingPreview;
  const server = (id, view=state) => id && view.servers.find(s=>s.id===id);
  const enabled = () => state.servers.length > 0;
  const regionCodes = () => Object.keys(regions).filter(code=>state.servers.some(s=>s.region===code));
  const buttonRow = (action, title, hint, symbol, off=false) => `<button class="route" data-act="${action}" ${off?'disabled':''}>${icon(symbol,'cyan')}<span class="details">${esc(title)}<small class="dim">${esc(hint)}</small></span>${icon('right','small dim')}</button>`;
  const buttons = (action,text,value='') => `<div class="buttons">${btn('close','Cancel')}${btn(action,text,value,'raised primary')}</div>`;
  const label = (via, view=state) => {
    const [kind, key] = via.split(':');
    if(kind==='region') return `${key} Favorites · Auto`;
    if(kind==='fav' || kind==='server') return server(key,view)?.name || 'Unavailable server';
    return ({direct:'Direct',reject:'Blocked',default:'Default server',tailnet:'Tailnet'})[kind] || 'Choose a server';
  };
  const outcome = (d,view=state) => d.blocked ? 'Blocked' : d.server ? server(d.server,view)?.name || 'Previous server' : label(d.via,view);
  const latency = s => s?.delay ? signal(s.delay)+s.delay+' ms' : s?.online ? 'Untested' : 'Failed';
  const coverage = () => state.mobile ? 'Android VPN' : `127.0.0.1:${state.port}`;
  const modeText = {
    Selective:'Only your matching rules use a server. Other covered traffic goes direct.',
    Smart:'Your rules come first. Other traffic follows the imported rules, which may send traffic direct.',
    Global:'All covered public traffic uses the default server. Direct and Block rules stay active. Other overrides pause.'
  };
  function toast(text) {
    clearTimeout(toastTimer);
    $('announce').textContent=text;
    toastTimer=setTimeout(()=>$('announce').textContent='',4200);
  }
  function modal(title,html) {
    if(!dialog.open) returnFocus=document.activeElement;
    $('title').textContent=title;
    $('body').innerHTML=html+'<p class="error" role="alert" id="error"></p>';
    if(!dialog.open) dialog.showModal();
    dialog.scrollTop=0;
    (dialog.querySelector('input') || dialog.querySelector('#body button:not(:disabled)') || dialog.querySelector('button')).focus({preventScroll:true});
  }
  function finish() {
    if(dialog.open) dialog.close();
    if(returnFocus?.isConnected) returnFocus.focus({preventScroll:true});
    pendingPreview=null;
  }
  function report(e) {
    if(!state) $('loading').textContent=e.message;
    else if(dialog.open) $('error').textContent=e.message;
    else toast(e.message);
  }
  // A single in-flight request binds each reply to its originating action.
  // Only native pickers see file contents, subscription URLs and storage keys.
  function send(op,fields={}) {
    if(waiting) throw Error('Wait for the current action to finish.');
    return new Promise((resolve,reject)=>{
      waiting={resolve,reject,op};
      try { host.postMessage(JSON.stringify({version:1,op,revision,...fields})); }
      catch { waiting=null; reject(Error('Cannot contact the native app. Reopen Pingrunner.')); }
    });
  }
  function receive(text) {
    if(!waiting) return;
    const {resolve,reject}=waiting;
    waiting=null;
    let r;
    try { r=JSON.parse(text); } catch { reject(Error('Could not read the engine response.')); return; }
    if(r?.version!==1 || (!r.state && !r.error)) {reject(Error('Incompatible engine response.'));return;}
    if(r.state) { state=r.state; revision=r.revision; }
    if(r.error) reject(Error(r.error)); else resolve(r);
  }
  async function poll() {
    if(!host || waiting || dialog.open || document.hidden) return;
    const old=state, before=revision;
    await send('state');
    if(!old || before!==revision || old.running!==state.running || old.tailscale!==state.tailscale || old.incoming!==state.incoming || old.expired!==state.expired || old.auto!==state.auto || old.testing!==state.testing || old.finished!==state.finished || old.sequence!==state.sequence) render(true);
  }
  function boot(channel) {
    host=channel;
    poll().catch(report);
    document.addEventListener('visibilitychange',()=>poll().catch(report));
    setInterval(()=>{clock(); if(state) poll().catch(report);},1500);
  }
  function clock() {
    if(!$('time') || !state?.started) return;
    const t=Math.max(0,Math.floor(Date.now()/1000)-state.started);
    $('time').textContent=[Math.floor(t/3600),Math.floor(t/60)%60,t%60].map(x=>String(x).padStart(2,'0')).join(':');
  }
  function status() {
    const active=state.running, problem=enabled() && (state.expired || state.current.blocked);
    const title=!enabled()?'NO PROFILE':active?(problem?'RESTRICTED':state.mobile?'VPN ACTIVE':'PROXY ON'):problem?'UNAVAILABLE':'STOPPED';
    const chosen=server(state.current.server) || server(state.selection.split(':')[1]);
    const action=active?'Stop':state.mobile?'Start VPN':'Start proxy';
    const selection=enabled()?label(state.selection):'Import a subscription';
    $('status').innerHTML=`<div class="top-status">
      ${btn('power',icon('power'),'','power '+(problem?'problem':active?'':'off'),enabled()?action:selection)}
      <div class="readout"><h1 class="${problem?'warn':active?'good':'dim'}">${title}</h1>
      <div class="choice">${btn('pick',`${chosen?flag(chosen.region):''}<span class="clamp">${esc(selection)}</span>${icon('down','small')}`,'','chosen',selection)}
      ${chosen?.delay?`<span class="ping good">${latency(chosen)}</span>`:''}</div></div>
      <div class="scope"><div class="mono cyan">${state.servers.length} SERVERS</div><div class="legend">${state.ruleCount} provider rules</div></div></div>
      <div class="sub-status">${btn('coverage',icon(state.mobile?'shield':'monitor','cyan')+coverage(),'','')}
      ${state.mobile?btn('tailnet',`<span class="${state.tailscale==='Online'?'good':''}">Tailscale · ${esc(state.tailscale||'Off')}</span>`,'',''):btn('privacy',icon('lock','small')+'Tailnet separate','','')}
      <span class="clock mono">${icon('clock')}<span id="time">—</span></span></div>`;
    clock();
    $('modes').hidden=!enabled();
    $('modes').innerHTML=modes.map(m=>`<button data-act="mode" data-val="${m}" aria-pressed="${m===state.mode}">${icon(m.toLowerCase())}${m}</button>`).join('');
  }
  function importButtons() {
    return buttonRow('link','Import HTTPS link','Paste securely in the native dialog','lock',state.running)+
      buttonRow('file','Open Clash YAML','Use a local profile up to 2 MiB','servers',state.running)+
      (state.mobile?'':buttonRow('verge','Copy from Clash Verge','Use its selected profile and refresh link','monitor',state.running));
  }
  function settings() {
    const saved=state.persistent?'Encrypted on this device':'Session only · changes will not be saved';
    const expiry=state.expires?'Expires '+new Date(state.expires*1000).toLocaleDateString():'No expiry supplied';
    $('page').innerHTML=heading(enabled()?'SETTINGS':'GET STARTED',btn('coverage','How it works'))+`<div class="list" id="list">
      ${!enabled()?'<div class="empty">Choose a profile. Nothing starts until you press the power button.</div>':''}
      ${state.mobile&&enabled()?buttonRow('tailnet','Tailscale',state.running?`${state.tailscale||'Off'} · Incoming ${state.incoming?'TCP '+state.incoming:'off'}`:'Start the VPN to connect','lock'):''}
      ${enabled()?buttonRow('refresh','Refresh subscription',state.refreshable?expiry:'No HTTPS refresh link','activity',!state.refreshable):''}
      ${enabled()?buttonRow('regions','Favorite regions',regionCodes().filter(c=>state.regions[c]).join(' · ') || 'Individual stars only','star'):''}
      ${enabled()?buttonRow('undo','Restore previous settings',state.undo?'Keep current prices and health':'No previous changes','clock',!state.undo):''}
      ${enabled()?'<div class="empty">'+(state.running?'Stop before replacing this profile.':'Replacing the profile resets custom routes and Favorites.')+'</div>':''}
      ${importButtons()}<div class="empty">${saved}</div></div>`;
  }
  function servers() {
    const fav=state.servers.filter(s=>s.favorite), count=fav.length;
    const good=fav.filter(s=>s.online && s.delay).length;
    const sort=btn('sort','PING '+(order===1?'↑':order===-1?'↓':'↕'),'','','Sort by latency');
    const progress=state.testing?`${state.finished}/${state.total} tested`:state.lastTest?`${good}/${count} OK`:'Not tested';
    $('page').innerHTML=`<div class="tools">${btn('favorites',`<span class="yellow">${icon('star')}</span>Favorites`,'','raised '+(!all?'active':''))}
      ${btn('all','All Servers','','raised '+(all?'active':''))}<span class="groove"></span>${btn('regions','Regions '+icon('down','small'),'','raised region')}
      ${btn('search',icon(search?'close':'search'),'','raised search',search?'Clear search':'Search servers')}</div>
      ${search?`<div class="searchline"><input id="find" type="search" aria-label="Search servers" placeholder="Name, region or protocol" value="${esc(phrase)}" maxlength="64" autocomplete="off"></div>`:''}
      ${all?`<div class="head"><span>SERVER</span><span>RATE</span>${sort}</div>`:`<div class="tests">
      <button data-act="latency" class="raised primary" ${count&&!state.testing&&!state.expired?'':'disabled'}>${icon('activity')}Test all ${count}</button>
      <span role="status" class="sample mono ${state.lastTest&&good<count?'warn':'dim'}">${progress}</span>
      <button data-act="auto" role="switch" aria-checked="${state.auto}" aria-label="Automatically retest Favorites about every five minutes" ${state.auto || count&&!state.expired?'':'disabled'}><span aria-hidden="true" class="switch"></span>Auto 5m</button>${sort}</div>`}
      <div class="list" id="list" tabindex="0" role="region" aria-label="${all?'All servers':'Favorite servers'}"></div>`;
    rows();
    if(search) $('find').oninput=e=>{phrase=e.target.value;rows();};
  }
  function rows() {
    const text=phrase.toLowerCase().trim();
    const list=state.servers.map((s,i)=>({s,i})).filter(({s})=>(all||s.favorite) && `${s.name} ${s.region} ${regions[s.region]||''} ${s.protocol}`.toLowerCase().includes(text));
    const leader=s=>!all && !!s.id && state.leaders[s.region]===s.id;
    if(!all || order) list.sort(({s:a},{s:b})=>{
      if(!order && leader(a)!==leader(b)) return leader(a)?-1:1;
      return Number(!!b.delay)-Number(!!a.delay) || (a.delay-b.delay)*(order||1) || Number(b.online)-Number(a.online);
    });
    $('list').innerHTML=list.map(({s,i})=>{
      const current=!!s.id && ['fav:'+s.id,'server:'+s.id].includes(state.selection);
      const why=s.exclusion || (s.favorite?'Remove from Favorites':'Add to Favorites');
      return `<div class="row ${current?'chosen-row':''}"><button data-act="server" data-val="${i}" class="server" aria-pressed="${current}">
        <span class="name">${flag(s.region)}<span class="identity"><span class="clamp">${esc(s.name)}</span>${leader(s)?`<span class="fastest">${s.region} FASTEST</span>`:''}</span></span>
        <span class="rate ${s.exclusion?'warn':''}">${esc(s.rate)}×</span><span class="ping">${s.id?latency(s):'Locked'}</span></button>
        <button data-act="star" data-val="${s.id}" class="star ${s.favorite?'starred':''}" title="${esc(why)}" aria-label="${esc(s.name+': '+why)}" ${s.exclusion?'disabled':''} aria-pressed="${s.favorite}">${icon(s.exclusion?'lock':'star')}</button></div>`;
    }).join('') || `<div class="empty">${text?'No matching servers.':'No Favorites yet. Choose a region or star a server.'}<br>${btn('all','View all servers')}</div>`;
  }
  function routes() {
    $('page').innerHTML=heading('ROUTES',btn('add',icon('plus')+'Add route','','raised primary'))+
      `<div class="list apps" id="list">${state.rules.map((r,i)=>{
        const suspended=state.mode==='Global'&&!['direct','reject'].includes(r.via);
        return btn('edit',`${icon(r.kind==='app'?'monitor':'global','cyan')}<span class="app details"><span class="clamp">${esc(r.match)}</span><small class="clamp dim">${kinds[r.kind]} ${esc(r.app)}</small></span>${icon('arrow','dim small')}<span class="target ${suspended?'dim':''}"><span class="clamp">${suspended?'Paused':esc(label(r.via))}</span></span>${icon('right','dim small')}`,i,'route');
      }).join('') || '<div class="empty">Route an app, a domain or an IP range. You can also create a rule from a recent connection in Activity.</div>'}</div>`;
  }
  function activity() {
    $('page').innerHTML=heading('CONNECTIONS',btn('predict',icon('routes')+'Explain route','','raised primary'))+
      `<div class="list" id="list">${(state.events||[]).map((e,i)=>btn('event',`${icon(e.failed?'lock':'activity',e.failed?'warn':'cyan')}<span class="details"><span class="clamp">${esc(e.host)}</span><small class="dim clamp">${esc(e.app||'Unknown app')} · ${esc(e.network.toUpperCase())}</small></span><span class="clamp ${e.failed?'warn':'cyan'}">${e.failed?(e.blocked?'Blocked':'Dial failed'):esc(outcome(e))}</span>${icon('right','small dim')}`,i,'route')).join('') || '<div class="empty">No connections yet. The last 32 routing decisions stay in memory. A successful dial does not guarantee that a site replied.</div>'}</div>`;
  }
  function render(keep=false) {
    const top=keep && $('list')?$('list').scrollTop:0;
    const focus=document.activeElement, focusFind=focus?.id==='find';
    const range=focusFind?[focus.selectionStart,focus.selectionEnd]:null;
    document.body.classList.toggle('phone',state.mobile||innerWidth<500);
    $('loading').hidden=true;
    for(const id of ['status','page','strip']) $(id).hidden=false;
    $('nav').hidden=!enabled();
    $('about').textContent=state.mobile?'ANDROID':'DESKTOP';
    status();
    if(enabled()) ({Servers:servers,Routes:routes,Activity:activity,Settings:settings})[page](); else settings();
    $('nav').innerHTML=sections.map(n=>`<button data-act="page" data-val="${n}" ${page===n?'aria-current="page"':''}>${icon(n.toLowerCase())}${n}</button>`).join('');
    const hint=!state.persistent?'Session only · secure storage unavailable':!enabled()?'Profile stays encrypted on this device':state.expired?'Subscription expired · refresh in Settings':state.current.blocked?state.current.reason:page==='Servers'&&state.auto?`Auto · while visible${state.mobile?', unmetered only':''}`:page==='Activity'?'Last 32 dials · memory only':page==='Routes'?modeText[state.mode]:state.running?(state.mobile?'Other apps · IPv4 + IPv6':`HTTP / SOCKS5 · ${coverage()}`):'Power starts routing';
    $('strip').innerHTML=`${mini(state.running?'activity':'shield',state.running?'LIVE':'READY')}<span class="grow clamp" title="${esc(hint)}">${esc(hint)}</span>${btn(enabled()?'power':'coverage',enabled()?state.running?'Stop':'Start':'Details','','raised '+(state.running?'':'primary'))}`;
    if($('list')) $('list').scrollTop=top;
    if(focusFind && $('find')) {$('find').focus({preventScroll:true});$('find').setSelectionRange(...range);}
    else if(keep && focus?.dataset.act) Array.from(document.querySelectorAll('#case [data-act]')).find(b=>b.dataset.act===focus.dataset.act && b.dataset.val===focus.dataset.val)?.focus({preventScroll:true});
  }
  function navigate(dest) { finish(); page=dest; phrase=''; search=false; render(); }
  function showCoverage() {
    const text=state.mobile?'Android has one VPN slot. Pingrunner routes other apps, except those excluded by Android. To reach peers, start the VPN and tap Tailscale. This enrolls a separate device. Keep your original VPN if you rely on remote access.':'Set the HTTP or SOCKS5 proxy in a chosen app to '+coverage()+'. Use remote DNS with SOCKS5. Pingrunner never changes system proxy settings. Other local processes can also use the listener.';
    const privacy=state.mobile?'Peer addresses and names use the connected tailnet or stay blocked. Incoming access requires permission for one device and TCP port. Apps using their own encrypted DNS can hide names from Pingrunner.':'Tailnet names and addresses are blocked inside Pingrunner. Access them outside the proxy through your existing Tailscale client.';
    modal('What is covered?',`<p>${esc(text)}</p><p class="info">${esc(privacy)} Local IP addresses go direct.</p><p>Global, Smart and Selective apply only to covered connections. A rule cannot change traffic outside Pingrunner.</p>${btn('close','Understood','','raised primary')}`);
  }
  function picker() {
    if(!enabled()) return navigate('Settings');
    const pools=regionCodes().filter(code=>state.leaders[code]);
    modal('Default server',`<p>Choose a measured regional winner or pin a specific server. Automatic routes never cross regions.</p><div class="scroller">${pools.map(code=>btn('pool',`${flag(code)}<span class="grow clamp">${regions[code]}</span><span class="good">${server(state.leaders[code]).delay} ms · Auto</span>`,code,'route')).join('')||'<p class="info">Test Favorites to find eligible regional winners.</p>'}</div>${btn('browse','Browse servers','','raised primary')}`);
  }
  async function preview(edit,title) {
    const {proposed:p,previewId,changes=[]}=await send('preview',{edit});
    pendingPreview={id:previewId,revision};
    const paused=p.mode==='Global' && p.rules.some(r=>!['direct','reject'].includes(r.via));
    const diff=changes.map(({host,before,after})=>`<div class="diff">${esc(host)} · ${esc(outcome(before))} → <b>${esc(outcome(after,p))}</b><br><small>${esc(before.reason)} → ${esc(after.reason)}</small></div>`).join('');
    modal('Preview change',`<b class="big">${esc(title)}</b><p>${modeText[p.mode]}</p>
      <div class="summary"><div>Default<b>${esc(outcome(p.current,p))}</b></div><div>Favorites<b>${p.servers.filter(s=>s.favorite).length}</b></div>${diff}</div>
      ${p.current.blocked?`<p class="risk">${esc(p.current.reason)}</p>`:''}${paused?'<p class="risk">Global pauses server overrides. Switch to Selective or Smart to use them.</p>':''}
      <p class="info">Only new connections change. Predictions use known addresses, without DNS lookups.</p>${buttons('apply','Apply')}`);
  }
  function serverDialog(index) {
    const s=state.servers[index];
    modal(s.name,`<div class="summary"><div>${flag(s.region)} ${esc(regions[s.region]||'Other')}<b>${esc(s.protocol.toUpperCase())} · ${esc(s.rate)}×</b></div><div>HTTPS latency<b>${latency(s)}</b></div><div>Authentication<b>${s.pin?'Certificate pin':'System trust'}</b></div></div>
      ${s.exclusion?`<p class="risk">${esc(s.exclusion)}</p>`:''}${!s.eligible?'<p class="info">Outside provider Auto. Manual choice only.</p>':''}
      ${s.id&&!state.expired&&!state.testing?btn('probe','Test this server',s.id):''}
      ${s.verified&&s.online?btn('pin',all?'Pin from All Servers':'Pin this Favorite',s.id,'raised primary'):btn('close','Close')}`);
  }
  function routeEditor(index=null,seed=null) {
    const r=seed||state.rules[index]||{kind:'app',match:'',via:'default'};
    const options=(pairs,value)=>pairs.map(([v,n])=>`<option value="${esc(v)}" ${value===v?'selected':''}>${esc(n)}</option>`).join('');
    const targets=[['default','Default server'],['direct','Direct'],['reject','Block'],...regionCodes().map(c=>['region:'+c,c+' Favorites · Auto']),...state.servers.filter(s=>s.verified&&s.favorite).map(s=>['fav:'+s.id,'Pin · '+s.name])];
    if(!targets.some(([v])=>v===r.via)) targets.push([r.via,'Unavailable · '+label(r.via)]);
    const appLabel=state.mobile?'Android package name':'Executable name';
    modal(index===null?'Add route':'Edit route',`<form id="rule-form" class="stack"><label>Match by<select id="kind">${options(Object.entries(kinds),r.kind)}</select></label>
      <label><span id="match-label"></span><input id="match" maxlength="253" value="${esc(r.match)}" required autocomplete="off"></label>
      <label id="binding">${appLabel} (optional)<input id="binding-app" maxlength="96" value="${esc(r.app)}" placeholder="Any app" autocomplete="off"></label>
      <label>Route to<select id="via">${options(targets,r.via)}</select></label><p class="info">App names must match Activity exactly. IP rules match known IPs. Private destinations take priority.</p>
      <div class="buttons">${btn('close','Cancel')}<button type="submit" class="raised primary">Preview</button></div>${index!==null?btn('remove','Remove route',index,'raised risk'):''}</form>`);
    function adjust() {
      const k=$('kind').value;
      $('match-label').textContent=k==='app'?appLabel:kinds[k];
      $('match').placeholder=({app:state.mobile?'org.example.browser':'firefox',domain:'news.example',suffix:'example.org',cidr:'203.0.113.0/24'})[k];
      $('binding').hidden=k==='app';
    }
    $('kind').onchange=adjust;adjust();
    $('rule-form').onsubmit=e=>{
      e.preventDefault();
      const rule={kind:$('kind').value,match:$('match').value.trim(),via:$('via').value,app:$('binding').hidden?'':$('binding-app').value.trim()};
      preview({kind:'rule',rule,index},`${rule.match} → ${label(rule.via)}`).catch(report);
    };
  }
  function explain(f,d,observed) {
    const ip=f.host.includes(':')||/^[0-9.]+$/.test(f.host);
    modal(observed?'Observed dial':'Predicted route',`<div class="summary"><div>App<b>${esc(f.app||'Unknown')}</b></div><div>Destination<b>${esc(f.host)}</b></div><div>Route<b>${esc(outcome(d))}</b></div></div><p>${esc(d.reason)}</p>
      ${observed?`<p class="info">${esc(new Date(d.time*1000).toLocaleTimeString())} · ${esc(d.network)} · ${d.failed?'Blocked or failed':'Dial opened'}</p>`:''}
      ${btn('site','Route this destination','','raised primary')}${f.app?btn('byapp','Route this app'):''}${btn('close','Close')}`);
    dialog.querySelector('[data-act=site]').onclick=()=>routeEditor(null,{kind:ip?'cidr':'domain',match:f.host+(ip?f.host.includes(':')?'/128':'/32':''),via:'default'});
    if(f.app) dialog.querySelector('[data-act=byapp]').onclick=()=>routeEditor(null,{kind:'app',match:f.app,via:'default'});
  }
  async function act(a,v) {
    if(waiting) return;
    switch(a) {
      case 'about': return modal('Pingrunner',`<p>${modeText[state.mode]||'Import a profile to choose routing rules.'}</p><p>Test all measures HTTPS response time via each Favorite, two at a time. Tests use subscription data. Auto repeats about every five minutes while this window is visible${state.mobile?' on an unmetered network':''} and backs off after failures.</p><p>Manual pins never follow a new winner. Failed tests block that server until it passes again.</p>${btn('coverage','Coverage and privacy')}${btn('close','Close')}`);
      case 'privacy': case 'coverage': return showCoverage();
      case 'close': if(pendingPreview) {await send('cancel'); render(true);} finish(); return;
      case 'page': return navigate(v);
      case 'file': case 'link': case 'verge': case 'refresh':
        await send(a); all=!state.servers.some(s=>s.favorite);navigate('Servers');toast(a==='refresh'?'Profile refreshed.':'Profile imported. Press power to start.');return;
      case 'power':
        if(!enabled()) return navigate('Settings');
        if(state.tailscale) return modal('Stop VPN?',`<p>Stopping ends subscription routing and Tailscale. Remote access to this phone will stop. To keep public routing, disconnect only Tailscale.</p>${buttons('stopBoth','Stop VPN')}`);
        await send(state.running?'stop':'start');break;
      case 'stopBoth':await send('stop');break;
      case 'tailnet':
        if(!state.running) return showCoverage();
        await send('tailnet');break;
      case 'pick':return picker();
      case 'browse':case 'all':case 'favorites':all=a!=='favorites';order=0;return navigate('Servers');
      case 'search':search=!search;phrase='';servers();$('find')?.focus();return;
      case 'sort':order=order===0?1:order===1?-1:0;servers();document.querySelector('[data-act=sort]').focus();return;
      case 'regions':return modal('Favorite regions',`<p>Individual stars override regions. 2× and ambiguous entries stay outside Favorites.</p><div class="scroller">${regionCodes().map(c=>btn('region',`${flag(c)}<span class="grow clamp">${regions[c]}</span><span class="${state.regions[c]?'good':'dim'}">${state.regions[c]?'Included':'Add'}</span>`,c,'route')).join('')||'Star individual servers from All Servers.'}</div>${btn('close','Done')}`);
      case 'region':return preview({kind:'region',value:v},(state.regions[v]?'Remove ':'Include ')+regions[v]);
      case 'star':return preview({kind:'star',value:v},(server(v).favorite?'Unstar ':'Star ')+server(v).name);
      case 'server':return serverDialog(+v);
      case 'pin':return preview({kind:'select',value:(all?'server:':'fav:')+v},`Pin ${server(v).name} · ${server(v).rate}×`);
      case 'pool':return preview({kind:'select',value:'region:'+v},regions[v]+' · Auto');
      case 'latency':case 'probe':await send('test',{edit:{value:a==='probe'?v:''}});break;
      case 'auto':await send('auto');break;
      case 'mode':if(v===state.mode) return toast(modeText[v]);return preview({kind:'mode',value:v},'Switch to '+v);
      case 'add':return routeEditor();
      case 'edit':return routeEditor(+v);
      case 'remove':return preview({kind:'remove',index:+v},'Remove '+state.rules[v].match+'?');
      case 'undo':return preview({kind:'undo'},'Restore the previous settings?');
      case 'apply':await send('apply',pendingPreview);break;
      case 'event':return explain(state.events[v],state.events[v],true);
      case 'predict':
        modal('Explain a route',`<form id="lookup" class="stack"><label>Application (optional)<input id="app" maxlength="96" autocomplete="off"></label><label>Domain or IP address<input id="host" maxlength="253" autocomplete="off" required></label><p class="info">Prediction only. No DNS lookup or request is sent.</p><button class="raised primary" type="submit">Explain</button></form>`);
        $('lookup').onsubmit=e=>{e.preventDefault();const f={app:$('app').value.trim(),host:$('host').value.trim()};send('explain',{flow:f}).then(r=>explain(f,r.answer,false)).catch(report);};return;
      default:return;
    }
    finish();render(true);
  }
  document.addEventListener('click',e=>{
    const b=e.target.closest('button[data-act]');
    if(!b || !state || b.onclick) return;
    act(b.dataset.act,b.dataset.val).catch(report);
  });
  dialog.addEventListener('cancel',e=>{e.preventDefault();act('close').catch(report);});
  if(desktop) {window.pingrunnerReply=receive;boot(desktop);}
  else if(location.origin==='https://appassets.androidplatform.net') {
    window.addEventListener('message',e=>{
      if(host || e.data!=='pingrunner' || e.ports.length!==1) return;
      const port=e.ports[0];port.onmessage=m=>receive(m.data);boot(port);
    });
  } else $('loading').textContent='Open Pingrunner from the native desktop or Android app.';
})();
