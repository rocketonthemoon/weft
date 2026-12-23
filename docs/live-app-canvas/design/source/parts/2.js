({
state:{p2phase:'plan',p2read:0,p2cmd:['go run ./cmd/api','pnpm dev'],p2bad:-1,p2err:'',p2fixed:-1,p2known:false,p2saved:false,p2last:''},
vars:(s,v,set,self)=>{
  const FOUND=['go run ./cmd/api','pnpm dev'],NAME=['API','web app'],FILE=['Makefile','package.json'];
  const here=()=>self.state.step===1&&self.state.proj===0,ph=s.p2phase,ok=Boolean(s.draft.trim())&&s.proj===0;
  const later=(f,ms)=>{ clearTimeout(self.p2t); self.p2t=setTimeout(f,ms); };
  const focus=(q)=>setTimeout(()=>{ const e=document.querySelector(q); if(e) e.focus({preventScroll:true}); },40);
  const tick=(n)=>later(()=>{ if(!here()||self.state.p2phase!=='read') return; if(n<3){ self.setState({p2read:n}); tick(n+1); } else { self.setState({p2phase:'plan',p2known:true}); focus('.p2-title'); } },650);
  const send=()=>{ if(!ok) return; const known=s.p2known||s.p2saved; self.setState({step:1,p2phase:known?'plan':'read',p2read:0,p2bad:-1,p2fixed:-1}); if(!known) tick(1); focus('.p2-title'); };
  // What each command would print if it cannot start. Empty string means it starts.
  const check=(c)=>{ const w=c.trim().replace(/^(\w+=\S+\s+)+/,'').split(/\s+/),x=w[0];
    if(!['go','pnpm','npm','npx','yarn','bun','node','make','docker','air'].includes(x)) return `sh: ${x}: command not found`;
    const run=w[1]==='run'?w[2]:w[1];
    if(x==='pnpm'&&run!=='dev') return run?`ERR_PNPM_NO_SCRIPT  Missing script: ${run}`:'ERR_PNPM_NO_SCRIPT  No script name given';
    if(x==='npm'&&!(w[1]==='run'&&w[2]==='dev')) return `npm error Missing script: "${run||''}"`;
    if(x==='go'&&w[1]==='run'&&w[2]!=='./cmd/api') return w[2]?`stat ${w[2]}: directory not found`:'go: no go files listed';
    return ''; };
  const same=s.p2saved&&s.p2last===s.p2cmd.join('|');
  const full=s.p2cmd.every(c=>c.trim()),busy=ph==='start'||ph==='fix',fail=ph==='fail',bad=s.p2bad;
  const start=()=>{ if(!full||busy) return; const e=s.p2cmd.map(check),i=e.findIndex(Boolean);
    if(i<0){ clearTimeout(self.p2t); self.setState({p2saved:true,p2last:s.p2cmd.join('|'),p2known:true,p2fixed:-1}); v.run(); return; }
    self.setState({p2phase:'start',p2fixed:-1}); later(()=>{ if(here()){ self.setState({p2phase:'fail',p2bad:i,p2err:e[i]}); focus('.p2-title'); } },800); };
  const put=(i,t)=>self.setState(p=>({p2cmd:p.p2cmd.map((c,j)=>j===i?t:c),p2phase:'plan',p2bad:-1,p2fixed:-1}));
  const fix=()=>{ self.setState({p2phase:'fix'}); focus('.p2-title'); later(()=>{ if(!here()) return; put(bad,FOUND[bad]); self.setState({p2fixed:bad}); focus('.p2-title'); },1100); };
  const row=(i)=>{ const c=s.p2cmd[i],ed=c!==FOUND[i],none=!c.trim(); return {
    ['p2cmd'+i]:c,['p2type'+i]:(e)=>put(i,e.target.value),['p2undo'+i]:()=>{ put(i,FOUND[i]); focus('.p2-c'+i); },['p2edit'+i]:()=>focus('.p2-c'+i),['p2ed'+i]:ed,['p2same'+i]:!ed,
    ['p2key'+i]:(e)=>{ if(e.key==='Enter'){ e.preventDefault(); focus(i?'.p2-go':'.p2-c1'); } if(e.key==='Escape'&&ed) put(i,FOUND[i]); },
    ['p2bad'+i]:fail&&bad===i?'y':'n',['p2inv'+i]:(fail&&bad===i)||none?'true':'false',['p2none'+i]:none?'y':'n',['p2meta'+i]:none?'Enter a command':'Edited' }; };
  const f=s.p2fixed,rd=(i)=>({['p2r'+i]:s.p2read>i?'done':s.p2read===i?'now':'wait',['p2rd'+i]:s.p2read>i,['p2rn'+i]:s.p2read===i,['p2rw'+i]:s.p2read<i});
  return {
    p2send:send,p2submit:(e)=>{ e.preventDefault(); send(); },p2off:!ok,p2sendTip:s.proj!==0?'Only harbor runs in this prototype':ok?'Send':'Write a request first',
    p2name:['harbor','fieldnotes','atlas'][s.proj],p2own:s.proj===0,
    p2swap:()=>{ v.pick0(); focus('.p2-in'); },p2reading:ph==='read',p2count:`${s.p2read} of 3 read`,p2plan:ph!=='read',
    p2stop:()=>{ clearTimeout(self.p2t); self.setState({step:0,p2phase:'plan',p2bad:-1,p2fixed:-1,p2known:s.p2known||ph!=='read'}); focus('.p2-in'); },
    ...rd(0),...rd(1),...rd(2),...row(0),...row(1),
    p2title:fail?`The ${NAME[bad]} did not start`:ph==='fix'?'The agent is checking the command':f>=0?`The agent restored the ${NAME[f]} command`:same?'Run the same two commands as last time?':'Run two commands to start harbor?',
    p2sub:fail?s.p2err:ph==='fix'?`Reading ${FILE[bad]}`:f>=0?`${FILE[f]} starts it with ${FOUND[f]}. Allow it to try again.`:'Next.js web app with a Go API. The API starts first, then weft opens the address the web app prints.',
    p2tone:fail?'bad':'ok',p2busy:busy,p2locked:busy,p2cant:busy||!full,p2go:ph==='start'?'Starting':'Allow',p2failed:fail,p2normal:!fail,
    p2start:start,p2fix:fix,p2editBad:()=>{ self.setState({p2phase:'plan',p2bad:-1}); focus('.p2-c'+bad); },
    p2foot:same?'You allowed these before.':'weft remembers these commands for harbor.' };
}})
