({
state:{p1New:null,p1View:'files',p1Side:true,p1f0:true,p1f1:true,p1Q:false,p1Qt:'',p1Qi:0},
vars:(s,v,set,self)=>{
  const D=[
    {n:'harbor',b:'platform-numbers',c:[['go run ./cmd/api','API'],['pnpm dev','Web app']]},
    {n:'fieldnotes',b:'main',c:[['bin/dev','Web app']]},
    {n:'atlas',b:'main',c:[['python manage.py runserver','Web app']]}];
  const KNOWN=['README.md','Makefile','package.json','docker-compose.yml','Procfile','manage.py','go.mod','Gemfile','Cargo.toml','pyproject.toml'];
  const nw=s.p1New, fresh=s.proj===3&&Boolean(nw), p=fresh?{n:nw.name,b:'',c:[['','','']]}:(D[s.proj]||D[0]), c=p.c, on=(i)=>s.proj===i;
  // harbor's commands show only once the agent has read it (owner 2's state); edits made in the run plan show here too
  const know=s.proj!==0||Boolean(s.p2known||s.p2saved), cmd=(i)=>on(0)&&s.p2cmd?s.p2cmd[i]:c[i][0];
  const add=(name,found)=>self.setState({p1New:{name,found},proj:3,step:0});
  const viaInput=()=>{ const i=document.createElement('input'); i.type='file'; i.webkitdirectory=true;
    i.onchange=()=>{ const f=[...i.files]; if(!f.length) return; const top=f.map(x=>x.webkitRelativePath.split('/')).filter(x=>x.length===2).map(x=>x[1]); add(f[0].webkitRelativePath.split('/')[0],KNOWN.filter(k=>top.includes(k))); }; i.click(); };
  const open=async()=>{ if(!window.showDirectoryPicker) return viaInput();
    try{ const d=await window.showDirectoryPicker(), found=[]; for(const k of KNOWN){ try{ await d.getFileHandle(k); found.push(k); }catch(_){} } add(d.name,found); }
    catch(e){ if(e.name!=='AbortError') viaInput(); } };
  const list=(a)=>a.length<2?a[0]:a.slice(0,-1).join(', ')+' and '+a[a.length-1], f=fresh?nw.found:[];
  // side bar views: nothing is open yet, so every view but Files says what it will hold
  const V={pages:['Pages','Open a project to see its pages.'],files:['Files',''],search:['Search','Open a project to search its files.'],images:['Images','Open a project to see its images.'],run:['Run','Open a project to run it.'],git:['Source control','Open a project to see its changes.'],comments:['Comments','Open a project to see its comments.'],settings:['Settings','Open a project to change its settings.']}, view={};
  for(const k in V){ const yes=s.p1Side&&s.p1View===k; view['p1o_'+k]=yes?'y':'n'; view['p1p_'+k]=String(yes); view['p1v_'+k]=()=>self.setState(yes?{p1Side:false}:{p1View:k,p1Side:true}); }
  // project search
  const t=(s.p1Qt||'').trim().toLowerCase(), names={0:'harbor',1:'fieldnotes',2:'atlas'}; if(nw) names[3]=nw.name;
  const hit=[3,0,1,2].filter(i=>names[i]&&names[i].toLowerCase().includes(t)), all=[...hit,4], at=Math.min(s.p1Qi,all.length-1), back=()=>setTimeout(()=>{ const e=document.querySelector('.p1 .v-cmd'); if(e) e.focus(); },40);
  const go=(i)=>{ self.setState({p1Q:false}); back(); if(i===4) open(); else self.setState({proj:i,step:0}); }, quick={};
  for(let i=0;i<5;i++){ quick['p1qs'+i]=all.includes(i); quick['p1qo'+i]=all[at]===i?'y':'n'; quick['p1qk'+i]=()=>go(i); }
  return { ...view,...quick,
    p1Yes:true,p1Side:s.p1Side?'y':'n',p1SideOn:s.p1Side,p1SideOff:!s.p1Side,p1SideP:String(s.p1Side),p1SideT:set({p1Side:!s.p1Side}),
    p1vT:V[s.p1View][0],p1vP:V[s.p1View][1],p1Files:s.p1View==='files',p1Other:s.p1View!=='files',
    p1s0:s.p1f0,p1h0:!s.p1f0,p1x0:String(s.p1f0),p1t0:set({p1f0:!s.p1f0}),p1s1:s.p1f1,p1h1:!s.p1f1,p1x1:String(s.p1f1),p1t1:set({p1f1:!s.p1f1}),
    p1Q:s.p1Q,p1Qt:s.p1Qt,p1Qno:!hit.length,p1Qty:(e)=>self.setState({p1Qt:e.target.value,p1Qi:0}),p1Qx:()=>self.setState({p1Q:false}),
    p1Quick:()=>{ self.setState({p1Q:true,p1Qt:'',p1Qi:0}); setTimeout(()=>{ const e=document.querySelector('.p1-qi'); if(e) e.focus(); },40); },
    p1Qkey:(e)=>{ const n=all.length; if(e.key==='Escape'){ self.setState({p1Q:false}); back(); } else if(e.key==='ArrowDown'||e.key==='ArrowUp'){ e.preventDefault(); self.setState({p1Qi:(at+(e.key==='ArrowDown'?1:n-1))%n}); } else if(e.key==='Enter'&&e.target.tagName==='INPUT'){ e.preventDefault(); go(all[at]); } },
    p1m0:on(0),p1m1:on(1),p1m2:on(2),
    p1a0:String(on(0)),p1a1:String(on(1)),p1a2:String(on(2)),p1a3:String(fresh),p1k3:fresh?'y':'n',
    p1Has:Boolean(nw),p1NewName:nw?nw.name:'',p1Pick3:set({proj:3,step:0}),p1Open:open,
    p1Name:p.n,p1Info:!v.asking&&!fresh,p1Fresh:fresh,p1Two:c.length>1,
    p1c0:cmd(0),p1w0:c[0][1],p1c1:c[1]?cmd(1):'',p1w1:c[1]?c[1][1]:'',p1Branch:p.b,
    p1Slot:!fresh,p1Know:know,p1Ran:s.proj!==0||Boolean(s.p2saved),p1Unread:!know,
    p1FreshP:f.length?`Next, your agent would read ${list(f)} and propose how to start this project. Only harbor runs in this prototype.`:'There is no README, Makefile or package file at the top of this folder. Check that you picked the main project folder.'
  };
}})
