({
state:{p10xm:false,p10xw:null,p10xf:'png',p10xz:'2x',p10xt:'s10',p10xk:'html',p10xb:false,p10xok:'',p10xcd:false,br:'platform-numbers',brs:['platform-numbers','main','seat-map'],p10bm:false,p10bq:'',p10bto:'',p10shut:{'trips.header':true},p10sec:{pages:true,layers:true},p10hid:null,p10hid2:null,p10q:null,p10qi:0,p10pop:false,p10busy:'',p10err:'',p10title:null,p10desc:null,p10base:'main',p10pr:null,p10copied:false},
vars:(s,v,set,self)=>{
  const o={},live=s.step>1,put=(x)=>self.setState(x),yn=(b)=>b?'y':'n',tf=(b)=>b?'true':'false';
  const focus=(q)=>setTimeout(()=>{ const e=document.querySelector(q); if(e) e.focus({preventScroll:true}); },40);

  // Side bars. A hidden bar comes back by itself when something else asks for another view in it.
  const sideOff=(q)=>Boolean(q.p10hid&&q.p10hid===q.pane),secOff=(q)=>Boolean(q.p10hid2&&q.p10hid2===q.mode),noL=sideOff(s),noR=secOff(s);
  if(!self.p10box){ const b=self.p10box=self.box; self.box=(W,H,q)=>{ const r=b.call(self,W,H,q); return {...r,l:r.l-(sideOff(q)?216:0),r:r.r+(secOff(q)?304:0)}; }; }
  o.root={...v.root,'--p10l':noL?'48px':'264px','--p10r':noR?'0px':'304px','--p10rd':noR?'none':'flex'};
  o.p10side=!noL; o.p10noL=noL; o.p10noR=noR; o.p10sec2=!noR; o.p10noP=!v.sheet; o.p10aL=tf(!noL); o.p10aP=tf(Boolean(v.sheet)); o.p10aR=tf(!noR);
  o.p10tL=()=>put({p10hid:noL?null:s.pane}); o.p10tR=()=>put({p10hid2:noR?null:s.mode}); o.p10tP=v.toggleSheet;
  for(const n of ['pages','files','search','images','run','git','comments','settings']){ const on=s.pane===n&&!noL; o['p10on_'+n]=yn(on); o['p10ar_'+n]=tf(on); o['p10go_'+n]=()=>put(s.pane===n?{p10hid:noL?null:n}:{pane:n,p10hid:null}); }

  // Back and forward through the places you looked at on the canvas
  const H=self.p10h||(self.p10h={l:[s.at],i:0});
  if(live&&H.l[H.i]!==s.at){ H.l=[...H.l.slice(0,H.i+1),s.at]; H.i=H.l.length-1; }
  const step=(d)=>()=>{ if(H.l[H.i+d]===undefined) return; H.i+=d; put({at:H.l[H.i],rect:null,auto:false,mode:'use'}); };
  o.p10bk=step(-1); o.p10fw=step(1); o.p10noB=H.i===0; o.p10noF=H.i===H.l.length-1;

  // Processes follow the agent's timeline (part 7) and restarts by hand (part 8)
  const m=self.p7,now=Date.now(),e=(m&&m.end)||[],fresh=Boolean(m&&live&&s.sent&&m.key!==s.asked),work=Boolean(live&&(v.p7Working||(s.sent&&fresh)));
  const up=s.step>2,re=!up?'':s.p8busy||(work&&!fresh&&now>=e[3]&&now<e[4]?'api':'');
  const pro=(k,name,addr,ready)=>{ const wait=!ready||re===k; o['p10w_'+k]=wait; o['p10u_'+k]=!wait; o['p10a_'+k]=wait?(up?'restarting':'starting'):addr; o['p10t_'+k]=`${name} is ${wait?(up?'restarting':'starting'):'running on '+addr}. Open its terminal`; o['p10term_'+k]=()=>put({sheet:true,tab:'term',p8proc:k}); };
  pro('api','API',':8080',up||v.p3api==='y'); pro('web','Web app','localhost:3001',up);

  // Pages
  o.p10all=s.at==='all'; for(const k of ['home','trips','detail','pay']){ o['p10cur_'+k]=s.at===k?'page':undefined; o['p10at_'+k]=s.at===k; o['p10pg_'+k]=s.at!==k?'n':v.isEdit?'dim':'y'; }
  for(const k of ['pages','layers']){ const on=s.p10sec[k]; o['p10s_'+k]=on; o['p10sx_'+k]=tf(on); o['p10st_'+k]=()=>self.setState(p=>({p10sec:{...p.p10sec,[k]:!p.p10sec[k]}})); }

  // Layers: only the closed branches are stored, so new ones start open
  const sel=v.isEdit&&s.at==='trips',ALL=['home.header','home.form','trips.header','trips.list','trips.row','detail.header','detail.form','pay.header','pay.form'];
  for(const k of ALL){ const n=k.replace('.','_'),open=!s.p10shut[k]; o['p10o_'+n]=open; o['p10x_'+n]=tf(open);
    o['p10t_'+n]=()=>self.setState(p=>({p10shut:{...p.p10shut,[k]:!p.p10shut[k]}})); }
  o.p10fold=()=>put({p10shut:Object.fromEntries(ALL.map(k=>[k,true]))}); o.p10canFold=s.p10sec.layers&&ALL.some(k=>k.startsWith(s.at+'.')&&!s.p10shut[k]);
  o.p10rowTip=(o.p10o_trips_row?'Hide':'Show')+' what is inside TripRow'; o.p10hold=yn(sel&&!o.p10o_trips_list); o.p10pressed=tf(sel);
  o.p10key=(e)=>{ const b=e.target.closest('button'),row=b&&b.closest('.p10-t'); if(!row) return; const all=[...e.currentTarget.querySelectorAll('button:not(.p10-tw)')],t=row.matches('[aria-expanded]')?row:row.querySelector('[aria-expanded]'),i=all.indexOf(b);
    if(e.key==='ArrowDown'||e.key==='ArrowUp'){ const n=all[i+(e.key==='ArrowDown'?1:-1)]; if(n) n.focus(); e.preventDefault(); }
    if(t&&((e.key==='ArrowRight'&&t.getAttribute('aria-expanded')==='false')||(e.key==='ArrowLeft'&&t.getAttribute('aria-expanded')==='true'))){ t.click(); e.preventDefault(); } };

  // Next git step. dirty, done and the count come from parts 5 and 9.
  const sig=JSON.stringify([s.sent,s.asked,v.cls,s.p5alt,s.all]); if(!v.done) self.p10own=null; else if(!self.p10own) self.p10own=s.br; const here=!self.p10own||self.p10own===s.br, pr=here?s.p10pr:null,behind=pr&&v.done&&pr.sig!==sig,busy=s.p10busy;
  const kind=busy?'busy':work?'work':v.p5page?'save':v.dirty?'commit':behind?'push':pr?'pr':v.done&&here?'create':'none';
  const nf=(v.p9sent===undefined?s.sent:v.p9sent)?2:1,files=nf===1?'1 file':'2 files';
  o.p10label={busy:busy==='push'?'Pushing':'Creating pull request',work:'Editing files',save:'Saving to code',commit:`Commit ${files}`,push:'Push 1 commit',pr:pr?`Pull request #${pr.n}`:'',create:'Create pull request',none:'No changes'}[kind];
  o.p10st=kind==='commit'?`${files} changed`:kind==='pr'?`#${pr.n}`:o.p10label; o.p10any=kind!=='none'; o.p10turn=['busy','work','save'].includes(kind);
  o.p10iCom=kind==='commit'; o.p10iNew=kind==='create'; o.p10iPr=kind==='pr'; o.p10iPush=kind==='push'; o.p10next=yn((kind==='create'||kind==='push')&&!s.p10pop); o.p10brn=s.br+(v.dirty?'*':''); o.p10brT=`Branch ${s.br}. Choose a branch`;
  const bq=s.p10bq.trim().replace(/\s+/g,'-'),bl=s.brs.filter(b=>b.includes(bq)),bshut=()=>{ put({p10bm:false,p10bq:'',p10bto:''}); focus('.p10-br'); },go=(b)=>{ put({br:b,p10bm:false,p10bq:'',p10bto:''}); focus('.p10-br'); };
  const bad=/[~^:?*\[\\]|\.\.|^[-/]|[/.]$/.test(bq);
  o.p10bm=s.p10bm; o.p10bmx=tf(s.p10bm); o.p10bq=s.p10bq; o.p10bIn=(e)=>put({p10bq:e.target.value,p10bto:''}); o.p10bshut=bshut; o.p10bopen=()=>{ if(s.p10bm) return bshut(); put({p10bm:true}); focus('.p10-bm input'); };
  o.p10bwork=work||busy; o.p10bask=Boolean(s.p10bto)&&!o.p10bwork; o.p10blist=!s.p10bto&&!o.p10bwork; o.p10bto=s.p10bto;
  o.p10bmake=o.p10blist&&Boolean(bq)&&!bad&&!s.brs.includes(bq); o.p10bbad=o.p10blist&&bad; o.p10bnew=bq; o.p10bfrom=s.br; const make=()=>{ put({brs:[...s.brs,bq]}); go(bq); }; o.p10bdo=make;
  for(let i=0;i<5;i++){ const b=bl[i]; o['p10b_'+i]=Boolean(b)&&o.p10blist; o['p10bn_'+i]=b||''; o['p10bc_'+i]=b===s.br; o['p10bi_'+i]=b!==s.br; o['p10bg_'+i]=()=>{ if(b===s.br) bshut(); else if(v.dirty||v.p5page) put({p10bto:b}); else go(b); }; }
  o.p10btake=()=>go(s.p10bto); o.p10bcom=()=>put({p10bm:false,p10bq:'',p10bto:'',pane:'git',p10hid:null}); o.p10bno=()=>{ put({p10bto:''}); focus('.p10-bm input'); };
  o.p10bkey=(e)=>{ if(e.key==='Escape'){ e.preventDefault(); e.stopPropagation(); bshut(); } if(e.key==='Enter'&&e.target.tagName==='INPUT'){ e.preventDefault(); if(o.p10bmake&&!bl.length) make(); else if(bl[0]&&o.p10blist) o.p10bg_0(); }
    if(e.key==='ArrowDown'||e.key==='ArrowUp'){ const f=[...e.currentTarget.querySelectorAll('input,button')],i=f.indexOf(document.activeElement)+(e.key==='ArrowDown'?1:-1); if(f[i]) f[i].focus(); e.preventDefault(); } };
  o.p10gitT={busy:'Sending to GitHub',work:'The agent is still working',save:'Your edit is on the page only. You can commit it once it is saved in code',commit:'Review and commit in Source control',push:pr?`Add your new commit to #${pr.n}`:'',pr:pr?pr.title:'',create:'Your commit is only on this computer',none:''}[kind];
  o.p10dirty=v.p5page; o.p10clean=!v.p5page; o.p10tabT=v.p5page?'Canvas, an edit is not saved in code yet':'Canvas';
  o.p10mark=kind==='commit'; o.p10n=String(nf); o.p10gitTip=kind==='commit'?`Source control, ${files} changed`:'Source control'; o.p10com=!s.p11res; o.p10comTip=s.p11res?'Comments':'Comments, 1 open';
  o.p10scm=()=>put({pane:'git',p10hid:null});
  const has=['create','pr','busy'].includes(kind); o.p10has=has?'dialog':undefined; o.p10exp=has?tf(s.p10pop):undefined;
  const close=()=>{ put({p10pop:false,p10copied:false}); focus('.p10-git'); };
  const open=()=>{ put({p10pop:true,p10err:'',p10copied:false}); focus(pr?'.p10-link':'.p10-pop input'); };
  const finish=(what,next)=>{ if(navigator.onLine===false){ put({p10err:'You are offline, so nothing was sent. Connect and try again.',p10pop:true}); return; }
    put({p10busy:what,p10err:''}); clearTimeout(self.p10t); self.p10t=setTimeout(()=>{ put({p10busy:'',...next}); if(self.state.p10pop) focus('.p10-link'); },1100); };
  const push=()=>finish('push',{p10pr:{...pr,sig,note:'Updated'},p10pop:true});
  o.p10openPr=open; o.p10close=close;
  o.p10git=()=>{ if(['commit','none','work','save'].includes(kind)) return o.p10scm(); if(kind==='push') return push(); return s.p10pop?close():open(); };

  // Export: from the running page, never from a copy of the design
  const xn={home:'/',trips:'/trips',detail:'/trips/1042',pay:'/checkout'},xall=s.at==='all',xsel=v.isEdit&&s.at==='trips';
  const xw=(xall&&'all')||(s.p10xw==='el'&&!xsel?null:s.p10xw)||(xsel?'el':'page'),xf=s.p10xf,xbase=xw==='all'?'harbor-pages':xw==='el'?'trip-row':(s.at==='home'?'home':s.at);
  o.p10xm=s.p10xm; o.p10xe=tf(s.p10xm); o.p10xel='TripRow'; o.p10xpage=xall?'This page':(xn[s.at]||'This page');
  const xs=(k,on,x)=>{ o['p10xo_'+k]=yn(on); o['p10xa_'+k]=tf(on); o['p10xg_'+k]=()=>{ if(!s.p10xb) put({p10xok:'',p10xcd:false,...x}); }; };
  for(const k of ['el','page','all']) xs(k,xw===k,{p10xw:k}); for(const k of ['png','pdf','video','code']){ xs(k,xf===k,{p10xf:k}); o['p10xis_'+k]=xf===k; }
  for(const k of ['1x','2x','3x']) xs(k,s.p10xz===k,{p10xz:k}); for(const k of ['s5','s10','s30']) xs(k,s.p10xt===k,{p10xt:k}); for(const k of ['html','jsx']) xs(k,s.p10xk===k,{p10xk:k});
  o.p10xsel=xsel; o.p10xone=!xall;
  const four=xw==='all';
  o.p10xnote={png:four?'One picture for each of the 4 pages, full height, in a ZIP.':xw==='el'?'The element as it looks now.':'The whole page, also what is below the screen.',pdf:four?'One PDF, one sheet for each page. Text stays selectable.':'One sheet. Text stays selectable.',video:four?'One video for each page, with its animations.':'Records the page with its animations.',code:four?'Plain files that open in any browser, in a ZIP.':`The ${xw==='el'?'element':'page'} as it is now, with its styles.`}[xf]+(xall?' Open a page to export only that page.':!xsel?' Click an element’s tag to export only that element.':'');
  o.p10xok=Boolean(s.p10xok); o.p10xfile=s.p10xok; o.p10xbusy=s.p10xb; o.p10xcopy=xf==='code'&&!four&&!s.p10xb; o.p10xcpL=s.p10xcd?'Copied':'Copy'; o.p10xlab=s.p10xb?'Exporting':'Export';
  const xname=xbase+(four&&xf!=='pdf'?'.zip':{png:s.p10xz==='1x'?'.png':`@${s.p10xz}.png`,pdf:'.pdf',video:'.webm',code:s.p10xk==='jsx'?'.jsx':'.html'}[xf]);
  o.p10xgo=()=>{ put({p10xb:true,p10xok:''}); clearTimeout(self.p10xT); self.p10xT=setTimeout(()=>put({p10xb:false,p10xok:xname}),xf==='video'?1800:900); };
  o.p10xstop=()=>{ clearTimeout(self.p10xT); put({p10xb:false}); }; o.p10xcp=()=>put({p10xcd:true});
  const xshut=()=>{ clearTimeout(self.p10xT); put({p10xm:false,p10xb:false,p10xok:'',p10xcd:false}); focus('.p10-xb'); };
  o.p10xshut=xshut; o.p10xopen=()=>{ if(s.p10xm) return xshut(); put({p10xm:true}); focus('.p10-x .p10-xs [data-on=y]'); }; o.p10xkey=(e)=>{ if(e.key==='Escape'){ e.preventDefault(); e.stopPropagation(); xshut(); } };

  // Pull request
  const size=[s.p5w!==undefined&&s.p5w!==576&&`width ${s.p5w}`,s.h!==68&&`height ${s.h}`,s.r!==12&&`corners ${s.r}`,s.g!==14&&`gap ${s.g}`].filter(Boolean).join(', ');
  const desc=[s.sent&&'Shows the platform number next to the time on each trip. The API now sends it with every trip.',v.resized&&`${s.all?'Trip rows get':'One trip row gets'} ${size||'new colours'}.`].filter(Boolean).join('\n\n');
  const title=s.p10title??v.msg,body=s.p10desc??desc,bare=!title.trim(),failed=Boolean(s.p10err);
  o.p10pop=s.p10pop; o.p10form=!pr; o.p10made=Boolean(pr); o.p10title=title; o.p10desc=body; o.p10base=s.p10base; o.p10err=s.p10err; o.p10bad=failed; o.p10lock=Boolean(busy); o.p10off=Boolean(busy)||bare; o.p10bare=bare; o.p10inv=tf(bare);
  o.p10setT=(e)=>put({p10title:e.target.value}); o.p10setD=(e)=>put({p10desc:e.target.value}); o.p10setB=(e)=>put({p10base:e.target.value});
  o.p10go=busy?'Creating':failed?'Try again':'Create pull request'; o.p10api=s.sent; o.p10count=`1 commit, ${s.sent?'2 files':'1 file'}`;
  const create=(e)=>{ if(e) e.preventDefault(); if(busy||bare) return; finish('create',{p10pr:{n:42,title:title.trim(),base:s.p10base,sig,note:'Created'},p10title:null,p10desc:null}); };
  o.p10create=create; o.p10again=push;
  o.p10keys=(e)=>{ if(e.key==='Escape'){ e.preventDefault(); e.stopPropagation(); close(); } if(e.key==='Enter'&&(e.metaKey||e.ctrlKey)&&!pr) create(e);
    if(e.key==='Tab'){ const f=[...e.currentTarget.querySelectorAll('button,input,textarea,select')].filter(x=>!x.disabled),a=f[0],z=f[f.length-1]; if(e.shiftKey&&document.activeElement===a){ z.focus(); e.preventDefault(); } else if(!e.shiftKey&&document.activeElement===z){ a.focus(); e.preventDefault(); } } };
  o.p10prT=pr?pr.title:''; o.p10prN=pr?`#${pr.n} into ${pr.base}`:''; o.p10prH=pr?(failed?'Commit not pushed':pr.note==='Updated'?'Pull request updated':'Pull request created'):''; o.p10fine=!failed;
  o.p10copyL=s.p10copied?'Copied':'Copy link';
  o.p10copy=()=>{ const u='https://github.com/harbor/harbor/pull/42',ok=()=>put({p10copied:true}),old=()=>{ const t=document.createElement('textarea'); t.value=u; t.style.cssText='position:fixed;opacity:0'; document.body.append(t); t.select(); const y=document.execCommand('copy'); t.remove(); focus('.p10-link'); if(y) ok(); };
    if(navigator.clipboard) navigator.clipboard.writeText(u).then(ok,old); else old(); };

  // Command centre
  const q=(s.p10q||'').trim().toLowerCase(),I=[['home','/',v.see_home],['trips','/trips',v.see_trips],['detail','/trips/[id]',v.see_detail],['pay','/checkout',v.see_pay],
    ['tsx','TripRow.tsx web/components',set({sheet:true,tab:'code',p8file:'tsx'})],['fn','fieldnotes',v.pick1],['at','atlas',v.pick2],['all','All projects',v.back]];
  const hit=I.filter(x=>!q||x[1].toLowerCase().includes(q)),qi=Math.min(s.p10qi,Math.max(0,hit.length-1)),shut=()=>put({p10q:null,p10qi:0});
  for(const x of I){ const i=hit.indexOf(x); o['p10qs_'+x[0]]=i>=0; o['p10qo_'+x[0]]=yn(i===qi); o['p10qa_'+x[0]]=tf(i===qi); o['p10qr_'+x[0]]=()=>{ shut(); x[2](); }; }
  o.p10qOn=s.p10q!==null; o.p10q=s.p10q||''; o.p10qNone=!hit.length; o.p10qx=()=>{ shut(); focus('.p10-cmd'); }; o.p10qAct=hit.length?'p10-q-'+hit[qi][0]:undefined;
  o.p10qOpen=()=>{ put({p10q:'',p10qi:0,p10pop:false}); focus('.p10-qi'); }; o.p10qIn=(e)=>put({p10q:e.target.value,p10qi:0});
  o.p10qKey=(e)=>{ const n=hit.length; if(e.key==='Escape'){ e.preventDefault(); e.stopPropagation(); o.p10qx(); } else if(n&&(e.key==='ArrowDown'||e.key==='ArrowUp')){ e.preventDefault(); put({p10qi:(qi+(e.key==='ArrowDown'?1:n-1))%n}); } else if(e.key==='Enter'&&n){ e.preventDefault(); shut(); hit[qi][2](); } else if(e.key==='Tab') e.preventDefault(); };
  o.p10code=set({sheet:true,tab:'code'});

  // Right end of the status bar
  o.p10file=sel; o.p10toFile=set({sheet:true,tab:'code',p8file:'tsx'}); o.p10agent=work?'The agent is working':(v.p7agent||'Agent'); o.p10work=work; o.p10rest=!work;
  o.p10chat=()=>{ put({p10hid2:null}); if(v.isEdit) v.toChat(); focus('.p6-ta'); };

  self.p10cmd=live?{p:o.p10qOpen,b:o.p10tL,j:o.p10tP}:{};
  if(!self.p10on){ self.p10on=(e)=>{ if((e.metaKey||e.ctrlKey)&&!e.shiftKey&&!e.altKey){ const f=self.p10cmd[e.key.toLowerCase()]; if(f){ e.preventDefault(); f(); } } }; window.addEventListener('keydown',self.p10on);
    const off=self.componentWillUnmount; self.componentWillUnmount=function(){ window.removeEventListener('keydown',self.p10on); clearTimeout(self.p10t); return off&&off.call(this); }; }
  return o;
}})
