({ state:{ p8proc:'web', p8file:'tsx', p8shut:{}, p8re:{}, p8busy:null, p8cp:false },
vars:(s,v,set,self)=>{
  const o={}, yn=(b)=>b?'y':'n', tf=(b)=>b?'true':'false', re=s.p8re, cmd=s.p2cmd||[], work=Boolean(v.p7Working);
  // while the agent works, a file only shows its new line once that step is done (part 7 keeps the time)
  const web=Boolean(s.sent&&!(work&&v.p7v3!=='Edited')), api=Boolean(s.sent&&!(work&&v.p7v4!=='Edited')), apiRe=work&&v.p7b5==='y';
  o.p8web=web; o.p8api=api;
  // terminal: a restart by hand starts a clean log, as a new process does
  const P={api:['API',cmd[0]||'go run ./cmd/api',':8080'],web:['web app',cmd[1]||'pnpm dev','localhost:3001']};
  for(const k of ['api','web']){ const alive=v.ready||(k==='api'&&v.p3api==='y'), up=alive&&s.p8busy!==k, wait=!up||(k==='api'&&apiRe), on=s.p8proc===k;
    o['p8to_'+k]=set({p8proc:k}); o['p8on_'+k]=yn(on); o['p8pr_'+k]=tf(on); o['p8is_'+k]=on; o['p8cmd_'+k]=P[k][1];
    o['p8up_'+k]=up; o['p8dn_'+k]=!up; o['p8s_'+k]=wait?'wait':'up'; o['p8t_'+k]=!alive?'Starting':wait?'Restarting':'Running'; o['p8a_'+k]=up?P[k][2]:''; o['p8old_'+k]=up&&!re[k]; }
  o.p8at=re.api?'10:48:20':'10:42:07';
  o.p8again=Boolean(o.p8up_api&&s.sent&&re.api!=='after'&&(!work||apiRe||v.p7v5==='Restarted')); o.p8edited=o.p8again&&!apiRe;
  o.p8reload=Boolean(o.p8up_web&&re.web!=='after'&&((s.sent&&!(work&&v.p7v6!=='Reloaded'))||(!s.sent&&v.resized&&!v.p5page)));
  const p=s.p8proc; o.p8ol=P[p][0]+' output'; o.p8wait=!v.ready||Boolean(s.p8busy)||apiRe; o.p8rl='Restart '+P[p][0];
  o.p8restart=()=>{ if(o.p8wait) return; self.setState({p8busy:p,p8re:{...re,[p]:s.sent||v.resized?'after':'before'}}); clearTimeout(self.p8t); self.p8t=setTimeout(()=>self.setState({p8busy:null}),1100); };
  // editor group: the file in view always has a tab; trips.go joins once the agent changed it
  const f=s.p8file==='go'?'go':'tsx', un=!s.committed, shut=s.p8shut;
  const has={tsx:f==='tsx'||!shut.tsx, go:f==='go'||(api&&!shut.go)};
  for(const k of ['tsx','go']){ const other=k==='go'?'tsx':'go';
    o['p8to_'+k]=set({p8file:k,p8cp:false,p8shut:{...shut,[k]:false,[f]:false}}); o['p8on_'+k]=yn(f===k); o['p8pr_'+k]=tf(f===k); o['p8is_'+k]=f===k; o['p8tab_'+k]=has[k];
    o['p8x_'+k]=()=>has[other]?self.setState({p8file:other,p8cp:false,p8shut:{...shut,[k]:true,[other]:false}}):self.setState({sheet:false,p8shut:{}}); }
  // a visual edit is on the running page first, then in the file (part 5 keeps that state)
  const st=v.p5page?s.p5st:'saved';
  o.p8ch_tsx=Boolean(un&&(web||v.resized)); o.p8ch_go=Boolean(un&&api); o.p8any=f==='go'?o.p8ch_go:o.p8ch_tsx;
  o.p8m_tsx=yn(o.p8ch_tsx); o.p8m_go=yn(o.p8ch_go); o.p8d_tsx=yn(st!=='saved'); o.p8d_go='n';
  o.p8kc=v.resized&&un?'mod':''; o.p8kb=un?'add':'';
  o.p8sv=f==='go'?'saved':st; o.p8sl=o.p8sv==='page'?'On the page only':o.p8sv==='saving'?'Saving to TripRow.tsx':o.p8any?'Saved in code':'';
  o.p8path=f==='go'?'api/trips.go:15':'web/components/TripRow.tsx:14';
  o.p8cpY=Boolean(s.p8cp); o.p8cpN=!s.p8cp;
  o.p8copy=async()=>{ let ok=true; try{ await navigator.clipboard.writeText(o.p8path); }catch(_){ const a=document.createElement('textarea'),b=document.activeElement; a.value=o.p8path; a.style.cssText='position:fixed;opacity:0'; document.body.appendChild(a); a.select(); ok=document.execCommand('copy'); a.remove(); if(b) b.focus(); } self.setState({p8cp:ok}); clearTimeout(self.p8c); self.p8c=setTimeout(()=>self.setState({p8cp:false}),1600); };
  // open the file at the part that matters, once per opening
  o.p8top=self.p8top||(self.p8top=(e)=>{ if(e) e.scrollTop=198; });
  return o; } })
