({ state:{ p7Tick:0 },
vars:(s,v,set,self)=>{
  // Time, threads and open cards live on the instance, so a render never restarts anything. The first render is always the finished story.
  // Shared with other parts: m.key (the request being answered), m.end (six step times), m.agent.
  const first=!self.p7, m=self.p7||(self.p7={key:null,end:[],has:s.sent,asked:s.asked,shot:true,where:'/trips',crop:null,pin:true,gate:'ok',gateT:0,
    open:{},past:[],view:'thread',menu:'',act:'a',th:'a',names:{},n:0,agent:'Claude Code',list:[],rq:'',adding:'',plan:'',men:[],img:'',
    // sample data: agents this person added earlier. None is built in.
    ags:[{name:'Claude Code',cmd:'claude-code-acp',args:'',env:'',st:'ready',ran:true},{name:'Codex',cmd:'codex-acp',args:'',env:'',st:'ready',ran:true},{name:'Gemini CLI',cmd:'gemini',args:'--experimental-acp',env:'',st:'signin',ran:false}]});
  const redraw=()=>self.setState(p=>({p7Tick:p.p7Tick+1})), run=(f)=>(e)=>{ f(e); redraw(); };
  if(first){ m.def=m.ags[0]; m.list=[{id:'a',ag:m.ags[0]},{id:'b',ag:m.ags[1]}]; const off=self.componentWillUnmount; self.componentWillUnmount=function(){ clearTimeout(m.t); clearTimeout(m.ct); if(m.ro) m.ro.disconnect(); return off&&off.call(this); };
    m.ref=(el)=>{ if(m.ro){ m.ro.disconnect(); m.ro=null; } if(!el) return; m.pin=true; const down=()=>{ if(m.pin) el.scrollTop=el.scrollHeight; };
      el.onscroll=()=>{ m.pin=el.scrollHeight-el.scrollTop-el.clientHeight<24; }; m.ro=new ResizeObserver(down); m.ro.observe(el); m.ro.observe(el.firstElementChild); down(); }; }
  if(s.step<2) m.has=false;
  const key=s.sent&&s.step>1?s.asked:null, back=Boolean(m.kept&&!s.p9kept); // back: undone changes were restored in Source Control
  if(key!==m.key&&!s.drag){
    clearTimeout(m.t); m.t=0; m.ed=null;
    const last=m.past[m.past.length-1];
    if(m.plan==='ready'&&(key===null||back)){ m.end=[]; m.old=false; if(last) last.undone=key===null; } // the change before the plan was undone or restored
    else if(key===null){ m.stop=m.end.some(t=>t>Date.now()); if(m.old&&last&&!last.plan) last.undone=true; m.end=[]; m.old=false; m.plan=''; }
    else { const again=m.re; m.re=false;
      if(!first&&!back&&!again&&m.has&&(m.key!==null||m.th!==m.act||m.plan==='ready')) m.past.push({th:m.th,q:m.asked,undone:m.key===null&&m.plan!=='ready',plan:m.plan==='ready'});
      m.old=again?Boolean(m.was):m.key!==null; // an earlier change is already in the page
      m.has=true; m.asked=key; m.pin=true; m.plan='';
      if(back) m.end=[]; else if(!first){ const p=m.prev||{}; if(!again){ m.th=m.act; m.view='thread'; m.menu=''; m.shot=Boolean(p.had); m.men=p.men||[]; m.img=p.img||''; m.where=p.where||'/trips'; m.crop=p.crop||null; m.bdg=Boolean(p.sent); }
        for(const k of ['think','tsx','go','test']) delete m.open[k];
        let t=Date.now(); m.end=[450,500,550,500].map(d=>t+=d);
        const perm=m.run?'ask':s.p6Perm||'accept'; m.run=false; // the mode picked in the message editor
        if(perm==='plan'){ m.plan='make'; m.gate=''; m.end.splice(3,1,Infinity,Infinity,Infinity); m.back=again&&!m.was?{sent:false,asked:'',committed:false,p6Res:null}:{sent:p.sent,asked:p.asked,committed:p.committed,p6Res:p.p6Res}; }
        else if(perm==='accept'||(m.always&&s.p11b)){ m.gate='run'; m.gateT=t+900; m.end.push(t+1600,t+2100); } else { m.gate='ask'; m.gateT=0; m.end.push(Infinity,Infinity); } } }
    m.key=key;
  }
  m.kept=s.p9kept;
  { const a=/scale\(([\d.]+)\) translate\((-?[\d.]+)px, ?(-?[\d.]+)px\)/.exec((v.thIn||{}).transform||''), k=a&&+a[1];
    m.prev={sent:s.sent,asked:s.asked,committed:s.committed,p6Res:s.p6Res,men:s.p6Men,img:s.p6Img,had:v.p6Att===undefined?v.hasRect&&!s.sent:v.p6Att,where:v.where,crop:a&&k?{x:-a[2],y:-a[3],w:v.thBox.width/k,h:v.thBox.height/k}:null}; }
  const now=Date.now(), i=m.end.findIndex(t=>t>now), cur=i<0?6:i, busy=s.sent&&cur<6, wait=busy&&cur===4&&m.gate==='ask', testing=busy&&m.gate==='run'&&m.gateT>now, held=wait||(testing&&cur===4);
  const next=busy?Math.min(m.end[cur],testing?m.gateT:Infinity):Infinity;
  clearTimeout(m.t); if(next<Infinity) m.t=setTimeout(()=>{ if(m.plan!=='make'||Date.now()<m.end[2]) return redraw();
    // the plan is ready: nothing was changed, so the project goes back to how it was before the message
    const b=m.back; m.plan='ready'; m.end=[]; m.old=false; m.key=b.sent?b.asked:null; self.setState(x=>x.p6Shot||x.drag?b:{...b,rect:null,auto:false,mode:x.mode==='ask'?'use':x.mode}); redraw(); },Math.max(16,next-now+5));
  const answer=(g,always)=>run(()=>{ if(m.gate!=='ask') return; const t=Date.now(), d=g==='run'?900:0; m.gate=g; m.gateT=t+d; m.end[4]=t+d+700; m.end[5]=t+d+1200; m.pin=true; if(always){ m.always=true; self.setState({p11b:true}); } });
  const o={}, V=[['Reading','Read'],['Finding','Found'],['Editing','Edited'],['Editing','Edited'],['Restarting','Restarted'],['Reloading','Reloaded']];
  V.forEach((w,n)=>{ const h=n===4&&held; o['p7r'+(n+1)]=cur>=n&&!h; o['p7b'+(n+1)]=busy&&cur===n&&!h?'y':'n'; o['p7v'+(n+1)]=w[cur>n?1:0]; });
  const mk=m.plan==='make', rdy=m.plan==='ready'; for(let n=1;n<7;n++) o['p7x'+n]=rdy?n<3:o['p7r'+n]&&!(mk&&n>2);
  // Tool calls start closed. Each remembers its own state.
  const ALL=['api','web','think','tsx','go','test'];
  for(const k of ALL){ const on=Boolean(m.open[k])&&!(k==='test'&&held); o['p7o_'+k]=on; o['p7e_'+k]=String(on); o['p7k_'+k]=on?'Hide details':'Show details'; o['p7f_'+k]=run(()=>{ m.pin=false; m.open[k]=!on; }); }

  // Threads
  const NOW=(id)=>m.has&&m.th===id, past=(id)=>m.past.filter(p=>p.th===id);
  const name=(t)=>m.names[t.id]||(t.id==='a'?(NOW('a')||past('a').length?'Show platforms':'Run harbor'):t.id==='b'?'Where departures come from':(past(t.id)[0]||(NOW(t.id)?{q:m.asked}:{q:'New thread'})).q);
  const state=(t)=>NOW(t.id)?(rdy?'Plan ready':wait?'Needs your approval':busy?'Working':!s.sent?(m.stop?'Stopped':'Undone'):s.committed?'Committed':v.p6Bar?'2 files to review':'Done'):t.id==='a'&&!v.ready?'Starting harbor':t.id==='b'||t.id==='a'||past(t.id).length?'Done':'No messages yet';
  const at=m.list.find(t=>t.id===m.act), inT=m.view==='thread', later=(q)=>setTimeout(()=>{ const e=document.querySelector(q); if(e){ e.focus({preventScroll:true}); if(e.select) e.select(); } },40);
  const pick=(t)=>{ m.act=t.id; m.agent=t.ag.name; m.view='thread'; m.menu=''; m.ed=null; m.pin=true; };
  const today=m.list.filter(t=>t.id!=='b'); [...Array(6)].map((_,n)=>today[n]).concat(m.list.find(t=>t.id==='b')).forEach((t,n)=>{ n++; o['p7l'+n]=Boolean(t); if(!t) return;
    const w=NOW(t.id)&&busy&&!rdy; o['p7n'+n]=name(t); o['p7s'+n+'l']=t.ag.name+', '+state(t).toLowerCase(); o['p7on'+n]=t.id===m.act?'y':'n'; o['p7w'+n]=w&&!wait; o['p7q'+n]=w&&wait; o['p7go'+n]=run(()=>pick(t)); });
  const empty=(t)=>t.id.length>1&&!NOW(t.id)&&!past(t.id).length;

  // Agents. weft starts nothing it has not shown: a new agent's command is approved once before it runs.
  const line=(a)=>(a.cmd+' '+a.args).trim(), vars=(a)=>a.env.split('\n').map(x=>x.trim()).filter(Boolean), go=(view)=>{ m.view=view; m.menu=''; };
  const REG=[['Auggie','auggie','--acp','signin'],['Goose','goose','acp','ready'],['Kimi CLI','kimi','acp','signin'],['OpenCode','opencode','acp','ready'],['Qwen Code','qwen','--acp','ready']];
  // What the command would answer. Empty string means the agent replied.
  const probe=(a)=>{ const x=a.cmd.trim().split('/').pop(), own=['claude-code-acp','codex-acp'], acp=['gemini',...REG.map(q=>q[1])], hosts=['npx','node','bunx','bun','uvx','python3'];
    if(!own.concat(acp,hosts).includes(x)) return `sh: ${a.cmd.trim()}: command not found`;
    return (acp.includes(x)&&!/acp/.test(a.args))||(hosts.includes(x)&&!a.args.trim())?`${x} started but did not answer as an agent. Check its arguments.`:''; };
  const start=(g)=>{ let t=m.list.find(empty); if(t) t.ag=g; else { t={id:'n'+(++m.n),ag:g}; m.list.unshift(t); } pick(t); later('.p6-ta'); };
  const wish=(g)=>run(()=>{ if(g.st!=='ready') go('agents'); else if(!g.ran){ m.next=g; go('start'); later('.p7-end .v-btn'); } else start(g); });
  const form=(g,x)=>{ m.f={g,name:'',cmd:'',args:'',env:'',res:null,...x}; go('form'); later('.p7-f0'); };
  const order=[m.def,...m.ags.filter(g=>g!==m.def)].filter(Boolean), ST={ready:'Ready',signin:'Needs sign-in',missing:'Not found',busy:'Signing in',bad:'No answer'};
  for(let i=0;i<10;i++){ const g=order[i]; o['p7g'+i]=Boolean(g); if(!g) continue;
    o['p7gN'+i]=g.name; o['p7gC'+i]=line(g); o['p7gs'+i]=g.st; o['p7gS'+i]=ST[g.st]; o['p7gd'+i]=g===m.def; o['p7gu'+i]=g!==m.def; o['p7gq'+i]=g.st==='signin'; o['p7gm'+i]=g.st==='missing'||g.st==='bad'; o['p7gX'+i]=probe(g);
    o['p7gH'+i]=g.st==='ready'?(g===m.def?'Default':''):ST[g.st]; o['p7gn'+i]=wish(g);
    o['p7gD'+i]=run(()=>{ m.def=g; }); o['p7gE'+i]=run(()=>form(g,g)); o['p7gR'+i]=run(()=>{ m.gone={g,i:m.ags.indexOf(g),def:g===m.def}; m.ags=m.ags.filter(x=>x!==g); if(g===m.def) m.def=m.ags[0]||null; });
    o['p7gI'+i]=run(()=>{ g.st='busy'; setTimeout(run(()=>{ g.st='ready'; }),1100); }); }
  const rq=m.rq.trim().toLowerCase(), full=m.ags.length>=10; let shown=0;
  REG.forEach(([n,c0,a0,st],i)=>{ const have=m.ags.some(g=>g.name===n), on=!rq||n.toLowerCase().includes(rq); shown+=on; o['p7rs'+i]=on; o['p7rN'+i]=n; o['p7rC'+i]=c0+' '+a0; o['p7ri'+i]=have; o['p7ra'+i]=!have; o['p7rb'+i]=full||m.adding===n; o['p7rL'+i]=m.adding===n?'Adding':'Add';
    o['p7rA'+i]=run(()=>{ m.adding=n; setTimeout(run(()=>{ if(m.adding===n) m.adding=''; if(m.ags.some(g=>g.name===n)) return; const g={name:n,cmd:c0,args:a0,env:'',st,ran:false}; m.ags.push(g); m.def=m.def||g; m.gone=null; }),900); }); });
  const f=m.f||{name:'',cmd:'',args:'',env:''}, badEnv=vars(f).find(x=>!/^[A-Za-z_]\w*=/.test(x)), dup=m.ags.some(g=>g!==f.g&&g.name.toLowerCase()===f.name.trim().toLowerCase()), lack=!f.name.trim()||!f.cmd.trim();
  const inp=(k)=>run((e)=>{ f[k]=e.target.value; if(k!=='name') f.res=null; });
  const views={agents:'Agents',form:f.g?'Edit '+f.g.name:'Custom agent',start:'Start '+(m.next||{name:''}).name}, inA=m.view in views;
  Object.assign(o,{ p7gsome:order.length>0, p7gnone:!order.length, p7gone:Boolean(m.gone), p7goneT:m.gone?`${m.gone.g.name} removed`:'', p7goneU:run(()=>{ const x=m.gone; m.gone=null; m.ags.splice(x.i,0,x.g); if(x.def) m.def=x.g; }),
    p7rq:m.rq, p7rqIn:run((e)=>{ m.rq=e.target.value; }), p7rnone:!shown, p7cus:run(()=>form(null,{})),
    p7inA:inA, p7tools:!inA, p7vt:views[m.view]||'', p7vA:m.view==='agents', p7vF:m.view==='form', p7vS:m.view==='start', p7bk:run(()=>{ m.gone=null; go(m.view==='form'?'agents':'thread'); }),
    p7agents:()=>{ if(v.isEdit) v.toChat(); m.gone=null; m.rq=''; go('agents'); self.setState(p=>({p10hid2:null,p7Tick:p.p7Tick+1})); later('.p7-bar button'); },
    p7fN:f.name, p7fC:f.cmd, p7fA:f.args, p7fE:f.env, p7iN:inp('name'), p7iC:inp('cmd'), p7iA:inp('args'), p7iE:inp('env'), p7fp:f.cmd.trim()?line(f):'',
    p7ft:run(()=>{ f.res='wait'; setTimeout(run(()=>{ if(f.res==='wait') f.res=probe(f)||'ok'; }),900); }), p7ftx:!f.cmd.trim()||f.res==='wait'||Boolean(badEnv), p7ftL:f.res==='wait'?'Testing':'Test connection',
    p7fok:f.res==='ok', p7fbad:Boolean(f.res&&f.res!=='ok'&&f.res!=='wait'), p7ferr:f.res||'', p7fw:badEnv?'Write each variable as NAME=value':dup?'You already have an agent with this name':'', p7fx:lack||dup||Boolean(badEnv)||(!f.g&&full), p7fL:f.g?'Save':'Add agent',
    p7fgo:(e)=>{ e.preventDefault(); if(o.p7fx) return; const g=f.g||{ran:false}, was=f.g?line(g)+g.env:'', err=probe(f); Object.assign(g,{name:f.name.trim(),cmd:f.cmd.trim(),args:f.args.trim(),env:f.env.trim()}); const now2=line(g)+g.env;
      if(now2!==was){ g.ran=f.res==='ok'; g.st=err?(/not found/.test(err)?'missing':'bad'):'ready'; } if(!f.g) m.ags.push(g); m.def=m.def||g; m.agent=m.list.find(x=>x.id===m.act).ag.name; m.gone=null; go('agents'); redraw(); },
    p7sN:(m.next||{name:''}).name, p7sC:m.next?line(m.next):'', p7sE:m.next?vars(m.next).map(x=>x.split('=')[0]).join(', '):'', p7sgo:run(()=>{ m.next.ran=true; start(m.next); }) });
  const old=past(m.act).slice(-3); [1,2,3].forEach(n=>{ const p=old[n-1]; o['p7h'+n]=Boolean(p); o['p7hq'+n]=p?p.q:''; o['p7he'+n]=Boolean(p&&!p.undone&&!p.plan); o['p7ht'+n]=p?(p.plan?'Planned, not started.':p.undone?'Undone. Both files are as they were.':'Every departure on /trips now shows its platform next to the time.'):''; });
  const menu=(k,sel)=>run(()=>{ m.menu=m.menu===k?'':k; m.copied=''; if(m.menu) later('.p7-menu button:not(:disabled)'); });
  const shut=()=>{ const k=m.menu; m.menu=''; later(k==='new'?'.p7-bar [aria-label="New thread"]':'.p7-bar [aria-label="More"]'); };
  const text=()=>{ const L=['# '+name(at)]; if(at.id==='a') L.push('You: Run it and show me every page',at.ag.name+': The app is running and its pages are on the canvas.'); if(at.id==='b') L.push('You: Where do the departure times come from?',at.ag.name+': From the API. trips.go sends each departure and TripRow.tsx shows it.');
    past(at.id).forEach(p=>L.push('You: '+p.q)); if(NOW(at.id)){ L.push('You: '+m.asked); if(o.p7said) L.push(at.ag.name+': Every departure on /trips now shows its platform next to the time.'); } return L.join('\n\n'); };

  // Editing a sent message goes back to that point and asks again.
  const mine=NOW(m.act), eding=mine&&m.ed!=null, etGo=()=>{ const t=(m.ed||'').trim(); if(!t) return; if(s.committed&&!rdy) m.past.push({th:m.th,q:m.asked}); m.was=Boolean(s.committed||(rdy&&s.sent)); m.re=true; m.key=false; m.ed=null; self.setState({asked:t,sent:true,committed:false,p6Res:true}); later('.p6-ta'); };
  const c=m.crop||{x:24,y:168,w:592,h:84}, z=Math.min(262/c.w,88/c.h), up=Boolean(v.ready);
  // The commands the person approved on Start, edits included.
  const DEF=['go run ./cmd/api','pnpm dev'], cmd=(n)=>(s.p2cmd||[])[n]||DEF[n], src=(n,what,file)=>cmd(n)===DEF[n]?`${what}, found in ${file}`:`${what}, edited by you`;
  const api=up||v.p3api==='y', open=(tab,x)=>(e)=>{ if(e&&e.stopPropagation) e.stopPropagation(); (tab==='code'?v.tabCode:v.tabTerm)(); self.setState(x); }, done=s.sent&&!busy, review=Boolean(v.p6Bar);
  for(const k of ['home','trips','detail','pay','tsx','go','pkg','mk','sel']) o['p7c_'+k]=m.men.includes(k);
  Object.assign(o,{
    p7Ref:m.ref, p7Chat:v.tChat==='y'?()=>{}:v.toChat, p7Design:v.eOn==='y'?()=>{}:v.toEdit, p7ChatOn:String(v.tChat==='y'), p7DesignOn:String(v.eOn==='y'),
    p7inT:inT, p7inL:m.view==='list', p7agent:at.ag.name, p7title:m.names[at.id]===undefined?name(at):m.names[at.id], p7setT:run((e)=>{ m.names[at.id]=e.target.value; }), p7endT:run(()=>{ if(!(m.names[at.id]||'').trim()) delete m.names[at.id]; }),
    p7keyT:(e)=>{ if(e.key==='Enter'){ e.preventDefault(); e.currentTarget.blur(); } if(e.key==='Escape'){ delete m.names[at.id]; e.currentTarget.blur(); } },
    p7list:run(()=>{ m.view=inT?'list':'thread'; m.menu=''; }), p7listL:inT?'Show threads':'Back to the thread', p7xList:String(!inT), p7dot:inT&&busy&&!rdy&&m.th!==m.act?'y':'n',
    p7mNew:menu('new'), p7mMore:menu('more'), p7menu:Boolean(m.menu), p7isNew:m.menu==='new', p7isMore:m.menu==='more', p7xNew:String(m.menu==='new'), p7xMore:String(m.menu==='more'), p7shut:run(shut), p7full:today.length>=6&&!m.list.some(empty),
    p7keyM:(e)=>{ if(e.key==='Escape'){ e.stopPropagation(); run(shut)(); } if(e.key==='Tab') run(()=>{ m.menu=''; })(); if(e.key==='ArrowDown'||e.key==='ArrowUp'){ e.preventDefault(); const b=[...e.currentTarget.querySelectorAll('button:not(:disabled)')]; b[(b.indexOf(document.activeElement)+(e.key==='ArrowDown'?1:-1)+b.length)%b.length].focus(); } },
    p7ren:run(()=>{ m.menu=''; later('.p7-title'); }), p7exp:run(()=>{ m.menu=''; m.pin=false; ALL.forEach(k=>m.open[k]=true); }), p7col:run(()=>{ m.menu=''; m.open={}; }),
    p7copyT:m.copied||'Copy thread', p7copy:async()=>{ let t='Copied'; try{ await navigator.clipboard.writeText(text()); }catch(_){ t='Could not copy'; } m.copied=t; redraw(); clearTimeout(m.ct); m.ct=setTimeout(run(()=>{ if(m.copied&&m.menu==='more') shut(); m.copied=''; }),1200); },
    p7isA:m.act==='a', p7isB:m.act==='b', p7empty:empty(at), p7has:mine, p7view:mine&&!eding, p7eding:eding, p7et:m.ed||'', p7edit:run((e)=>{ if(e) e.stopPropagation(); if(m.ed!=null) return; m.ed=m.asked; m.pin=false; later('.p7-ta'); }), p7etIn:run((e)=>{ m.ed=e.target.value; }), p7etX:run((e)=>{ m.ed=null; later('.p7-pen'); }), p7etGo:etGo, p7etOff:!(m.ed||'').trim(),
    p7etKey:(e)=>{ if(e.key==='Enter'&&!e.shiftKey&&!e.nativeEvent?.isComposing){ e.preventDefault(); etGo(); } if(e.key==='Escape'){ e.preventDefault(); run(()=>{ m.ed=null; later('.p7-pen'); })(); } },
    p7no:'n', p7boot:up?'n':'y', p7bootA:api?'n':'y', p7cmd0:cmd(0), p7cmd1:cmd(1), p7stA:api?':8080':'Starting', p7stW:up?':3001':'Starting', p7api:src(0,'API','Makefile'), p7web:src(1,'Web app','package.json'), p7outA:api?'Ready on :8080':'Waiting for its address', p7outW:up?'Ready on http://localhost:3001':'Waiting for its address',
    p7toApi:open('term',{p8proc:'api'}), p7toWeb:open('term',{p8proc:'web'}), p7toTsx:open('code',{p8file:'tsx'}), p7toGo:open('code',{p8file:'go'}),
    p7asked:m.asked, p7shot:m.shot, p7bdg:Boolean(m.bdg), p7where:m.where, p7thumb:m.shot&&m.where==='/trips', p7thS:{width:c.w*z,height:c.h*z}, p7thI:{transform:`scale(${z}) translate(${-c.x}px,${-c.y}px)`},
    p7look:cur===1&&!rdy, p7found:cur>1||rdy, p7turn:mine&&(s.sent||rdy), p7said:mine&&done&&!rdy, p7plan:rdy, p7pmake:mk&&cur===2,
    p7start:()=>{ m.was=Boolean(s.sent); m.re=true; m.run=true; m.key=false; self.setState({asked:m.asked,sent:true,committed:false,p6Res:true,p6Perm:'ask'}); later('.p6-ta'); },
    p7ctx:m.shot||m.men.length>0||Boolean(m.img), p7img:Boolean(m.img), p7imgN:m.img, p7and:m.shot?'and the screenshot':'', p7ed3:cur>2, p7ed4:cur>3, p7s5:cur>4?'ready on :8080':'',
    p7gate:cur>3&&!rdy, p7wait:wait, p7yes:answer('run'), p7always:answer('run',true), p7no2:answer('no'), p7bT:testing?'y':'n', p7stT:wait?'':testing?'Running':m.gate==='no'?'Rejected':'Passed', p7outT:m.gate==='no'?'This command was not run.':testing?'Running the tests':'ok  harbor/api  0.214s',
    p7tests:m.gate==='no'?'I did not run the API tests.':'The API tests pass.',
    p7Working:busy, p7done:done, p7landed:Boolean((s.sent&&(!busy||m.old))||(s.drag&&m.key!==null)), p7foot:!review, p7open:s.sent&&!s.committed, p7undoT:(m.stop?'Stopped':'Undone')+'. Both files are as they were.', p7undone:mine&&!s.sent&&!rdy, p7saved:s.committed?`Committed to ${s.br||'platform-numbers'}`:'Saved in 2 files, not committed' });
  return o;
} })
