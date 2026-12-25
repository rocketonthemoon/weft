({ state:{ p9msg:null, p9log:[], p9open:1, p9kept:null, p9base:null, p9shut:{}, p9k:{}, p9q:0, p9cur:1 },
vars:(s,v,set,self)=>{
  const o={}, yn=(b)=>b?'y':'n', put=(x)=>self.setState(x);
  const D={h:68,r:12,g:14,p5w:576,p5f:'#FFFFFF',p5o:'#D5DFE2',p5b:1}, K=Object.keys(D), R=[0,1,2], same=(a,b)=>K.every(k=>a[k]===b[k]);
  // What each of the 3 rows looks like in a given state, and the class that says so in the file
  const rowsOf=(q)=>q?R.map(i=>q.all||i===(q.sel||0)?Object.fromEntries(K.map(k=>[k,q[k]??D[k]])):(q.p5alt||{})[i]||D):R.map(()=>D);
  const toks=(c)=>({h:`h-[${c.h}px]`,r:`rounded-[${c.r}px]`,g:`gap-[${c.g}px]`,p5w:`w-[${c.p5w}px]`,p5f:`bg-[${c.p5f}]`,p5b:`border-[${c.p5b}px]`,p5o:`border-[${c.p5o}]`});
  const code=(rows)=>{ const c=rows.find((a,i)=>rows.some((b,j)=>j!==i&&same(a,b)))||D, t=toks(c), x=K.slice(3).filter(k=>c[k]!==D[k]).map(k=>t[k]);
    rows.forEach((q,i)=>{ const u=toks(q); K.forEach(k=>{ if(q[k]!==c[k]) x.push(`nth-[${i+1}]:${u[k]}`); }); });
    return [t.h,t.r,t.g,x.length?' '+x.join(' '):'']; };
  const base=s.p9base, was=rowsOf(base), now=rowsOf(s), hit=R.filter(i=>!same(was[i],now[i])), re=hit.length>0;
  const sent=Boolean(s.sent&&!(base&&base.sent&&base.asked===s.asked)), left=sent||re;
  // Only work since the last commit counts; going back to what was committed is not a change
  o.dirty=Boolean(v.dirty&&left); o.done=Boolean(v.done||(v.dirty&&!left));
  const files=sent?'2 files':'1 file'; o.p9files=files+' changed'; o.p9go='Commit '+files; if(o.dirty) o.nextStep=o.p9go;

  // One plain sentence for the row file
  const N={surface:'#FFFFFF',soft:'#DFF0EE',mist:'#DFE7E9',border:'#D5DFE2',field:'#B9C7CB',brand:'#0B655E',text:'#12262B'}, col=(x,l)=>l.find(n=>N[n]===x)||x;
  const says=(i)=>{ const a=was[i],b=now[i],r=[], px=(k,n)=>{ if(a[k]!==b[k]) r.push([n,`${n} ${a[k]} to ${b[k]} px`]); };
    px('r','corners'); px('h','height'); px('p5w','width'); px('g','gap');
    if(a.p5f!==b.p5f) r.push(['fill',`fill ${col(b.p5f,['surface','soft','mist'])}`]);
    if(a.p5b!==b.p5b||a.p5o!==b.p5o) r.push(['outline',b.p5b?'outline '+[a.p5b!==b.p5b&&b.p5b+' px',a.p5o!==b.p5o&&col(b.p5o,['border','field','brand','text'])].filter(Boolean).join(' '):'no outline']);
    return r; };
  const each=hit.map(says), alike=each.every(e=>JSON.stringify(e)===JSON.stringify(each[0])), names=[...new Set(each.flat().map(x=>x[0]))];
  const and=(l)=>l.length>1?l.slice(0,-1).join(', ')+' and '+l[l.length-1]:l[0]||'', nums=and(hit.map(i=>i+1));
  const who=hit.length===3&&alike?'Trip rows':(hit.length>1?'Rows ':'Row ')+nums;
  const exact=!re?'':alike?`${who}: ${each[0].map(x=>x[1]).join(', ')}`:hit.map((i,j)=>`Row ${i+1}: ${each[j].map(x=>x[1]).join(', ')}`).join('. ');
  const first=sent?'Shows the platform next to the time':'', join=(b)=>first&&b?`${first}. ${b}`:first||b;
  o.p9say=[exact,`${who}: new ${and(names)}`,`${who}: ${names.length} style changes`].map(join).find(t=>t.length<69)||join(`${who}: new styles`);
  o.p9full=join(exact);
  o.p9sent=sent; o.p9re=re; o.p9same=!re; o.p9ns=!sent;
  const A=code(was), B=code(now); [0,1,2,3].forEach(i=>{ o['p9a'+i]=A[i]; o['p9b'+i]=B[i]; o['p9d'+i]=yn(A[i]!==B[i]); });

  // Suggested message: covers everything in the list
  const what=names.length===1?names[0]:names.every(n=>n!=='fill'&&n!=='outline')?'layout':'style', tail=who==='Trip rows'?`trip row ${what}`:`${what} on ${who.toLowerCase()}`;
  const sug=sent?(re?`Show platform next to time, adjust ${tail}`:'Show the platform next to the time'):re?`Adjust ${tail}`:v.msg;
  const log=s.p9log, last=log[log.length-1];
  const msg=o.done?(last?last.msg:sug):(s.p9msg??sug), empty=!msg.trim();
  o.msg=msg; o.p9type=(e)=>put({p9msg:e.target.value}); o.p9sug=()=>{ put({p9msg:null}); at('p9-m'); }; o.p9own=s.p9msg!==null&&s.p9msg!==sug;

  // Commit waits for the file (part 5) and for the agent (part 7)
  const work=Boolean(sent&&v.p7Working), page=Boolean(v.p5page||(v.dirty&&(s.p5st||'saved')!=='saved'));
  const busyW=page||(work&&v.p7v3!=='Edited'), busyA=work&&v.p7v4!=='Edited', saving=s.p5st==='saving';
  o.p9okW=!busyW; o.p9noW=busyW; o.p9okA=!busyA; o.p9noA=busyA;  o.p9spin=yn(page?saving:work);
  o.p9stW=page?(saving?'Saving to TripRow.tsx':'On the page only'):busyW?'Not written yet':'Saved in code'; o.p9stA=busyA?'Not written yet':'Saved in code';
  o.p9off=empty||page||work;
  o.p9hint=page?(saving?'Saving to TripRow.tsx.':'This edit is on the page only.')+' You can commit once it is saved in code.':work?'The agent is still working. You can commit when it is done.':empty?'Write a message to commit.':'';
  o.p9hinted=Boolean(o.p9hint)&&o.dirty;
  const snap=()=>({sent:s.sent,asked:s.asked,all:s.all,sel:s.sel,p5alt:s.p5alt,...Object.fromEntries(K.map(k=>[k,s[k]]))});
  const at=(id)=>setTimeout(()=>{ const e=document.getElementById(id); if(e) e.focus({preventScroll:true}); },60);
  // committing closes the diff, there is nothing left to compare
  const go=()=>{ if(o.p9off) return; v.commit(); put({p9log:[...log,{msg:msg.trim(),base,files}],p9msg:null,p9kept:null,p9k:{},p6Res:false,p9base:snap(),...(v.isG?{sheet:false}:{})}); at('p9-next'); };
  o.p9commit=go; o.p9key=(e)=>{ if(e.key==='Enter'&&(e.metaKey||e.ctrlKey)){ e.preventDefault(); go(); } };
  o.p9unc=!s.p10pr; o.p9uncommit=()=>{ put({committed:false,p9base:last?last.base:null,p9log:log.slice(0,-1),p9msg:last?last.msg:null}); at('p9-m'); };
  o.p9did=`${last?last.files:files} committed to ${s.br}`;
  o.p9next=s.p10pr?`Your team can review the work in pull request #${s.p10pr.n}.`:'The commit is on this computer only. Create a pull request so your team can review it.';

  // Discard goes back to the last commit, and can itself be undone
  const kept=()=>({...snap(),p9msg:s.p9msg});
  o.p9undo=()=>{ const k=kept(); v.undoAll(); if(base) put({...base,committed:true}); put({p9kept:k,p9msg:null}); at('p9-top'); };
  o.p9undoA=()=>{ if(!re) return o.p9undo(); const k=kept(); put({sent:Boolean(base&&base.sent),asked:base?base.asked:'',p9kept:k,p9msg:null}); at('p9-top'); };
  o.p9tipU=sent?'Discard all changes':'Discard changes'; o.p9tipW=sent?'Discard changes in both files, they work together':'Discard changes'; o.p9tipA=sent?'Discard the platform number in both files':'';
  o.p9can=Boolean(s.p9kept)&&!work; o.p9back=()=>{ const {rev,...k}=s.p9kept; put({...k,...(rev?{p6Res:true,p9k:{}}:{}),p5st:'saved',p5d:null,committed:false,p9kept:null}); at('p9-top'); setTimeout(()=>put({p9q:0}),90); };

  // Review: the agent's answer waits here until every change is kept or rejected (part 6 owns s.p6Res)
  const rev=Boolean(sent&&!s.committed&&(s.p6Res??self.p6I)), k=s.p9k.f===s.asked?s.p9k:{}, q=rev?s.p9q:0, todo=[1,2].filter(i=>!k[i]);
  const see=(i)=>{ put({p9cur:i}); setTimeout(()=>{ const b=document.getElementById('p9-rv'),e=document.getElementById('p9-c'+i); if(b&&e) b.scrollTo({top:e.offsetTop,behavior:matchMedia('(prefers-reduced-motion:reduce)').matches?'auto':'smooth'}); },60); };
  const foc=(q)=>setTimeout(()=>{ const e=document.querySelector(q); if(e) e.focus({preventScroll:true}); },60);
  const over={p9k:{},p9q:0,p9cur:1};
  o.p9rev=rev; o.p9one=todo.length<2; o.p9git=!rev; o.p9busy=work;
  o.p9keepall=()=>{ v.keep(); put({...over,p6Res:false}); foc('.p9-dd [data-on=y] .p9-tb'); };
  o.p9rejall=()=>{ const old={...kept(),rev:true}; v.undo(); put({...over,rect:null,auto:false,mode:'use',sent:Boolean(base&&base.sent),asked:base?base.asked:s.asked,p6Res:false,p9kept:old,p9msg:null}); foc('.p9-dd .v-link'); };
  for(const i of [1,2]){ const j=3-i, cur=s.p9cur===i;
    o['p9cur'+i]=yn(cur); o['p9ask'+i]=q===i; o['p9asknot'+i]=q!==i; o['p9todo'+i]=!k[i]; o['p9kep'+i]=Boolean(k[i]);
    o['p9yes_'+i]=()=>{ if(k[j]) return o.p9keepall(); put({p9k:{...k,f:s.asked,[i]:true},p9q:0}); see(j); foc(`#p9-c${j} .p9-kp`); };
    o['p9no_'+i]=()=>{ put({p9q:i,p9cur:i}); foc(`#p9-c${i} .p9-can`); }; o['p9re_'+i]=()=>{ put({p9k:{...k,[i]:false}}); see(i); foc(`#p9-c${i} .p9-kp`); }; }
  o.p9noq=()=>{ put({p9q:0}); foc(`#p9-c${q} .p9-rj`); };
  o.p9pos=work?'The agent is still working':todo.length===2?`Change ${s.p9cur} of 2`:'1 change left'; o.p9prv=()=>see(s.p9cur===1?2:1); o.p9nxt=o.p9prv;
  o.p9rejd=Boolean(s.p9kept&&s.p9kept.rev&&!rev&&!work);

  // Sections, and which file the diff shows
  const sh=s.p9shut; for(const k of ['ch','gr']){ o['p9o_'+k]=!sh[k]; o['p9x_'+k]=sh[k]?'false':'true'; o['p9t_'+k]=()=>put({p9shut:{...sh,[k]:!sh[k]}}); }
  const open=s.p9open===2&&sent?2:1; o.p9n=sent?2:1;
  for(const i of [1,2]){ o['p9s'+i]=o.dirty&&open===i; o['p9on'+i]=yn(o.dirty&&v.sheet&&v.isG&&open===i); o['p9t'+i]=()=>{ v.tabGit(); put({p9open:i}); if(rev) see(i); }; o['p9f'+i]=()=>{ v.tabCode(); put({p8file:i===2?'go':'tsx'}); }; }
  o.p9f=o['p9f'+open]; o.p9none=!o.dirty; o.p9why=o.done?'Everything is committed, so there is nothing to compare.':'Nothing has changed. Changes you have not committed show here.';

  // Graph: newest first, the branch sits on the newest
  const G=(log.length?log.map(x=>x.msg):v.done?[msg]:[]).slice().reverse();
  for(const i of [0,1,2]){ o['p9g'+i]=G.length>i; o['p9gm'+i]=G[i]||''; } o.p9g_=!G.length; o.p9gl=s.p10pr?'Pushed to GitHub':'On this computer only';
  return o; } })
