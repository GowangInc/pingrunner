(() => {
  'use strict';
  const desktop = window.webkit?.messageHandlers?.pingrunner;
  const pages=['Home',...sections];
  let host, waiting, state, revision = 0, page = 'Home', order = 0;
  let all = false, search = false, phrase = '', returnFocus, toastTimer, pendingPreview;
  document.body.classList.add('live');
  const header=document.querySelector('.titlebar');
  const artwork=document.querySelector('.banner');
  artwork.hidden=true;
  const badge=new Image();
  badge.src=document.querySelector('link[rel=icon]').href;
  badge.className='banner';
  const track=document.createElement('button');
  const runner=header.querySelector('b');
  track.className='runway';
  runner.className='wordmark';
  badge.alt='';
  runner.append(badge);
  track.append(runner);
  header.querySelector('.chev').after(track);
  const reduced=matchMedia('(prefers-reduced-motion: reduce)');
  function pauseBanner(paused) {
    track.classList.toggle('paused',paused);
    track.setAttribute('aria-label',paused?'Play Pingrunner banner':'Pause Pingrunner banner');
  }
  let manualMotion=false;
  pauseBanner(reduced.matches);
  reduced.onchange=e=>{manualMotion=false;pauseBanner(e.matches);};
  track.onclick=()=>{manualMotion=true;pauseBanner(!track.classList.contains('paused'));};
  // On Android, let the GPU rest after two laps unless the user chose continuous motion.
  runner.onanimationiteration=e=>{
    if(!desktop && !manualMotion && e.elapsedTime>=12) pauseBanner(true);
  };
  $('about').textContent='Help';
  $('strip').setAttribute('role','status');
  const server = (id, view=state) => id && view.servers.find(s=>s.id===id);
  const enabled = () => state.servers.length > 0;
  const dashboard = () => state.classic && page==='Servers' && enabled();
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
  const latency = s => s.delay ? `${s.delay} ms` : s.online ? 'Not tested' : 'Failed';
  const service = () => state.mobile?'VPN':'proxy';
  const selected = () => server(state.current.server) || server(state.selection.split(':')[1]);
  const removedFavorite = s => state.selection.startsWith('fav:') && s?.verified && !s.favorite && !s.exclusion;
  const favoriteCount = () => state.servers.filter(s=>s.favorite).length;
  const displayName = s => s.region ? s.name.replace(/^[\u{1F1E6}-\u{1F1FF}]{2}\s*/u,'') || s.name : s.name;
  const coverage = () => `127.0.0.1:${state.port}`;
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
    (dialog.querySelector('#body :is(input,select,button,summary):not(:disabled)') || dialog.querySelector('button')).focus({preventScroll:true});
  }
  function finish() {
    pendingPreview=null;
    if(dialog.open) dialog.close();
    restoreFocus(returnFocus);
    returnFocus=null;
  }
  function restoreFocus(el) {
    if(el?.isConnected) return el.focus({preventScroll:true});
    if(!el?.dataset.act) return;
    const {act,val}=el.dataset;
    const button=Array.from(document.querySelectorAll('#case [data-act]')).find(b=>b.dataset.act===act && b.dataset.val===val);
    (button || document.querySelector('#nav [aria-current]'))?.focus({preventScroll:true});
  }
  function report(e) {
    if(!state) $('loading').textContent=e.message;
    else if(dialog.open) {
      $('error').textContent=e.message;
      $('error').scrollIntoView({block:'nearest'});
    } else {
      render(true);
      toast(e.message);
    }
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
    const {resolve,reject,op}=waiting;
    let r;
    try { r=JSON.parse(text); } catch { waiting=null; reject(Error('Could not read the engine response.')); return; }
    if(r?.version===1 && r.progress) {
      if(op==='updateDownload') updateProgress(r.progress);
      return;
    }
    waiting=null;
    if(r?.version!==1 || (!r.state && !r.error && !r.update && !r.opened)) {reject(Error('Incompatible engine response.'));return;}
    if(r.state) { state=r.state; revision=r.revision; }
    if(r.error) reject(Error(r.error)); else resolve(r);
  }
  async function poll() {
    if(!host || waiting || dialog.open || document.hidden) return;
    const old=state, before=revision;
    await send('state');
    if(!old || before!==revision || old.running!==state.running || old.tailscale!==state.tailscale || old.incoming!==state.incoming || old.expired!==state.expired || old.auto!==state.auto || old.testing!==state.testing || old.finished!==state.finished) render(true);
    else if(old.sequence!==state.sequence) {
      if(page==='Activity') render(true);
      else if(page==='Home' || dashboard()) notices();
    }
  }
  function boot(channel) {
    host=channel;
    let timer;
    function visibility() {
      clearInterval(timer);
      if(!desktop && !manualMotion) pauseBanner(document.hidden || reduced.matches);
      if(document.hidden) return;
      clock();
      poll().catch(report);
      timer=setInterval(()=>{clock(); if(state) poll().catch(report);},1500);
    }
    visibility();
    document.addEventListener('visibilitychange',visibility);
    window.addEventListener('resize',()=>document.body.classList.toggle('phone',state?.mobile||innerWidth<500));
  }
  function clock() {
    if(!$('time') || !state?.started) return;
    const t=Math.max(0,Math.floor(Date.now()/1000)-state.started);
    $('time').textContent=[Math.floor(t/3600),Math.floor(t/60)%60,t%60].map(x=>String(x).padStart(2,'0')).join(':');
  }
  function status() {
    const active=state.running, chosen=selected(), automatic=state.selection.startsWith('region:');
    const blocked=state.current.blocked;
    const name=state.mobile?'VPN':'App proxy';
    const title=`${name} ${active?'on':'off'}`;
    const [action,next]=active?['power','Stop '+service()]:
      state.expired?['subscription','Subscription']:
      blocked?['pick','Choose server']:['power',state.mobile?'Connect':'Start proxy'];
    const selection=chosen?displayName(chosen):label(state.selection);
    const tone=state.expired||blocked?'warn':active?'good':'';
    const indicator=`<span class="lamp"></span>${title}${active?'<small id="time" class="mono dim"></small>':''}`;
    notices();
    if(page!=='Home' && !dashboard()) {
      $('status').innerHTML=btn('page',`${indicator}<span class="grow clamp">${esc(selection)}</span>${icon('right','small')}`,'Home','return-home '+tone);
      clock();
      return;
    }
    const context=state.mobile?(state.testing&&!active&&!blocked?'Connecting stops the current server test.':'Routes other apps on this device'):'Only apps using this proxy are routed';
    const kind=automatic?`${state.selection.split(':')[1]} · Auto`:'Default server';
    const canProbe=chosen?.verified && !state.expired && !state.testing;
    const tested=chosen && !chosen.online?'warn':chosen?.delay?'good':'cyan';
    const probeLabel=chosen?.delay?latency(chosen):chosen?.online?'Test':'Retest';
    const probe=chosen?`<button data-act="probe" data-val="${esc(chosen.id)}" class="check-one ${tested}" ${canProbe?'':'disabled'} aria-label="${probeLabel} · Test selected server">${icon('activity','small')}${probeLabel}</button>`:'';
    if(dashboard()) {
      $('status').innerHTML=`<div class="top-status">
        ${btn(action,icon(action==='power'?'power':'right'),'','power '+(active?'':blocked?'problem':'off'),next)}
        <div class="readout"><h1 tabindex="-1" class="${tone}">${state.mobile?'VPN':'Proxy'} ${active?'on':'off'}</h1>
          ${btn('pick',`${chosen?flag(chosen.region):''}<span class="clamp">${automatic?esc(kind)+' · ':''}${esc(selection)}</span>${icon('down','small')}`,'','chosen','Change default server: '+selection)}
        </div>${probe}
        <div class="scope mono cyan">${state.servers.length} servers<small class="dim">${state.ruleCount.toLocaleString()} provider rules</small></div>
      </div>
      <div class="sub-status">
        ${btn('coverage',state.mobile?icon('shield','cyan')+'Android VPN':icon('monitor','cyan')+coverage(),'','','Set up '+(state.mobile?'Android VPN':'an app'))}
        ${state.mobile?btn('tailnet',`Tailscale · ${esc(state.tailscale||'Off')}`,'',state.tailscale==='Online'?'good':''):`<span>${icon('lock','small')}Tailnet separate</span>`}
        ${active?`<span class="clock mono">${icon('clock','small')}<span id="time"></span></span>`:''}
      </div>`;
    } else {
      $('status').innerHTML=`<div class="connection ${tone}">
      <h1 tabindex="-1">${indicator}</h1>
      <button class="connect" data-act="${action}">
        ${icon(action==='power'?'power':'right')}<span>${esc(next)}</span>
      </button>
      <span class="scope-note">${context}</span></div>
      <div class="selection">
        ${btn('pick',`${chosen?flag(chosen.region):icon('servers','cyan')}<span class="identity"><small>${esc(kind)}</small><b class="clamp">${esc(selection)}</b></span>${icon('down','small cyan')}`,'','selected-server','Change default server: '+selection)}
        ${probe}
      </div>`;
      $('page').innerHTML=state.mobile?
        btn('tailnet',`${icon('lock','small')}Tailscale<span class="grow"></span><b class="${state.tailscale==='Online'?'good':''}">${esc(state.tailscale||'Off')}</b>${icon('right','small')}`,'','access'):
        btn('coverage',`${icon('monitor','small')}Set up an app<span class="grow"></span><span class="mono">${coverage()}</span>${icon('right','small')}`,'','access');
    }
    clock();
    const short={Selective:'Only your rules use a server. Other traffic goes direct.',Smart:`Your rules first, then ${state.ruleCount.toLocaleString()} subscription rules.`,Global:'One server for public traffic, except Direct and Block rules.'};
    $('modes').innerHTML=modes.map(m=>`<button data-act="mode" data-val="${m}" aria-pressed="${m===state.mode}">${icon(m.toLowerCase())}${m}</button>`).join('')+
      (dashboard()?'':`<p class="mode-hint">${short[state.mode]}</p>`);
  }
  function notices() {
    const last=state.running && state.events?.[0]?.time>=state.started ? state.events[0] : null;
    const warnings=[];
    if(!state.persistent) warnings.push('Changes won’t be saved. Secure storage is unavailable.');
    if(state.expired) warnings.push('Subscription expired. '+(state.refreshable?'Refresh in Settings.':'Import a new profile in Settings.'));
    else if(state.current.blocked) {
      const chosen=selected();
      if(removedFavorite(chosen)) warnings.push('Default server removed from Favorites. Open the server menu to restore it or pick another.');
      else if(state.selection.startsWith('region:')) warnings.push('No available favorite in this region. Retest or choose another server.');
      else warnings.push(chosen?.online===false?'Server test failed. Retest or choose another server.':'Default route unavailable. Choose another server.');
    } else if(last?.failed) warnings.push('Last connection failed. Open Activity for details.');
    const strip=$('strip');
    const summary=dashboard() && !warnings.length;
    strip.hidden=!warnings.length && !summary;
    if(summary) {
      const active=state.running;
      if(strip.classList.contains('summary-line') && strip.dataset.running===String(active)) return;
      strip.dataset.running=active;
      const text=state.mobile?'Other apps · IPv4 + IPv6':'Apps using this proxy';
      strip.innerHTML=`${mini('activity',active?'LIVE':'IDLE')}<span class="grow">${text}</span>${btn('power',active?'Stop':state.mobile?'Connect':'Start proxy')}`;
    } else strip.textContent=warnings.join(' ');
    strip.classList.toggle('summary-line',summary);
  }
  function importButtons() {
    return (state.mobile?'':buttonRow('verge','Copy from Clash Verge','Use the selected profile without changing Clash','monitor',state.running))+
      buttonRow('link','Import HTTPS link','Paste a subscription link in a private window','lock',state.running)+
      buttonRow('file','Open Clash YAML','Use a local file without automatic updates','servers',state.running);
  }
  function settings() {
    const saved=state.persistent?'Encrypted on this device':'Session only · changes will not be saved';
    const expiry=state.expires?'Expires '+new Date(state.expires*1000).toLocaleDateString():'No expiry supplied';
    const first=!enabled();
    const profile=first?`<div class="empty">Choose one way to add your servers. The ${service()} stays off until you start it.</div>${importButtons()}`:
      `<div class="appearance" role="group" aria-label="Appearance">
        <h3>Appearance</h3>
        <button data-act="appearance" data-val="original" aria-pressed="${state.classic}">Original</button>
        <button data-act="appearance" data-val="belter" aria-pressed="${!state.classic}">Belter</button>
      </div>
      <h3>Profile</h3>
      ${buttonRow('refresh',state.refreshable?'Refresh subscription':'Local file',state.refreshable?expiry:'Replace the file to update these servers','activity',!state.refreshable)}
      ${buttonRow('replace','Replace profile',state.running?'Stop before replacing this profile':'Import another subscription or file','servers',state.running)}
      ${buttonRow('regions','Favorite regions',regionCodes().filter(c=>state.regions[c]).join(' · ') || 'Individual stars only','star')}
      <h3>Network</h3>
      ${buttonRow('coverage',state.mobile?'VPN coverage':'Set up an app',state.mobile?'Which apps and destinations are routed':coverage(),'monitor')}
      ${state.mobile?buttonRow('tailnet','Tailscale',state.running?`${state.tailscale||'Off'} · Incoming ${state.incoming?'TCP '+state.incoming:'off'}`:'Start the VPN to connect','lock'):''}
      ${state.mobile?buttonRow('notifications','VPN notifications','Show connection details in the notification shade','activity'):''}
      <h3>Maintenance</h3>
      ${buttonRow('undo','Restore previous settings',state.undo?'Keep current prices and health':'No previous changes','clock',!state.undo)}`;
    $('page').innerHTML=heading(first?'Add your servers':'Settings',first?btn('coverage','How it works'):'')+
      `<div class="list" id="list">${profile}${buttonRow('updateCheck','Check for app updates','Download a verified GitHub release','activity')}<div class="empty">${saved}</div></div>`;
  }
  function servers() {
    let count=0, tested=0, good=0;
    for(const s of state.servers) {
      if(!s.favorite) continue;
      count++;
      if(s.delay || !s.online) tested++;
      if(s.delay) good++;
    }
    const progress=state.testing?`Testing ${state.finished}/${state.total}`:tested?`${good}/${tested} passed`:'Not tested';
    let detail='';
    if(!state.testing && tested) {
      if(tested<count) detail=`${count-tested} untested`;
      else if(state.lastTest) detail='<span>Last test </span>'+new Date(state.lastTest*1000).toLocaleTimeString([],{hour:'2-digit',minute:'2-digit',hour12:false});
    }
    $('page').innerHTML=(state.classic?'':heading('Servers',btn('pick','Fastest by region '+icon('down','small'))))+`<div class="tools">
      <button class="raised" data-act="favorites" aria-pressed="${!all}">Favorites ${count}</button>
      <button class="raised" data-act="all" aria-pressed="${all}">All ${state.servers.length}</button>
      <span class="groove"></span>${btn('regions','Regions '+icon('down','small'),'','raised region','Edit favorite regions')}
      ${btn('search',icon(search?'close':'search'),'','raised search',search?'Clear search':'Search servers')}</div>
      ${search?`<div class="searchline"><input id="find" name="find" type="search" aria-label="Search servers" placeholder="Name, region or protocol" value="${esc(phrase)}" maxlength="64" autocomplete="off" spellcheck="false"></div>`:''}
      <div class="tests">
      <button data-act="latency" class="raised" ${count&&!state.testing&&!state.expired?'':'disabled'}>${icon('activity')}Test favorites</button>
      <span role="status" class="sample ${state.testing?'cyan':good?'good':tested?'warn':'dim'}">${progress}${detail?`<small>${detail}</small>`:''}</span>
      <button data-act="auto" role="switch" aria-checked="${state.auto}" aria-label="Auto 5m · Retest favorites about every five minutes" ${state.auto || count&&!state.expired?'':'disabled'}><span aria-hidden="true" class="switch"></span>Auto 5m</button>
      ${btn('sort','Sort '+(order===1?'↑':order===-1?'↓':'↕'),'','','Sort by response time: '+(order===1?'ascending':order===-1?'descending':'default'))}</div>
      <div class="list" id="list" tabindex="0" role="region" aria-label="${all?'All servers':'Favorite servers'}"></div>`;
    rows();
    if(search) $('find').oninput=e=>{phrase=e.target.value;rows();};
  }
  function rows() {
    const text=phrase.toLowerCase().trim();
    const list=state.servers.map((s,i)=>({s,i})).filter(({s})=>(all||s.favorite) && `${s.name} ${s.region} ${regions[s.region]||''} ${s.protocol}`.toLowerCase().includes(text));
    const leader=s=>!!s.id && state.leaders[s.region]===s.id;
    if(!all || order) list.sort(({s:a},{s:b})=>{
      if(!order && leader(a)!==leader(b)) return leader(a)?-1:1;
      return Number(!!b.delay)-Number(!!a.delay) || (a.delay-b.delay)*(order||1) || Number(b.online)-Number(a.online);
    });
    $('list').innerHTML=list.map(({s,i})=>{
      const current=!!s.id && (s.id===state.current.server || ['fav:'+s.id,'server:'+s.id].includes(state.selection));
      const why=s.exclusion || (s.favorite?'Remove from Favorites':'Add to Favorites');
      const detail=`${s.protocol==='anytls'?'AnyTLS':'Trojan'} · ${s.rate}×`;
      return `<div class="row ${current?'chosen-row':''}"><button data-act="server" data-val="${i}" class="server" aria-pressed="${current}">
        ${flag(s.region)}<span class="identity"><b class="clamp">${esc(displayName(s))}</b>
        <small class="clamp">${current?'Selected · ':''}<span class="${s.exclusion?'warn':''}">${esc(detail)}</span></small></span>
        ${leader(s)?`<span class="fastest">${s.region} best</span>`:''}
        <span class="result ${!s.id || !s.online?'warn':s.delay?'good':'dim'}">${s.id?latency(s):'Locked'}</span></button>
        <button data-act="star" data-val="${esc(s.id)}" class="star ${s.favorite?'starred':''}" title="${esc(why)}" aria-label="${esc(s.name+': '+why)}" ${s.exclusion?'disabled':''} aria-pressed="${s.favorite}">${icon(s.exclusion?'lock':'star')}</button></div>`;
    }).join('') || `<div class="empty">${text?'No matching servers.':'No favorites yet. Choose a region or star a server.'}<br>${btn('all','View all servers')}</div>`;
  }
  function routes() {
    $('page').innerHTML=heading('Routes',btn('add',icon('plus')+'Add route','','raised primary'))+
      `<div class="list apps" id="list">${state.rules.map((r,i)=>{
        const suspended=state.mode==='Global'&&!['direct','reject'].includes(r.via);
        return btn('edit',`${icon(r.kind==='app'?'monitor':'global','cyan')}<span class="app details"><span class="clamp">${esc(r.match)}</span><small class="clamp dim">${kinds[r.kind]} ${esc(r.app)}</small></span>${icon('arrow','dim small')}<span class="target ${suspended?'dim':''}"><span class="clamp">${suspended?'Paused':esc(label(r.via))}</span></span>${icon('right','dim small')}`,i,'route');
      }).join('') || '<div class="empty">Route an app, a domain or an IP range. You can also create a rule from a recent connection in Activity.</div>'}</div>`;
  }
  function activity() {
    $('page').innerHTML=heading('Activity',btn('predict',icon('routes')+'Explain route','','raised primary'))+
      `<div class="list" id="list">${(state.events||[]).map((e,i)=>btn('event',`${icon(e.failed?'lock':'activity',e.failed?'warn':'cyan')}<span class="details"><span class="clamp">${esc(e.host)}</span><small class="dim clamp">${esc(e.app||'Unknown app')} · ${esc(e.network.toUpperCase())}</small></span><span class="clamp ${e.failed?'warn':'cyan'}">${e.failed?(e.blocked?'Blocked':'Dial failed'):esc(outcome(e))}</span>${icon('right','small dim')}`,i,'route')).join('') || '<div class="empty">No connections yet. The last 32 routing decisions stay in memory. A successful dial does not guarantee that a site replied.</div>'}</div>`;
  }
  function render(keep=false) {
    const top=keep && $('list')?$('list').scrollTop:0;
    const focus=document.activeElement, focusFind=focus?.id==='find';
    const range=focusFind?[focus.selectionStart,focus.selectionEnd]:null;
    document.body.classList.toggle('phone',state.mobile||innerWidth<500);
    document.body.classList.toggle('belter',!state.classic);
    document.body.classList.toggle('classic',state.classic);
    if(state.classic && page==='Home') page='Servers';
    artwork.hidden=!dashboard();
    const beforeStrip=dashboard()?$('page'):$('modes');
    if(beforeStrip.nextElementSibling!==$('strip')) beforeStrip.after($('strip'));
    $('loading').hidden=true;
    $('page').hidden=false;
    for(const id of ['status','modes','nav','strip']) $(id).hidden=!enabled();
    const home=enabled() && page==='Home';
    $('case').classList.toggle('home',home);
    $('modes').hidden=!home && !dashboard();
    if(enabled()) {
      status();
      if(!home) ({Servers:servers,Routes:routes,Activity:activity,Settings:settings})[page]();
      $('nav').innerHTML=(state.classic?sections:pages).map(n=>`<button data-act="page" data-val="${n}" ${page===n?'aria-current="page"':''}>${icon(n.toLowerCase())}${n}</button>`).join('');
    } else settings();
    if($('list')) {
      $('list').scrollTop=top;
      $('list').tabIndex=0;
    }
    if(focusFind && $('find')) {$('find').focus({preventScroll:true});$('find').setSelectionRange(...range);}
    else if(keep && (focus?.dataset.act==='event' || focus?.id==='list')) $('list')?.focus({preventScroll:true});
    else if(keep) restoreFocus(focus);
  }
  function navigate(dest) {
    finish(); page=dest; phrase=''; search=false; render();
    const heading=document.querySelector('#status h1, #page h2');
    heading.tabIndex=-1;
    heading.focus({preventScroll:true});
  }
  function showCoverage() {
    if(!state.mobile) {
      return modal('Set up an app',`<p>Start the proxy, then open the proxy settings <b>in the app you want to route</b>. Choose HTTP or SOCKS5.</p>
        <div class="summary"><div>Host<b class="mono">127.0.0.1</b></div><div>Port<b class="mono">${state.port}</b></div></div>
        <p>For SOCKS5, enable remote DNS. Bypass the proxy for Tailscale and local services. Keep your existing Tailscale client running.</p>
        <p>Open a website in that app, then check <b>Activity</b> here. If no connection appears, check the app’s proxy settings.</p>
        <p class="info">System settings stay unchanged, even in Global. Other local processes can use this proxy while it’s on.</p>
        ${state.running?btn('page','Open Activity','Activity','raised primary'):btn('close','Got it','','raised primary')}`);
    }
    modal('Android VPN',`<p>Android allows one VPN at a time. Keep your original VPN if you rely on remote access. Pingrunner routes other apps, except those excluded by Android.</p>
      <p>Start the VPN, then tap Tailscale to enroll a separate device. Private names and addresses use Tailscale or stay blocked. Incoming access requires permission for one device and TCP port.</p>
      <p class="info">Local IP addresses go direct. Apps using encrypted DNS can hide names from Pingrunner.</p>${btn('close','Got it','','raised primary')}`);
  }
  function picker() {
    if(!enabled()) return navigate('Settings');
    const pools=regionCodes().filter(code=>state.leaders[code]);
    const chosen=selected();
    modal('Choose a server',`${removedFavorite(chosen)?btn('star','Restore favorite · '+esc(displayName(chosen)),chosen.id,'raised primary'):''}
      <p>Pick a region to follow its fastest working favorite after each test. Pingrunner won’t switch countries.</p>
      ${pools.length?`<div class="scroller">${pools.map(code=>{
        const s=server(state.leaders[code]);
        return btn('pool',`${flag(code)}<span class="details">${regions[code]} · Auto<small class="clamp dim">${esc(displayName(s))}</small></span><span class="good">${latency(s)}</span>`,code,'route');
      }).join('')}</div>`:'<p class="info">Test favorites to find the fastest servers in each region.</p>'}
      ${favoriteCount()&&!state.testing&&!state.expired?btn('latency','Test favorites'):''}
      ${btn('browse','Choose a specific server','','raised primary')}`);
  }
  async function preview(edit,title) {
    const {proposed:p,previewId,changes=[]}=await send('preview',{edit});
    pendingPreview={id:previewId,revision,selecting:edit.kind==='select'};
    const paused=p.mode==='Global' && p.rules.some(r=>!['direct','reject'].includes(r.via));
    const diff=changes.map(({host,before,after})=>`<div class="diff">${esc(host)} · ${esc(outcome(before))} → <b>${esc(outcome(after,p))}</b><br><small>${esc(before.reason)} → ${esc(after.reason)}</small></div>`).join('');
    const selecting=edit.kind==='select', automatic=selecting && edit.value.startsWith('region:');
    const target=selecting && server(p.current.server,p);
    const summary=target?`<div class="summary"><div>Current<b>${esc(label(state.selection))}</b></div><div>New default<b>${esc(target.name)}</b></div><div>HTTPS test<b>${latency(target)}</b></div></div>`:
      `<div class="summary"><div>Default<b>${esc(outcome(p.current,p))}</b></div><div>Favorites<b>${p.servers.filter(s=>s.favorite).length}</b></div></div>`;
    modal(selecting?'Change default server?':'Preview change',`<b class="big">${esc(title)}</b>${summary}
      ${target?`<p>${automatic?'Follow the fastest eligible favorite in this region after each test.':'Keep this server until you choose another.'}</p>${serverDetails(target)}`:''}
      ${p.current.blocked?`<p class="risk">${esc(p.current.reason)}</p>`:''}${paused?'<p class="risk">Global pauses server overrides. Switch to Selective or Smart to use them.</p>':''}
      ${!selecting || p.mode!=='Global'?`<p>${modeText[p.mode]}</p>`:''}
      ${diff?`<details><summary>Predicted changes for recent connections (${changes.length})</summary><div class="summary">${diff}</div><p class="info">No DNS lookups were made.</p></details>`:''}
      <p class="info">${state.running?'Only new connections change.':`The ${service()} stays off until you start it.`}</p>
      ${buttons('apply',selecting?automatic?'Use region':'Use server':'Apply')}
      ${target&&!automatic&&!state.testing&&!state.expired?btn('probe','Test this server',target.id):''}`);
  }
  function serverDetails(s) {
    return `<p class="info">${esc(s.protocol.toUpperCase())} · ${esc(s.rate)}× · ${s.pin?'Certificate pin':'System trust'}${!s.eligible?' · Manual choice only':''}</p>${s.exclusion?`<p class="risk">${esc(s.exclusion)}</p>`:''}`;
  }
  function serverDialog(index) {
    const s=state.servers[index];
    const via=(s.favorite?'fav:':'server:')+s.id;
    const pinned=state.selection===via || state.selection==='server:'+s.id;
    if(s.verified && s.online && !pinned) return preview({kind:'select',value:via},s.name);
    modal(s.name,`${serverDetails(s)}
      <p>${!s.verified?'This server cannot be selected.':!s.online?'The HTTPS test failed. Retest before using this server.':`Already selected · ${latency(s)}`}</p>
      ${s.verified&&!state.expired&&!state.testing?btn('probe','Test this server',s.id,'raised primary'):''}
      ${btn('close','Close')}`);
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
  const browserDownload=()=>state.mobile?btn('updateBrowser','Download APK in browser'):'';
  const mib=bytes=>(bytes/1048576).toFixed(1);
  function updateProgress({received,total,verified}) {
    const bar=$('download'), now=performance.now();
    if(!received) waiting.started=now;
    clearTimeout(waiting.stall);
    bar.max=total;
    bar.value=received;
    $('percent').textContent=Math.floor(received*100/total)+'%';
    $('amount').textContent=`${mib(received)} / ${mib(total)} MiB`;
    if(received===total) {
      $('stage').textContent=verified?'Download verified':'Checking SHA-256…';
      $('rate').textContent=verified?(state.mobile?'Checking the APK signature…':'Preparing the replacement…'):'';
      return;
    }
    $('stage').textContent='Downloading';
    const elapsed=(now-waiting.started)/1000;
    if(elapsed>=1 && received) {
      const speed=received/elapsed, seconds=Math.ceil((total-received)/speed);
      const rate=speed<104858?`${Math.ceil(speed/1024)} KiB/s`:`${mib(speed)} MiB/s`;
      $('rate').textContent=`${rate} · about ${seconds<60?seconds+' s':Math.ceil(seconds/60)+' min'} left`;
    } else $('rate').textContent='Measuring speed…';
    waiting.stall=setTimeout(()=>{$('rate').textContent='Waiting for data from GitHub…';},8000);
  }
  async function act(a,v) {
    if(waiting) return;
    switch(a) {
      case 'about': return modal('Using Pingrunner',`<p class="info mono">Version ${esc(state.version)}</p><p>${state.mobile?'Tap Connect to start the VPN. Android may ask for permission.':'Start the proxy and set it up in each app you want to route.'} Testing is optional. A saved region uses its first eligible favorite until you test.</p>
        <p><b>Test favorites</b> checks HTTPS response times, two servers at a time. Lower is faster. A failed server stays blocked for this session unless it passes a retest.</p>
        <p>Tap the default server to follow the fastest favorite in a region, or select a row to keep one server. Auto 5m repeats tests while this window is visible${state.mobile?' on an unmetered network':''} and backs off after failures.</p>
        ${btn('coverage',state.mobile?'VPN and Tailscale':'Set up an app','','raised primary')}${btn('updateCheck','Check for updates','','raised')}${btn('close','Close')}`);
      case 'updateCheck': {
        modal('App updates','<p role="status">Checking the latest stable GitHub release…</p><progress aria-label="Checking for updates"></progress>');
        let update;
        try { ({update}=await send('updateCheck')); }
        catch(e) {
          modal('App updates',`${btn('updateCheck','Check again','','raised primary')}${browserDownload()}${btn('close','Close')}`);
          report(e);return;
        }
        if(!update.available) return modal('App updates',`<p>Pingrunner ${esc(update.current||state.version)} has no newer stable release available.</p>${btn('close','Close')}`);
        return modal('App update available',`<p>Installed: <b>${esc(update.current)}</b><br>Available: <b>${esc(update.tag)}</b> · ${mib(update.size)} MiB</p><p>${state.mobile?'Tap Update in Android’s installer, then Open. Your settings are saved and the VPN stays off.':'The download is verified against GitHub’s SHA-256 digest. Profiles and settings are stored separately.'}</p>${state.running?'<p class="info">Stop Pingrunner before updating, and make sure you have local access.</p>'+browserDownload():btn('updateDownload','Download and install',update.tag,'raised primary')}${btn('close','Close')}`);
      }
      case 'updateDownload': {
        modal('Pingrunner '+v,`<div class="transfer">
          <div><b role="status" id="stage">Preparing download…</b><b class="cyan" id="percent"></b></div>
          <progress id="download" aria-label="Update download"></progress>
          <div id="amount">Connecting to GitHub…</div><small class="dim" id="rate"></small></div>
          <p class="info">Keep Pingrunner open. ${state.mobile?'If asked, allow installs from Pingrunner and return. After verification, tap Update, then Open.':'After verification, Pingrunner will close and reopen.'}</p>`);
        const close=dialog.querySelector('.dialog-top button');
        close.disabled=true;
        const download=send('updateDownload'), request=waiting;
        try {
          const {update}=await download;
          if(update.installedPrompt) return modal('App update',`<p>Still on ${esc(state.version)}. You can try again or close this window.</p>${btn('updateDownload','Retry download and install',v,'raised primary')}${browserDownload()}${btn('close','Close')}`);
          return modal('App update',`<p>The verified replacement is ready. Pingrunner will close and reopen.</p>${btn('close','Close')}`);
        } catch(e) {
          const amount=$('download').hasAttribute('value')?` · ${$('amount').textContent}`:'';
          modal('Update not installed',`<p>Pingrunner ${esc(v)}${amount}</p><p class="risk">${esc(e.message)}</p>${btn('updateDownload','Retry download and install',v,'raised primary')}${browserDownload()}${btn('updateCheck','Check again')}${btn('close','Close')}`);
          return;
        } finally {
          clearTimeout(request?.stall);
          close.disabled=false;
        }
      }
      case 'updateBrowser':case 'notifications':await send(a);break;
      case 'coverage': return showCoverage();
      case 'close': if(pendingPreview) {await send('cancel'); render(true);} finish(); return;
      case 'page': return navigate(v);
      case 'subscription':return navigate('Settings');
      case 'replace':return modal('Replace profile?',`<p class="risk">Replacing the profile resets custom routes and Favorites.</p>${importButtons()}${btn('close','Cancel')}`);
      case 'file': case 'link': case 'verge': case 'refresh':
        await send(a); all=!state.servers.some(s=>s.favorite);navigate('Home');toast(a==='refresh'?'Profile refreshed.':`${state.servers.length} servers added. Compare favorites in Servers.`);return;
      case 'power':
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
      case 'pool':return preview({kind:'select',value:'region:'+v},regions[v]+' · Auto');
      case 'latency':case 'probe':
        if(pendingPreview) {await send('cancel');finish();}
        await send('test',{edit:{value:a==='probe'?v:''}});
        if(a==='latency' && page!=='Servers') return navigate('Servers');
        break;
      case 'appearance':
        if(state.classic===(v==='original')) return;
        await send(a);
        break;
      case 'auto':await send('auto');break;
      case 'mode':if(v===state.mode) return toast(modeText[v]);return preview({kind:'mode',value:v},'Switch to '+v);
      case 'add':return routeEditor();
      case 'edit':return routeEditor(+v);
      case 'remove':return preview({kind:'remove',index:+v},'Remove '+state.rules[v].match+'?');
      case 'undo':return preview({kind:'undo'},'Restore the previous settings?');
      case 'apply':
        await send('apply',{id:pendingPreview.id,revision:pendingPreview.revision});
        if(!state.current.blocked) toast(state.running?'Applied to new connections.':'Settings updated.');
        if(page==='Servers' && pendingPreview.selecting) return navigate('Home');
        break;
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
